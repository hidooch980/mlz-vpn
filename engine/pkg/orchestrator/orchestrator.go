// Package orchestrator coordinates the full MLZ VPN connection lifecycle:
// 5-minute signed feed refresh, Real Delay probing, hybrid sing-box + Xray + All-In Sidecar startup,
// self-healing diagnostics, LAN sharing, and Windows/Android tunnel setup.
package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/diagnostics"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/fallback"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/lan"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/updater"
)

// CoreRunner abstracts starting/stopping sing-box & Xray runtime instances
// (implemented via libbox/libXray on Android gomobile or managed subprocesses/libs on Windows).
type CoreRunner interface {
	StartSingBox(ctx context.Context, singBoxJSON []byte) error
	StopSingBox() error
	StartXray(ctx context.Context, xrayJSON []byte) error
	StopXray() error
}

// nodeDelayProber is implemented by runners that can measure true proxy delay
// through a temporary local core (desktop subprocess runner).
type nodeDelayProber interface {
	ProbeNodeDelays(ctx context.Context, nodes []model.Node) (map[string]int, error)
}

// Config configures the orchestrator instance.
type Config struct {
	CurrentBuild    int
	CurrentVersion  string
	UpdatePublicKey string
	CacheDir        string
	RuleSetDir      string
	AndroidLibDir   string
	IsElevated      bool
	// UpdateDir overrides where verified update installers are saved
	// (default CacheDir/updates). The elevated Windows engine points it at
	// the admin-only install dir so the file it verified cannot be swapped
	// before the UAC-launched installer runs.
	UpdateDir      string
	FeedSource     subscription.FeedSourceConfig
	ManifestURLs   []string
	LocalMixedPort int
	LANSharePort   int
	ClashAPIPort   int

	// DisableHealthCheck is used by tests and by runners that expose no Clash API.
	DisableHealthCheck bool
	HealthCheckTimeout time.Duration

	// DisableFallback turns off the emergency WARP -> Psiphon -> Tor chain
	// that is tried automatically when no feed server works.
	DisableFallback bool
	// FallbackBinaries overrides where the Psiphon/Tor sidecars are found
	// (tests); nil means the hash-pinned <exe dir>/cores release layout.
	FallbackBinaries *cores.FallbackBinaries
}

// ConnectRequest carries the user's zero-config mode and country selections.
type ConnectRequest struct {
	TunnelMode   model.TunnelMode
	EngineMode   model.EngineMode
	Country      model.CountryPreference
	BatterySaver bool
	// KillSwitch (desktop TUN only): if sing-box exits unexpectedly, keep a
	// block-all TUN up until the user reconnects or disconnects.
	KillSwitch bool
}

// StatusSnapshot is emitted to Flutter UI / Android Kotlin over IPC/EventChannel.
type StatusSnapshot struct {
	State          model.ConnectionState   `json:"state"`
	TunnelMode     model.TunnelMode        `json:"tunnel_mode"`
	EngineMode     model.EngineMode        `json:"engine_mode"`
	Country        model.CountryPreference `json:"country"`
	ActiveCore     model.CoreKind          `json:"active_core"`
	ActiveNodeName string                  `json:"active_node_name"`
	ActiveRegion   string                  `json:"active_region"`
	Stats          model.TrafficStats      `json:"stats"`
	LastSyncUnix   int64                   `json:"last_sync_unix"`
	LastIPTest     *model.IPTestResult     `json:"last_ip_test,omitempty"`
	LAN            lan.ShareInfo           `json:"lan"`
	ErrorMessageFA string                  `json:"error_message_fa,omitempty"`
	// KillSwitch is the setting of the current session; KillSwitchActive is
	// true while the block-all lockdown core is holding traffic.
	KillSwitch       bool `json:"kill_switch"`
	KillSwitchActive bool `json:"kill_switch_active"`
	// Fallback names the emergency transport in use or being tried
	// (warp | psiphon | tor); empty while on a feed server.
	Fallback         model.CoreKind `json:"fallback,omitempty"`
	FallbackStatusFA string         `json:"fallback_status_fa,omitempty"`
	// Countries is the ordered country picker: measured countries by best
	// ping, then by server count, with flag-less servers grouped last.
	Countries []probe.CountrySummary `json:"countries,omitempty"`
}

// Orchestrator owns the complete VPN runtime state machine.
type Orchestrator struct {
	mu       sync.RWMutex
	maintenanceMu sync.RWMutex // excludes connect/disconnect and live core restarts during signed core activation
	runnerMu sync.Mutex // serializes core/sidecar start and stop operations
	cfg      Config
	fetcher  *subscription.Fetcher
	sidecars *cores.Manager
	runner   CoreRunner
	dialer   probe.NodeDialer
	prober   diagnostics.Prober

	state           model.ConnectionState
	tunnelMode      model.TunnelMode
	engineMode      model.EngineMode
	country         model.CountryPreference
	batterySaver    bool
	activeNode      *model.Node
	activeCore      model.CoreKind
	lastIPTest      *model.IPTestResult
	lanInfo         lan.ShareInfo
	stats           model.TrafficStats
	errorMsgFA      string
	connectedAt     time.Time
	clashSecret     string
	telemetryCancel context.CancelFunc
	proxyApplied    bool

	// Kill switch state. ksMu serializes arming, lockdown and teardown so a
	// concurrent Disconnect can never leave the lockdown core running.
	ksMu             sync.Mutex
	killSwitch       bool
	killSwitchCancel context.CancelFunc
	lockdownActive   bool
	fallbacks        []fallback.Transport
	activeFallback   fallback.Transport
	fallbackRoute    fallback.Route
	fallbackKind     model.CoreKind
	fallbackStatusFA string
	// history is the per-endpoint EWMA success/failure record used by the
	// automatic priority; lastDelays holds the last probe round (NodeKey -> ms)
	// for the country picker.
	history    *probe.History
	lastDelays map[string]int

	res   resilienceState // resilience hook: shutdown-mode state (resilience.go)
	guard connectGuard
	live  *liveness
}

