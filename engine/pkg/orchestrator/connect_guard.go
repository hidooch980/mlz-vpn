package orchestrator

import (
	"context"
	"errors"
	"sync"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// ErrConnectAborted is returned when a connect attempt was cancelled by
// Disconnect or by a newer Connect (the user's own action).
var ErrConnectAborted = errors.New("connect aborted")

// ErrConnectTimeout is returned when the caller's overall connect budget
// expired (wave 2.5.0). It is deliberately distinct from ErrConnectAborted:
// a timeout is a failure the user must see («زمان اتصال به پایان رسید»),
// while a user cancel is silent. Before this split the timeout was joined
// into ErrConnectAborted and the Android UI showed plain "disconnected"
// with no error after minutes of searching.
var ErrConnectTimeout = errors.New("connect timeout")

// connectGuard serializes connection attempts. Without it a double tap, an
// auto-heal and a user connect could start cores concurrently, and a
// Disconnect issued while connecting was overwritten by the late "connected"
// state of the attempt still running.
type connectGuard struct {
	serial sync.Mutex // held for the whole attempt
	seq    uint64     // guarded by Orchestrator.mu
	cancel context.CancelFunc
}

// cancelInFlightLocked cancels the running attempt. o.mu must be held.
func (g *connectGuard) cancelInFlightLocked() {
	if g.cancel != nil {
		g.cancel()
		g.cancel = nil
	}
}

// Connect runs one connection attempt. A newer Connect cancels an older one
// and waits for it to unwind; Disconnect cancels it without waiting, so the
// UI thread on Android never blocks behind a slow probe.
func (o *Orchestrator) Connect(ctx context.Context, req ConnectRequest) error {
	if ctx == nil {
		ctx = context.Background()
	}
	attemptCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	o.mu.Lock()
	o.guard.cancelInFlightLocked()
	o.guard.seq++
	seq := o.guard.seq
	o.guard.cancel = cancel
	o.mu.Unlock()

	o.guard.serial.Lock()
	defer o.guard.serial.Unlock()
	defer func() {
		o.mu.Lock()
		if o.guard.seq == seq {
			o.guard.cancel = nil
		}
		o.mu.Unlock()
	}()

	if err := attemptCtx.Err(); err != nil {
		return o.abortConnect(ctx, seq, err)
	}

	// The previous session's telemetry stream must not outlive it: when this
	// attempt fails it would otherwise keep polling a dead Clash API forever.
	o.mu.Lock()
	if o.telemetryCancel != nil {
		o.telemetryCancel()
		o.telemetryCancel = nil
	}
	o.mu.Unlock()

	err := o.connect(attemptCtx, req)
	if err == nil {
		return nil
	}
	if attemptCtx.Err() != nil {
		return o.abortConnect(ctx, seq, attemptCtx.Err())
	}
	// A failed attempt has already stopped its cores. A system proxy left from
	// the previous session would now point at a dead port and cut the user's
	// whole internet, so it is cleared too.
	o.clearSystemProxyIfApplied()
	return err
}

// abortConnect tears down whatever a cancelled attempt started and reports
// the state the user asked for: disconnected after a disconnect, or a timeout
// message when the caller's deadline expired.
func (o *Orchestrator) abortConnect(parent context.Context, seq uint64, cause error) error {
	o.stopCores()
	o.stopFallback()
	o.clearSystemProxyIfApplied()

	timedOut := errors.Is(parent.Err(), context.DeadlineExceeded)
	o.mu.Lock()
	if o.guard.seq == seq {
		o.activeNode = nil
		o.stats.UploadBPS = 0
		o.stats.DownloadBPS = 0
		if timedOut {
			o.state = model.StateError
			o.errorMsgFA = "زمان اتصال به پایان رسید؛ سرور سالمی در مهلت مقرر پیدا نشد. دوباره تلاش کنید."
			o.lastAttemptFA = o.errorMsgFA
		} else {
			o.state = model.StateDisconnected
			o.errorMsgFA = ""
		}
	}
	o.mu.Unlock()
	if timedOut {
		return errors.Join(ErrConnectTimeout, cause)
	}
	return errors.Join(ErrConnectAborted, cause)
}

func (o *Orchestrator) clearSystemProxyIfApplied() {
	o.mu.Lock()
	applied := o.proxyApplied
	o.proxyApplied = false
	o.mu.Unlock()
	if applied {
		_ = clearSystemProxyFn()
	}
}

// BuildInfo reports the engine version for the health endpoint.
func (o *Orchestrator) BuildInfo() (version string, build int) {
	return o.cfg.CurrentVersion, o.cfg.CurrentBuild
}
