//go:build !windows && !linux && !darwin

package orchestrator

// ApplySystemProxy is a no-op on Android (VpnService TUN captures traffic
// directly) and other platforms without a desktop system-proxy concept.
// Windows, Linux and macOS have their own implementations (wave 2.0.0).
func ApplySystemProxy(_ int) error { return nil }

// ClearSystemProxy is a no-op where ApplySystemProxy is.
func ClearSystemProxy() error { return nil }
