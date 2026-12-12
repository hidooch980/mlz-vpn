package cores

import (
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
