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
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/mirrors"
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
	// connectInFlight rejects a second simultaneous Connect (wave 2.5.0)
	// instead of letting it cancel/race the attempt already running.
	connectInFlight bool
)

// connectBudget is the hard overall budget for one Android connect
// attempt (feed sync + probing + candidate attempts + fallback reserve).
// Before wave 2.5.0 Connect ran on context.Background() and could search
// for over six minutes with no error ever reaching the UI.
const connectBudget = 170 * time.Second // wave 2.7.0: staged budget with real fallback reserve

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
	runner := newAndroidRunner(cacheDir, nativeLibDir, tunFD, protector, networkJSON)
	activeRunner = runner
	orch = orchestrator.New(orchestrator.Config{
		CurrentBuild:   330,
		CurrentVersion: "3.3.0",
		CacheDir:       cacheDir,
		RuleSetDir:     ruleSetDir,
		AndroidLibDir:  nativeLibDir,
		LocalMixedPort: 10809,
		LANSharePort:   10808,
		FeedSource: subscription.FeedSourceConfig{
			PublicKeyBase64:     feedPublicKey,
			NextPublicKeyBase64: feedPublicKeyNext,
			EmbeddedSeeds:       subscription.EmbeddedSeeds(),
			FeedURLs:            allFeedURLs(),
		},
		ManifestURLs: allManifestURLs(),
	}, runner)
	if bgCancel != nil {
		bgCancel()
	}
	orch.SetOperatorHint(operatorFromNetworkJSON(networkJSON)) // wave 1.2.0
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
	updater, ok := runner.(interface{ updateNetworkJSON(string) })
	if !ok {
		return `{"ok":false,"error":"network update is not supported on this platform"}`
	}
	updater.updateNetworkJSON(networkJSON)
	if o := currentOrch(); o != nil {
		o.SetOperatorHint(operatorFromNetworkJSON(networkJSON)) // wave 1.2.0
	}
	// Re-detects the filtering mode and (wave 1.1.0) re-checks the live
	// tunnel for auto-reconnect on the new network.
	notifyResilienceNetworkChanged()
	return `{"ok":true}`
}

func currentOrch() *orchestrator.Orchestrator {
	mu.Lock()
	defer mu.Unlock()
	return orch
}

