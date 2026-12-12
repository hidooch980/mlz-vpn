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

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/asi"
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
	asiPlatformRegistry = asi.NewEvidenceRegistry()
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
	_ = recordAndroidPlatformEvidence(networkJSON)
	orch = orchestrator.New(orchestrator.Config{
		CurrentBuild:    111,
		CurrentVersion:  "1.0.11",
		UpdatePublicKey: releasePublicKey,
		CacheDir:        cacheDir,
		RuleSetDir:      ruleSetDir,
		AndroidLibDir:   nativeLibDir,
		LocalMixedPort:  10809,
		LANSharePort:    10808,
		FeedSource: subscription.FeedSourceConfig{
			PublicKeyBase64: releasePublicKey,
			EmbeddedSeeds:   subscription.EmbeddedSeeds(),
			FeedURLs: []string{
				"https://raw.githubusercontent.com/hidooch980/mlz-vpn/main/feeds/feed.v1.json",
				"https://cdn.jsdelivr.net/gh/hidooch980/mlz-vpn@main/feeds/feed.v1.json",
			},
		},
		ManifestURLs: releaseManifestURLs,
	}, runner)
	if bgCancel != nil {
		bgCancel()
	}
	bgCtx, cancel := context.WithCancel(context.Background())
	bgCancel = cancel
	o := orch
	mu.Unlock()
	go o.StartBackgroundSync(bgCtx)
	return GetStatusJSON()
}

// UpdatePlatformNetwork refreshes the Android interface snapshot after Wi-Fi,
// cellular, or hotspot changes. Kotlin calls this from a ConnectivityManager
// callback so the running tunnel can switch its underlying network without a
// full reconnect. It is a no-op on non-Android builds.
func UpdatePlatformNetwork(networkJSON string) (out string) {
	defer recoverJSON("UpdatePlatformNetwork", &out)
	mu.Lock()
	runner := activeRunner
	mu.Unlock()
	if runner == nil {
		return `{"ok":false,"error":"هسته هنوز راه‌اندازی نشده است.","code":"not_initialized"}`
	}
	if err := recordAndroidPlatformEvidence(networkJSON); err != nil {
		return `{"ok":false,"error":"invalid Android network evidence"}`
	}
	updater, ok := runner.(interface{ updateNetworkJSON(string) })
	if !ok {
		return `{"ok":false,"error":"network update is not supported on this platform"}`
	}
	updater.updateNetworkJSON(networkJSON)
	notifyResilienceNetworkChanged() // resilience hook: re-detect filtering mode
	return `{"ok":true}`
}

// Connect starts the smart connection pipeline and returns JSON status.
func Connect(engineMode, countryCode string, batterySaver bool) (out string) {
	defer recoverJSON("Connect", &out)
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return errNotInitializedJSON
	}

	country := model.CountryPreference{Auto: countryCode == "" || countryCode == "auto", Code: countryCode}
	if engineMode == "" {
		engineMode = string(model.EngineModeAuto)
	}
	err := o.Connect(context.Background(), orchestrator.ConnectRequest{
		TunnelMode:   model.TunnelModeTUN,
		EngineMode:   model.EngineMode(engineMode),
		Country:      country,
		BatterySaver: batterySaver,
	})
	return connectResultJSON(o.Snapshot(), err)
}

// Disconnect stops all cores cleanly.
func Disconnect() (out string) {
	defer recoverJSON("Disconnect", &out)
	mu.Lock()
	o := orch
	mu.Unlock()
	if o != nil {
		_ = o.Disconnect()
	}
	return GetStatusJSON()
}

// SetPowerState tells the engine whether the screen is on and whether
// Android battery saver is active. The connected-server health check runs
// every probe.ActiveHealthInterval (10 s) normally and backs off to
// probe.ActiveHealthIntervalThrottled while the screen is off or battery
// saver is on. Kotlin calls it from screen and power-save broadcasts.
func SetPowerState(screenOn, powerSave bool) string {
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return `{"ok":false,"error":"engine not initialized"}`
	}
	o.SetPowerState(screenOn, powerSave)
	return `{"ok":true}`
}

// TestIPHealth runs the clickable IP rectangle verification and returns JSON.
func TestIPHealth() (out string) {
	defer recoverJSON("TestIPHealth", &out)
	mu.Lock()
	o := orch
	mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// The IP rectangle must also work before the first successful VPN connection:
	// a direct check still tells the user their real ISP IP and proves that the
	// public-IP endpoints are reachable. It is explicitly marked as non-tunneled.
	if o == nil {
		res, err := probe.RunIPHealthCheck(ctx, 0)
		if err != nil {
			b, _ := json.Marshal(map[string]string{"error": err.Error()})
			return string(b)
		}
		b, _ := json.Marshal(res)
		return string(b)
	}
	res, err := o.TestIPHealth(ctx)
	if err != nil {
		b, _ := json.Marshal(map[string]string{"error": err.Error()})
		return string(b)
	}
	b, _ := json.Marshal(res)
	return string(b)
}

