package orchestrator

// Wave 1.3.0 user features glue: per-app split tunneling, personal
// servers, usage history. Kept out of orchestrator.go; hooks there are
// marked "wave 1.3.0".

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/personal"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/routing"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/usage"
)

type userState struct {
	mu       sync.Mutex
	split    routing.SplitTunnelConfig
	personal *personal.Store
	usage    *usage.Store
	// blockAds is the competitor-gap ad/malware DNS block. Default ON
	// (competitor parity, saves metered data, conservative list — see
	// routing/adblock.go); the persisted opt-out lives in block-ads.json.
	blockAds bool
	// multihop is the competitor-gap two-hop chain choice. Default OFF
	// (it costs latency/speed); the persisted opt-in lives in
	// multihop.json. multihopExit is the exit node picked for the
	// current attempt, multihopActive is true only when launchSingBox
	// really put the chain into the running config, and
	// multihopStatusFA is the honest Persian line for the UI (active
	// chain, or why this connection stayed single-hop).
	multihop         bool
	multihopExit     *model.Node
	multihopActive   bool
	multihopStatusFA string

	// Live session accounting (wave 1.3.0 usage history). Bytes come
	// only from the Clash telemetry stream of the running tunnel.
	sessionID       string
	sessionStart    time.Time
	sessionUp       int64
	sessionDown     int64
	sessionNode     string
	sessionPersonal bool
	lastCheckpoint  time.Time
}

func (o *Orchestrator) userInit() {
	personalPath, usagePath := "", ""
	if o.cfg.CacheDir != "" {
		personalPath = filepath.Join(o.cfg.CacheDir, "personal-servers.json")
		usagePath = filepath.Join(o.cfg.CacheDir, "usage-history.json")
	}
	o.user.personal = personal.NewStore(personalPath)
	o.user.usage = usage.NewStore(usagePath)
	o.user.split = o.loadSplitTunnel()
	o.user.blockAds = BlockAdsSetting(o.cfg.CacheDir)
	o.user.multihop = MultihopSetting(o.cfg.CacheDir)
}

// BlockAds reports the ad/malware DNS blocking choice (default on).
func (o *Orchestrator) BlockAds() bool {
	o.user.mu.Lock()
	defer o.user.mu.Unlock()
	return o.user.blockAds
}

// SetBlockAds persists the choice; it applies on the next connect.
func (o *Orchestrator) SetBlockAds(enabled bool) bool {
	o.user.mu.Lock()
	o.user.blockAds = enabled
	o.user.mu.Unlock()
	SetBlockAdsSetting(o.cfg.CacheDir, enabled)
	return enabled
}

// BlockAdsSetting reads the persisted ad-block choice from cacheDir
// (default on; missing/corrupt never guesses off). Exported so the
// Android gomobile surface can answer before the orchestrator exists,
// using the exact same file the orchestrator reads at Init.
func BlockAdsSetting(cacheDir string) bool {
	return loadBoolSetting(cacheDir, "block-ads.json", true)
}

// SetBlockAdsSetting persists the ad-block choice in cacheDir.
func SetBlockAdsSetting(cacheDir string, enabled bool) {
	persistBoolSetting(cacheDir, "block-ads.json", enabled)
}

// MultihopSetting reads the persisted two-hop choice (default off;
// missing/corrupt never guesses on).
func MultihopSetting(cacheDir string) bool {
	return loadBoolSetting(cacheDir, "multihop.json", false)
}

// SetMultihopSetting persists the two-hop choice in cacheDir.
func SetMultihopSetting(cacheDir string, enabled bool) {
	persistBoolSetting(cacheDir, "multihop.json", enabled)
}

func loadBoolSetting(cacheDir, name string, def bool) bool {
	if cacheDir == "" {
		return def
	}
	raw, err := os.ReadFile(filepath.Join(cacheDir, name))
	if err != nil {
		return def
	}
	var stored map[string]bool
	if json.Unmarshal(raw, &stored) != nil {
		return def
	}
	if enabled, ok := stored["enabled"]; ok {
		return enabled
	}
	return def
}

func persistBoolSetting(cacheDir, name string, enabled bool) {
	if cacheDir == "" {
		return
	}
	raw, err := json.Marshal(map[string]bool{"enabled": enabled})
	if err != nil {
		return
	}
	_ = os.MkdirAll(cacheDir, 0o700)
	path := filepath.Join(cacheDir, name)
	tmp := path + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Chmod(tmp, 0o600)
		_ = os.Rename(tmp, path)
	}
}

