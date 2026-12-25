// Package orchestrator coordinates the full SHAH connection lifecycle:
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
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/diagnostics"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/fallback"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/lan"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/personal"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/resilience"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/routing"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/updater"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/usage"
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

// nodeQualityProber is implemented by runners that can measure real
// throughput/stability through a temporary local core (wave 1.1.0).
type nodeQualityProber interface {
	ProbeNodeQuality(ctx context.Context, nodes []model.Node) (map[string]probe.QualitySample, error)
}

// Config configures the orchestrator instance.
type Config struct {
	CurrentBuild   int
	CurrentVersion string
	// UpdateManifestVerifier overrides keyless Sigstore bundle verification
	// in tests only; nil selects the production verifier. There is no
	// long-lived release key to configure.
	UpdateManifestVerifier updater.ManifestVerifier
	CacheDir               string
	RuleSetDir             string
	AndroidLibDir          string
	IsElevated             bool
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
	// SplitTunnel (wave 1.3.0), when non-nil, replaces the persisted
	// per-app routing choice for this and future connects.
	SplitTunnel *routing.SplitTunnelConfig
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
	// Wave 2.1.0 honest feed state: a stale feed is labelled, not hidden.
	FeedStale         bool   `json:"feed_stale,omitempty"`
	FeedAgeSeconds    int64  `json:"feed_age_seconds,omitempty"`
	FeedSource        string `json:"feed_source,omitempty"`
	FeedGeneratedUnix int64  `json:"feed_generated_unix,omitempty"`
	// feed-smart: urgent retry state so the UI can say when the next
	// automatic mirror attempt happens instead of looking stuck.
	FeedUrgent           bool                `json:"feed_urgent,omitempty"`
	FeedNextRetrySeconds int64               `json:"feed_next_retry_seconds,omitempty"`
	FeedSyncFailures     int                 `json:"feed_sync_failures,omitempty"`
	LastIPTest           *model.IPTestResult `json:"last_ip_test,omitempty"`
	LAN                  lan.ShareInfo       `json:"lan"`
	ErrorMessageFA       string              `json:"error_message_fa,omitempty"`
	// KillSwitch is the setting of the current session; KillSwitchActive is
	// true while the block-all lockdown core is holding traffic.
	KillSwitch       bool `json:"kill_switch"`
	KillSwitchActive bool `json:"kill_switch_active"`
	// Fallback names the emergency transport in use or being tried
	// (warp | psiphon | tor); empty while on a feed server.
	Fallback         model.CoreKind `json:"fallback,omitempty"`
	FallbackStatusFA string         `json:"fallback_status_fa,omitempty"`
	// Wave 2.7.0: live connect stage so the UI never shows a bare
	// "connecting" for minutes (feed/probe/attempt i of n/fallback).
	StageFA string `json:"stage_fa,omitempty"`
	// Wave 3.0.1: detailed Persian summary of the last failed attempt.
	// It survives the fail-closed Disconnect that used to erase the
	// only precise reason and leave the generic «بدون نتیجه» banner.
	LastAttemptFA string `json:"last_attempt_fa,omitempty"`
	// Countries is the ordered country picker: measured countries by best
	// ping, then by server count, with flag-less servers grouped last.
	// Wave 1.2.0 protocol status: honest label (e.g. ByeDPI binary missing,
	// multipath pair) — never claims a transport that is not running.
	ProtocolStatusFA  string `json:"protocol_status_fa,omitempty"`
	Multipath         bool   `json:"multipath,omitempty"`
	SecondaryNodeName string `json:"secondary_node_name,omitempty"`
	// Competitor-gap wave: ad/malware block setting (default on) and
	// the two-hop chain. BlockAds/Multihop are the persisted settings
	// (always present so the UI switch never guesses); MultihopActive
	// is true only while a real chain carries the connected session,
	// and MultihopStatusFA honestly names the exit or why this
	// connection stayed single-hop.
	BlockAds             bool                   `json:"block_ads"`
	Multihop             bool                   `json:"multihop"`
	MultihopActive       bool                   `json:"multihop_active,omitempty"`
	MultihopExitNodeName string                 `json:"multihop_exit_node_name,omitempty"`
	MultihopStatusFA     string                 `json:"multihop_status_fa,omitempty"`
	Countries            []probe.CountrySummary `json:"countries,omitempty"`
	// Wave 1.3.0 user features: split-tunnel choice, personal server
	// count / active flag, and measured usage for the daily chart.
	SplitTunnel    routing.SplitTunnelConfig `json:"split_tunnel"`
	PersonalCount  int                       `json:"personal_count"`
	ActivePersonal bool                      `json:"active_personal,omitempty"`
	// Wave 2.0.0 dedicated SHAH servers (adapter-ready: zero/false until
	// a real dedicated server is in the signed feed).
	DedicatedCount  int                    `json:"dedicated_count"`
	ActiveDedicated bool                   `json:"active_dedicated,omitempty"`
	PersonalServers []personal.PublicEntry `json:"personal_servers,omitempty"`
	Usage           usage.Summary          `json:"usage"`
	// LastProbeUnix is when servers were last tested (0 = never); the
	// in-app server-health report shows it next to per-country rows.
	LastProbeUnix int64 `json:"last_probe_unix,omitempty"`
	// Wave 2.2.0 per-operator profile: detected operator, what its
	// starting profile does, and the protocol family this device has
	// actually learned works on this operator/network (empty until
	// proven by real connects; learning never leaves the device).
	OperatorID          string `json:"operator_id,omitempty"`
	OperatorTitleFA     string `json:"operator_title_fa,omitempty"`
	OperatorProfileFA   string `json:"operator_profile_fa,omitempty"`
	LearnedBestFamilyFA string `json:"learned_best_family_fa,omitempty"`
	// Wave 2.2.0 auto-reconnect accounting: how many network-change
	// failovers actually ran and when the last one did.
	AutoReconnectCount    int   `json:"auto_reconnect_count,omitempty"`
	LastAutoReconnectUnix int64 `json:"last_auto_reconnect_unix,omitempty"`
	// Wave 2.4.0: the explicit shutdown plan for the currently detected
	// filtering mode (resilience.ShutdownPlanFA) and the anonymous
	// no-log mode flag. The plan names adapter-ready requirements; it
	// never claims a step without its binary/server will run.
	ShutdownPlanFA string `json:"shutdown_plan_fa,omitempty"`
	AnonymousMode  bool   `json:"anonymous_mode"`
	// Bundled core versions shipped inside the app; cores update only
	// with a signed app release, never as a separate phone install.
	CoreVersions []cores.CoreVersionInfo `json:"core_versions,omitempty"`
}

