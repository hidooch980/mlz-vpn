package orchestrator

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
)

// blockingRunner holds StartSingBox until the attempt is cancelled or release
// is closed, and records how many starts overlapped.
type blockingRunner struct {
	started      chan struct{}
	startCalls   chan struct{}
	cancelled    chan struct{}
	release      chan struct{}
	inFlight     atomic.Int32
	maxSeen      atomic.Int32
	running      atomic.Bool
	stopOverlappedStart atomic.Bool
	once         sync.Once
	cancelOnce   sync.Once
}

func newBlockingRunner() *blockingRunner {
	return &blockingRunner{
		started:    make(chan struct{}),
		startCalls: make(chan struct{}, 4),
		cancelled:  make(chan struct{}),
		release:    make(chan struct{}),
	}
}

func (b *blockingRunner) StartSingBox(ctx context.Context, _ []byte) error {
	b.startCalls <- struct{}{}
	n := b.inFlight.Add(1)
	defer b.inFlight.Add(-1)
	for {
		m := b.maxSeen.Load()
		if n <= m || b.maxSeen.CompareAndSwap(m, n) {
			break
		}
	}
	b.once.Do(func() { close(b.started) })
	select {
	case <-ctx.Done():
		b.cancelOnce.Do(func() { close(b.cancelled) })
		return ctx.Err()
	case <-b.release:
		b.running.Store(true)
		return nil
	}
}
func (b *blockingRunner) StopSingBox() error {
	if b.inFlight.Load() != 0 {
		b.stopOverlappedStart.Store(true)
	}
	b.running.Store(false)
	return nil
}
func (b *blockingRunner) StartXray(_ context.Context, _ []byte) error { return nil }
func (b *blockingRunner) StopXray() error                             { return nil }

func guardTestOrchestrator(t *testing.T, runner CoreRunner) *Orchestrator {
	t.Helper()
	o := New(Config{
		DisableFallback:    true,
		CacheDir:           t.TempDir(),
		DisableHealthCheck: true,
		FeedSource: subscription.FeedSourceConfig{
			EmbeddedSeeds: []model.FeedNode{{
				ID:        "de-1",
				Engine:    model.CoreSingBox,
				Protocol:  "trojan",
				Region:    "DE",
				Weight:    0.9,
				ConfigURI: "trojan://pass@de.example.com:443?sni=de.example.com#DE",
			}},
		},
	}, runner)
	o.dialer = stubDialer{}
	o.prober = stubProber{}
	return o
}

func tunReq() ConnectRequest {
	return ConnectRequest{TunnelMode: model.TunnelModeTUN, EngineMode: model.EngineModeAuto, Country: model.CountryPreference{Auto: true}}
}