// Multihop reports the persisted two-hop chain choice (default off).
func (o *Orchestrator) Multihop() bool {
	o.user.mu.Lock()
	defer o.user.mu.Unlock()
	return o.user.multihop
}

// SetMultihop persists the choice; it applies on the next connect. A
// live chain is never torn down (or faked) by toggling: the status
// line says honestly when the change takes effect.
func (o *Orchestrator) SetMultihop(enabled bool) bool {
	o.mu.RLock()
	connected := o.state == model.StateConnected
	o.mu.RUnlock()
	o.user.mu.Lock()
	o.user.multihop = enabled
	switch {
	case enabled && connected && !o.user.multihopActive:
		o.user.multihopStatusFA = "چندپرشی روشن شد و از اتصال بعدی فعال می‌شود؛ اتصال فعلی تک‌پرشی می‌ماند."
	case !enabled && connected && o.user.multihopActive:
		o.user.multihopStatusFA = "چندپرشی خاموش شد؛ زنجیرهٔ اتصال فعلی تا قطع اتصال ادامه دارد و از اتصال بعدی تک‌پرشی می‌شود."
	case !enabled:
		o.user.multihopExit = nil
		o.user.multihopActive = false
		o.user.multihopStatusFA = ""
	}
	o.user.mu.Unlock()
	SetMultihopSetting(o.cfg.CacheDir, enabled)
	return enabled
}

// multihopSnapshotFields feeds the snapshot: the setting, whether a
// chain is really in the running config, the exit name and the honest
// status line. The caller gates active/exit on the connected state.
func (o *Orchestrator) multihopSnapshotFields() (enabled, active bool, exitName, statusFA string) {
	o.user.mu.Lock()
	defer o.user.mu.Unlock()
	enabled, active, statusFA = o.user.multihop, o.user.multihopActive, o.user.multihopStatusFA
	if active && o.user.multihopExit != nil {
		exitName = o.user.multihopExit.Name
	}
	return enabled, active, exitName, statusFA
}

// resetMultihopAttempt clears per-attempt chain state at the start of
// a connect so a stale exit/status never describes the new attempt.
func (o *Orchestrator) resetMultihopAttempt() {
	o.user.mu.Lock()
	o.user.multihopExit = nil
	o.user.multihopActive = false
	if o.user.multihop {
		o.user.multihopStatusFA = ""
	}
	o.user.mu.Unlock()
}

// clearMultihopActive ends the live-chain claim on disconnect/failure;
// the setting and the explanatory status line survive.
func (o *Orchestrator) clearMultihopActive() {
	o.user.mu.Lock()
	o.user.multihopActive = false
	o.user.multihopExit = nil
	o.user.mu.Unlock()
}

// multihopEligible reports whether a node can be a chain hop in this
// build: a sing-box outbound protocol with a real endpoint. Sidecar /
// Xray nodes ride an upstream SOCKS chain already, and WireGuard /
// AmneziaWG hops are rejected by the config builder, so none of them
// may silently become a "two-hop" claim.
func multihopEligible(n model.Node) bool {
	if n.Engine != "" && n.Engine != model.CoreSingBox {
		return false
	}
	switch strings.ToLower(n.Protocol) {
	case "wireguard", "amneziawg", "awg", "":
		return false
	}
	return strings.TrimSpace(n.Address) != "" && n.Port > 0 && n.Port <= 65535
}

// pickMultihopExit chooses the exit (second) hop from the ranked
// candidates: a distinct endpoint from the entry, preferably a
// different protocol family so one DPI signature cannot kill both
// hops. Nil means no honest second hop exists in this pool.
func pickMultihopExit(ranked []probe.ProbeResult, primary model.Node) *model.Node {
	var fallback *model.Node
	for _, r := range ranked {
		n := r.Node
		if !multihopEligible(n) {
			continue
		}
		if strings.EqualFold(n.Address, primary.Address) && n.Port == primary.Port {
			continue // same endpoint is not a second hop
		}
		candidate := n
		if probe.ProtocolFamily(n) != probe.ProtocolFamily(primary) {
			return &candidate
		}
		if fallback == nil {
			fallback = &candidate
		}
	}
	return fallback
}

