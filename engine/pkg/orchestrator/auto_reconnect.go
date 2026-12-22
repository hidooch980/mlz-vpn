package orchestrator

import (
	"context"
	"runtime"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
)

// Auto-reconnect after a network change (wave 1.1.0). The setting defaults
// ON because it only ever acts while the user is already connected: it
// re-checks the active server immediately instead of waiting for the health
// monitor, and fails over only when that check fails. It never connects a
// disconnected app on its own — that is the separate, default-OFF
// auto-connect-on-boot setting in the UI.

// SetAutoReconnect stores the user's auto-reconnect preference.
func (o *Orchestrator) SetAutoReconnect(enabled bool) {
	o.mu.Lock()
	o.autoReconnect = enabled
	o.mu.Unlock()
}

// AutoReconnect reports the current preference.
func (o *Orchestrator) AutoReconnect() bool {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.autoReconnect
}

// maybeAutoReconnect schedules the wave 1.1.0 tunnel re-check after a
// network change. NotifyNetworkChanged (resilience.go) calls it; it returns
// true when a check was scheduled.
func (o *Orchestrator) maybeAutoReconnect() bool {
	o.mu.RLock()
	eligible := o.autoReconnect && o.state == model.StateConnected && o.activeNode != nil
	o.mu.RUnlock()
	if !eligible {
		return false
	}
	go o.networkChanged(context.Background(), time.Now())
	return true
}

// Wave 2.2.0 auto-reconnect hardening: the new network gets a moment to
// settle before the tunnel is judged, a single failed check is confirmed
// once before failing over, and a loop guard caps network-change
// failovers so a flapping interface can never spin connect/disconnect
// forever. Vars (not consts) so tests can shrink them.
var (
	networkSettleDelay  = 1200 * time.Millisecond
	autoReconnectMaxPer = 5
	autoReconnectWindow = 10 * time.Minute
)

func (o *Orchestrator) networkChanged(ctx context.Context, now time.Time) bool {
	o.mu.Lock()
	if !o.autoReconnect || o.state != model.StateConnected || o.activeNode == nil {
		o.mu.Unlock()
		return false
	}
	// Debounce: interface flaps arrive in bursts; one check per window.
	if !o.lastNetworkChange.IsZero() && now.Sub(o.lastNetworkChange) < 3*time.Second {
		o.mu.Unlock()
		return false
	}
	o.lastNetworkChange = now
	active := *o.activeNode
	req := o.lastConnectReq
	o.mu.Unlock()

	// Give the new network a moment to settle (Wi-Fi association, DHCP,
	// cellular re-attach), then verify the tunnel still carries traffic.
	// A healthy tunnel is left completely alone.
	if !sleepCtx(ctx, networkSettleDelay) {
		return false
	}
	if o.tunnelHealthy(ctx) {
		return false
	}
	// One failed check right after a network change can be the network
	// still settling; confirm once before tearing the tunnel down.
	if !sleepCtx(ctx, networkSettleDelay/2) {
		return false
	}
	if o.tunnelHealthy(ctx) {
		return false
	}
	// Loop guard: too many network-change failovers in the window means
	// the interface is flapping; stand down and let the liveness monitor
	// and the user decide instead of spinning.
	o.mu.Lock()
	cutoff := now.Add(-autoReconnectWindow)
	kept := o.autoReconnectLog[:0]
	for _, at := range o.autoReconnectLog {
		if at.After(cutoff) {
			kept = append(kept, at)
		}
	}
	o.autoReconnectLog = kept
	if len(o.autoReconnectLog) >= autoReconnectMaxPer {
		o.mu.Unlock()
		return false
	}
	o.autoReconnectLog = append(o.autoReconnectLog, now)
	o.autoReconnectCount++
	o.lastAutoReconnect = now
	o.mu.Unlock()

	o.live.markDead(active)
	o.failoverFrom(ctx, req, active)
	return true
}

// tunnelHealthy runs one bounded end-to-end check of the active tunnel.
func (o *Orchestrator) tunnelHealthy(ctx context.Context) bool {
	checkCtx, cancel := context.WithTimeout(ctx, probe.ActiveHealthTimeout)
	defer cancel()
	return o.checkActive(checkCtx) == nil
}

// sleepCtx sleeps or reports context cancellation.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// watchNetworkChanges polls the interface fingerprint on desktop platforms
// (Android reports changes through its ConnectivityManager callback instead)
// and notifies the auto-reconnect logic on change. Polling is cheap and
// only acts while connected.
func (o *Orchestrator) watchNetworkChanges(ctx context.Context) {
	if runtime.GOOS == "android" {
		return
	}
	last := o.NetworkKey()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			current := o.NetworkKey()
			if current != last {
				last = current
				o.NotifyNetworkChanged()
			}
		}
	}
}