// New constructs an Orchestrator with defaults and embedded dependencies.
func New(cfg Config, runner CoreRunner) *Orchestrator {
	if cfg.LocalMixedPort == 0 {
		cfg.LocalMixedPort = 10809
	}
	if cfg.LANSharePort == 0 {
		cfg.LANSharePort = 10808
	}
	if cfg.ClashAPIPort == 0 {
		cfg.ClashAPIPort = 9090
	}
	ip, ips := lan.DetectLANAddresses()
	historyPath := ""
	if cfg.CacheDir != "" {
		historyPath = filepath.Join(cfg.CacheDir, "node-history.json")
	}
	o := &Orchestrator{
		history:    probe.NewHistory(historyPath),
		cfg:        cfg,
		fetcher:    subscription.NewFetcher(withFeedState(cfg)),
		sidecars:   cores.NewManager(cfg.CacheDir, cfg.AndroidLibDir, cfg.IsElevated),
		runner:     runner,
		dialer:     probe.DirectDialer{},
		prober:     diagnostics.NewLiveProber(),
		state:      model.StateDisconnected,
		tunnelMode: model.TunnelModeTUN,
		engineMode: model.EngineModeAuto,
		country:    model.CountryPreference{Auto: true},
		activeCore: model.CoreSingBox,
		live:       newLiveness(),
		lanInfo: lan.ShareInfo{
			Enabled:      false,
			PrimaryIP:    ip,
			CandidateIPs: ips,
			Port:         cfg.LANSharePort,
		},
	}
	if !cfg.DisableFallback {
		bins := cores.DefaultFallbackBinaries()
		if cfg.FallbackBinaries != nil {
			bins = *cfg.FallbackBinaries
		}
		stateDir := cfg.CacheDir
		if stateDir == "" {
			stateDir = filepath.Join(os.TempDir(), "mlz-vpn")
		}
		o.fallbacks = fallback.DefaultChain(fallback.ChainConfig{
			StateDir: filepath.Join(stateDir, "fallback"),
			Android:  runtime.GOOS == "android" || cfg.AndroidLibDir != "",
			Binaries: bins,
		})
	}
	return o
}

func withFeedState(cfg Config) subscription.FeedSourceConfig {
	feed := cfg.FeedSource
	if feed.StatePath == "" && cfg.CacheDir != "" {
		feed.StatePath = filepath.Join(cfg.CacheDir, "feed.sequence")
	}
	if feed.CachePath == "" && cfg.CacheDir != "" {
		feed.CachePath = filepath.Join(cfg.CacheDir, "feed.v1.cache.json")
	}
	return feed
}

 // SetSSHCredentialProvider installs the OS-backed credential resolver used by SSH overlays.
 // A nil provider deliberately leaves SSH unavailable (fail closed).
func (o *Orchestrator) SetSSHCredentialProvider(provider cores.SSHCredentialProvider) {
	if o == nil || o.sidecars == nil {
		return
	}
	o.sidecars.SetSSHCredentialProvider(provider)
}

// Snapshot returns a thread-safe copy of the current VPN status for the UI.
func (o *Orchestrator) Snapshot() StatusSnapshot {
	o.mu.RLock()
	defer o.mu.RUnlock()

	cached, lastSync := o.fetcher.CachedNodes()
	lastSyncUnix := int64(0)
	if !lastSync.IsZero() {
		lastSyncUnix = lastSync.Unix()
	}
	nodeName := ""
	region := ""
	if o.activeNode != nil {
		nodeName = o.activeNode.Name
		region = o.activeNode.Region
	}
	return StatusSnapshot{
		State:          o.state,
		TunnelMode:     o.tunnelMode,
		EngineMode:     o.engineMode,
		Country:        o.country,
		ActiveCore:     o.activeCore,
		ActiveNodeName: nodeName,
		ActiveRegion:   region,
		Stats:          o.stats,
		LastSyncUnix:   lastSyncUnix,
		LastIPTest:     o.lastIPTest,
		LAN:            o.lanInfo,
		ErrorMessageFA: o.errorMsgFA,

		KillSwitch:       o.killSwitch,
		KillSwitchActive: o.lockdownActive,
		Fallback:         o.fallbackKind,
		FallbackStatusFA: o.fallbackStatusFA,
		Countries:        probe.SummarizeCountries(platformNodes(cached), o.lastDelays),
	}
}

// platformNodes drops nodes the current platform cannot run (Android ships
// only the sing-box dataplane), so picker counts match what can connect.
func platformNodes(nodes []model.Node) []model.Node {
	if runtime.GOOS != "android" {
		return nodes
	}
	out := make([]model.Node, 0, len(nodes))
	for _, n := range nodes {
		if n.Engine == "" || n.Engine == model.CoreSingBox {
			out = append(out, n)
		}
	}
	return out
}

// rankForConnect probes candidates, learns from the round (history, measured
// delays, network conditions) and returns them in automatic-priority order.
func (o *Orchestrator) rankForConnect(ctx context.Context, nodes []model.Node, mode model.EngineMode, country model.CountryPreference, dialer probe.NodeDialer) []probe.ProbeResult {
	udpCh := make(chan bool, 1)
	go func() {
		udpCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		udpCh <- o.prober.TestUDPReachable(udpCtx)
	}()
	all := probe.ProbeNodes(ctx, nodes, mode, country, dialer)
	udpOK := <-udpCh

	delays := make(map[string]int, len(all))
	for _, r := range all {
		ok := r.Err == nil && r.RealDelayMS > 0
		o.history.RecordProbe(r.Node, ok, r.RealDelayMS)
		if ok {
			delays[probe.NodeKey(r.Node)] = r.RealDelayMS
		} else {
			delays[probe.NodeKey(r.Node)] = 0
		}
	}
	o.mu.Lock()
	if o.lastDelays == nil {
		o.lastDelays = make(map[string]int, len(delays))
	}
	for k, v := range delays {
		o.lastDelays[k] = v
	}
	o.mu.Unlock()

	return probe.PreferVerifiedTLS(probe.Prioritize(all, probe.PriorityInput{
		Mode:        mode,
		History:     o.history,
		Conditions:  probe.InferNetworkConditions(all, &udpOK),
		AutoCountry: country.Auto || country.Code == "",
		Now:         time.Now(),
	}))
}

// StartBackgroundSync runs the 5-minute feed refresh loop (backing off to 15m in battery saver).
func (o *Orchestrator) StartBackgroundSync(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	// Sync immediately so a fresh install does not wait a full minute for the
	// first signed feed and a zero Unix timestamp never reaches the UI.
	_, _ = o.SyncFeed(ctx, false)
	go o.runResilienceSupervisor(ctx) // resilience hook: automatic detection/failover
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = o.SyncFeed(ctx, false)
		}
	}
}

// SyncFeed checks if the 5-minute interval elapsed and updates the standby node pool seamlessly.
func (o *Orchestrator) SyncFeed(ctx context.Context, force bool) (bool, error) {
	o.mu.RLock()
	battery := o.batterySaver
	proxyPort := 0
	if o.state == model.StateConnected {
		proxyPort = o.cfg.LocalMixedPort
	}
	o.mu.RUnlock()

	updated, err := o.fetcher.SyncIfDue(ctx, force, battery, proxyPort)
	if updated {
		// Re-test new servers before auto-connect can pick them.
		nodes, _ := o.fetcher.CachedNodes()
		go o.RetestNewNodes(ctx, nodes)
	}
	return updated, err
}