// Orchestrator owns the complete VPN runtime state machine.
type Orchestrator struct {
	mu       sync.RWMutex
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
	lastAttemptFA   string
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
	stageFA          string // wave 2.7.0 live connect stage
	// Wave 3.1.1: last measured UDP state from the ranking round, so the
	// attempt order and diagnostics agree with the UDP check.
	lastUDPKnown   bool
	lastUDPBlocked bool
	// history is the per-endpoint EWMA success/failure record used by the
	// automatic priority; lastDelays holds the last probe round (NodeKey -> ms)
	// for the country picker.
	history    *probe.History
	lastDelays map[string]int
	// lastHealth holds the last measured delay/quality/tested-at per node
	// (NodeKey) for the server-health report; lastProbeUnix is the most
	// recent probe round overall.
	lastHealth    map[string]probe.NodeHealth
	lastProbeUnix int64
	// autoReconnect (wave 1.1.0, default on) re-checks/fails over after a
	// network change while connected; lastConnectReq is what a failover
	// reconnects with.
	autoReconnect     bool
	lastNetworkChange time.Time
	lastConnectReq    ConnectRequest
	// Wave 2.2.0 auto-reconnect loop guard + accounting.
	autoReconnectLog   []time.Time
	autoReconnectCount int
	lastAutoReconnect  time.Time

	res     resilienceState // resilience hook: shutdown-mode state (resilience.go)
	wave    waveState       // wave 1.2.0: selector learning, profiles, multipath
	user    userState       // wave 1.3.0: split tunnel, personal servers, usage
	guard   connectGuard
	wave240 wave240State // wave 2.4.0: anonymous (no-log) mode
	live    *liveness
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
		history:       probe.NewHistory(historyPath),
		cfg:           cfg,
		fetcher:       subscription.NewFetcher(withFeedState(cfg)),
		sidecars:      cores.NewManager(cfg.CacheDir, cfg.AndroidLibDir, cfg.IsElevated),
		runner:        runner,
		dialer:        probe.TCPDialer{Timeout: 2500 * time.Millisecond}, // wave 2.7.0: ranking must test the node itself, never direct internet
		prober:        diagnostics.NewLiveProber(),
		state:         model.StateDisconnected,
		autoReconnect: true,
		tunnelMode:    model.TunnelModeTUN,
		engineMode:    model.EngineModeAuto,
		country:       model.CountryPreference{Auto: true},
		activeCore:    model.CoreSingBox,
		live:          newLiveness(),
		lanInfo: lan.ShareInfo{
			Enabled:      false,
			PrimaryIP:    ip,
			CandidateIPs: ips,
			Port:         cfg.LANSharePort,
		},
	}
	o.waveInit() // wave 1.2.0
	o.userInit() // wave 1.3.0
	if !cfg.DisableFallback {
		bins := cores.DefaultFallbackBinaries()
		if cfg.AndroidLibDir != "" {
			bins = cores.AndroidFallbackBinaries(cfg.AndroidLibDir)
		}
		if cfg.FallbackBinaries != nil {
			bins = *cfg.FallbackBinaries
		}
		stateDir := cfg.CacheDir
		if stateDir == "" {
			stateDir = filepath.Join(os.TempDir(), "mlz-vpn")
		}
		o.fallbacks = fallback.DefaultChain(fallback.ChainConfig{
			StateDir:        filepath.Join(stateDir, "fallback"),
			Android:         runtime.GOOS == "android" || cfg.AndroidLibDir != "",
			AndroidSidecars: cfg.AndroidLibDir != "",
			Binaries:        bins,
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

// Snapshot returns a thread-safe copy of the current VPN status for the UI.
func (o *Orchestrator) Snapshot() StatusSnapshot {
	shutdownPlanFA := resilience.ShutdownPlanFA(o.effectiveResult().Mode) // wave 2.4.0
	o.mu.RLock()
	defer o.mu.RUnlock()

	cached, lastSync := o.fetcher.CachedNodes()
	feedStatus := o.fetcher.FeedStatus(time.Now())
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
	health := make(map[string]probe.NodeHealth, len(o.lastDelays)+len(o.lastHealth))
	for k, ms := range o.lastDelays {
		health[k] = probe.NodeHealth{DelayMS: ms}
	}
	for k, h := range o.lastHealth {
		if h.DelayMS == 0 {
			h.DelayMS = o.lastDelays[k]
		}
		health[k] = h
	}
	operatorID, operatorTitleFA, operatorProfileFA, learnedBestFA := o.operatorSnapshotFields()
	multihopEnabled, multihopActive, multihopExitName, multihopStatusFA := o.multihopSnapshotFields()
	if o.state != model.StateConnected {
		multihopActive, multihopExitName = false, ""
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
		FeedStale:      feedStatus.Stale,
		FeedAgeSeconds: feedStatus.AgeSeconds,
		FeedSource:     feedStatus.Source,
		FeedGeneratedUnix: func() int64 {
			if feedStatus.GeneratedAt.IsZero() {
				return 0
			}
			return feedStatus.GeneratedAt.Unix()
		}(),
		FeedUrgent:           feedStatus.Urgent,
		FeedNextRetrySeconds: feedStatus.NextRetryInSeconds,
		FeedSyncFailures:     feedStatus.ConsecutiveFailures,
		LastIPTest:           o.lastIPTest,
		LAN:                  o.lanInfo,
		ErrorMessageFA:       o.errorMsgFA,
		LastAttemptFA:        o.lastAttemptFA,

		KillSwitch:       o.killSwitch,
		KillSwitchActive: o.lockdownActive,
		Fallback:         o.fallbackKind,
		FallbackStatusFA: o.fallbackStatusFA,
		StageFA:          o.stageFA,
		ProtocolStatusFA: func() string { st, _, _ := o.waveStatusFA(); return st }(),
		Multipath:        func() bool { _, _, mp := o.waveStatusFA(); return mp && o.state == model.StateConnected }(),
		SecondaryNodeName: func() string {
			_, sec, mp := o.waveStatusFA()
			if mp && o.state == model.StateConnected {
				return sec
			}
			return ""
		}(),
		BlockAds:             o.BlockAds(),
		Multihop:             multihopEnabled,
		MultihopActive:       multihopActive,
		MultihopExitNodeName: multihopExitName,
		MultihopStatusFA:     multihopStatusFA,
		Countries: probe.SummarizeCountriesWithHealth(
			platformNodes(append(cached, o.user.personal.Nodes()...)), health),
		LastProbeUnix:       o.lastProbeUnix,
		SplitTunnel:         o.SplitTunnel(),
		PersonalCount:       o.user.personal.Count(),
		ActivePersonal:      o.activeNode != nil && o.activeNode.Personal,
		DedicatedCount:      countDedicated(cached),
		ActiveDedicated:     o.activeNode != nil && o.activeNode.Dedicated,
		PersonalServers:     o.user.personal.Public(),
		Usage:               o.UsageSummary(7),
		OperatorID:          operatorID,
		OperatorTitleFA:     operatorTitleFA,
		OperatorProfileFA:   operatorProfileFA,
		LearnedBestFamilyFA: learnedBestFA,
		ShutdownPlanFA:      shutdownPlanFA,
		AnonymousMode:       o.AnonymousMode(),
		CoreVersions:        cores.CoreVersions(),
		AutoReconnectCount:  o.autoReconnectCount,
		LastAutoReconnectUnix: func() int64 {
			if o.lastAutoReconnect.IsZero() {
				return 0
			}
			return o.lastAutoReconnect.Unix()
		}(),
	}
}

func countDedicated(nodes []model.Node) int {
	n := 0
	for _, node := range nodes {
		if node.Dedicated {
			n++
		}
	}
	return n
}

// platformNodes drops nodes the current platform cannot run (Android ships
// only the sing-box dataplane), so picker counts match what can connect.
func platformNodes(nodes []model.Node) []model.Node {
	if runtime.GOOS != "android" {
		return nodes
	}
	out := make([]model.Node, 0, len(nodes))
	for _, n := range nodes {
		if n.Engine == "" || n.Engine == model.CoreSingBox || n.Engine == model.CoreXray {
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

	now := time.Now()
	delays := make(map[string]int, len(all))
	anonymous := o.AnonymousMode() // wave 2.4.0: ranking uses in-hand results, records nothing
	healthResults := make([]probe.ProbeResult, 0, len(all))
	for _, r := range all {
		ok := r.Err == nil && r.RealDelayMS > 0
		// Wave 2.5.0: on Android the ranking probe is TCP-only, so a
		// UDP node (Hysteria2/TUIC) "failing" it proves nothing.
		// Never learn it as a failure or a dead health entry; its
		// real test is the connect loop's end-to-end verification.
		udpUnmeasured := !ok && probe.IsUDPProtocol(r.Node)
		if !anonymous && !udpUnmeasured {
			o.history.RecordProbe(r.Node, ok, r.RealDelayMS)
		}
		if ok {
			delays[probe.NodeKey(r.Node)] = r.RealDelayMS
		} else if !udpUnmeasured {
			delays[probe.NodeKey(r.Node)] = 0
		}
		if !udpUnmeasured {
			healthResults = append(healthResults, r)
		}
	}
	o.recordHealth(healthResults, delays, now)

	conditions := probe.InferNetworkConditions(all, &udpOK)
	o.mu.Lock()
	o.lastUDPKnown = conditions.UDPKnown
	o.lastUDPBlocked = conditions.UDPBlocked
	o.mu.Unlock()
	familyBonus, burned := o.waveLearningInputs() // wave 1.2.0 smart selector + 2.2.0 operator profile
	// Wave 2.2.0: per-server learned bonus on this operator/network.
	candidateNodes := make([]model.Node, 0, len(all))
	for _, r := range all {
		candidateNodes = append(candidateNodes, r.Node)
	}
	nodeBonus := o.waveNodeBonus(candidateNodes)
	rank := func(results []probe.ProbeResult) []probe.ProbeResult {
		return probe.Prioritize(results, probe.PriorityInput{
			Mode:           mode,
			History:        o.history,
			Conditions:     conditions,
			AutoCountry:    country.Auto || country.Code == "",
			Now:            time.Now(),
			FamilyBonus:    familyBonus,
			BurnedFamilies: burned,
			NodeBonus:      nodeBonus,
		})
	}
	ranked := rank(all)

	// Wave 1.1.0: measure real throughput/stability for the shortlist the
	// user would actually get, then re-rank with the quality term. Skipped
	// in battery-saver mode and when the runner cannot sample through a
	// local core (Android); unmeasured nodes score neutrally.
	if mode != model.EngineModeBatterySaver && len(ranked) > 1 {
		if qp, ok := o.runner.(nodeQualityProber); ok {
			shortlist := ranked
			if len(shortlist) > probe.QualityShortlist {
				shortlist = shortlist[:probe.QualityShortlist]
			}
			nodes := make([]model.Node, len(shortlist))
			for i, r := range shortlist {
				nodes[i] = r.Node
			}
			qCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			samples, err := qp.ProbeNodeQuality(qCtx, nodes)
			cancel()
			if err == nil && len(samples) > 0 {
				for i := range all {
					if sample, ok := samples[all[i].Node.ID]; ok {
						all[i].Quality = sample
					}
				}
				o.recordQuality(samples, all)
				ranked = rank(all)
			}
		}
	}
	return probe.PreferVerifiedTLS(ranked)
}

// recordHealth stores one probe round for the server-health report.
func (o *Orchestrator) recordHealth(all []probe.ProbeResult, delays map[string]int, now time.Time) {
	if o.AnonymousMode() { // wave 2.4.0: no connection history in no-log mode
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.lastDelays == nil {
		o.lastDelays = make(map[string]int, len(delays))
	}
	if o.lastHealth == nil {
		o.lastHealth = make(map[string]probe.NodeHealth, len(all))
	}
	for k, v := range delays {
		o.lastDelays[k] = v
	}
	for _, r := range all {
		key := probe.NodeKey(r.Node)
		h := o.lastHealth[key]
		h.DelayMS = delays[key]
		testedAt := r.TestedAt
		if testedAt.IsZero() {
			testedAt = now
		}
		h.TestedAt = testedAt
		o.lastHealth[key] = h
	}
	if len(all) > 0 {
		o.lastProbeUnix = now.Unix()
	}
}

// recordQuality merges quality samples (keyed by node ID) into the health
// report state.
func (o *Orchestrator) recordQuality(samples map[string]probe.QualitySample, all []probe.ProbeResult) {
	if o.AnonymousMode() { // wave 2.4.0
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.lastHealth == nil {
		o.lastHealth = map[string]probe.NodeHealth{}
	}
	for _, r := range all {
		sample, ok := samples[r.Node.ID]
		if !ok {
			continue
		}
		key := probe.NodeKey(r.Node)
		h := o.lastHealth[key]
		h.Quality = sample
		if !sample.TestedAt.IsZero() {
			h.TestedAt = sample.TestedAt
			if sample.TestedAt.Unix() > o.lastProbeUnix {
				o.lastProbeUnix = sample.TestedAt.Unix()
			}
		}
		o.lastHealth[key] = h
	}
}

// StartBackgroundSync runs the 5-minute feed refresh loop (backing off to 15m in battery saver).
func (o *Orchestrator) StartBackgroundSync(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	// Sync immediately so a fresh install does not wait a full minute for the
	// first signed feed and a zero Unix timestamp never reaches the UI.
	_, _ = o.SyncFeed(ctx, false)
	go o.runResilienceSupervisor(ctx) // resilience hook: automatic detection/failover
	go o.watchNetworkChanges(ctx)     // wave 1.1.0: auto-reconnect on network change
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
// and launches sing-box as the master TUN/DNS router. Up to sixteen distinct
// top-ranked nodes are attempted; a node is only accepted after the core
// health check passes. When no feed server works (or the feed is empty), the
// emergency chain WARP -> Psiphon -> Tor is tried automatically.
// Callers go through Connect (connect_guard.go), which serializes attempts and
// lets Disconnect cancel one in flight.
func (o *Orchestrator) connect(ctx context.Context, req ConnectRequest) error {
	o.stopHealthMonitor()
	// A new connection replaces any watchdog or kill-switch lockdown. Server
	// probing needs the network, so the lockdown is lifted for the attempt.
	o.ksMu.Lock()
	o.releaseLockdownLocked()
	o.ksMu.Unlock()

	if req.SplitTunnel != nil { // wave 1.3.0
		if _, err := o.SetSplitTunnel(*req.SplitTunnel); err != nil {
			o.failWith(err.Error())
			return err
		}
	}
	o.mu.Lock()
	o.killSwitch = req.KillSwitch
	o.lastConnectReq = req
	o.state = model.StateConnecting
	o.tunnelMode = req.TunnelMode
	o.engineMode = req.EngineMode
	o.country = req.Country
	o.batterySaver = req.BatterySaver
	o.errorMsgFA = ""
	o.lastAttemptFA = ""
	o.stageFA = "در حال آماده‌سازی اتصال…"
	// Do not leave a previous session's exit IP on screen while reconnecting.
	o.lastIPTest = nil
	o.mu.Unlock()
	o.resetMultihopAttempt() // competitor-gap wave: no stale chain claim
	// A reconnect always starts from the feed servers again.
	o.stopFallback()

	if runtime.GOOS == "android" {
		switch req.EngineMode {
		case model.EngineModeAuto, model.EngineModeSingBoxFast, model.EngineModeBatterySaver,
			model.EngineModeProfileSpeed, model.EngineModeProfileGaming,
			model.EngineModeProfileAntiFilter, model.EngineModeProfileEmergency,
			model.EngineModeProfileStreaming, model.EngineModeProfileBanking,
			model.EngineModeProfileP2P:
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
	// feed-smart: never fail silently — name the feed age and point at
	// the one-tap diagnostics report when the feed is stale.
	if note := o.feedStaleNoteFA(); note != "" {
		feedMsgFA += " " + note
	}
	o.failWith(feedMsgFA)
	return feedErr
}

// Connect budget allocation (wave 3.3.1, owner's SHAH 3.2.0 report:
// "زمان اتصال پیش از امتحان‌کردن سرورها تمام شد" with a fresh feed and the
// emergency chain also failing). Inside the 170 s Android budget the
// pre-attempt stages may spend at most the remainder after these reserves:
// real feed-server attempts and the emergency chain are guaranteed time,
// and the first feed servers are tried directly before any ranking.
const (
	attemptReserve  = 45 * time.Second // real feed-server attempts
	fallbackReserve = 80 * time.Second // WARP/usque/Psiphon/Tor chain
	preStageReserve = attemptReserve + fallbackReserve
	directAttempts  = 4 // feed servers tried before ranking
)

// connectFeedServers tries the signed feed's servers. On failure it returns
// the error and the Persian message that would be shown if no fallback works.
func (o *Orchestrator) connectFeedServers(ctx context.Context, req ConnectRequest) (*probe.ProbeResult, string, error) {
	// Wave 2.7.0: feed refresh inside connect is capped at 8s and never
	// blocks the attempt; cached/seed servers start the search and the
	// background sync keeps refreshing. Its failure is named in the stage.
	o.setStage("در حال گرفتن فهرست سرورها…")
	syncCtx, syncCancel := boundedStageCtx(ctx, 5*time.Second, preStageReserve)
	if _, err := o.fetcher.SyncIfDue(syncCtx, false, req.BatterySaver, 0); err != nil && ctx.Err() == nil {
		o.setStage("فهرست سرورها تازه نشد؛ با فهرست قبلی تلاش می‌کنم…")
	}
	syncCancel()
	nodes, _ := o.fetcher.CachedNodes()
	// Wave 1.3.0: the user's own servers join the same candidate pool,
	// probing and ranking as the public feed (labelled personal, never
	// published back). They also keep connect working with an empty feed.
	personalCtx, personalCancel := boundedStageCtx(ctx, 5*time.Second, preStageReserve)
	nodes = append(nodes, o.personalNodesForConnect(personalCtx)...)
	personalCancel()
	nodes = o.live.filterDead(nodes)
	if len(nodes) == 0 {
		return nil, "هیچ سروری در مخزن آفلاین و فید پیدا نشد؛ اتصال اینترنت را بررسی کنید.", errors.New("no candidate nodes")
	}
	resCtx, resCancel := boundedStageCtx(ctx, 10*time.Second, preStageReserve)
	nodes = o.resiliencePrepareNodes(resCtx, req, nodes) // resilience hook: detect mode, clean-IP clones
	resCancel()
	nodes = o.prepareWaveNodes(req, nodes) // wave 1.2.0: bridges/ByeDPI extraction, profile hints

	// Wave 3.3.1 direct-first: really try the best feed servers end to end
	// BEFORE probing/ranking/diagnostics. Whatever those stages do later,
	// the report can never again say time ran out before any server was
	// tried, and on a healthy network this connects in seconds.
	// Know the UDP state before ordering direct attempts, so under UDP
	// restriction TCP/Xray really goes first (wave 3.1.1 evidence).
	o.mu.RLock()
	udpKnown := o.lastUDPKnown
	o.mu.RUnlock()
	if !udpKnown {
		udpCtx, udpCancel := boundedStageCtx(ctx, 3*time.Second, preStageReserve)
		udpOK := o.prober.TestUDPReachable(udpCtx)
		udpCancel()
		o.mu.Lock()
		o.lastUDPKnown = true
		o.lastUDPBlocked = !udpOK
		o.mu.Unlock()
	}
	direct := shortlistConnectionAttempts(unrankedFallbackAttempts(nodes, o.udpBlocked()), directAttempts)
	if runtime.GOOS == "android" {
		kept := direct[:0]
		for _, a := range direct {
			if a.Node.Engine == "" || a.Node.Engine == model.CoreSingBox || a.Node.Engine == model.CoreXray {
				kept = append(kept, a)
			}
		}
		direct = kept
	}
	// Direct-first is for the tight Android budget (170 s). Desktop keeps
	// ranking-first (quality sampling, multipath, learned order) inside
	// its longer budget, still hard-capped by the reserves above.
	directOut := attemptOutcome{failures: map[connectFailureCategory]int{}, triedEndpoints: map[string]bool{}}
	_, hasQuality := o.runner.(nodeQualityProber)
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= 200*time.Second && !hasQuality {
		directCtx, directCancel := boundedStageCtx(ctx, 40*time.Second, fallbackReserve)
		directOut = o.tryAttempts(directCtx, req, direct, direct, 0)
		directCancel()
	}
	if directOut.chosen != nil {
		return directOut.chosen, "", nil
	}
	if ctx.Err() != nil {
		return nil, "زمان اتصال به پایان رسید؛ سرور سالمی در مهلت مقرر پیدا نشد. دوباره تلاش کنید.", ctx.Err()
	}

	// Protocol-aware local core probing gives true end-to-end Real Delay.
	if coreProber, ok := o.runner.(nodeDelayProber); ok {
		probeCtx, cancel := boundedStageCtx(ctx, 10*time.Second, preStageReserve)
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

	o.setStage("در حال سنجش سرورها…")
	rankCtx, rankCancel := boundedStageCtx(ctx, 12*time.Second, fallbackReserve+20*time.Second)
	ranked := o.rankForConnect(rankCtx, nodes, req.EngineMode, req.Country, dialer)
	rankCancel()
	if len(ranked) == 0 {
		// Automatic self-healing attempt before failing.
		o.mu.Lock()
		o.state = model.StateHealing
		o.mu.Unlock()
		diagCtx, diagCancel := boundedStageCtx(ctx, 6*time.Second, fallbackReserve+15*time.Second)
		_, healAction := diagnostics.RunDiagnostics(diagCtx, o.prober)
		diagCancel()
		healMode := o.resilientEngineMode(healAction.RecommendedMode)
		if healMode != "" && healMode != req.EngineMode {
			healCtx, healCancel := boundedStageCtx(ctx, 10*time.Second, fallbackReserve+10*time.Second)
			ranked = o.rankForConnect(healCtx, nodes, healMode, req.Country, dialer)
			healCancel()
		}
		if len(ranked) == 0 {
			// Wave 2.7.0: ranking only orders attempts; it is never a
			// gate. A probe round that measured nothing (filtered
			// network, ICMP/TCP interference) must not stop the app
			// from really trying servers end to end.
			o.setStage("سنجش اولیه نتیجه نداد؛ سرورها را مستقیم امتحان می‌کنم…")
			ranked = unrankedFallbackAttempts(nodes, o.udpBlocked())
		}
	}

	if runtime.GOOS == "android" {
		filtered := make([]probe.ProbeResult, 0, len(ranked))
		for _, candidate := range ranked {
			if candidate.Node.Engine != "" && candidate.Node.Engine != model.CoreSingBox && candidate.Node.Engine != model.CoreXray {
				continue
			}
			filtered = append(filtered, candidate)
		}
		if len(filtered) == 0 {
			return nil, "در اندروید سرور سازگار با sing-box یا Xray پیدا نشد؛ سرور دیگری انتخاب کنید یا فید را تازه کنید.", errors.New("no sing-box/xray compatible nodes for android")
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
	mode := o.effectiveResult().Mode
	// Wave 2.4.0 intranet: the DNS tunnel is the one path that can ride a
	// domestic resolver during an international shutdown, so when a
	// candidate exists it gets its chance before the ranked attempts and
	// long before the generic WARP/Psiphon/Tor fallback chain. A missing
	// binary/server still fails closed inside the attempt.
	dnsTunnelTried := false
	if mode == resilience.ModeIntranet && o.resilienceHasLastResort() {
		dnsTunnelTried = true
		if chosen := o.resilienceLastResort(ctx, req); chosen != nil {
			return chosen, "", nil
		}
		o.stopCores()
	}
	// Wave 2.5.0: try more candidates (16, protocol-diverse) inside the
	// overall connect budget instead of giving up after 8 similar nodes.
	attempts := shortlistConnectionAttempts(ranked, 16)
	// Wave 2.5.0: UDP candidates the TCP-only Android ranking could
	// not measure get reserved slots in the attempt loop (health-check
	// gated like every candidate), instead of being silently dropped.
	if !o.udpBlocked() {
		attempts = reserveUDPCandidates(attempts, nodes, ranked, 16)
	}
	// Wave 2.4.0: in whitelist/intranet the shutdown sidecars
	// (dnstt/slipstream/conjure) are tried ahead of the ordinary
	// untested sidecars.
	untested := orderShutdownCandidates(untestedWaveCandidates(nodes, ranked), mode)
	if runtime.GOOS == "android" {
		// Wave 2.7.0: sidecar binaries do not exist on Android; trying
		// them only burns the connect budget.
		kept := untested[:0]
		for _, a := range untested {
			if a.Node.Engine == "" || a.Node.Engine == model.CoreSingBox || a.Node.Engine == model.CoreXray {
				kept = append(kept, a)
			}
		}
		untested = kept
	}
	attempts = append(attempts, untested...) // wave 1.2.0 sidecars, health-check gated
	if o.udpBlocked() {
		attempts = tcpAttemptsFirst(attempts)
	}
	if dnsTunnelTried {
		// The feed dnstt nodes were already part of the early DNS-tunnel
		// attempt; do not retry the same transport in the loop.
		kept := attempts[:0]
		for _, a := range attempts {
			if a.Node.Engine != model.CoreDNSTT {
				kept = append(kept, a)
			}
		}
		attempts = kept
	}
	// Skip endpoints the direct-first wave already really tried.
	remaining := attempts[:0]
	for _, a := range attempts {
		if !directOut.triedEndpoints[endpointKey(a.Node)] {
			remaining = append(remaining, a)
		}
	}
	attempts = remaining
	out := o.tryAttempts(ctx, req, attempts, ranked, directOut.tried)
	lastErr := out.lastErr
	failures := directOut.failures
	for k, v := range out.failures {
		failures[k] += v
	}
	tried := directOut.tried + out.tried
	if out.chosen != nil {
		return out.chosen, "", nil
	}
	o.saveHistory()
	if !dnsTunnelTried {
		lastCtx, lastCancel := boundedStageCtx(ctx, 20*time.Second, fallbackReserve)
		chosen := o.resilienceLastResort(lastCtx, req) // resilience hook: DNS tunnel last resort
		lastCancel()
		if chosen != nil {
			return chosen, "", nil
		}
	}
	msg := fmt.Sprintf("هیچ‌کدام از %d مسیر برتر اتصال سالم برقرار نکردند؛ ممکن است سرورها در شبکهٔ شما مسدود یا خاموش باشند. فید را تازه کنید یا حالت هسته/کشور را تغییر دهید.", tried)
	if tried == 0 {
		// Wave 3.1.1: never report "0 paths tried" as if servers were
		// tested; name the real cause (budget spent before the loop).
		msg = "زمان اتصال پیش از امتحان‌کردن سرورها تمام شد؛ دوباره تلاش کنید تا سرورهای فید مستقیم امتحان شوند."
	}
	if summary := connectFailureSummaryFA(failures); summary != "" {
		msg += " " + summary
	}
	if fa := persianCoreErrorFA(lastErr); fa != "" {
		msg += " آخرین خطا: " + fa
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
		if err := applySystemProxyFn(o.cfg.LocalMixedPort); err != nil {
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
	o.stageFA = ""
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
	o.startUsageSession(node) // wave 1.3.0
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
	o.wave.mu.Lock()
	fallback.SetTorBridges(o.fallbacks, o.wave.snowflake, o.wave.webtunnel) // wave 1.2.0
	o.wave.mu.Unlock()

	var failures []string
	for i, t := range o.fallbacks {
		if chainCtx.Err() != nil {
			failures = append(failures, string(t.Kind())+": skipped (time budget exhausted)")
			continue
		}
		o.mu.Lock()
		o.state = model.StateConnecting
		o.fallbackKind = t.Kind()
		o.fallbackStatusFA = fallback.TryingStatusFA(t.Kind())
		o.stageFA = o.fallbackStatusFA
		o.mu.Unlock()

		// Wave 3.3.1: share the remaining chain time so an early transport
		// (WARP/usque) cannot eat the whole reserve and leave Psiphon/Tor
		// "skipped (time budget exhausted)" without a real try.
		share := fallbackShare(chainCtx, t.Budget(), len(o.fallbacks)-i-1)
		tCtx, tCancel := context.WithTimeout(chainCtx, share)
		err := o.tryFallback(tCtx, t, req)
		tCancel()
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
	if t.Kind() == model.CoreTor || t.Kind() == model.CorePsiphon || t.Kind() == model.CoreUsque {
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
		timeout = 4 * time.Second // wave 2.7.0: core is up quickly or not at all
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
			o.recordUsageBytes(upBPS, downBPS) // wave 1.3.0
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
	_ = o.runner.StopSingBox()
	_ = o.runner.StopXray()
	o.sidecars.StopAll()

	upstreamSocks := ""
	upstreamUser := ""
	upstreamPass := ""

	isSidecarNode := node.Engine != "" && node.Engine != model.CoreSingBox && node.Engine != model.CoreXray
	if isSidecarNode {
		// Wave 1.2.0 fail-closed: a sidecar protocol whose binary/server is
		// absent fails this candidate with a labelled error. It must never
		// silently fall through to a direct sing-box outbound pretending
		// the protocol ran.
		inst, err := o.sidecars.StartProcessSidecar(ctx, node.Engine, node)
		if err != nil {
			return fmt.Errorf("%s: %w", node.Protocol, err)
		}
		upstreamSocks = inst.SocksAddress()
		upstreamUser = inst.Username()
		upstreamPass = inst.Password()
	} else if err := o.maybeByeDPIChain(ctx, node, req); err != nil {
		return err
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
	// Competitor-gap wave: the two-hop chain wins over the multipath
	// pair (they are mutually exclusive in one config); applyMultihop
	// also refuses WARP/upstream-SOCKS routes honestly.
	multihopApplied := o.applyMultihop(&opts)
	// Wave 1.2.0: multipath pair, ByeDPI dialer chain, DoQ preference.
	o.wave.mu.Lock()
	if multihopApplied {
		// The snapshot must not claim a multipath pair that the chain
		// replaced.
		o.wave.multipath = false
		o.wave.secondary = nil
		o.wave.secondaryName = ""
	}
	if !multihopApplied && o.wave.multipath && o.wave.secondary != nil && opts.UpstreamSocks == "" && opts.WARP == nil {
		opts.Multipath = true
		opts.SecondaryNode = o.wave.secondary
	}
	if o.wave.dialerSocks != "" && opts.WARP == nil {
		opts.DialerSocks = o.wave.dialerSocks
		opts.DialerUser = o.wave.dialerUser
		opts.DialerPassword = o.wave.dialerPass
	}
	o.wave.mu.Unlock()
	if profile, ok := resilience.ProfileForMode(req.EngineMode); ok && profile.PreferDoQ {
		opts.PreferDoQ = true
	}
	// Wave 1.3.0: per-app split tunneling + banking direct domains.
	opts.SplitTunnel = o.SplitTunnel()
	if profile, ok := resilience.ProfileForMode(req.EngineMode); ok && profile.BankingDirect {
		opts.BankingDirect = true
	}
	// Competitor-gap wave: ad/malware blocking (persisted user setting,
	// default on) and streaming/P2P routing profiles.
	opts.BlockAds = o.BlockAds()
	if profile, ok := resilience.ProfileForMode(req.EngineMode); ok {
		opts.StreamingProfile = profile.Streaming
		opts.P2PProfile = profile.P2P
	}
	sbJSON, err := cores.BuildSingBoxConfig(opts)
	if err != nil {
		return err
	}

	// Persist active config in cache for debug/diagnostics visibility.
	// Wave 2.4.0: never in anonymous mode (it names the live server).
	if o.cfg.CacheDir != "" && !o.AnonymousMode() {
		_ = os.MkdirAll(o.cfg.CacheDir, 0o755)
		_ = os.WriteFile(filepath.Join(o.cfg.CacheDir, "active-singbox.json"), sbJSON, 0o600)
	}
	return o.runner.StartSingBox(ctx, sbJSON)
}

// Disconnect cleanly tears down cores, temporary Windows firewall rules, and system proxy.
func (o *Orchestrator) Disconnect() error {
	o.clearMultihopActive() // competitor-gap wave: chain claim ends here
	o.finishUsageSession()  // wave 1.3.0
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
		_ = clearSystemProxyFn()
	}
	_ = lan.CloseFirewallPort()

	o.mu.Lock()
	o.state = model.StateDisconnected
	o.activeNode = nil
	o.stats.UploadBPS = 0
	o.stats.DownloadBPS = 0
	// Wave 3.0.1: fail-closed teardown calls Disconnect right after a
	// failed attempt; clearing the message here erased the precise
	// Persian reason before UI/diagnostics could read it. Keep it as
	// lastAttemptFA (a new connect clears it) while the live error and
	// exit IP still end with the session.
	if o.errorMsgFA != "" {
		o.lastAttemptFA = o.errorMsgFA
	}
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
	if rt.LastErrorFA == "" {
		rt.LastErrorFA = o.lastAttemptFA
	}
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
// Wave 3.0.0: Android bundles a hash-pinned Xray binary (arm64/amd64), so
// the anti-DPI Xray mode runs there too; only ABIs without an official
// Xray build (armeabi-v7a) degrade to automatic sing-box selection instead
// of leaving the user disconnected with an unsupported-mode error.
func (o *Orchestrator) resilientEngineMode(mode model.EngineMode) model.EngineMode {
	if mode == "" {
		return model.EngineModeAuto
	}
	if o.cfg.AndroidLibDir != "" && mode == model.EngineModeXrayAntiDPI && !cores.AndroidXrayAvailable(o.cfg.AndroidLibDir) {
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
	// LAN sharing must never expose an unauthenticated proxy. Keep the
	// legacy usePIN argument for API compatibility, but credentials are
	// mandatory whenever sharing is enabled.
	if enabled {
		var err error
		pin, err = lan.GeneratePIN()
		if err != nil {
			return lan.ShareInfo{}, err
		}
		user = "mlz"
	}

	fwManaged := false
	if enabled {
		if err := lan.OpenFirewallPort(o.cfg.LANSharePort); err != nil {
			// Do not report sharing as enabled if the platform firewall could
			// not install its protection rule.
			return lan.ShareInfo{}, fmt.Errorf("secure LAN sharing firewall setup failed: %w", err)
		}
		// Non-Windows implementations are intentional no-ops; do not
		// claim that an OS firewall rule is managed on those platforms.
		fwManaged = runtime.GOOS == "windows"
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

	if connected && hasActive {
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
	return updater.CheckForUpdateVersionWithVerifier(ctx, o.cfg.CurrentBuild, o.cfg.CurrentVersion, o.cfg.ManifestURLs, port, o.cfg.UpdateManifestVerifier)
}

// DownloadAppUpdate re-fetches the release manifest, verifies its keyless
// Sigstore bundle, and downloads the selected platform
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
		CurrentBuild:     o.cfg.CurrentBuild,
		CurrentVersion:   o.cfg.CurrentVersion,
		ManifestURLs:     o.cfg.ManifestURLs,
		ManifestVerifier: o.cfg.UpdateManifestVerifier,
		AssetKey:         assetKey,
		DestDir:          updateDir,
		LocalProxyPort:   port,
	})
}

// udpBlocked reports the last measured UDP state (wave 3.1.1).
func (o *Orchestrator) udpBlocked() bool {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.lastUDPKnown && o.lastUDPBlocked
}

// fallbackShare caps one emergency transport so every later transport
// keeps at least 18 s of real try time inside the chain deadline. With no
// deadline (desktop) the transport's own budget stands.
func fallbackShare(ctx context.Context, budget time.Duration, later int) time.Duration {
	deadline, ok := ctx.Deadline()
	if !ok {
		return budget
	}
	share := time.Until(deadline) - time.Duration(later)*18*time.Second
	if share > budget {
		share = budget
	}
	if share < 5*time.Second {
		share = 5 * time.Second
	}
	return share
}

type attemptOutcome struct {
	chosen         *probe.ProbeResult
	tried          int
	failures       map[connectFailureCategory]int
	lastErr        error
	triedEndpoints map[string]bool
}

// tryAttempts really tries candidates end to end (core start + tunnel
// health check). It stops starting new candidates when only the emergency
// reserve remains, but always tries at least the first candidate it is
// given while the context is alive.
func (o *Orchestrator) tryAttempts(ctx context.Context, req ConnectRequest, attempts []probe.ProbeResult, ranked []probe.ProbeResult, alreadyTried int) attemptOutcome {
	out := attemptOutcome{failures: map[connectFailureCategory]int{}, triedEndpoints: map[string]bool{}}
	for i := range attempts {
		if ctx.Err() != nil {
			break
		}
		if i > 0 && len(o.fallbacks) > 0 {
			if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < fallbackReserve {
				break
			}
		}
		out.tried++
		candidate := attempts[i]
		out.triedEndpoints[endpointKey(candidate.Node)] = true
		o.setStage(fmt.Sprintf("در حال تلاش با سرور %d از %d…", alreadyTried+out.tried, alreadyTried+len(attempts)))
		o.waveAttemptSetup(req, ranked, candidate.Node)
		o.multihopAttemptSetup(ranked, candidate.Node)
		if err := o.startCoresForNode(ctx, candidate.Node, req); err != nil {
			out.lastErr = err
			out.failures[classifyConnectError("start", err)]++
			o.recordConnectOutcome(candidate.Node, false, 0)
			o.stopCores()
			continue
		}
		delay, err := o.verifyTunnel(ctx, attemptVerifyTimeout(ctx, len(attempts)-i))
		if err != nil {
			out.lastErr = err
			out.failures[classifyConnectError("verify", err)]++
			o.recordConnectOutcome(candidate.Node, false, 0)
			o.stopCores()
			continue
		}
		if delay > 0 {
			attempts[i].RealDelayMS = delay
		}
		o.recordConnectOutcome(candidate.Node, true, attempts[i].RealDelayMS)
		o.saveHistory()
		out.chosen = &attempts[i]
		return out
	}
	return out
}

// boundedStageCtx caps a pre-attempt stage (feed/rank/diagnostics) so it can
// never consume the whole connect budget: at least reserve stays for really
// trying servers and the emergency chain. Wave 3.1.1 root cause of the
// "0 top paths" report: pre-attempt stages could spend the budget and the
// attempt loop then broke on the expired context before trying any server.
func boundedStageCtx(ctx context.Context, max, reserve time.Duration) (context.Context, context.CancelFunc) {
	d := max
	if deadline, ok := ctx.Deadline(); ok {
		if left := time.Until(deadline) - reserve; left < d {
			d = left
		}
		if d < 0 {
			// Reserve already reached: the stage gets no time at all
			// instead of a minimum that eats the attempt reserve.
			d = 0
		}
	}
	return context.WithTimeout(ctx, d)
}

// unrankedFallbackAttempts orders feed servers for direct end-to-end attempts
// when ranking measured nothing (wave 3.1.1). Ranking is never a gate: the
// servers are really tried, best quality first. With UDP restricted the
// TCP/Xray paths go first and UDP-only protocols (Hysteria2/TUIC) go last.
func unrankedFallbackAttempts(nodes []model.Node, udpBlocked bool) []probe.ProbeResult {
	mode := resilience.ModeOpen
	if udpBlocked {
		mode = resilience.ModeUDPBlocked
	}
	ordered := resilience.OrderNodes(append([]model.Node(nil), nodes...), resilience.Result{Mode: mode, UDPBlocked: udpBlocked})
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if udpBlocked {
			if ua, ub := probe.IsUDPProtocol(a), probe.IsUDPProtocol(b); ua != ub {
				return ub // TCP before UDP-only
			}
			if xa, xb := a.Engine == model.CoreXray, b.Engine == model.CoreXray; xa != xb {
				return xa // Xray TCP paths first under UDP restriction
			}
		}
		if a.Weight != b.Weight {
			return a.Weight > b.Weight
		}
		return a.Score > b.Score
	})
	out := make([]probe.ProbeResult, 0, len(ordered))
	for _, n := range ordered {
		out = append(out, probe.ProbeResult{Node: n})
	}
	return out
}

// tcpAttemptsFirst stable-partitions attempts so TCP paths are tried before
// UDP-only protocols when UDP is restricted (wave 3.1.1); the protocol-
// diversity shortlist must not re-promote Hysteria2/TUIC to the front.
func tcpAttemptsFirst(attempts []probe.ProbeResult) []probe.ProbeResult {
	out := make([]probe.ProbeResult, 0, len(attempts))
	for _, a := range attempts {
		if !probe.IsUDPProtocol(a.Node) {
			out = append(out, a)
		}
	}
	for _, a := range attempts {
		if probe.IsUDPProtocol(a.Node) {
			out = append(out, a)
		}
	}
	return out
}

// shortlistConnectionAttempts returns up to limit candidates with distinct
// address:port endpoints. Duplicate feed entries are common after subscriptions
// are merged; counting them twice would waste the whole connection budget on one
// dead server.
func shortlistConnectionAttempts(ranked []probe.ProbeResult, limit int) []probe.ProbeResult {
	if limit <= 0 {
		limit = 16
	}
	// Dedupe endpoints first, preserving ranked order.
	unique := make([]probe.ProbeResult, 0, len(ranked))
	seen := make(map[string]struct{}, len(ranked))
	for _, candidate := range ranked {
		endpoint := fmt.Sprintf("%s:%d", candidate.Node.Address, candidate.Node.Port)
		if _, ok := seen[endpoint]; ok {
			continue
		}
		seen[endpoint] = struct{}{}
		unique = append(unique, candidate)
	}
	if len(unique) <= limit {
		return unique
	}
	// Wave 2.5.0 protocol diversity: the best candidate of every protocol
	// family goes first (Reality, XHTTP, CDN-TLS, Hysteria2/TUIC, ...),
	// then the rest fill in ranked order. Eight near-identical Reality
	// nodes dying to one SNI block must not consume the whole budget
	// while a working XHTTP/UDP candidate sits at rank 9.
	out := make([]probe.ProbeResult, 0, limit)
	taken := make([]bool, len(unique))
	seenFamily := map[string]bool{}
	for i, candidate := range unique {
		if len(out) >= limit {
			break
		}
		fam := probe.ProtocolFamily(candidate.Node)
		if seenFamily[fam] {
			continue
		}
		seenFamily[fam] = true
		taken[i] = true
		out = append(out, candidate)
	}
	for i, candidate := range unique {
		if len(out) >= limit {
			break
		}
		if taken[i] {
			continue
		}
		out = append(out, candidate)
	}
	return out
}

// attemptVerifyTimeout sizes one candidate's health check from the
// remaining overall budget: 6 s when time is plentiful, shrinking toward
// 3 s so later diverse candidates still get their turn (wave 2.5.0).
func attemptVerifyTimeout(ctx context.Context, remainingAttempts int) time.Duration {
	deadline, ok := ctx.Deadline()
	if !ok || remainingAttempts <= 0 {
		return 6 * time.Second
	}
	share := time.Until(deadline) / time.Duration(remainingAttempts)
	if share > 6*time.Second {
		return 6 * time.Second
	}
	if share < 3*time.Second {
		return 3 * time.Second
	}
	return share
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

// feedStaleNoteFA explains a stale feed in the failure message and
// suggests the diagnostics report; empty when the feed is fresh.
func (o *Orchestrator) feedStaleNoteFA() string {
	st := o.fetcher.FeedStatus(time.Now())
	if (!st.Stale && !st.Urgent) || st.AgeSeconds <= 0 {
		return ""
	}
	age := fmt.Sprintf("%d دقیقه", st.AgeSeconds/60)
	return "فید سرورها کهنه است (سن: " + age + ") و برنامه خودکار از آینه‌ها دوباره می‌گیرد؛ اگر وصل نشد، از بخش عیب‌یابی گزارش را کپی و ارسال کنید."
}

// setStage publishes the live connect stage (wave 2.7.0) so the UI can
// show exactly what is being tried instead of a bare "connecting".
func (o *Orchestrator) setStage(msgFA string) {
	o.mu.Lock()
	o.stageFA = msgFA
	o.mu.Unlock()
}

func (o *Orchestrator) failWith(msgFA string) {
	o.clearMultihopActive() // competitor-gap wave: no chain on a failed session
	o.mu.Lock()
	o.state = model.StateError
	o.errorMsgFA = msgFA
	o.lastAttemptFA = msgFA
	o.stageFA = ""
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

// reserveUDPCandidates ensures up to 3 UDP-protocol candidates (Hysteria2,
// TUIC) that ranking could not measure are present in the attempt list,
// within the overall limit. Ranked UDP nodes already present count
// toward the reserve; extra UDP nodes replace the tail of the list so
// the connect budget is unchanged. Only sing-box-runnable nodes qualify
// (Android ships only that dataplane; desktop Xray nodes rank normally).
func reserveUDPCandidates(attempts []probe.ProbeResult, nodes []model.Node, ranked []probe.ProbeResult, limit int) []probe.ProbeResult {
	const reserve = 3
	have := 0
	inAttempts := map[string]bool{}
	for _, a := range attempts {
		inAttempts[endpointKey(a.Node)] = true
		if probe.IsUDPProtocol(a.Node) {
			have++
		}
	}
	if have >= reserve {
		return attempts
	}
	var extra []probe.ProbeResult
	for _, n := range nodes {
		if have+len(extra) >= reserve {
			break
		}
		if !probe.IsUDPProtocol(n) || inAttempts[endpointKey(n)] {
			continue
		}
		if n.Engine != "" && n.Engine != model.CoreSingBox {
			continue
		}
		extra = append(extra, probe.ProbeResult{Node: n})
		inAttempts[endpointKey(n)] = true
	}
	if len(extra) == 0 {
		return attempts
	}
	// Insert after the first few ranked attempts: proven TCP candidates
	// still go first, UDP gets its chance before the budget reserve
	// cuts the loop, and the total stays within limit.
	head := min(4, len(attempts))
	out := make([]probe.ProbeResult, 0, limit)
	out = append(out, attempts[:head]...)
	out = append(out, extra...)
	out = append(out, attempts[head:]...)
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
