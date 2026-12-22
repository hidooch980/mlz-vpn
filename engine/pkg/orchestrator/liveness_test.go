package orchestrator

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
)

// proberRunner is a stub core runner that also measures node delays, like
// the desktop runner's temporary sing-box prober.
type proberRunner struct {
	stubRunner
	mu      sync.Mutex
	alive   map[string]bool // address -> alive
	calls   int
	maxSeen int
	sleep   time.Duration
}

func (p *proberRunner) ProbeNodeDelays(ctx context.Context, nodes []model.Node) (map[string]int, error) {
	p.mu.Lock()
	p.calls++
	p.maxSeen = max(p.maxSeen, len(nodes))
	p.mu.Unlock()
	if p.sleep > 0 {
		select {
		case <-time.After(p.sleep):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	out := map[string]int{}
	for _, n := range nodes {
		if p.alive[n.Address] {
			out[n.ID] = 50
		}
	}
	return out, nil
}

func node(addr string) model.Node {
	return model.Node{Protocol: "trojan", Address: addr, Port: 443, Params: map[string]string{"password": "pw"}}
}

func TestRetestNewNodesMarksDeadAndFiltersThem(t *testing.T) {
	runner := &proberRunner{alive: map[string]bool{"a.example": true, "c.example": true}}
	o := New(Config{CacheDir: t.TempDir(), DisableHealthCheck: true}, runner)
	nodes := []model.Node{node("a.example"), node("b.example"), node("c.example")}

	tested, dead := o.RetestNewNodes(context.Background(), nodes)
	if tested != 3 || dead != 1 {
		t.Fatalf("tested=%d dead=%d, want 3/1", tested, dead)
	}
	kept := o.live.filterDead(nodes)
	if len(kept) != 2 || kept[0].Address != "a.example" || kept[1].Address != "c.example" {
		t.Fatalf("dead node not filtered: %+v", kept)
	}
	// Already-tested servers are not re-tested on the next feed update.
	if tested, _ := o.RetestNewNodes(context.Background(), nodes); tested != 0 {
		t.Fatalf("verified/dead servers re-tested: %d", tested)
	}
	// If everything is dead, auto-connect still gets the full list.
	o.live.markDead(nodes[0])
	o.live.markDead(nodes[2])
	if got := o.live.filterDead(nodes); len(got) != 3 {
		t.Fatalf("all-dead must fall back to full list, got %d", len(got))
	}
}

func TestRetestRunsInParallelBatchesWithinBudget(t *testing.T) {
	oldBudget, oldConc := probe.ServerTestBudget, probe.FeedRetestConcurrency
	probe.ServerTestBudget, probe.FeedRetestConcurrency = 300*time.Millisecond, 4
	defer func() { probe.ServerTestBudget, probe.FeedRetestConcurrency = oldBudget, oldConc }()

	runner := &proberRunner{alive: map[string]bool{}, sleep: time.Second} // slower than budget
	o := New(Config{CacheDir: t.TempDir(), DisableHealthCheck: true}, runner)
	var nodes []model.Node
	for _, a := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"} {
		nodes = append(nodes, node(a+".example"))
	}
	start := time.Now()
	tested, _ := o.RetestNewNodes(context.Background(), nodes)
	if runner.maxSeen > 4 || runner.calls != 3 {
		t.Fatalf("want 3 batches of <=4, got %d calls, max batch %d", runner.calls, runner.maxSeen)
	}
	if el := time.Since(start); el > 3*probe.ServerTestBudget+500*time.Millisecond {
		t.Fatalf("re-test took %v; each batch must be capped by the budget", el)
	}
	// A prober that errors (here: hit the budget) proves nothing about the
	// servers, so none are marked dead.
	if tested != 0 || len(o.live.filterDead(nodes)) != len(nodes) {
		t.Fatalf("prober errors must not mark servers dead (tested=%d)", tested)
	}
}

func TestRetestTCPFallbackWhenDisconnected(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	closedPort := closed.Addr().(*net.TCPAddr).Port
	closed.Close()

	o := New(Config{CacheDir: t.TempDir(), DisableHealthCheck: true}, &stubRunner{})
	up := model.Node{Protocol: "trojan", Address: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port}
	down := model.Node{Protocol: "trojan", Address: "127.0.0.1", Port: closedPort}
	tested, dead := o.RetestNewNodes(context.Background(), []model.Node{up, down})
	if tested != 2 || dead != 1 {
		t.Fatalf("tested=%d dead=%d", tested, dead)
	}
	o.state = model.StateConnected
	if tested, _ := o.RetestNewNodes(context.Background(), []model.Node{node("x.example")}); tested != 0 {
		t.Fatal("TCP fallback must not run through a connected tunnel")
	}
}

func TestHealthMonitorFailsOverAfterConsecutiveFailures(t *testing.T) {
	oldI, oldN := probe.ActiveHealthInterval, probe.HealthFailuresBeforeFailover
	probe.ActiveHealthInterval, probe.HealthFailuresBeforeFailover = 10*time.Millisecond, 2
	defer func() { probe.ActiveHealthInterval, probe.HealthFailuresBeforeFailover = oldI, oldN }()

	o := New(Config{CacheDir: t.TempDir(), DisableHealthCheck: true}, &stubRunner{})
	// pass, fail, pass, fail, fail -> failover on the 5th check only.
	pattern := []bool{true, false, true, false, false}
	var checks atomic.Int32
	o.live.check = func(context.Context) error {
		i := int(checks.Add(1)) - 1
		if i < len(pattern) && pattern[i] {
			return nil
		}
		return errors.New("204 failed")
	}
	failed := make(chan model.Node, 1)
	o.live.failover = func(_ context.Context, _ ConnectRequest, n model.Node) { failed <- n }

	active := node("active.example")
	o.startHealthMonitor(ConnectRequest{}, active)
	select {
	case n := <-failed:
		if n.Address != "active.example" {
			t.Fatalf("failover for wrong node %q", n.Address)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no failover after consecutive failures")
	}
	if got := checks.Load(); got != 5 {
		t.Fatalf("failover after %d checks, want 5 (one failure alone must not fail over)", got)
	}
	if len(o.live.filterDead([]model.Node{active, node("other.example")})) != 1 {
		t.Fatal("failed active server must be marked dead")
	}
}

func TestHealthMonitorStopsOnDisconnect(t *testing.T) {
	oldI := probe.ActiveHealthInterval
	probe.ActiveHealthInterval = 10 * time.Millisecond
	defer func() { probe.ActiveHealthInterval = oldI }()

	o := New(Config{CacheDir: t.TempDir(), DisableHealthCheck: true}, &stubRunner{})
	var checks atomic.Int32
	o.live.check = func(context.Context) error { checks.Add(1); return nil }
	o.startHealthMonitor(ConnectRequest{}, node("a.example"))
	time.Sleep(60 * time.Millisecond)
	_ = o.Disconnect()
	after := checks.Load()
	if after == 0 {
		t.Fatal("monitor never checked")
	}
	time.Sleep(60 * time.Millisecond)
	if checks.Load() > after+1 {
		t.Fatal("monitor kept running after disconnect")
	}
}

func TestHealthIntervalThrottling(t *testing.T) {
	o := New(Config{CacheDir: t.TempDir(), FeedSource: subscription.FeedSourceConfig{}}, &stubRunner{})
	if got := o.healthInterval(); got != probe.ActiveHealthInterval {
		t.Fatalf("screen on: %v", got)
	}
	o.SetPowerState(false, false)
	if got := o.healthInterval(); got != probe.ActiveHealthIntervalThrottled {
		t.Fatalf("screen off must throttle: %v", got)
	}
	o.SetPowerState(true, true)
	if got := o.healthInterval(); got != probe.ActiveHealthIntervalThrottled {
		t.Fatalf("battery saver must throttle: %v", got)
	}
	o.SetPowerState(true, false)
	o.batterySaver = true // app-level battery-saver mode from ConnectRequest
	if got := o.healthInterval(); got != probe.ActiveHealthIntervalThrottled {
		t.Fatalf("battery-saver connect mode must throttle: %v", got)
	}
	if probe.ActiveHealthInterval != 10*time.Second || probe.ServerTestBudget != 10*time.Second {
		t.Fatal("default budgets must be 10 s")
	}
}

// Wave 2.5.0: the TCP-only Android re-test must not mark UDP nodes dead;
// they stay candidates for the real connect loop.
func TestRetestTCPFallbackSkipsUDP(t *testing.T) {
	o := New(Config{CacheDir: t.TempDir(), DisableHealthCheck: true}, &stubRunner{})
	hy2 := model.Node{Protocol: "hysteria2", Address: "127.0.0.1", Port: 9}
	tuic := model.Node{Protocol: "tuic", Address: "127.0.0.1", Port: 10}
	tested, dead := o.RetestNewNodes(context.Background(), []model.Node{hy2, tuic})
	if tested != 0 || dead != 0 {
		t.Fatalf("UDP nodes must not be TCP-tested: tested=%d dead=%d", tested, dead)
	}
	if o.live.isDead(hy2, time.Now()) || o.live.isDead(tuic, time.Now()) {
		t.Fatal("UDP nodes marked dead by TCP fallback")
	}
	if kept := o.live.filterDead([]model.Node{hy2, tuic}); len(kept) != 2 {
		t.Fatalf("UDP nodes filtered as dead: %d kept", len(kept))
	}
}
