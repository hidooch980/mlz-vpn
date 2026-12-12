package orchestrator

import (
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func TestActivationGateRequiresDisconnectedAndExcludesLifecycle(t *testing.T) {
	o := &Orchestrator{state: model.StateDisconnected}

	release, err := o.AcquireCoreActivationGate()
	if err != nil {
		t.Fatal(err)
	}
	if o.maintenanceMu.TryRLock() {
		o.maintenanceMu.RUnlock()
		t.Fatal("connect/disconnect lifecycle entered during activation lease")
	}
	release()
	if !o.maintenanceMu.TryRLock() {
		t.Fatal("lifecycle lock remained blocked after activation release")
	}
	o.maintenanceMu.RUnlock()

	o.mu.Lock()
	o.state = model.StateConnected
	o.mu.Unlock()
	if _, err := o.AcquireCoreActivationGate(); err == nil {
		t.Fatal("activation gate granted while VPN is connected")
	}

	o.mu.Lock()
	o.state = model.StateDisconnected
	o.mu.Unlock()
	o.ksMu.Lock()
	o.lockdownActive = true
	o.ksMu.Unlock()
	if _, err := o.AcquireCoreActivationGate(); err == nil {
		t.Fatal("activation gate granted while kill-switch lockdown is active")
	}
	if !o.maintenanceMu.TryRLock() {
		t.Fatal("maintenance lock leaked after lockdown rejection")
	}
	o.maintenanceMu.RUnlock()
}
