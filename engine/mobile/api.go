// Package mobile exposes gomobile-compatible APIs compiled into mlz-core.aar
// for direct invocation by Kotlin MlzVpnService on Android.
package mobile

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/diagnostics"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/orchestrator"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/updater"
)

// SocketProtector is implemented in Kotlin via Android VpnService.protect(fd)
// to prevent outgoing proxy sockets from looping back into the TUN interface.
type SocketProtector interface {
	Protect(fd int32) bool
}

var (
	mu           sync.Mutex
	orch         *orchestrator.Orchestrator
	bgCancel     context.CancelFunc
	activeRunner orchestrator.CoreRunner
)

// Init initializes the shared Android Go engine inside MlzVpnService and
// returns a JSON status string (including an error when initialization fails).
func Init(cacheDir, ruleSetDir, nativeLibDir, networkJSON string, tunFD int32, protector SocketProtector) (out string) {
	defer recoverJSON("Init", &out)
	mu.Lock()
	// A re-Init (service restarted after a crash or a failed start) must not
	// leave the previous orchestrator's cores and goroutines running.
	if prev := orch; prev != nil {
		mu.Unlock()
		_ = prev.Disconnect()
		mu.Lock()
	}
	runner := newAndroidRunner(cacheDir, tunFD, protector, networkJSON)
	activeRunner = runner
	diag := diagnostics.New(probe.NewClient(probe.Config{}))
	fs := subscription.NewFetcher(androidFeedMirrors, filepath.Join(cacheDir, "feed.v1.json"), androidFeedPublicKey)
	ruleSets := map[string]string{
		"geosite-ir": filepath.Join(ruleSetDir, "geosite-ir.srs"),
		"geoip-ir":  filepath.Join(ruleSetDir, "geoip-ir.srs"),
	}
	o := orchestrator.New(fs, diag, runner, ruleSets)
	o.SetRuntimeConstraints(orchConstraints{networkJSON: networkJSON})
	orch = o
	mu.Unlock()

	return initResult(nil)
}

// Connect starts the automatic diagnosis and connection flow. The selected
// mode is the stable EngineMode string used by Flutter (for example "auto").
func Connect(mode string) (out string) {
	defer recoverJSON("Connect", &out)
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return statusJSON(model.ConnectionStatus{State: model.StateError, Error: "موتور اندروید مقداردهی نشده است"})
	}
	if err := o.Connect(context.Background(), model.EngineMode(mode)); err != nil {
		return statusJSON(connectErrorStatus(o, err))
	}
	return statusJSON(o.Status())
}

// Disconnect stops the core and cleans all temporary files created by Go.
func Disconnect() (out string) {
	defer recoverJSON("Disconnect", &out)
	stopHealing()
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return statusJSON(model.ConnectionStatus{State: model.StateDisconnected})
	}
	if err := o.Disconnect(); err != nil {
		return statusJSON(model.ConnectionStatus{State: model.StateError, Error: err.Error()})
	}
	return statusJSON(o.Status())
}

// CancelConnect aborts diagnosis/retry work but does not wait for the
// underlying Connect call. Kotlin calls Disconnect afterwards, off the main
// thread, to perform the bounded cleanup.
func CancelConnect() (out string) {
	defer recoverJSON("CancelConnect", &out)
	stopHealing()
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return statusJSON(model.ConnectionStatus{State: model.StateDisconnected})
	}
	o.CancelConnect()
	return statusJSON(o.Status())
}

// Status returns the current Go engine state as JSON.
func Status() (out string) {
	defer recoverJSON("Status", &out)
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return statusJSON(model.ConnectionStatus{State: model.StateDisconnected})
	}
	return statusJSON(o.Status())
}

// Health is a cheap liveness probe used by the UI to distinguish a real
// disconnected state from an unreachable/crashed platform engine.
func Health() (out string) {
	defer recoverJSON("Health", &out)
	return `{"ok":true}`
}

// Probe runs a diagnosis snapshot and returns it as JSON without connecting.
func Probe(networkJSON string) (out string) {
	defer recoverJSON("Probe", &out)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	d := diagnostics.New(probe.NewClient(probe.Config{}))
	c := diagnostics.ParseConstraints(networkJSON)
	r, err := d.Diagnose(ctx, c)
	if err != nil {
		return errorJSON(err)
	}
	return marshalJSON(r)
}

