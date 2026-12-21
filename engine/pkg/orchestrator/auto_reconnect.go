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

	// Give the new network a moment to settle, then verify the tunnel still
	// carries traffic. A healthy tunnel is left completely alone.
	checkCtx, cancel := context.WithTimeout(ctx, probe.ActiveHealthTimeout)
	err := o.checkActive(checkCtx)
	cancel()
	if err == nil {
		return false
	}
	o.live.markDead(active)
	o.failoverFrom(ctx, req, active)
	return true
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
