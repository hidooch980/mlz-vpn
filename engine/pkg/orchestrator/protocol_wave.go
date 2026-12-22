package orchestrator

// Wave 1.2.0 protocol-wave glue: smart-selector learning, ready profiles,
// multipath pairing, ByeDPI chaining and bridge extraction. Kept out of
// orchestrator.go; hooks there are marked "wave 1.2.0".

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/resilience"
)

type waveState struct {
	mu       sync.Mutex
	learning *resilience.LearningStore
	operator string
	counter  uint64
	lastFP   string
	// byedpiParams is the strategy from a byedpi:// feed node, if any.
	byedpiParams map[string]string
	// snowflake/webtunnel bridge lines from the feed, healthiest first.
	snowflake []string
	webtunnel []string
	// Per-attempt multipath/dialer wiring consumed by launchSingBox.
	secondary     *model.Node
	multipath     bool
	dialerSocks   string
	dialerUser    string
	dialerPass    string
	statusFA      string
	secondaryName string
}

func (o *Orchestrator) waveInit() {
	path := ""
	if o.cfg.CacheDir != "" {
		path = filepath.Join(o.cfg.CacheDir, "protocol-learning.json")
	}
	o.wave.learning = resilience.NewLearningStore(path)
}

// SetOperatorHint records the carrier/operator name when the platform can
// provide it (Android TelephonyManager). Wave 2.2.0: known Iranian
// operators are stored under their canonical ID so the per-operator
// profile and learning survive carrier-name spelling differences; an
// unknown name is kept raw for honest display. Empty keeps network-only
// learning. The hint never leaves the device.
func (o *Orchestrator) SetOperatorHint(operator string) {
	raw := strings.TrimSpace(operator)
	if op := resilience.NormalizeOperator(raw); op.Known {
		raw = op.ID
	}
	o.wave.mu.Lock()
	o.wave.operator = raw
	o.wave.mu.Unlock()
}

func (o *Orchestrator) operatorHint() string {
	o.wave.mu.Lock()
	defer o.wave.mu.Unlock()
	return o.wave.operator
}

// prepareWaveNodes extracts non-server wave nodes (ByeDPI strategy, Tor
// bridges) from the candidate list and applies profile hints (fragmentation,
// uTLS rotation) for this connection attempt.
func (o *Orchestrator) prepareWaveNodes(req ConnectRequest, nodes []model.Node) []model.Node {
	var snow, web []cores.BridgeCandidate
	kept := make([]model.Node, 0, len(nodes))
	o.wave.mu.Lock()
	o.wave.byedpiParams = nil
	o.wave.mu.Unlock()
	for _, n := range nodes {
		switch strings.ToLower(n.Protocol) {
		case "byedpi":
			o.wave.mu.Lock()
			o.wave.byedpiParams = n.Params
			o.wave.mu.Unlock()
		case "webtunnel":
			if line, err := cores.BuildWebTunnelBridgeLine(n); err == nil {
				web = append(web, cores.BridgeCandidate{Line: line})
			}
		case "snowflake":
			if line, err := cores.BuildSnowflakeBridgeLine(n); err == nil {
				snow = append(snow, cores.BridgeCandidate{Line: line})
			}
		default:
			kept = append(kept, n)
		}
	}
	now := time.Now()
	o.wave.mu.Lock()
	o.wave.snowflake = cores.SelectHealthyBridges(snow, 4, now)
	o.wave.webtunnel = cores.SelectHealthyBridges(web, 4, now)
	o.wave.counter++
	seed := o.wave.counter
	prevFP := o.wave.lastFP
	o.wave.mu.Unlock()
	// Mix in randomness so the fingerprint rotation is not predictable
	// across restarts; the counter guarantees it changes per connect.
	var rb [8]byte
	if _, err := rand.Read(rb[:]); err == nil {
		seed ^= binary.LittleEndian.Uint64(rb[:])
	}
	// Wave 2.2.0: the operator profile supplies the starting hints for
	// this carrier; an explicit user profile layers on top (flags only
	// ever turn on, never silently off).
	_, opProfile := o.operatorInfo()
	if profile, ok := resilience.ProfileForMode(req.EngineMode); ok {
		profile.FragmentTLS = profile.FragmentTLS || opProfile.FragmentTLS
		profile.RotateUTLS = profile.RotateUTLS || opProfile.RotateUTLS
		profile.PreferDoQ = profile.PreferDoQ || opProfile.PreferDoQ
		kept = resilience.ApplyProfileHints(kept, profile, seed, prevFP)
		o.wave.mu.Lock()
		o.wave.lastFP = cores.RotateUTLSFingerprint(seed, prevFP)
		o.wave.mu.Unlock()
	} else if req.EngineMode == model.EngineModeXrayAntiDPI || req.EngineMode == model.EngineModeDPIDesync {
		profile := resilience.ProtocolProfile{FragmentTLS: true, RotateUTLS: true}
		kept = resilience.ApplyProfileHints(kept, profile, seed, prevFP)
		o.wave.mu.Lock()
		o.wave.lastFP = cores.RotateUTLSFingerprint(seed, prevFP)
		o.wave.mu.Unlock()
	} else if opProfile.FragmentTLS || opProfile.RotateUTLS || opProfile.PreferDoQ {
		profile := resilience.ProtocolProfile{
			FragmentTLS: opProfile.FragmentTLS,
			RotateUTLS:  opProfile.RotateUTLS,
			PreferDoQ:   opProfile.PreferDoQ,
		}
		kept = resilience.ApplyProfileHints(kept, profile, seed, prevFP)
		o.wave.mu.Lock()
		o.wave.lastFP = cores.RotateUTLSFingerprint(seed, prevFP)
		o.wave.mu.Unlock()
	}
	return kept
}