// connect selects the optimal node using Real Delay, starts Xray/Sidecars if needed,
// and launches sing-box as the master TUN/DNS router. Up to eight distinct
// top-ranked nodes are attempted; a node is only accepted after the core
// health check passes. When no feed server works (or the feed is empty), the
// emergency chain WARP -> Psiphon -> Tor is tried automatically.
// Callers go through Connect (connect_guard.go), which serializes attempts and
// lets Disconnect cancel one in flight.
func (o *Orchestrator) connect(ctx context.Context, req ConnectRequest) error {
	o.maintenanceMu.RLock()
	defer o.maintenanceMu.RUnlock()
	o.stopHealthMonitor()
	// A new connection replaces any watchdog or kill-switch lockdown. Server
	// probing needs the network, so the lockdown is lifted for the attempt.
	o.ksMu.Lock()
	o.releaseLockdownLocked()
	o.ksMu.Unlock()

	o.mu.Lock()
	o.killSwitch = req.KillSwitch
	o.state = model.StateConnecting
	o.tunnelMode = req.TunnelMode
	o.engineMode = req.EngineMode
	o.country = req.Country
	o.batterySaver = req.BatterySaver
	o.errorMsgFA = ""
	// Do not leave a previous session's exit IP on screen while reconnecting.
	o.lastIPTest = nil
	o.mu.Unlock()
	// A reconnect always starts from the feed servers again.
	o.stopFallback()

	if runtime.GOOS == "android" {
		switch req.EngineMode {
		case model.EngineModeAuto, model.EngineModeSingBoxFast, model.EngineModeBatterySaver:
		default:
			o.failWith("این حالت هسته فقط در ویندوز پشتیبانی می‌شود؛ در اندروید حالت «اتوماتیک هوشمند» یا «سرعت و گیمینگ» را انتخاب کنید.")
			return errors.New("engine mode is not available on android")
		}
	}

	chosen, feedMsgFA, feedErr := o.connectFeedServers(ctx, req)
	if chosen != nil {
		return o.finishConnect(ctx, req, &chosen.Node, chosen.Node.Engine, chosen.RealDelayMS, nil)
	}
	if fbErr := o.connectFallbackChain(ctx, req); fbErr == nil {
		return nil
	} else if len(o.fallbacks) > 0 {
		feedMsgFA += " مسیرهای اضطراری (WARP، سایفون و Tor) هم وصل نشدند: " + trimConnectionError(fbErr.Error())
	}
	o.failWith(feedMsgFA)
	return feedErr
}

// connectFeedServers tries the signed feed's servers. On failure it returns
// the error and the Persian message that would be shown if no fallback works.
func (o *Orchestrator) connectFeedServers(ctx context.Context, req ConnectRequest) (*probe.ProbeResult, string, error) {
	// Refresh cached feed opportunistically if stale, falling back to seeds cleanly.
	_, _ = o.fetcher.SyncIfDue(ctx, false, req.BatterySaver, 0)
	nodes, _ := o.fetcher.CachedNodes()
	nodes = o.live.filterDead(nodes)
	if len(nodes) == 0 {
		return nil, "هیچ سروری در مخزن آفلاین و فید پیدا نشد؛ اتصال اینترنت را بررسی کنید.", errors.New("no candidate nodes")
	}
	nodes = o.resiliencePrepareNodes(ctx, req, nodes) // resilience hook: detect mode, clean-IP clones

	// Protocol-aware local core probing gives true end-to-end Real Delay.
	if coreProber, ok := o.runner.(nodeDelayProber); ok {
		probeCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		delays, err := coreProber.ProbeNodeDelays(probeCtx, nodes)
		cancel()
		if err == nil && len(delays) > 0 {
			o.mu.Lock()
			o.dialer = probe.MeasuredDialer{Delays: delays, Fallback: probe.TCPDialer{}}
			o.mu.Unlock()
		}
	}

	o.mu.RLock()
	dialer := o.dialer
	o.mu.RUnlock()

	ranked := o.rankForConnect(ctx, nodes, req.EngineMode, req.Country, dialer)
	if len(ranked) == 0 {
		// Automatic self-healing attempt before failing.
		o.mu.Lock()
		o.state = model.StateHealing
		o.mu.Unlock()
		_, healAction := diagnostics.RunDiagnostics(ctx, o.prober)
		healMode := o.resilientEngineMode(healAction.RecommendedMode)
		if healMode != "" && healMode != req.EngineMode {
			ranked = o.rankForConnect(ctx, nodes, healMode, req.Country, dialer)
		}
		if len(ranked) == 0 {
			// resilience hook: fall through to the DNS tunnel last resort when one is configured.
			if !o.resilienceHasLastResort() {
				return nil, o.resilienceFailureMessage("هیچ سرور در دسترسی پیدا نشد؛ اتصال اینترنت را بررسی کنید و دوباره تلاش کنید."), errors.New("all candidate nodes unreachable")
			}
		}
	}

	if runtime.GOOS == "android" {
		filtered := make([]probe.ProbeResult, 0, len(ranked))
		for _, candidate := range ranked {
			if candidate.Node.Engine != "" && candidate.Node.Engine != model.CoreSingBox {
				continue
			}
			filtered = append(filtered, candidate)
		}
		if len(filtered) == 0 {
			return nil, "در اندروید فقط سرورهای سازگار با sing-box پشتیبانی می‌شوند؛ سرور دیگری انتخاب کنید یا فید را تازه کنید.", errors.New("no sing-box compatible nodes for android")
		}
		ranked = filtered
	}
	ranked = o.resilienceOrderRanked(ranked) // resilience hook: mode-aware transport order

	// Try a wider, endpoint-diverse shortlist. Probing can only measure raw TCP
	// reachability on Android (there is no temporary local core prober), so the
	// highest-scoring four nodes are often alive at the TCP layer but unable to
	// carry the actual proxy protocol. Retrying more distinct endpoints is the
	// difference between "no server worked" and a usable connection on hostile
	// networks.
	attempts := shortlistConnectionAttempts(ranked, 8)
	var lastErr error
	for i := range attempts {
		candidate := attempts[i]
		if err := o.startCoresForNode(ctx, candidate.Node, req); err != nil {
			lastErr = err
			o.history.RecordConnect(candidate.Node, false, 0)
			o.stopCores()
			continue
		}
		delay, err := o.verifyTunnel(ctx, 6*time.Second)
		if err != nil {
			lastErr = err
			o.history.RecordConnect(candidate.Node, false, 0)
			o.stopCores()
			continue
		}
		if delay > 0 {
			attempts[i].RealDelayMS = delay
		}
		o.history.RecordConnect(candidate.Node, true, attempts[i].RealDelayMS)
		_ = o.history.Save()
		return &attempts[i], "", nil
	}
	_ = o.history.Save()
	if chosen := o.resilienceLastResort(ctx, req); chosen != nil { // resilience hook: DNS tunnel last resort
		return chosen, "", nil
	}
	msg := fmt.Sprintf("هیچ‌کدام از %d مسیر برتر اتصال سالم برقرار نکردند؛ ممکن است سرورها در شبکهٔ شما مسدود یا خاموش باشند. فید را تازه کنید یا حالت هسته/کشور را تغییر دهید.", len(attempts))
	if lastErr != nil && !strings.Contains(strings.ToLower(lastErr.Error()), "health check") {
		msg = "راه‌اندازی هستهٔ اتصال ناموفق بود: " + trimConnectionError(lastErr.Error())
	}
	if lastErr == nil {
		lastErr = errors.New("failed to start any candidate node")
	}
	return nil, o.resilienceFailureMessage(msg), lastErr // resilience hook: intranet-only message
}