// StartHealing enables the mobile 30-second health-check loop.
func StartHealing() (out string) {
	defer recoverJSON("StartHealing", &out)
	mu.Lock()
	if orch == nil {
		mu.Unlock()
		return errorJSON(fmt.Errorf("موتور اندروید مقداردهی نشده است"))
	}
	if bgCancel != nil {
		bgCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	bgCancel = cancel
	o := orch
	mu.Unlock()
	go o.RunHealthLoop(ctx, 30*time.Second)
	return `{"ok":true}`
}

// StopHealing disables background checks before Android tears the service down.
func StopHealing() (out string) {
	defer recoverJSON("StopHealing", &out)
	stopHealing()
	return `{"ok":true}`
}

func stopHealing() {
	mu.Lock()
	if bgCancel != nil {
		bgCancel()
		bgCancel = nil
	}
	mu.Unlock()
}

// CheckForUpdate returns a signed-version result as JSON. Android downloads
// the verified APK URL itself so PackageInstaller remains in Kotlin.
func CheckForUpdate(currentVersion string, buildNumber int64, manifestURLsJSON string) (out string) {
	defer recoverJSON("CheckForUpdate", &out)
	var urls []string
	if err := json.Unmarshal([]byte(manifestURLsJSON), &urls); err != nil {
		return errorJSON(err)
	}
	u := updater.New(urls, releasePublicKey, filepath.Join(os.TempDir(), "mlz-android-updates"))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	m, available, err := u.Check(ctx, currentVersion, buildNumber)
	if err != nil {
		return errorJSON(err)
	}
	return marshalJSON(map[string]any{"available": available, "manifest": m})
}

// Shutdown releases Go-owned resources when VpnService is destroyed.
func Shutdown() (out string) {
	defer recoverJSON("Shutdown", &out)
	stopHealing()
	mu.Lock()
	o := orch
	orch = nil
	activeRunner = nil
	mu.Unlock()
	if o != nil {
		if err := o.Disconnect(); err != nil {
			return errorJSON(err)
		}
	}
	return `{"ok":true}`
}

func statusJSON(s model.ConnectionStatus) string { return marshalJSON(s) }
func errorJSON(err error) string                 { return marshalJSON(map[string]any{"error": err.Error()}) }

func marshalJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf(`{"error":%q}`, err.Error())
	}
	return string(b)
}

func initResult(err error) string {
	if err != nil {
		return errorJSON(err)
	}
	return `{"ok":true}`
}

func connectErrorStatus(o *orchestrator.Orchestrator, err error) model.ConnectionStatus {
	st := o.Status()
	if st.Error == "" {
		st.State = model.StateError
		st.Error = err.Error()
	}
	return st
}

type orchConstraints struct{ networkJSON string }

func (c orchConstraints) IsRoaming() bool { return jsonBool(c.networkJSON, "is_roaming") }
func (c orchConstraints) IsMetered() bool { return jsonBool(c.networkJSON, "is_metered") }
func (c orchConstraints) BatteryPct() int { return jsonInt(c.networkJSON, "battery_pct") }

func jsonBool(raw, key string) bool {
	var v map[string]any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return false
	}
	b, _ := v[key].(bool)
	return b
}

func jsonInt(raw, key string) int {
	var v map[string]any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return 0
	}
	if n, ok := v[key].(float64); ok {
		return int(n)
	}
	return 0
}

// The feed signer and release signer are deliberately separate identities.
// The release key is provisioned once and embedded before a public release.
const (
	androidFeedPublicKey = "6ZcGl3tK1+MmN/ix3C14i//iC8kyBWt7vagvP7NfWm8="
	releasePublicKey     = "REPLACE_WITH_MLZ_RELEASE_PUBKEY"
)

var androidFeedMirrors = []string{
	"https://raw.githubusercontent.com/hidooch980/mlz-vpn/main/feeds/feed.v1.json",
	"https://cdn.jsdelivr.net/gh/hidooch980/mlz-vpn@main/feeds/feed.v1.json",
}

// Keep Android TLS policy strict even when public subscription nodes request
// allowInsecure: the runner removes those nodes before they reach a core.
func isTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