// SetAutoReconnect stores the user's wave 1.1.0 auto-reconnect preference
// (reconnect after a network change while connected; default on).
func SetAutoReconnect(enabled bool) (out string) {
	defer recoverJSON("SetAutoReconnect", &out)
	if o := currentOrch(); o != nil {
		o.SetAutoReconnect(enabled)
	}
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

	mu.Lock()
	if connectInFlight {
		mu.Unlock()
		return errorJSON("connect_in_progress", "اتصال دیگری در حال انجام است؛ صبر کنید تا تمام شود یا آن را قطع کنید.")
	}
	connectInFlight = true
	mu.Unlock()
	defer func() {
		mu.Lock()
		connectInFlight = false
		mu.Unlock()
	}()

	country := model.CountryPreference{Auto: countryCode == "" || countryCode == "auto", Code: countryCode}
	if engineMode == "" {
		engineMode = string(model.EngineModeAuto)
	}
	ctx, cancel := context.WithTimeout(context.Background(), connectBudget)
	defer cancel()
	err := o.Connect(ctx, orchestrator.ConnectRequest{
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
	res, err := updater.CheckForUpdateVersion(ctx, int(currentBuild), currentVersion, allManifestURLs(), 0)
	if err != nil {
		b, _ := json.Marshal(map[string]string{"error": err.Error()})
		return string(b)
	}
	b, _ := json.Marshal(res)
	return string(b)
}

// releaseManifestURLs lists where version.json is published (the GitHub
// release asset; version.json is not committed to main). Its keyless
// Sigstore bundle is fetched from the same mirror
// (version.json.sigstore.json) and verified before the manifest is read.
var releaseManifestURLs = []string{
	"https://github.com/hidooch980/mlz-vpn/releases/latest/download/version.json",
}

// feedURLs are the built-in signed-feed mirrors, tried in order.
var feedURLs = []string{
	"https://raw.githubusercontent.com/hidooch980/mlz-vpn/main/feeds/feed.v1.json",
	"https://cdn.jsdelivr.net/gh/hidooch980/mlz-vpn@main/feeds/feed.v1.json",
	"https://gcore.jsdelivr.net/gh/hidooch980/mlz-vpn@main/feeds/feed.v1.json",
	"https://fastly.jsdelivr.net/gh/hidooch980/mlz-vpn@main/feeds/feed.v1.json",
	"https://cdn.statically.io/gh/hidooch980/mlz-vpn/main/feeds/feed.v1.json",
}

// independentFeedMirrorURLs / independentManifestMirrorURLs are the
// owner-operated mirror slots (wave 1.1.0, adapter-ready): empty until the
// owner deploys the VPS mirror (docs/MIRROR-DEPLOY-FA.md), then they hold
// its HTTPS URLs. Every response is verified whichever mirror served it
// (feed signature; keyless bundle for the manifest), so a mirror can
// withhold data but never forge it.
var (
	independentFeedMirrorURLs     []string
	independentManifestMirrorURLs []string
)

// allFeedURLs / allManifestURLs are the full failover orders: built-ins
// first, then the sanitized independent mirrors.
func allFeedURLs() []string { return mirrors.Merge(feedURLs, independentFeedMirrorURLs) }
func allManifestURLs() []string {
	return mirrors.Merge(releaseManifestURLs, independentManifestMirrorURLs)
}

// The feed has its own Ed25519 identity. Update manifests are signed
// keylessly (Sigstore) by the GitHub Actions release workflow, so there is
// no long-lived release key in this binary at all.
const (
	feedPublicKey = "6ZcGl3tK1+MmN/ix3C14i//iC8kyBWt7vagvP7NfWm8="
	// feedPublicKeyNext is the rotation slot (wave 1.1.0): empty until the
	// owner starts a feed-key rotation, then it holds the next public key
	// while both keys are trusted. See docs/FEED-KEY-ROTATION-FA.md.
	feedPublicKeyNext = ""
)

// DownloadVerifiedAppUpdate fetches the release manifest itself, verifies its
// keyless Sigstore bundle, and downloads this device's APK into
// cacheDir/updates using only the URL and SHA-256 from the verified manifest
// (host allowlist and SHA-256 enforced). cacheDir must be the directory
// exposed by the
// FileProvider (cache/updates).
func DownloadVerifiedAppUpdate(cacheDir string, currentBuild int32, currentVersion string) (out string) {
	defer recoverJSON("DownloadVerifiedAppUpdate", &out)
	if strings.TrimSpace(cacheDir) == "" {
		return updateErrorJSON("مسیر کش برنامه برای دریافت به‌روزرسانی در دسترس نیست.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	res, err := updater.DownloadVerifiedUpdate(ctx, updater.VerifiedDownloadOptions{
		CurrentBuild:   int(currentBuild),
		CurrentVersion: currentVersion,
		ManifestURLs:   allManifestURLs(),
		DestDir:        filepath.Join(cacheDir, "updates"),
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

// SpeedTestJSON runs the wave 2.2.0 in-app real speed test through the
// live tunnel and returns the JSON report (download/upload/ping/jitter,
// unmeasured parts flagged honestly). Kotlin calls it from the
// runSpeedTest method channel.
func SpeedTestJSON() (out string) {
	defer recoverJSON("SpeedTestJSON", &out)
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return `{"ok":false,"error_fa":"هسته هنوز راه‌اندازی نشده است؛ اول وصل شوید."}`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	b, err := json.Marshal(o.RunSpeedTest(ctx))
	if err != nil {
		return `{"ok":false,"error_fa":"نتیجه تست سرعت خوانده نشد."}`
	}
	return string(b)
}

// SetAnonymousModeJSON toggles the wave 2.4.0 anonymous no-log mode:
// learning, history and usage stop being recorded and stored copies are
// cleared. Kotlin calls it from the setAnonymousMode method channel.
func SetAnonymousModeJSON(enabled bool) (out string) {
	defer recoverJSON("SetAnonymousModeJSON", &out)
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return `{"ok":false,"enabled":false,"error_fa":"هسته هنوز راه‌اندازی نشده است."}`
	}
	o.SetAnonymousMode(enabled)
	b, _ := json.Marshal(map[string]any{"ok": true, "enabled": o.AnonymousMode()})
	return string(b)
}

// LeakCheckJSON runs the wave 2.4.0 DNS/IP leak check through the live
// tunnel and returns the honest JSON report.
func LeakCheckJSON() (out string) {
	defer recoverJSON("LeakCheckJSON", &out)
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return `{"ok":false,"connected":false,"error_fa":"هسته هنوز راه‌اندازی نشده است؛ اول وصل شوید."}`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b, err := json.Marshal(o.LeakCheck(ctx))
	if err != nil {
		return `{"ok":false,"error_fa":"نتیجه بررسی نشت خوانده نشد."}`
	}
	return string(b)
}

// KillSwitchSelfTestJSON verifies the kill-switch lockdown path without
// interrupting the user's connection and returns the JSON result.
func KillSwitchSelfTestJSON() (out string) {
	defer recoverJSON("KillSwitchSelfTestJSON", &out)
	mu.Lock()
	o := orch
	mu.Unlock()
	if o == nil {
		return `{"ok":false,"supported":false,"detail_fa":"هسته هنوز راه‌اندازی نشده است."}`
	}
	b, err := json.Marshal(o.KillSwitchSelfTest())
	if err != nil {
		return `{"ok":false,"supported":false,"detail_fa":"نتیجه خودآزمایی خوانده نشد."}`
	}
	return string(b)
}

// operatorFromNetworkJSON extracts the carrier/operator name Kotlin put in
// the network snapshot (wave 1.2.0 smart selector). Absent = "".
func operatorFromNetworkJSON(raw string) string {
	var snap struct {
		Operator string `json:"operator"`
	}
	if raw == "" || json.Unmarshal([]byte(raw), &snap) != nil {
		return ""
	}
	return strings.TrimSpace(snap.Operator)
}
