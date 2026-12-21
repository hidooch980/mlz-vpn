//go:build linux

package orchestrator

import (
	"fmt"
	"os/exec"
	"sync"
)

// Linux system proxy (wave 2.0.0): GNOME gsettings, the settings most
// desktop apps (and Chromium/Firefox in "system" mode) honour. The prior
// configuration is snapshotted once and restored on disconnect, exactly
// like Windows. Without gsettings the apply fails closed with an honest
// error instead of claiming proxy mode captures traffic; TUN remains
// available. Non-GNOME desktops that ignore gsettings are a documented
// limitation (docs/PLATFORM-2.0.0-FA.md), not silently papered over.

type gnomeProxyState struct {
	mu       sync.Mutex
	active   bool
	snapshot gnomeProxySnapshot
}

var linuxProxyState gnomeProxyState

func runProxyCommand(c proxyCommand) error {
	out, err := exec.Command(c.name, c.args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w (%s)", c, err, string(out))
	}
	return nil
}

// ApplySystemProxy points GNOME at the local mixed inbound.
func ApplySystemProxy(port int) error {
	if err := validateProxyPort(port); err != nil {
		return err
	}
	if _, err := exec.LookPath("gsettings"); err != nil {
		return fmt.Errorf("gsettings پیدا نشد؛ پراکسی سیستم لینوکس تنظیم نشد (حالت TUN را امتحان کنید): %w", err)
	}
	linuxProxyState.mu.Lock()
	defer linuxProxyState.mu.Unlock()
	if !linuxProxyState.active {
		outs := make([]string, 0, 8)
		for _, c := range gnomeSnapshotCommands() {
			out, err := exec.Command(c.name, c.args...).Output()
			if err != nil {
				outs = append(outs, "")
				continue
			}
			outs = append(outs, string(out))
		}
		linuxProxyState.snapshot = gnomeSnapshotFromOutputs(outs)
		linuxProxyState.active = true
	}
	for _, c := range gnomeApplyCommands(port) {
		if err := runProxyCommand(c); err != nil {
			_ = restoreGnomeLocked()
			return err
		}
	}
	return nil
}

// ClearSystemProxy restores the exact GNOME values captured by Apply.
func ClearSystemProxy() error {
	linuxProxyState.mu.Lock()
	defer linuxProxyState.mu.Unlock()
	if !linuxProxyState.active {
		return nil
	}
	return restoreGnomeLocked()
}

func restoreGnomeLocked() error {
	var firstErr error
	for _, c := range gnomeRestoreCommands(linuxProxyState.snapshot) {
		if err := runProxyCommand(c); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	linuxProxyState.active = false
	return firstErr
}