// multihopAttemptSetup runs per connect attempt, after the multipath
// setup: when the user enabled multihop it picks a distinct exit from
// the ranked candidates for this entry node. When no honest chain is
// possible the attempt continues single-hop and the status line says
// so; it never blocks connecting and never claims a chain.
func (o *Orchestrator) multihopAttemptSetup(ranked []probe.ProbeResult, primary model.Node) {
	o.user.mu.Lock()
	defer o.user.mu.Unlock()
	o.user.multihopExit = nil
	o.user.multihopActive = false
	if !o.user.multihop {
		o.user.multihopStatusFA = ""
		return
	}
	if !multihopEligible(primary) {
		o.user.multihopStatusFA = "چندپرشی برای سرور ورود این تلاش ممکن نیست (سایدکار/Xray/WireGuard)؛ اتصال تک‌پرشی ادامه یافت."
		return
	}
	exit := pickMultihopExit(ranked, primary)
	if exit == nil {
		o.user.multihopStatusFA = "سرور دوم متمایزی برای چندپرشی پیدا نشد؛ اتصال تک‌پرشی ادامه یافت."
		return
	}
	o.user.multihopExit = exit
	o.user.multihopStatusFA = ""
}

// applyMultihop is the launchSingBox gate: the chain enters the config
// only when the setting is on, an exit was picked for this entry, and
// the route is a plain sing-box node route. WARP / upstream-SOCKS
// sidecar routes and a stale exit (entry changed since the pick) stay
// honestly single-hop. Returns true when the chain was applied, so
// the caller can skip the mutually exclusive multipath pair.
func (o *Orchestrator) applyMultihop(opts *cores.SingBoxBuildOptions) bool {
	o.user.mu.Lock()
	defer o.user.mu.Unlock()
	if !o.user.multihop {
		o.user.multihopExit = nil
		o.user.multihopActive = false
		return false
	}
	if opts.WARP != nil || opts.UpstreamSocks != "" {
		o.user.multihopExit = nil
		o.user.multihopActive = false
		o.user.multihopStatusFA = "چندپرشی با مسیر اضطراری (WARP/سایدکار) ترکیب نمی‌شود؛ این اتصال تک‌پرشی است."
		return false
	}
	exit := o.user.multihopExit
	if exit == nil {
		o.user.multihopActive = false
		if o.user.multihopStatusFA == "" {
			o.user.multihopStatusFA = "سرور دوم متمایزی برای چندپرشی پیدا نشد؛ اتصال تک‌پرشی ادامه یافت."
		}
		return false
	}
	if !multihopEligible(opts.PrimaryNode) || !multihopEligible(*exit) ||
		(strings.EqualFold(exit.Address, opts.PrimaryNode.Address) && exit.Port == opts.PrimaryNode.Port) {
		o.user.multihopExit = nil
		o.user.multihopActive = false
		o.user.multihopStatusFA = "سرور خروج چندپرشی با سرور ورود این اتصال سازگار نبود؛ اتصال تک‌پرشی ادامه یافت."
		return false
	}
	exitCopy := *exit
	opts.MultihopNode = &exitCopy
	o.user.multihopActive = true
	o.user.multihopStatusFA = fmt.Sprintf("چندپرشی فعال است؛ ورود: %s، خروج: %s.", opts.PrimaryNode.Name, exit.Name)
	return true
}

func (o *Orchestrator) isAndroid() bool {
	return runtime.GOOS == "android" || o.cfg.AndroidLibDir != ""
}

func (o *Orchestrator) splitPath() string {
	if o.cfg.CacheDir == "" {
		return ""
	}
	return filepath.Join(o.cfg.CacheDir, "split-tunnel.json")
}

// loadSplitTunnel reads the persisted choice; anything unreadable or
// invalid falls back to the safe default (off) instead of guessing.
func (o *Orchestrator) loadSplitTunnel() routing.SplitTunnelConfig {
	path := o.splitPath()
	if path == "" {
		return routing.DefaultSplitTunnel()
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return routing.DefaultSplitTunnel()
	}
	var cfg routing.SplitTunnelConfig
	if json.Unmarshal(raw, &cfg) != nil {
		return routing.DefaultSplitTunnel()
	}
	normalized, err := cfg.Normalize(o.isAndroid())
	if err != nil {
		return routing.DefaultSplitTunnel()
	}
	return normalized
}

