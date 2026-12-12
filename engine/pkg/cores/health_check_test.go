package cores

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/updater"
)

func TestCoreHealthCheckRejectsUnsupportedAndEmptyCandidates(t *testing.T) {
	if err:=NewCoreHealthCheck("tor")(updater.InstalledCore{EntryPointPath:"/tmp/tor"});err==nil{
		t.Fatal("unsupported component received an unsafe generic health check")
	}
	if err:=NewCoreHealthCheck("sing-box")(updater.InstalledCore{});err==nil{
		t.Fatal("empty candidate path accepted")
	}
}

func TestCoreHealthCheckRunsSupportedInstalledCLIsWhenAvailable(t *testing.T) {
	for _,component:=range []string{"sing-box","xray"}{
		component:=component
		t.Run(component,func(t *testing.T){
			bin,err:=exec.LookPath(component)
			if err!=nil{t.Skipf("%s binary not installed in this test environment",component)}
			if err:=NewCoreHealthCheck(component)(updater.InstalledCore{Version:"",EntryPointPath:filepath.Clean(bin)});err!=nil{
				t.Fatalf("%s version health check failed: %v",component,err)
			}
		})
	}
}
