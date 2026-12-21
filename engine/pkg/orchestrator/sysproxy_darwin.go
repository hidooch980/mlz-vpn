//go:build darwin

package orchestrator

import (
	"fmt"
	"os/exec"
	"sync"
)

// macOS system proxy (wave 2.0.0, adapter-ready): networksetup per active
// network service, snapshot/restore like Windows and Linux. This code is
// cross-compile-verified and its command plans are unit-tested, but it has
// NOT run on a real Mac in this project yet; modern macOS may require
// administrator rights for networksetup changes, in which case Apply
// fails closed with the real error and TUN mode is the path. Never claim
// macOS proxy mode is proven until it runs on hardware.

type macProxySnapshot struct {
	mu       sync.Mutex
	active   bool
	services map[string]map[string]macProxyState // service -> set-flag -> prior
}

var darwinProxyState macProxySnapshot

func runProxyCommand(c proxyCommand) error {
	out, err := exec.Command(c.name, c.args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w (%s)", c, err, string(out))
	}
	return nil
}

var macGetFlags = map[string]string{
	"-setwebproxy":           "-getwebproxy",
	"-setsecurewebproxy":     "-getsecurewebproxy",
	"-setsocksfirewallproxy": "-getsocksfirewallproxy",
}

// ApplySystemProxy points every active network service at the local
// mixed inbound.
func ApplySystemProxy(port int) error {
	if err := validateProxyPort(port); err != nil {
		return err
	}
	darwinProxyState.mu.Lock()
	defer darwinProxyState.mu.Unlock()
	if !darwinProxyState.active {
		out, err := exec.Command("networksetup", "-listallnetworkservices").Output()
		if err != nil {
			return fmt.Errorf("networksetup -listallnetworkservices: %w", err)
		}
		services := parseNetworkServices(string(out))
		if len(services) == 0 {
			return fmt.Errorf("هیچ سرویس شبکهٔ فعالی در macOS پیدا نشد؛ پراکسی سیستم تنظیم نشد")
		}
		darwinProxyState.services = map[string]map[string]macProxyState{}
		for _, svc := range services {
			states := map[string]macProxyState{}
			for setFlag, getFlag := range macGetFlags {
				o, err := exec.Command("networksetup", getFlag, svc).Output()
				if err == nil {
					states[setFlag] = parseMacProxyState(string(o))
				}
			}
			darwinProxyState.services[svc] = states
		}
		darwinProxyState.active = true
	}
	for svc := range darwinProxyState.services {
		for _, c := range macApplyCommands(svc, port) {
			if err := runProxyCommand(c); err != nil {
				_ = restoreMacLocked()
				return err
			}
		}
	}
	return nil
}

// ClearSystemProxy restores the exact per-service values captured by Apply.
func ClearSystemProxy() error {
	darwinProxyState.mu.Lock()
	defer darwinProxyState.mu.Unlock()
	if !darwinProxyState.active {
		return nil
	}
	return restoreMacLocked()
}

func restoreMacLocked() error {
	var firstErr error
	for svc, states := range darwinProxyState.services {
		for _, c := range macRestoreCommands(svc, states) {
			if err := runProxyCommand(c); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	darwinProxyState.active = false
	darwinProxyState.services = nil
	return firstErr
}