// SplitTunnel returns the current per-app routing choice.
func (o *Orchestrator) SplitTunnel() routing.SplitTunnelConfig {
	o.user.mu.Lock()
	defer o.user.mu.Unlock()
	return o.user.split
}

// SetSplitTunnel validates (fail-closed), persists and applies the
// choice on the next connect. It never silently drops an invalid app.
func (o *Orchestrator) SetSplitTunnel(cfg routing.SplitTunnelConfig) (routing.SplitTunnelConfig, error) {
	normalized, err := cfg.Normalize(o.isAndroid())
	if err != nil {
		return o.SplitTunnel(), err
	}
	o.user.mu.Lock()
	o.user.split = normalized
	o.user.mu.Unlock()
	if path := o.splitPath(); path != "" {
		if raw, err := json.Marshal(normalized); err == nil {
			_ = os.MkdirAll(filepath.Dir(path), 0o700)
			tmp := path + ".tmp"
			if os.WriteFile(tmp, raw, 0o600) == nil {
				_ = os.Chmod(tmp, 0o600)
				_ = os.Rename(tmp, path)
			}
		}
	}
	return normalized, nil
}

// PersonalServers lists the user's own servers without credentials.
func (o *Orchestrator) PersonalServers() []personal.PublicEntry {
	return o.user.personal.Public()
}

// AddPersonalServer validates/fetches and stores a personal config or
// subscription (see package personal for the fail-closed rules).
func (o *Orchestrator) AddPersonalServer(ctx context.Context, name string, kind personal.Kind, secret string) (personal.PublicEntry, error) {
	return o.user.personal.Add(ctx, name, kind, secret)
}

// UpdatePersonalServer renames and/or replaces a personal entry.
func (o *Orchestrator) UpdatePersonalServer(ctx context.Context, id, name string, kind personal.Kind, secret string) (personal.PublicEntry, error) {
	return o.user.personal.Update(ctx, id, name, kind, secret)
}

// DeletePersonalServer removes a personal entry.
func (o *Orchestrator) DeletePersonalServer(id string) error {
	return o.user.personal.Delete(id)
}

// PersonalTestResult is one measured personal node (same probe engine as
// the feed). DelayMS is 0 with OK=false when unmeasured — never invented.
type PersonalTestResult struct {
	EntryID string  `json:"entry_id"`
	Name    string  `json:"name"`
	Detail  string  `json:"detail"`
	DelayMS int     `json:"delay_ms"`
	OK      bool    `json:"ok"`
	Score   float64 `json:"score,omitempty"`
}

// TestPersonalServers probes and ranks personal nodes with the same
// ProbeNodes/Prioritize pipeline used for feed servers at connect time.
func (o *Orchestrator) TestPersonalServers(ctx context.Context) []PersonalTestResult {
	nodes := o.user.personal.Nodes()
	if len(nodes) == 0 {
		return nil
	}
	o.mu.RLock()
	dialer := o.dialer
	mode := o.engineMode
	o.mu.RUnlock()
	if dialer == nil {
		dialer = probe.TCPDialer{}
	}
	results := probe.ProbeNodes(ctx, nodes, mode, model.CountryPreference{Auto: true}, dialer)
	ranked := probe.Prioritize(results, probe.PriorityInput{Mode: mode, AutoCountry: true, History: o.history})
	scoreByID := map[string]float64{}
	for _, r := range ranked {
		scoreByID[r.Node.ID] = r.FinalScore
	}
	out := make([]PersonalTestResult, 0, len(results))
	for _, r := range results {
		entryID := ""
		// Node IDs are personal-<entryID>-<index>.
		if len(r.Node.ID) > len("personal-") {
			rest := r.Node.ID[len("personal-"):]
			for i := len(rest) - 1; i >= 0; i-- {
				if rest[i] == '-' {
					entryID = rest[:i]
					break
				}
			}
		}
		res := PersonalTestResult{
			EntryID: entryID,
			Name:    r.Node.Name,
			Detail:  r.Node.Protocol + "@" + r.Node.Address,
			OK:      r.Err == nil && r.RealDelayMS > 0,
			Score:   scoreByID[r.Node.ID],
		}
		if res.OK {
			res.DelayMS = r.RealDelayMS
		}
		out = append(out, res)
	}
	return out
}

