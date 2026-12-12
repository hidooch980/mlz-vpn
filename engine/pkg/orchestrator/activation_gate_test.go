package orchestrator

import (
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func TestActivationGateRequiresDisconnectedAndExcludesLifecycle(t *testing.T) {
	o:=&Orchestrator{state:model.StateDisconnected}
	release,err:=o.AcquireCoreActivationGate()
	if err!=nil{t.Fatal(err)}
	acquired:=make(chan struct{})
	go func(){
		o.maintenanceMu.RLock()
		close(acquired)
		o.maintenanceMu.RUnlock()
	}()
	select {
	case <-acquired:
		t.Fatal("connect/disconnect lifecycle entered during activation lease")
	case <-time.After(30*time.Millisecond):
	}
	release()
	select {
	case <-acquired:
	case <-time.After(time.Second):
		t.Fatal("lifecycle lock remained blocked after activation release")
	}
	o.mu.Lock()
	o.state=model.StateConnected
	o.mu.Unlock()
	if _,err:=o.AcquireCoreActivationGate();err==nil{
		t.Fatal("activation gate granted while VPN is connected")
	}
}
