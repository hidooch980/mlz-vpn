package orchestrator

// Wave 1.3.0 user features glue: per-app split tunneling, personal
// servers, usage history. Kept out of orchestrator.go; hooks there are
// marked "wave 1.3.0".

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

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