// personalNodesForConnect merges personal nodes into the candidate pool
// and refreshes stale subscriptions first (bounded, best effort: a
// failed refresh keeps the cached nodes and never blocks connecting).
func (o *Orchestrator) personalNodesForConnect(ctx context.Context) []model.Node {
	stale := false
	for _, e := range o.user.personal.Public() {
		if e.Kind == personal.KindSubscription &&
			time.Since(time.Unix(e.LastFetchUnix, 0)) > time.Hour {
			stale = true
		}
	}
	if stale {
		refreshCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		o.user.personal.Refresh(refreshCtx)
		cancel()
	}
	return o.user.personal.Nodes()
}

// UsageSummary returns daily totals + recent sessions, with the live
// session's measured bytes folded into today (only real telemetry).
func (o *Orchestrator) UsageSummary(days int) usage.Summary {
	sum := o.user.usage.Summary(days, 20, time.Now())
	o.user.mu.Lock()
	if !o.user.sessionStart.IsZero() {
		sum.CurrentUpload = o.user.sessionUp
		sum.CurrentDownload = o.user.sessionDown
		sum.CurrentSinceUnix = o.user.sessionStart.Unix()
		// The checkpointed record of this same session is already in
		// today's totals; add only the un-checkpointed remainder is
		// complex, so today shows stored totals and the UI adds the
		// current session separately when it is not yet stored. The
		// checkpoint interval keeps the gap under 30 s of traffic.
	}
	o.user.mu.Unlock()
	return sum
}

// startUsageSession begins accounting for a connected session. A previous
// unfinished session (failover) is finalized first.
func (o *Orchestrator) startUsageSession(node *model.Node) {
	o.finishUsageSession()
	if o.AnonymousMode() { // wave 2.4.0: no usage accounting in no-log mode
		return
	}
	var b [8]byte
	id := ""
	if _, err := rand.Read(b[:]); err == nil {
		id = hex.EncodeToString(b[:])
	}
	o.user.mu.Lock()
	o.user.sessionID = id
	o.user.sessionStart = time.Now()
	o.user.sessionUp, o.user.sessionDown = 0, 0
	o.user.sessionNode = ""
	o.user.sessionPersonal = false
	if node != nil {
		o.user.sessionNode = node.Name
		o.user.sessionPersonal = node.Personal
	}
	o.user.lastCheckpoint = time.Now()
	o.user.mu.Unlock()
}

// recordUsageBytes folds one telemetry sample (bytes/second over the
// stream's 1 s cadence) into the live session and checkpoints to disk
// every 30 s so a crash does not lose the day's totals.
func (o *Orchestrator) recordUsageBytes(upBPS, downBPS int64) {
	if o.AnonymousMode() { // wave 2.4.0
		return
	}
	o.user.mu.Lock()
	if o.user.sessionStart.IsZero() {
		o.user.mu.Unlock()
		return
	}
	if upBPS > 0 {
		o.user.sessionUp += upBPS
	}
	if downBPS > 0 {
		o.user.sessionDown += downBPS
	}
	checkpoint := time.Since(o.user.lastCheckpoint) >= 30*time.Second
	var sess usage.Session
	if checkpoint {
		o.user.lastCheckpoint = time.Now()
		sess = o.sessionSnapshotLocked()
	}
	o.user.mu.Unlock()
	if checkpoint && !o.AnonymousMode() {
		o.user.usage.Record(sess)
	}
}

func (o *Orchestrator) sessionSnapshotLocked() usage.Session {
	return usage.Session{
		ID:            o.user.sessionID,
		StartedUnix:   o.user.sessionStart.Unix(),
		EndedUnix:     time.Now().Unix(),
		UploadBytes:   o.user.sessionUp,
		DownloadBytes: o.user.sessionDown,
		NodeName:      o.user.sessionNode,
		Personal:      o.user.sessionPersonal,
	}
}

// finishUsageSession persists the live session (if any) exactly once.
func (o *Orchestrator) finishUsageSession() {
	o.user.mu.Lock()
	if o.user.sessionStart.IsZero() {
		o.user.mu.Unlock()
		return
	}
	sess := o.sessionSnapshotLocked()
	o.user.sessionStart = time.Time{}
	o.user.sessionID = ""
	o.user.sessionUp, o.user.sessionDown = 0, 0
	o.user.mu.Unlock()
	if !o.AnonymousMode() { // wave 2.4.0: anonymous sessions are dropped, not stored
		o.user.usage.Record(sess)
	}
}