// RunDiagnostics runs the 9-step diagnostic pipeline and returns JSON.
func RunDiagnostics() (out string) {
	defer recoverJSON("RunDiagnostics", &out)
	mu.Lock()
	o := orch
	mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if o == nil {
		// The VPN service is not running yet (the user opened diagnostics while
		// disconnected). Still run the local, read-only checks so the screen can
		// explain the base network/DNS/DPI state instead of failing with a raw
		// engine error. Core/exit checks remain informational.
		report, _ := diagnostics.RunDiagnostics(ctx, diagnostics.NewLiveProber())
		appendOfflineFilteringStep(ctx, &report) // resilience hook
		b, _ := json.Marshal(report)
		return string(b)
	}
	b, _ := json.Marshal(o.RunSmartDiagnostics(ctx))
	return string(b)
}

// AutoHealDiagnostics runs diagnostics, applies safe automatic repairs, and
// verifies the exit IP. Exposed to Flutter through the same JSON bridge.
func AutoHealDiagnostics() (out string) {
	defer recoverJSON("AutoHealDiagnostics", &out)
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return `{"error":"برای رفع خودکار، ابتدا اتصال VPN را برقرار کنید."}`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	b, _ := json.Marshal(o.AutoHealDiagnostics(ctx))
	return string(b)
}

// ToggleLANSharing toggles hotspot proxy sharing on 0.0.0.0:10808.
func ToggleLANSharing(enabled, usePIN bool) (out string) {
	defer recoverJSON("ToggleLANSharing", &out)
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return errNotInitializedJSON
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	info, err := o.SetLANSharing(ctx, enabled, usePIN)
	if err != nil {
		b, _ := json.Marshal(map[string]string{"error": err.Error()})
		return string(b)
	}
	b, _ := json.Marshal(info)
	return string(b)
}

// CheckAppUpdate checks GitHub Releases and returns JSON for the Flutter UI.
func CheckAppUpdate() (out string) {
	defer recoverJSON("CheckAppUpdate", &out)
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return errNotInitializedJSON
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	res, err := o.CheckAppUpdate(ctx)
	if err != nil {
		b, _ := json.Marshal(map[string]string{"error": err.Error()})
		return string(b)
	}
	b, _ := json.Marshal(res)
	return string(b)
}

// CheckAppUpdateStandalone checks GitHub Releases without requiring a live
// tunnel, so the Android UI can offer updates before connecting.
func CheckAppUpdateStandalone(currentBuild int32, currentVersion string) (out string) {
	defer recoverJSON("CheckAppUpdateStandalone", &out)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	res, err := updater.CheckForUpdateVersionSigned(ctx, int(currentBuild), currentVersion, releaseManifestURLs, 0, releasePublicKey)
	if err != nil {
		b, _ := json.Marshal(map[string]string{"error": err.Error()})
		return string(b)
	}
	b, _ := json.Marshal(res)
	return string(b)
}

// releaseManifestURLs lists where the signed version.json is published (the
// GitHub release asset; version.json is not committed to main).
var releaseManifestURLs = []string{
	"https://github.com/hidooch980/mlz-vpn/releases/latest/download/version.json",
}

// releasePublicKey is the pinned MLZ Ed25519 release/feed public key.
const releasePublicKey = "6ZcGl3tK1+MmN/ix3C14i//iC8kyBWt7vagvP7NfWm8="

// DownloadVerifiedAppUpdate fetches the release manifest itself, verifies its
// Ed25519 signature, and downloads this device's APK into cacheDir/updates
// using only the URL and SHA-256 from the signed manifest (host allowlist and
// SHA-256 enforced). cacheDir must be the directory exposed by the
// FileProvider (cache/updates).
func DownloadVerifiedAppUpdate(cacheDir string, currentBuild int32, currentVersion string) (out string) {
	defer recoverJSON("DownloadVerifiedAppUpdate", &out)
	if strings.TrimSpace(cacheDir) == "" {
		return updateErrorJSON("مسیر کش برنامه برای دریافت به‌روزرسانی در دسترس نیست.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	res, err := updater.DownloadVerifiedUpdate(ctx, updater.VerifiedDownloadOptions{
		CurrentBuild:    int(currentBuild),
		CurrentVersion:  currentVersion,
		ManifestURLs:    releaseManifestURLs,
		PublicKeyBase64: releasePublicKey,
		DestDir:         filepath.Join(cacheDir, "updates"),
	})
	if err != nil {
		return updateErrorJSON(fmt.Sprintf("دریافت به‌روزرسانی ناموفق بود: %v", err))
	}
	info, err := os.Stat(res.Path)
	if err != nil || info.Size() <= 0 {
		return updateErrorJSON("فایل به‌روزرسانی پس از دانلود معتبر نیست.")
	}
	b, _ := json.Marshal(map[string]any{
		"path":    res.Path,
		"bytes":   info.Size(),
		"sha256":  res.SHA256,
		"version": res.Version,
	})
	return string(b)
}