// Regression: a Disconnect issued while connecting used to be overwritten by
// the attempt's late "connected" state, leaving cores running behind a UI
// that showed "disconnected".
func TestDisconnectDuringConnectWins(t *testing.T) {
	runner := newBlockingRunner()
	o := guardTestOrchestrator(t, runner)

	done := make(chan error, 1)
	go func() { done <- o.Connect(context.Background(), tunReq()) }()

	select {
	case <-runner.started:
	case <-time.After(5 * time.Second):
		t.Fatal("connect never reached the core start")
	}
	// Drain the first invocation marker so the later wait proves that the
	// superseding attempt itself reaches StartSingBox.
	select {
	case <-runner.startCalls:
	case <-time.After(5 * time.Second):
		t.Fatal("first connect did not enter the core start")
	}
	if got := o.Snapshot().State; got != model.StateConnecting {
		t.Fatalf("expected connecting while the core starts, got %s", got)
	}
	if err := o.Disconnect(); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-done:
		if !errors.Is(err, ErrConnectAborted) {
			t.Fatalf("expected ErrConnectAborted, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("connect did not unwind after disconnect")
	}
	snap := o.Snapshot()
	if snap.State != model.StateDisconnected || snap.ErrorMessageFA != "" {
		t.Fatalf("expected clean disconnected state, got %+v", snap)
	}
	if runner.running.Load() {
		t.Fatal("core left running after an aborted connect")
	}
	if runner.stopOverlappedStart.Load() {
		t.Fatal("StopSingBox overlapped an in-flight StartSingBox")
	}
}

// Regression: two overlapping Connect calls used to start cores in parallel.
func TestConcurrentConnectsAreSerialized(t *testing.T) {
	runner := newBlockingRunner()
	o := guardTestOrchestrator(t, runner)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Add(1)
	go func() { defer wg.Done(); errs[0] = o.Connect(context.Background(), tunReq()) }()
	<-runner.started
	wg.Add(1)
	go func() { defer wg.Done(); errs[1] = o.Connect(context.Background(), tunReq()) }()

	// Wait for the first runner to observe cancellation, then for the second
	// runner invocation. This proves the newer attempt reached the serialized
	// start path without relying on scheduler timing or a fixed sleep.
	select {
	case <-runner.cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("second connect did not cancel the first attempt")
	}
	select {
	case <-runner.startCalls:
	case <-time.After(5 * time.Second):
		t.Fatal("second connect did not reach the core start")
	}
	close(runner.release)
	wg.Wait()

	if runner.maxSeen.Load() > 1 {
		t.Fatalf("core starts overlapped: %d at once", runner.maxSeen.Load())
	}
	if !errors.Is(errs[0], ErrConnectAborted) {
		t.Fatalf("first attempt should be superseded, got %v", errs[0])
	}
	if errs[1] != nil {
		t.Fatalf("second attempt should connect, got %v", errs[1])
	}
	if got := o.Snapshot().State; got != model.StateConnected {
		t.Fatalf("expected connected, got %s", got)
	}
}

// Regression: an expired caller deadline must surface as a timeout, not as a
// silent "disconnected".
func TestConnectDeadlineReportsTimeout(t *testing.T) {
	runner := newBlockingRunner()
	o := guardTestOrchestrator(t, runner)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	err := o.Connect(ctx, tunReq())
	if !errors.Is(err, ErrConnectAborted) {
		t.Fatalf("expected aborted, got %v", err)
	}
	snap := o.Snapshot()
	if snap.State != model.StateError || snap.ErrorMessageFA == "" {
		t.Fatalf("expected a Persian timeout error, got %+v", snap)
	}
}

// Regression: Disconnect left the previous failure text and the tunnel's exit
// IP in the snapshot.
func TestDisconnectClearsErrorAndExitIP(t *testing.T) {
	o := guardTestOrchestrator(t, &stubRunner{})
	o.failWith("خطای قبلی")
	o.mu.Lock()
	o.lastIPTest = &model.IPTestResult{PublicIP: "203.0.113.9"}
	o.mu.Unlock()
	_ = o.Disconnect()
	snap := o.Snapshot()
	if snap.ErrorMessageFA != "" || snap.LastIPTest != nil {
		t.Fatalf("disconnect kept stale data: %+v", snap)
	}
}

// Regression: a failed reconnect stopped the cores but left the Windows system
// proxy pointing at the dead local port, cutting the user's internet, and
// leaked the old session's telemetry goroutine.
func TestFailedReconnectClearsProxyAndTelemetry(t *testing.T) {
	o := New(Config{CacheDir: t.TempDir(), DisableHealthCheck: true, DisableFallback: true}, &stubRunner{})
	o.dialer = stubDialer{}
	o.prober = stubProber{}
	telCtx, telCancel := context.WithCancel(context.Background())
	o.mu.Lock()
	o.proxyApplied = true
	o.telemetryCancel = telCancel
	o.mu.Unlock()

	if err := o.Connect(context.Background(), tunReq()); err == nil {
		t.Fatal("expected failure without any nodes")
	}
	o.mu.RLock()
	applied := o.proxyApplied
	o.mu.RUnlock()
	if applied {
		t.Fatal("system proxy still marked applied after a failed connect")
	}
	if telCtx.Err() == nil {
		t.Fatal("old telemetry stream was not cancelled")
	}
}
