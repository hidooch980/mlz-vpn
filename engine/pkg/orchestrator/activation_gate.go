package orchestrator

import (
	"fmt"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// AcquireCoreActivationGate obtains an exclusive maintenance lease and only
// grants it while the VPN is disconnected and the kill-switch is not holding
// traffic in lockdown. The caller must invoke release after activation.
func (o *Orchestrator) AcquireCoreActivationGate() (func(), error) {
	if o == nil {
		return nil, fmt.Errorf("orchestrator is unavailable")
	}
	deadline := time.Now().Add(10 * time.Second)
	for !o.maintenanceMu.TryLock() {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timed out waiting for VPN lifecycle to become idle")
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Keep the same lock order used by the kill-switch lifecycle: ksMu, then mu.
	// This makes the lockdown check atomic with respect to arm/release operations.
	o.ksMu.Lock()
	defer o.ksMu.Unlock()

	o.mu.RLock()
	disconnected := o.state == model.StateDisconnected
	lockdown := o.lockdownActive
	o.mu.RUnlock()

	if !disconnected {
		o.maintenanceMu.Unlock()
		return nil, fmt.Errorf("core activation is forbidden unless the VPN is disconnected")
	}
	if lockdown {
		o.maintenanceMu.Unlock()
		return nil, fmt.Errorf("core activation is forbidden while kill-switch lockdown is active")
	}
	return o.maintenanceMu.Unlock, nil
}