// verifyTunnel waits for the Clash API and measures end-to-end delay through
// proxy-out. It returns 0 without probing when health checks are disabled.
func (o *Orchestrator) verifyTunnel(ctx context.Context, perProbe time.Duration) (int, error) {
	if o.cfg.DisableHealthCheck || o.cfg.ClashAPIPort <= 0 {
		return 0, nil
	}
	if err := o.waitClashReady(ctx); err != nil {
		return 0, err
	}
	o.mu.RLock()
	secret := o.clashSecret
	o.mu.RUnlock()
	probeCtx, cancel := context.WithTimeout(ctx, perProbe+2*time.Second)
	defer cancel()
	clashClient := cores.NewClashClient(fmt.Sprintf("http://127.0.0.1:%d", o.cfg.ClashAPIPort), secret)
	delay, err := clashClient.TestDelay(probeCtx, "proxy-out", probe.DefaultProbeURL, perProbe)
	if err != nil {
		delay, err = clashClient.TestDelay(probeCtx, "proxy-out", probe.FallbackProbeURL, perProbe)
	}
	if err != nil {
		return 0, fmt.Errorf("server failed end-to-end health check: %w", err)
	}
	return delay, nil
}

// finishConnect applies the system proxy (Proxy mode), publishes the
// connected state and starts telemetry. fb is non-nil for emergency routes.
func (o *Orchestrator) finishConnect(ctx context.Context, req ConnectRequest, node *model.Node, core model.CoreKind, delayMS int, fb fallback.Transport) error {
	if req.TunnelMode == model.TunnelModeProxy {
		if err := ApplySystemProxy(o.cfg.LocalMixedPort); err != nil {
			o.stopCores()
			if fb != nil {
				fb.Stop()
			}
			o.failWith(fmt.Sprintf("تنظیم پراکسی سیستم ناموفق بود: %v", err))
			return err
		}
		o.mu.Lock()
		o.proxyApplied = true
		o.mu.Unlock()
	}

	o.mu.Lock()
	// Disconnect cancels ctx while holding o.mu, so this check and the state
	// change below are atomic with respect to a user's disconnect.
	if err := ctx.Err(); err != nil {
		o.mu.Unlock()
		if fb != nil {
			fb.Stop()
		}
		return err
	}
	o.state = model.StateConnected
	o.activeNode = node
	o.activeCore = core
	o.activeFallback = fb
	if fb != nil {
		o.fallbackKind = fb.Kind()
		o.fallbackStatusFA = fallback.ActiveStatusFA(fb.Kind())
	} else {
		o.fallbackKind = ""
		o.fallbackStatusFA = ""
	}
	o.stats.RealDelayMS = delayMS
	o.connectedAt = time.Now()
	if o.telemetryCancel != nil {
		o.telemetryCancel()
	}
	telCtx, telCancel := context.WithCancel(context.Background())
	o.telemetryCancel = telCancel
	secret := o.clashSecret
	clashPort := o.cfg.ClashAPIPort
	o.mu.Unlock()

	if clashPort > 0 {
		go o.streamClashTelemetry(telCtx, clashPort, secret)
	}
	o.armKillSwitch()
	if node != nil && (o.live.check != nil || (!o.cfg.DisableHealthCheck && clashPort > 0)) {
		o.startHealthMonitor(req, *node)
	}
	return nil
}

// fallbackChainBudget caps the whole emergency chain so a Connect request
// finishes well inside the IPC server's 5-minute write timeout.
const fallbackChainBudget = 4 * time.Minute

// connectFallbackChain walks the emergency transports in order and keeps the
// first one whose tunnel passes the end-to-end health check.
func (o *Orchestrator) connectFallbackChain(ctx context.Context, req ConnectRequest) error {
	if len(o.fallbacks) == 0 {
		return errors.New("fallback transports disabled")
	}
	chainCtx, cancel := context.WithTimeout(ctx, fallbackChainBudget)
	defer cancel()

	var failures []string
	for _, t := range o.fallbacks {
		if chainCtx.Err() != nil {
			failures = append(failures, string(t.Kind())+": skipped (time budget exhausted)")
			continue
		}
		o.mu.Lock()
		o.state = model.StateConnecting
		o.fallbackKind = t.Kind()
		o.fallbackStatusFA = fallback.TryingStatusFA(t.Kind())
		o.mu.Unlock()

		err := o.tryFallback(chainCtx, t, req)
		if err == nil {
			return nil
		}
		failures = append(failures, string(t.Kind())+": "+err.Error())
	}
	o.mu.Lock()
	o.fallbackKind = ""
	o.fallbackStatusFA = ""
	o.mu.Unlock()
	return errors.New(strings.Join(failures, "; "))
}

func (o *Orchestrator) tryFallback(ctx context.Context, t fallback.Transport, req ConnectRequest) error {
	prepCtx, cancel := context.WithTimeout(ctx, t.Budget())
	route, err := t.Prepare(prepCtx)
	cancel()
	if err != nil {
		t.Stop()
		return err
	}
	if err := o.startCoresForRoute(ctx, route, req); err != nil {
		o.stopCores()
		t.Stop()
		return err
	}
	// Tor circuits and fresh Psiphon tunnels are slow to carry the first
	// request; give the end-to-end probe more room than for feed servers.
	perProbe := 8 * time.Second
	if t.Kind() == model.CoreTor || t.Kind() == model.CorePsiphon {
		perProbe = 15 * time.Second
	}
	delay, err := o.verifyTunnel(ctx, perProbe)
	if err != nil {
		o.stopCores()
		t.Stop()
		return err
	}
	node := &model.Node{ID: "fallback-" + string(t.Kind()), Name: fallback.DisplayName(t.Kind()), Engine: t.Kind()}
	o.mu.Lock()
	o.fallbackRoute = route
	o.mu.Unlock()
	return o.finishConnect(ctx, req, node, t.Kind(), delay, t)
}