func updateErrorJSON(message string) string {
	b, _ := json.Marshal(map[string]string{"error": message})
	return string(b)
}

// GetStatusJSON returns the current StatusSnapshot as JSON for Flutter EventChannel.
func GetStatusJSON() (out string) {
	defer recoverJSON("GetStatusJSON", &out)
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return `{"state":"disconnected"}`
	}
	b, _ := json.Marshal(o.Snapshot())
	return string(b)
}

// recordAndroidPlatformEvidence converts Kotlin ConnectivityManager facts into
// bounded ASI observations. An active Android network is not proof of end-to-end
// route health, and configured DNS is not proof of resolver reachability.
func recordAndroidPlatformEvidence(raw string) error {
	if strings.TrimSpace(raw) == "" || len(raw) > 256<<10 {
		return fmt.Errorf("Android network snapshot is empty or oversized")
	}
	var snapshot map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
		return fmt.Errorf("decode Android network snapshot: %w", err)
	}
	var defaultName string
	var defaultIndex int32
	_ = json.Unmarshal(snapshot["default"], &defaultName)
	_ = json.Unmarshal(snapshot["default_index"], &defaultIndex)
	now := time.Now()
	routeState := asi.StateUnknown
	if strings.TrimSpace(defaultName) != "" && defaultIndex > 0 {
		routeState = asi.StateUp
	}
	observations := []asi.Observation{
		{Kind:asi.ObservationRouteState,State:routeState,Source:"android.connectivity",ObservedAt:now,ExpiresAt:now.Add(30*time.Second)},
		{Kind:asi.ObservationDNSState,State:asi.StateUnknown,Source:"android.connectivity",ObservedAt:now,ExpiresAt:now.Add(30*time.Second)},
	}
	if err := asi.ValidateObserverBatch("android.connectivity",now,observations); err != nil { return err }
	for _, observation := range observations {
		if err := asiPlatformRegistry.Upsert(observation); err != nil { return err }
	}
	return nil
}

// GetASIStatusJSON returns the current read-only ASI evidence snapshot and
// recommendation. It never starts probes, changes network settings, or
// controls the VPN. Missing independent DNS/route/transport evidence remains
// DATA_UNTRUSTED by design.
func GetASIStatusJSON() (out string) {
	defer recoverJSON("GetASIStatusJSON", &out)
	mu.Lock()
	o := orch
	mu.Unlock()

	state := model.StateDisconnected
	var core model.CoreKind
	latencyMS := -1
	if o != nil {
		snapshot := o.Snapshot()
		state = snapshot.State
		core = snapshot.ActiveCore
		if snapshot.Stats.RealDelayMS > 0 {
			latencyMS = snapshot.Stats.RealDelayMS
		}
	}
	now := time.Now()
	evidence := asi.CaptureRuntimeSnapshot(now, state, core, latencyMS, time.Minute)
	platformEvidence := asiPlatformRegistry.Snapshot(now)
	for _, kind := range []asi.ObservationKind{asi.ObservationDNSState, asi.ObservationRouteState} {
		if item, ok := platformEvidence.Evidence[kind]; ok && item.Quality != asi.QualityMissing {
			evidence.Evidence[kind] = item
		}
	}
	decision := asi.EvaluateEvidence(evidence)
	response := struct {
		Mode     string       `json:"mode"`
		ReadOnly bool         `json:"read_only"`
		Evidence asi.Snapshot `json:"evidence"`
		Decision asi.Decision `json:"decision"`
	}{
		Mode: "recommendation_only",
		ReadOnly: true,
		Evidence: evidence,
		Decision: decision,
	}
	b, err := json.Marshal(response)
	if err != nil {
		return errorJSON("asi_status_encode_failed", "ساخت وضعیت ASI ناموفق بود.")
	}
	return string(b)
}

// Health reports whether the engine is initialized and which build it is, so
// the UI can tell "engine not running" apart from a failed request.
func Health() (out string) {
	defer recoverJSON("Health", &out)
	mu.Lock()
	o := orch
	mu.Unlock()
	res := map[string]any{"ok": true, "api_version": 1, "initialized": o != nil, "state": "disconnected"}
	if o != nil {
		version, build := o.BuildInfo()
		res["version"] = version
		res["build"] = build
		res["state"] = o.Snapshot().State
	}
	b, _ := json.Marshal(res)
	return string(b)
}