// waveLearningInputs returns the selector bonus/burned maps for ranking.
// Wave 2.2.0: the operator profile's starting family bonus is merged
// under the on-device learned bonus, so real outcomes on this carrier
// override the defaults as samples accumulate. The merged bonus stays
// inside the ranking's documented [-0.3, 0.3] band.
func (o *Orchestrator) waveLearningInputs() (map[string]float64, map[string]bool) {
	op, profile := o.operatorInfo()
	bonus := map[string]float64{}
	for family, v := range profile.FamilyBonus {
		bonus[family] = v
	}
	if o.wave.learning == nil {
		return bonus, nil
	}
	key := o.NetworkKey()
	for family, v := range o.wave.learning.Bonus(op.ID, key) {
		bonus[family] += v
	}
	for family, v := range bonus {
		if v > 0.3 {
			bonus[family] = 0.3
		} else if v < -0.3 {
			bonus[family] = -0.3
		}
	}
	return bonus, o.wave.learning.Burned(op.ID, key)
}

// recordWaveLearning folds a real connect outcome into the selector.
func (o *Orchestrator) recordWaveLearning(node model.Node, ok bool) {
	if o.wave.learning == nil || o.AnonymousMode() { // wave 2.4.0: no learning in no-log mode
		return
	}
	op, _ := o.operatorInfo()
	key := o.NetworkKey()
	o.wave.learning.Record(op.ID, key, probe.ProtocolFamily(node), ok)
	// Wave 2.2.0: learn per server too, so the exact server that worked
	// on this operator is preferred next time (and a repeatedly failing
	// one sinks) without affecting other operators.
	o.wave.learning.RecordNode(op.ID, key, probe.NodeKey(node), ok)
	_ = o.wave.learning.Save()
}

// untestedWaveCandidates returns sidecar wave nodes that TCP probing cannot
// rank (UDP/DNS/refraction transports). They are attempted after the ranked
// list and accepted only if the end-to-end health check passes — never on
// an invented delay.
func untestedWaveCandidates(nodes []model.Node, ranked []probe.ProbeResult) []probe.ProbeResult {
	rankedIDs := map[string]bool{}
	for _, r := range ranked {
		rankedIDs[r.Node.ID] = true
	}
	var out []probe.ProbeResult
	for _, n := range nodes {
		if rankedIDs[n.ID] {
			continue
		}
		switch n.Engine {
		case model.CoreAmneziaWG, model.CoreMASQUE, model.CoreUsque,
			model.CoreSlipstream, model.CoreConjure, model.CoreDNSTT:
			out = append(out, probe.ProbeResult{Node: n})
		}
	}
	return out
}

