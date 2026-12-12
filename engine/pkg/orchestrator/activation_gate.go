package orchestrator

import (
	"fmt"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// AcquireCoreActivationGate obtains an exclusive maintenance lease and only
// grants it while the VPN is fully disconnected. The caller must invoke the
// returned release function after the activation transaction completes.
func (o *Orchestrator) AcquireCoreActivationGate() (func(),error) {
	if o==nil{return nil,fmt.Errorf("orchestrator is unavailable")}
	deadline:=time.Now().Add(10*time.Second)
	for !o.maintenanceMu.TryLock() {
		if time.Now().After(deadline){return nil,fmt.Errorf("timed out waiting for VPN lifecycle to become idle")}
		time.Sleep(25*time.Millisecond)
	}
	o.mu.RLock()
	disconnected:=o.state==model.StateDisconnected
	o.mu.RUnlock()
	if !disconnected {
		o.maintenanceMu.Unlock()
		return nil,fmt.Errorf("core activation is forbidden unless the VPN is disconnected")
	}
	return o.maintenanceMu.Unlock,nil
}