// stopFallback stops the active emergency transport, if any.
func (o *Orchestrator) stopFallback() {
	o.mu.Lock()
	fb := o.activeFallback
	o.activeFallback = nil
	o.fallbackRoute = fallback.Route{}
	o.fallbackKind = ""
	o.fallbackStatusFA = ""
	o.mu.Unlock()
	if fb != nil {
		fb.Stop()
	}
}

// waitClashReady waits until the newly started sing-box exposes its Clash API.
func (o *Orchestrator) waitClashReady(ctx context.Context) error {
	timeout := o.cfg.HealthCheckTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	o.mu.RLock()
	secret := o.clashSecret
	o.mu.RUnlock()
	client := cores.NewClashClient(fmt.Sprintf("http://127.0.0.1:%d", o.cfg.ClashAPIPort), secret)
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		probeCtx, cancel := context.WithTimeout(ctx, time.Second)
		lastErr = client.Ready(probeCtx)
		cancel()
		if lastErr == nil {
			return nil
		}
		if time.Now().After(deadline) {
			if reporter, ok := o.runner.(interface{ SingBoxFailure() string }); ok {
				if detail := reporter.SingBoxFailure(); detail != "" {
					return fmt.Errorf("%w: %s", lastErr, detail)
				}
			}
			return lastErr
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// stopCores tears down the active sing-box/Xray processes and all sidecars.
func (o *Orchestrator) stopCores() {
	o.runnerMu.Lock()
	defer o.runnerMu.Unlock()
	if o.runner != nil {
		_ = o.runner.StopSingBox()
		_ = o.runner.StopXray()
	}
	o.sidecars.StopAll()
}

func (o *Orchestrator) streamClashTelemetry(ctx context.Context, port int, secret string) {
	cc := cores.NewClashClient(fmt.Sprintf("http://127.0.0.1:%d", port), secret)
	for {
		if ctx.Err() != nil {
			return
		}
		_ = cc.StreamTraffic(ctx, func(upBPS, downBPS int64) {
			o.mu.Lock()
			o.stats.UploadBPS = upBPS
			o.stats.DownloadBPS = downBPS
			o.stats.UploadTotal += upBPS
			o.stats.DownloadTotal += downBPS
			o.mu.Unlock()
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(1500 * time.Millisecond):
		}
	}
}

func (o *Orchestrator) startCoresForNode(ctx context.Context, node model.Node, req ConnectRequest) error {
	if o.runner == nil {
		return nil
	}
	o.runnerMu.Lock()
	defer o.runnerMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	_ = o.runner.StopSingBox()
	_ = o.runner.StopXray()
	o.sidecars.StopAll()

	upstreamSocks := ""
	upstreamUser := ""
	upstreamPass := ""

	useSidecar := req.EngineMode == model.EngineModeSidecarModern ||
		req.EngineMode == model.EngineModeSidecarEmergency ||
		req.EngineMode == model.EngineModeDPIDesync ||
		(node.Engine != "" && node.Engine != model.CoreSingBox && node.Engine != model.CoreXray)

	if useSidecar && node.Engine != "" && node.Engine != model.CoreSingBox && node.Engine != model.CoreXray {
		inst, err := o.sidecars.StartProcessSidecar(ctx, node.Engine, node)
		if err != nil {
			// A node explicitly selected for a sidecar transport must never
			// silently fall through to a direct sing-box route.
			return fmt.Errorf("start %s sidecar: %w", node.Engine, err)
		}
		upstreamSocks = inst.SocksAddress()
		upstreamUser = inst.Username()
		upstreamPass = inst.Password()
		if upstreamSocks == "" {
			_ = inst.Stop()
			return fmt.Errorf("%s sidecar returned an empty upstream endpoint", node.Engine)
		}
	}

	useXray := upstreamSocks == "" && (req.EngineMode == model.EngineModeXrayAntiDPI || node.Engine == model.CoreXray)
	if useXray {
		addr, err := cores.AllocateLoopbackPort()
		if err != nil {
			return err
		}
		user := cores.RandomCredential()
		pass := cores.RandomCredential()
		xrayJSON, err := cores.BuildXrayChainConfig(cores.XrayChainOptions{
			ListenAddr:     addr,
			SocksUser:      user,
			SocksPass:      pass,
			Node:           node,
			EnableFragment: true,
		})
		if err != nil {
			return err
		}
		if err := o.runner.StartXray(ctx, xrayJSON); err != nil {
			return err
		}
		upstreamSocks = addr
		upstreamUser = user
		upstreamPass = pass
	}

	return o.launchSingBox(ctx, req, cores.SingBoxBuildOptions{
		UpstreamSocks:    upstreamSocks,
		UpstreamUser:     upstreamUser,
		UpstreamPassword: upstreamPass,
		PrimaryNode:      node,
	})
}

// startCoresForRoute starts sing-box on an emergency fallback route (WARP
// WireGuard endpoint or a loopback Psiphon/Tor SOCKS sidecar).
func (o *Orchestrator) startCoresForRoute(ctx context.Context, route fallback.Route, req ConnectRequest) error {
	if o.runner == nil {
		return nil
	}
	o.runnerMu.Lock()
	defer o.runnerMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	_ = o.runner.StopSingBox()
	_ = o.runner.StopXray()
	o.sidecars.StopAll()
	return o.launchSingBox(ctx, req, cores.SingBoxBuildOptions{
		UpstreamSocks: route.UpstreamSocks,
		WARP:          route.WARP,
	})
}

// launchSingBox fills the LAN, Clash API and rule-set settings shared by every
// route, then writes and starts the sing-box config.
func (o *Orchestrator) launchSingBox(ctx context.Context, req ConnectRequest, opts cores.SingBoxBuildOptions) error {
	o.mu.RLock()
	lanEnabled := o.lanInfo.Enabled
	lanPort := o.lanInfo.Port
	lanUser := o.lanInfo.Username
	lanPin := o.lanInfo.PIN
	o.mu.RUnlock()

	if lanEnabled && req.TunnelMode == model.TunnelModeTUN {
		_ = lan.OpenFirewallPort(lanPort)
	}

	clashSecret := cores.RandomCredential()
	o.mu.Lock()
	o.clashSecret = clashSecret
	o.mu.Unlock()

	opts.TunnelMode = req.TunnelMode
	opts.LocalMixedPort = o.cfg.LocalMixedPort
	opts.EnableLANShare = lanEnabled
	opts.LANSharePort = lanPort
	opts.LANUsername = lanUser
	opts.LANPassword = lanPin
	opts.ClashAPIPort = o.cfg.ClashAPIPort
	opts.ClashSecret = clashSecret
	opts.RuleSetDir = o.cfg.RuleSetDir
	opts.AutoInterface = true
	sbJSON, err := cores.BuildSingBoxConfig(opts)
	if err != nil {
		return err
	}

	// Persist active config in cache for debug/diagnostics visibility.
	if o.cfg.CacheDir != "" {
		_ = os.MkdirAll(o.cfg.CacheDir, 0o755)
		_ = os.WriteFile(filepath.Join(o.cfg.CacheDir, "active-singbox.json"), sbJSON, 0o600)
	}
	return o.runner.StartSingBox(ctx, sbJSON)
}

// Disconnect cleanly tears down cores, temporary Windows firewall rules, and system proxy.
func (o *Orchestrator) Disconnect() error {
	o.maintenanceMu.RLock()
	defer o.maintenanceMu.RUnlock()
	o.stopHealthMonitor()
	o.resilienceOnUserDisconnect() // resilience hook: stop automatic reconnects
	o.ksMu.Lock()
	defer o.ksMu.Unlock()
	o.releaseLockdownLocked()

	o.mu.Lock()
	o.guard.cancelInFlightLocked()
	if o.telemetryCancel != nil {
		o.telemetryCancel()
		o.telemetryCancel = nil
	}
	proxyWasApplied := o.proxyApplied
	o.proxyApplied = false
	o.mu.Unlock()

	o.stopCores()
	o.stopFallback()
	if proxyWasApplied {
		_ = ClearSystemProxy()
	}
	_ = lan.CloseFirewallPort()

	o.mu.Lock()
	o.state = model.StateDisconnected
	o.activeNode = nil
	o.stats.UploadBPS = 0
	o.stats.DownloadBPS = 0
	// A deliberate disconnect ends the session: an old failure message or the
	// tunnel's exit IP must not stay on screen afterwards.
	o.errorMsgFA = ""
	o.lastIPTest = nil
	o.mu.Unlock()
	return nil
}

// TestIPHealth runs the live IP, latency, DNS, and .ir check triggered by clicking the IP box.
func (o *Orchestrator) TestIPHealth(ctx context.Context) (model.IPTestResult, error) {
	o.mu.RLock()
	port := 0
	if o.state == model.StateConnected {
		port = o.cfg.LocalMixedPort
	}
	o.mu.RUnlock()

	res, err := probe.RunIPHealthCheck(ctx, port)
	if err != nil {
		return model.IPTestResult{}, err
	}
	o.mu.Lock()
	o.lastIPTest = &res
	o.stats.RealDelayMS = res.RealDelayMS
	o.mu.Unlock()
	return res, nil
}

// runtimeDiagnosticsContext snapshots the live engine state and signed feed age
// for the deterministic diagnostic pipeline.
func (o *Orchestrator) runtimeDiagnosticsContext() diagnostics.RuntimeContext {
	o.mu.RLock()
	rt := diagnostics.RuntimeContext{
		Connected:    o.state == model.StateConnected,
		State:        string(o.state),
		EngineMode:   string(o.engineMode),
		TunnelMode:   string(o.tunnelMode),
		ActiveCore:   string(o.activeCore),
		RuntimeKnown: true,
	}
	if o.activeNode != nil {
		rt.ActiveNode = o.activeNode.Name
	}
	if o.lastIPTest != nil {
		copyIP := *o.lastIPTest
		rt.LastIP = &copyIP
	}
	rt.LastErrorFA = o.errorMsgFA
	rt.ProxyPort = o.cfg.LocalMixedPort
	o.mu.RUnlock()

	if rt.Connected {
		if reporter, ok := o.runner.(interface{ SingBoxFailure() string }); ok {
			rt.CoreFailure = reporter.SingBoxFailure()
		}
	}

	nodes, lastSync := o.fetcher.CachedNodes()
	rt.NodeCount = len(nodes)
	for _, node := range nodes {
		switch node.Engine {
		case model.CoreXray:
			rt.XrayNodes++
		case model.CoreSingBox:
			rt.SingBoxNodes++
		}
	}
	if !lastSync.IsZero() {
		rt.FeedAge = time.Since(lastSync)
	}
	return rt
}

func (o *Orchestrator) diagnose(ctx context.Context) (model.DiagnosticsReport, diagnostics.HealingAction, diagnostics.RuntimeContext) {
	rt := o.runtimeDiagnosticsContext()
	report, action := diagnostics.RunDiagnostics(ctx, o.prober, rt)
	o.resilienceAppendDiagnostics(ctx, &report, rt) // resilience hook: filtering-mode step
	return report, action, rt
}

// resilientEngineMode keeps automatic repairs runnable on every platform.
// Android ships only sing-box (no Xray binary), so the Windows-oriented
// anti-DPI Xray mode must degrade to the automatic sing-box selection instead
// of leaving the user disconnected with an unsupported-mode error.
func (o *Orchestrator) resilientEngineMode(mode model.EngineMode) model.EngineMode {
	if mode == "" {
		return model.EngineModeAuto
	}
	if o.cfg.AndroidLibDir != "" && mode == model.EngineModeXrayAntiDPI {
		return model.EngineModeAuto
	}
	return mode
}

// RunSmartDiagnostics runs the 9-step diagnostic suite and applies only safe,
// non-disruptive repairs: refresh a stale signed feed and, when already
// connected on a UDP/DPI-blocked network, rebuild the tunnel on the resilient
// TCP/Xray path. It never starts a new VPN session without the user asking.
func (o *Orchestrator) RunSmartDiagnostics(ctx context.Context) model.DiagnosticsReport {
	report, action, rt := o.diagnose(ctx)

	if action.RefreshFeed && !stepStatusIs(report, "interface", "failed") {
		if _, err := o.SyncFeed(ctx, true); err == nil {
			markDiagnosticApplied(&report, "feed", "فید امضاشده به‌صورت خودکار تازه شد و استخر سرورها بازسازی شد.")
		} else {
			markDiagnosticFailed(&report, "feed", "تازه‌سازی خودکار فید ناموفق بود: "+err.Error())
		}
	}

	if rt.Connected && (action.Reconnect || action.CoreUnhealthy) {
		targetMode := o.resilientEngineMode(model.EngineMode(rt.EngineMode))
		if action.ForceTCPFallback && action.RecommendedMode != "" && action.RecommendedMode != model.EngineModeAuto {
			targetMode = o.resilientEngineMode(action.RecommendedMode)
		}
		o.mu.RLock()
		req := ConnectRequest{
			TunnelMode:   model.TunnelMode(rt.TunnelMode),
			EngineMode:   targetMode,
			Country:      o.country,
			BatterySaver: o.batterySaver,
			KillSwitch:   o.killSwitch,
		}
		o.mu.RUnlock()

		if err := o.Connect(ctx, req); err != nil {
			msg := fmt.Sprintf("بازسازی خودکار اتصال ناموفق بود: %v", err)
			if action.Reconnect {
				markDiagnosticFailed(&report, "dpi", msg)
			}
			markDiagnosticFailed(&report, "dns", msg)
		} else {
			if stepStatusIs(report, "dns", "failed") {
				markDiagnosticApplied(&report, "dns", "DNS مسموم شناسایی شد و اتصال با DoH امن به‌طور خودکار بازسازی شد.")
			}
			if stepStatusIs(report, "dpi", "failed") {
				markDiagnosticApplied(&report, "dpi", "محدودیت UDP/DPI شناسایی و اتصال روی مسیر مقاوم TCP/Xray بازسازی شد.")
			}
			if stepStatusIs(report, "cores", "failed") {
				markDiagnosticApplied(&report, "cores", "هستهٔ متوقف‌شده شناسایی و اتصال به‌طور کامل بازسازی شد.")
			}
			o.noteFallbackInReport(&report)
		}
	}

	report.SummaryFA = ""
	diagnostics.Recalculate(&report)
	diagnostics.ApplyRuntimeOutcome(&report, rt)
	return report
}

// AutoHealDiagnostics is the explicit one-tap remediation used by the
// diagnostics screen. It refreshes the feed, reconnects through the best
// resilient engine when needed, and verifies the exit IP afterwards.
func (o *Orchestrator) AutoHealDiagnostics(ctx context.Context, tunnelOverride ...model.TunnelMode) model.DiagnosticsReport {
	report, action, rt := o.diagnose(ctx)

	if stepStatusIs(report, "interface", "failed") {
		report.SummaryFA = ""
		diagnostics.Recalculate(&report)
		return report
	}

	if action.RefreshFeed {
		if _, err := o.SyncFeed(ctx, true); err == nil {
			markDiagnosticApplied(&report, "feed", "فید امضاشده تازه شد و استخر سرورها بازسازی شد.")
		} else {
			markDiagnosticFailed(&report, "feed", "دریافت فید ناموفق بود: "+err.Error())
		}
	}
	o.resilienceHeal(ctx, &report, rt) // resilience hook: clean-IP rescan

	needConnect := action.Reconnect || action.CoreUnhealthy || stepStatusIs(report, "exit", "failed") ||
		rt.State == "error" ||
		(!rt.Connected && (stepStatusIs(report, "dns", "failed") || stepStatusIs(report, "dpi", "failed")))

	if needConnect {
		targetMode := o.resilientEngineMode(model.EngineMode(rt.EngineMode))
		if action.ForceTCPFallback && action.RecommendedMode != "" && action.RecommendedMode != model.EngineModeAuto {
			targetMode = o.resilientEngineMode(action.RecommendedMode)
		}
		snap := o.Snapshot()
		tunnel := model.TunnelMode(rt.TunnelMode)
		if len(tunnelOverride) > 0 && tunnelOverride[0] != "" {
			tunnel = tunnelOverride[0]
		}
		req := ConnectRequest{
			TunnelMode:   tunnel,
			EngineMode:   targetMode,
			Country:      snap.Country,
			BatterySaver: o.batterySaver,
			KillSwitch:   o.killSwitch,
		}
		if err := o.Connect(ctx, req); err != nil {
			markDiagnosticFailed(&report, "dpi", "تلاش خودکار برای بازسازی اتصال ناموفق بود: "+err.Error())
			markDiagnosticFailed(&report, "exit", "اتصال پس از خودترمیمی برقرار نشد: "+err.Error())
		} else {
			if stepStatusIs(report, "dns", "failed") {
				markDiagnosticApplied(&report, "dns", "اتصال با DoH امن و تنظیمات تازه بازسازی شد.")
			}
			if stepStatusIs(report, "dpi", "failed") {
				markDiagnosticApplied(&report, "dpi", "اتصال روی مسیر مقاوم و هستهٔ جایگزین بازسازی شد.")
			}
			if stepStatusIs(report, "cores", "failed") {
				markDiagnosticApplied(&report, "cores", "هسته دوباره راه‌اندازی شد و پورت محلی پاسخ می‌دهد.")
			}
			o.noteFallbackInReport(&report)
			if ip, err := o.TestIPHealth(ctx); err != nil {
				markDiagnosticFailed(&report, "exit", "اتصال برقرار شد اما آزمون خروج موفق نبود: "+err.Error())
			} else {
				detail := "خروج تونل سالم است: " + ip.PublicIP
				if ip.CountryName != "" {
					detail += " • " + ip.CountryName
				}
				if ip.RealDelayMS > 0 {
					detail += fmt.Sprintf(" • تأخیر واقعی %dms", ip.RealDelayMS)
				}
				if stepStatusIs(report, "exit", "failed") {
					markDiagnosticApplied(&report, "exit", "خروج تونل پس از خودترمیمی با موفقیت آزمون شد: "+ip.PublicIP)
				} else {
					setDiagnosticDetail(&report, "exit", detail)
				}
			}
		}
	}

	report.SummaryFA = ""
	diagnostics.Recalculate(&report)
	diagnostics.ApplyRuntimeOutcome(&report, rt)
	report.AutoHealed = report.AutoFixCount > 0
	return report
}

// noteFallbackInReport records in the diagnostics report that self-heal had
// to use an emergency transport because no feed server worked.
func (o *Orchestrator) noteFallbackInReport(report *model.DiagnosticsReport) {
	o.mu.RLock()
	status := o.fallbackStatusFA
	active := o.activeFallback != nil
	o.mu.RUnlock()
	if !active || status == "" {
		return
	}
	markDiagnosticApplied(report, "cores", status)
}

func stepStatusIs(report model.DiagnosticsReport, id, status string) bool {
	for _, step := range report.Steps {
		if step.ID == id {
			return step.Status == status
		}
	}
	return false
}

func markDiagnosticApplied(report *model.DiagnosticsReport, id, detail string) {
	for i := range report.Steps {
		if report.Steps[i].ID == id {
			report.Steps[i].Status = "fixed"
			report.Steps[i].DetailFA = detail
			report.Steps[i].AutoApplied = true
			return
		}
	}
}

func setDiagnosticDetail(report *model.DiagnosticsReport, id, detail string) {
	for i := range report.Steps {
		if report.Steps[i].ID == id {
			report.Steps[i].DetailFA = detail
			return
		}
	}
}

func markDiagnosticFailed(report *model.DiagnosticsReport, id, detail string) {
	for i := range report.Steps {
		if report.Steps[i].ID == id {
			report.Steps[i].Status = "failed"
			report.Steps[i].DetailFA = detail
			report.Steps[i].AutoApplied = false
			return
		}
	}
}

// LANInfo returns the current LAN/Hotspot proxy sharing configuration.
func (o *Orchestrator) LANInfo() lan.ShareInfo {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.lanInfo
}

// SetLANSharing toggles hotspot/LAN proxy sharing, rebuilds the live sing-box
// config when connected, and opens/closes the Windows Firewall rule cleanly.
func (o *Orchestrator) SetLANSharing(ctx context.Context, enabled, usePIN bool) (lan.ShareInfo, error) {
	ip, ips := lan.DetectLANAddresses()
	pin := ""
	user := ""
	if usePIN {
		user = "mlz"
		pin = lan.GeneratePIN()
	}

	fwManaged := false
	if enabled {
		if err := lan.OpenFirewallPort(o.cfg.LANSharePort); err == nil {
			fwManaged = true
		}
	} else {
		_ = lan.CloseFirewallPort()
	}

	o.mu.Lock()
	o.lanInfo = lan.ShareInfo{
		Enabled:         enabled,
		PrimaryIP:       ip,
		CandidateIPs:    ips,
		Port:            o.cfg.LANSharePort,
		Username:        user,
		PIN:             pin,
		FirewallManaged: fwManaged,
	}
	info := o.lanInfo
	connected := o.state == model.StateConnected
	var active model.Node
	hasActive := false
	if o.activeNode != nil {
		active = *o.activeNode
		hasActive = true
	}
	onFallback := o.activeFallback != nil
	route := o.fallbackRoute
	req := ConnectRequest{
		TunnelMode:   o.tunnelMode,
		EngineMode:   o.engineMode,
		Country:      o.country,
		BatterySaver: o.batterySaver,
		KillSwitch:   o.killSwitch,
	}
	o.mu.Unlock()

	if connected && (hasActive || onFallback) {
		o.maintenanceMu.RLock()
		defer o.maintenanceMu.RUnlock()
		// Refresh the session snapshot after acquiring the maintenance lease.
		o.mu.RLock()
		connected = o.state == model.StateConnected
		hasActive = o.activeNode != nil
		if hasActive { active = *o.activeNode }
		onFallback = o.activeFallback != nil
		route = o.fallbackRoute
		req = ConnectRequest{TunnelMode:o.tunnelMode,EngineMode:o.engineMode,Country:o.country,BatterySaver:o.batterySaver,KillSwitch:o.killSwitch}
		o.mu.RUnlock()
		if !connected || (!hasActive && !onFallback) { return info,nil }
		// Restarting sing-box must not look like a crash to the watchdog.
		o.ksMu.Lock()
		o.disarmKillSwitchLocked()
		o.ksMu.Unlock()
		defer o.armKillSwitch()
		var err error
		if onFallback {
			err = o.startCoresForRoute(ctx, route, req)
		} else {
			err = o.startCoresForNode(ctx, active, req)
		}
		if err != nil {
			o.failWith(fmt.Sprintf("بازسازی تنظیمات اشتراک LAN ناموفق بود: %v", err))
			return info, err
		}
		if !o.cfg.DisableHealthCheck && o.cfg.ClashAPIPort > 0 {
			if err := o.waitClashReady(ctx); err != nil {
				o.failWith(fmt.Sprintf("هسته پس از تغییر اشتراک LAN پاسخ نداد: %v", err))
				return info, err
			}
		}
	}
	return info, nil
}

// CheckAppUpdate checks GitHub Releases / CDN mirrors for newer builds.
func (o *Orchestrator) CheckAppUpdate(ctx context.Context) (updater.CheckResult, error) {
	o.mu.RLock()
	port := 0
	if o.state == model.StateConnected {
		port = o.cfg.LocalMixedPort
	}
	o.mu.RUnlock()
	return updater.CheckForUpdateVersionSigned(ctx, o.cfg.CurrentBuild, o.cfg.CurrentVersion, o.cfg.ManifestURLs, port, o.cfg.UpdatePublicKey)
}

// DownloadAppUpdate re-fetches the release manifest, verifies its Ed25519
// signature with the pinned release key, and downloads the selected platform
// asset into CacheDir/updates using only the URL and SHA-256 from that signed
// manifest. assetKey may be empty (platform default).
func (o *Orchestrator) DownloadAppUpdate(ctx context.Context, assetKey string) (updater.VerifiedDownload, error) {
	o.mu.RLock()
	port := 0
	if o.state == model.StateConnected {
		port = o.cfg.LocalMixedPort
	}
	cacheDir := o.cfg.CacheDir
	updateDir := o.cfg.UpdateDir
	o.mu.RUnlock()

	if cacheDir == "" {
		cacheDir = os.TempDir()
	}
	if updateDir == "" {
		updateDir = filepath.Join(cacheDir, "updates")
	}
	return updater.DownloadVerifiedUpdate(ctx, updater.VerifiedDownloadOptions{
		CurrentBuild:    o.cfg.CurrentBuild,
		CurrentVersion:  o.cfg.CurrentVersion,
		ManifestURLs:    o.cfg.ManifestURLs,
		PublicKeyBase64: o.cfg.UpdatePublicKey,
		AssetKey:        assetKey,
		DestDir:         updateDir,
		LocalProxyPort:  port,
	})
}

// shortlistConnectionAttempts returns up to limit candidates with distinct
// address:port endpoints. Duplicate feed entries are common after subscriptions
// are merged; counting them twice would waste the whole connection budget on one
// dead server.
func shortlistConnectionAttempts(ranked []probe.ProbeResult, limit int) []probe.ProbeResult {
	if limit <= 0 {
		limit = 8
	}
	out := make([]probe.ProbeResult, 0, limit)
	seen := make(map[string]struct{}, limit)
	for _, candidate := range ranked {
		endpoint := fmt.Sprintf("%s:%d", candidate.Node.Address, candidate.Node.Port)
		if _, ok := seen[endpoint]; ok {
			continue
		}
		seen[endpoint] = struct{}{}
		out = append(out, candidate)
		if len(out) == limit {
			break
		}
	}
	return out
}

func trimConnectionError(raw string) string {
	raw = strings.TrimSpace(raw)
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, "deadline exceeded"):
		return "زمان راه‌اندازی هسته به پایان رسید."
	case strings.Contains(lower, "address already in use"):
		return "پورت محلی هسته در اختیار برنامهٔ دیگری است."
	case strings.Contains(lower, "permission denied"):
		return "دسترسی لازم برای اجرای هسته داده نشد."
	}
	runes := []rune(raw)
	if len(runes) > 160 {
		return string(runes[:160]) + "…"
	}
	return raw
}

func (o *Orchestrator) failWith(msgFA string) {
	o.mu.Lock()
	o.state = model.StateError
	o.errorMsgFA = msgFA
	o.mu.Unlock()
}

// UpdateTrafficStats updates live upload/download speeds and totals from Clash API telemetry.
func (o *Orchestrator) UpdateTrafficStats(upBPS, downBPS, upTotal, downTotal int64) {
	o.mu.Lock()
	o.stats.UploadBPS = upBPS
	o.stats.DownloadBPS = downBPS
	if upTotal >= o.stats.UploadTotal {
		o.stats.UploadTotal = upTotal
	}
	if downTotal >= o.stats.DownloadTotal {
		o.stats.DownloadTotal = downTotal
	}
	o.mu.Unlock()
}