// pickMultipathSecondary chooses a second, distinct sing-box server for the
// urltest pair: different endpoint, preferably a different protocol family
// so one DPI signature cannot kill both paths.
func pickMultipathSecondary(ranked []probe.ProbeResult, primary model.Node) *model.Node {
	var fallback *model.Node
	for _, r := range ranked {
		n := r.Node
		if n.Engine != "" && n.Engine != model.CoreSingBox {
			continue
		}
		if strings.EqualFold(n.Protocol, "wireguard") {
			continue // endpoint, not an outbound
		}
		if n.Address == primary.Address && n.Port == primary.Port {
			continue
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

// waveAttemptSetup records per-attempt multipath wiring for launchSingBox.
func (o *Orchestrator) waveAttemptSetup(req ConnectRequest, ranked []probe.ProbeResult, primary model.Node) {
	o.wave.mu.Lock()
	defer o.wave.mu.Unlock()
	o.wave.secondary = nil
	o.wave.multipath = false
	o.wave.secondaryName = ""
	o.wave.dialerSocks, o.wave.dialerUser, o.wave.dialerPass = "", "", ""
	profile, isProfile := resilience.ProfileForMode(req.EngineMode)
	if isProfile && profile.Multipath {
		if sec := pickMultipathSecondary(ranked, primary); sec != nil {
			o.wave.secondary = sec
			o.wave.multipath = true
			o.wave.secondaryName = sec.Name
		}
	}
}

// waveStatusFA is the honest protocol status line for the UI.
func (o *Orchestrator) waveStatusFA() (status, secondary string, multipath bool) {
	o.wave.mu.Lock()
	defer o.wave.mu.Unlock()
	return o.wave.statusFA, o.wave.secondaryName, o.wave.multipath
}

func (o *Orchestrator) setWaveStatusFA(s string) {
	o.wave.mu.Lock()
	o.wave.statusFA = s
	o.wave.mu.Unlock()
}

// maybeByeDPIChain starts the local ByeDPI desync sidecar and chains the
// proxy outbound's dial through it (wave 1.2.0 item 8). In the dedicated
// dpi_desync mode a missing ciadpi binary fails the candidate closed; in
// the anti-filter/emergency profiles ByeDPI is an enhancement, so the
// connection proceeds without it but the status line says so honestly.
func (o *Orchestrator) maybeByeDPIChain(ctx context.Context, node model.Node, req ConnectRequest) error {
	profile, isProfile := resilience.ProfileForMode(req.EngineMode)
	want := req.EngineMode == model.EngineModeDPIDesync || (isProfile && profile.ByeDPIChain)
	if !want {
		return nil
	}
	o.wave.mu.Lock()
	strategy := o.wave.byedpiParams
	o.wave.mu.Unlock()
	target := model.Node{Protocol: "byedpi", Engine: model.CoreByeDPI, Params: strategy}
	if target.Params == nil {
		target.Params = node.Params // byedpi_* params may ride on the proxy node
	}
	inst, err := o.sidecars.StartProcessSidecar(ctx, model.CoreByeDPI, target)
	if err != nil {
		if req.EngineMode == model.EngineModeDPIDesync {
			return fmt.Errorf("byedpi: نیازمند باینری ciadpi در بسته است و بدون آن این حالت اجرا نمی‌شود: %w", err)
		}
		o.setWaveStatusFA("ByeDPI در این بسته نیست (نیازمند باینری ciadpi)؛ اتصال بدون شکستن DPI محلی برقرار می‌شود.")
		return nil
	}
	o.wave.mu.Lock()
	o.wave.dialerSocks = inst.SocksAddress()
	o.wave.dialerUser = inst.Username()
	o.wave.dialerPass = inst.Password()
	o.wave.mu.Unlock()
	o.setWaveStatusFA("شکستن DPI محلی با ByeDPI فعال است.")
	return nil
}
