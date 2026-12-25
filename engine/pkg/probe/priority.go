package probe

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// NetworkConditions describes what the local network lets through. Unknown
// values are neutral: a protocol is only demoted on positive evidence.
type NetworkConditions struct {
	// UDPKnown is true when UDP reachability was actually measured.
	UDPKnown bool
	// UDPBlocked is true when the UDP probe failed (only meaningful with UDPKnown).
	UDPBlocked bool
	// SNIInterference is true when plain TLS (SNI-visible) servers fail while
	// other servers work, the typical Iranian SNI-filtering signature.
	SNIInterference bool
}

// PriorityInput carries everything Prioritize needs so the ranking is a pure,
// deterministic function of its arguments.
type PriorityInput struct {
	Mode       model.EngineMode
	History    *History
	Conditions NetworkConditions
	// AutoCountry enables the measured-ping regional preference. When a manual
	// country is selected the candidates are already filtered to it.
	AutoCountry bool
	Now         time.Time
	// FamilyBonus is the learned per-protocol-family adjustment for this
	// operator/network (wave 1.2.0 smart selector), in roughly [-0.3, 0.3].
	FamilyBonus map[string]float64
	// BurnedFamilies are protocol families that keep failing on this
	// network right now; they are demoted below every healthy family
	// (automatic rotation) but stay above insecure-TLS nodes.
	BurnedFamilies map[string]bool
	// NodeBonus is the learned per-server adjustment for this
	// operator/network (wave 2.2.0), keyed by NodeKey, in [-0.2, 0.2].
	// It only ever comes from real connect outcomes on this device.
	NodeBonus map[string]float64
}

// Priority tiers: lower is tried first regardless of score.
const (
	tierPreferred   = 0
	tierBurned      = 1 // protocol family burned on this network: rotate away
	tierUDPBlocked  = 2 // UDP-only protocols on a network where UDP is blocked
	tierInsecureTLS = 3 // certificate verification disabled: always last
)

// ProtocolFamily classifies a node by the transport property that matters for
// censorship resilience.
func ProtocolFamily(n model.Node) string {
	p := lowerParams(n)
	proto := strings.ToLower(n.Protocol)
	switch proto {
	case "amneziawg", "masque", "naive", "shadowtls", "anytls", "byedpi",
		"dnstt", "slipstream", "webtunnel", "snowflake", "conjure":
		return proto
	}
	switch {
	case p["security"] == "reality":
		return "reality"
	case p["type"] == "xhttp" || p["type"] == "splithttp":
		return "xhttp"
	case proto == "hysteria2" || proto == "hy2" || proto == "hysteria":
		return "hysteria2"
	case proto == "tuic":
		return "tuic"
	case proto == "wireguard" || proto == "juicity":
		return proto
	case proto == "trojan":
		return "trojan"
	case proto == "vless":
		return "vless"
	case proto == "vmess":
		return "vmess"
	case proto == "shadowsocks" || proto == "ss" || proto == "outline-ssconf":
		return "shadowsocks"
	}
	return proto
}

// IsUDPProtocol reports whether the node needs UDP egress to work.
func IsUDPProtocol(n model.Node) bool {
	switch ProtocolFamily(n) {
	case "hysteria2", "tuic", "wireguard", "juicity", "amneziawg", "masque", "conjure":
		return true
	case "naive":
		return truthyParam(n, "quic")
	}
	return false
}

// IsInsecureTLS reports whether the node disables certificate verification.
func IsInsecureTLS(n model.Node) bool {
	p := lowerParams(n)
	for _, k := range []string{"insecure", "allowinsecure", "skip-cert-verify"} {
		switch strings.ToLower(strings.TrimSpace(p[k])) {
		case "1", "true", "yes", "on":
			return true
		}
	}
	return false
}

// usesVisibleSNI reports whether the node exposes the real destination in a
// TLS ClientHello (plain TLS, not Reality), which SNI filtering can block.
func usesVisibleSNI(n model.Node) bool {
	fam := ProtocolFamily(n)
	switch fam {
	case "reality", "hysteria2", "tuic", "wireguard", "juicity", "shadowsocks",
		"amneziawg", "masque", "shadowtls", "dnstt", "slipstream",
		"webtunnel", "snowflake", "conjure", "byedpi":
		// ShadowTLS/WebTunnel borrow a real site's handshake; MASQUE and
		// the DNS/refraction transports never show a plain TLS SNI.
		return false
	case "naive", "anytls":
		return true
	case "trojan":
		return true
	case "xhttp":
		// XHTTP over plain TLS still shows SNI, but it is usually fronted
		// through a CDN; treat it as resilient rather than SNI-exposed.
		return false
	}
	sec := lowerParams(n)["security"]
	if sec == "tls" {
		return true
	}
	return fam == "vmess" && lowerParams(n)["tls"] == "tls"
}

// resilience scores how well a protocol survives Iranian filtering on the
// current network, in [0, 1].
func resilience(n model.Node, c NetworkConditions) float64 {
	switch ProtocolFamily(n) {
	case "reality":
		if c.SNIInterference {
			return 1.0
		}
		return 0.85
	case "xhttp":
		if c.SNIInterference {
			return 0.95
		}
		return 0.8
	case "hysteria2", "tuic", "juicity":
		if c.UDPKnown && !c.UDPBlocked {
			return 0.9
		}
		if c.UDPKnown && c.UDPBlocked {
			return 0
		}
		return 0.6
	case "wireguard":
		if c.UDPKnown && !c.UDPBlocked {
			return 0.55
		}
		return 0.2
	case "trojan", "vless", "vmess":
		if usesVisibleSNI(n) {
			if c.SNIInterference {
				return 0.25
			}
			return 0.65
		}
		return 0.45
	case "shadowsocks":
		return 0.5
	case "shadowtls":
		if c.SNIInterference {
			return 1.0
		}
		return 0.9
	case "anytls", "webtunnel", "conjure":
		if c.SNIInterference {
			return 0.95
		}
		return 0.85
	case "naive", "snowflake":
		return 0.85
	case "masque", "amneziawg":
		if c.UDPKnown && !c.UDPBlocked {
			return 0.9
		}
		if c.UDPKnown && c.UDPBlocked {
			return 0
		}
		return 0.65
	case "dnstt", "slipstream":
		// Slow, but survives when only DNS works.
		return 0.7
	case "byedpi":
		return 0.6
	}
	return 0.4
}

func priorityTier(n model.Node, c NetworkConditions) int {
	return priorityTierIn(n, PriorityInput{Conditions: c})
}

func priorityTierIn(n model.Node, in PriorityInput) int {
	if IsInsecureTLS(n) {
		return tierInsecureTLS
	}
	if in.Conditions.UDPKnown && in.Conditions.UDPBlocked && IsUDPProtocol(n) {
		return tierUDPBlocked
	}
	if in.BurnedFamilies[ProtocolFamily(n)] {
		return tierBurned
	}
	return tierPreferred
}

// InferNetworkConditions derives network conditions from one probe round (all
// results, including failures) plus an optional measured UDP reachability.
// SNI interference is reported only when at least three SNI-visible TLS
// servers were probed, none of them answered, and some other server did.
func InferNetworkConditions(all []ProbeResult, udpReachable *bool) NetworkConditions {
	c := NetworkConditions{}
	if udpReachable != nil {
		c.UDPKnown = true
		c.UDPBlocked = !*udpReachable
	}
	sniTried, sniOK, otherOK := 0, 0, 0
	for _, r := range all {
		healthy := r.Err == nil && r.RealDelayMS > 0
		if usesVisibleSNI(r.Node) {
			sniTried++
			if healthy {
				sniOK++
			}
		} else if healthy {
			otherOK++
		}
	}
	c.SNIInterference = sniTried >= 3 && sniOK == 0 && otherOK > 0
	return c
}

// Prioritize orders healthy probe results for automatic connection. Order is
// decided by, in turn: tier (insecure TLS last, UDP-only protocols demoted
// when UDP is blocked), a blended score (measured Real Delay, EWMA success
// rate, protocol resilience, feed weight, measured-ping regional preference,
// minus a decaying recent-failure penalty), then delay, endpoint key and ID so
// identical inputs always give identical output.
func Prioritize(results []ProbeResult, in PriorityInput) []ProbeResult {
	out := make([]ProbeResult, 0, len(results))
	for _, r := range results {
		if r.Err == nil && r.RealDelayMS > 0 {
			out = append(out, r)
		}
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	regionRank := map[string]float64{}
	if in.AutoCountry {
		regionRank = regionScores(out)
	}
	tiers := make([]int, len(out))
	for i := range out {
		n := out[i].Node
		success := in.History.successRate(n)
		score := blendScore(n, out[i].RealDelayMS, success, qualityForMode(in.Mode, out[i].Quality), in, regionRank) - in.History.failurePenalty(n, now) + in.FamilyBonus[ProtocolFamily(n)] + in.NodeBonus[NodeKey(n)]
		score = math.Round(score*1e6) / 1e6
		out[i].SuccessRate = success
		out[i].FinalScore = score
		out[i].Node.RealDelay = out[i].RealDelayMS
		out[i].Node.Score = score
		tiers[i] = priorityTierIn(n, in)
	}
	idx := make([]int, len(out))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		ra, rb := out[idx[a]], out[idx[b]]
		if tiers[idx[a]] != tiers[idx[b]] {
			return tiers[idx[a]] < tiers[idx[b]]
		}
		if ra.FinalScore != rb.FinalScore {
			return ra.FinalScore > rb.FinalScore
		}
		if ra.RealDelayMS != rb.RealDelayMS {
			return ra.RealDelayMS < rb.RealDelayMS
		}
		ka, kb := NodeKey(ra.Node), NodeKey(rb.Node)
		if ka != kb {
			return ka < kb
		}
		return ra.Node.ID < rb.Node.ID
	})
	sorted := make([]ProbeResult, len(out))
	for i, j := range idx {
		sorted[i] = out[j]
	}
	return sorted
}

// blendScore mixes the classic terms with the measured quality term
// (throughput + stability, wave 1.1.0). The classic part is scaled by
// (1-qualityWeight), so with no quality sample anywhere (neutral 0.5) the
// ordering is exactly the pre-1.1.0 ordering.
func blendScore(n model.Node, delayMS int, success, quality float64, in PriorityInput, regionRank map[string]float64) float64 {
	latency := 1.0 - float64(delayMS)/1500.0
	if latency < 0 {
		latency = 0
	}
	weight := n.Weight
	if weight <= 0 || weight > 1 {
		weight = 0.75
	}
	res := resilience(n, in.Conditions)
	region := 0.0
	if in.AutoCountry {
		if v, ok := regionRank[strings.ToUpper(n.Region)]; ok {
			region = v
		} else {
			region = 0.5
		}
	}

	var classic, qualityWeight float64
	switch in.Mode {
	case model.EngineModeProfileGaming:
		// Latency first, stability second; throughput barely matters.
		classic = 0.55*latency + 0.30*success + 0.05*res + 0.05*weight + 0.05*region
		qualityWeight = 0.25
	case model.EngineModeProfileSpeed:
		classic = 0.40*latency + 0.25*success + 0.10*res + 0.10*weight + 0.05*region
		qualityWeight = 0.35 // measured throughput decides
	case model.EngineModeProfileAntiFilter:
		classic = 0.15*latency + 0.25*success + 0.45*res + 0.10*weight + 0.05*region
		qualityWeight = 0.05
	case model.EngineModeProfileStreaming:
		// Streaming: country/region and proven stability first, measured
		// throughput decides via the quality term; raw ping matters less
		// than a path that does not stall mid-video.
		classic = 0.15*latency + 0.35*success + 0.15*res + 0.10*weight + 0.25*region
		qualityWeight = 0.40
	case model.EngineModeProfileP2P:
		// P2P: throughput and a stable, resilient exit; UDP-capable
		// protocols (Hysteria2/TUIC/WireGuard) get a bounded bonus
		// because DHT/uTP/trackers need real UDP through the tunnel.
		bonus := 0.0
		switch strings.ToLower(n.Protocol) {
		case "hysteria2", "hy2", "tuic", "wireguard":
			bonus = 0.10
		}
		classic = 0.15*latency + 0.30*success + 0.25*res + 0.10*weight + 0.05*region + bonus
		qualityWeight = 0.35
	case model.EngineModeProfileBanking:
		// Banking: a stable, resilient exit; speed is secondary and the
		// domestic banking domains never enter the tunnel at all.
		classic = 0.20*latency + 0.40*success + 0.25*res + 0.10*weight + 0.05*region
		qualityWeight = 0.10
	case model.EngineModeProfileEmergency:
		// Survival over speed: resilience and proven success dominate.
		classic = 0.05*latency + 0.35*success + 0.45*res + 0.10*weight + 0.05*region
		qualityWeight = 0.0
	case model.EngineModeSingBoxFast:
		classic = 0.50*latency + 0.25*success + 0.10*res + 0.10*weight + 0.05*region
		qualityWeight = 0.20
	case model.EngineModeXrayAntiDPI:
		bonus := 0.0
		if n.Engine == model.CoreXray {
			bonus = 0.15
		}
		classic = 0.30*latency + 0.25*success + 0.25*res + 0.10*weight + 0.05*region + bonus
		qualityWeight = 0.10
	default:
		classic = 0.35*latency + 0.30*success + 0.20*res + 0.10*weight + 0.05*region
		qualityWeight = 0.15
	}
	score := (1-qualityWeight)*classic + qualityWeight*quality
	if n.Dedicated {
		// Wave 2.0.0: MLZ-operated servers are preferred when healthy,
		// but the bonus is bounded so a much faster public server still
		// wins and a dead dedicated server (filtered by probe success
		// before ranking) never does.
		score += DedicatedBonus
	}
	return score
}

// DedicatedBonus is the bounded ranking priority for SHAH dedicated
// servers (wave 2.0.0).
const DedicatedBonus = 0.06

// regionScores ranks regions with at least one healthy server by their best
// measured Real Delay (ties by code) and maps the fastest to 1.0 and the
// slowest towards 0. Servers without a region are left out (neutral 0.5).
func regionScores(healthy []ProbeResult) map[string]float64 {
	best := map[string]int{}
	for _, r := range healthy {
		code := strings.ToUpper(strings.TrimSpace(r.Node.Region))
		if code == "" {
			continue
		}
		if cur, ok := best[code]; !ok || r.RealDelayMS < cur {
			best[code] = r.RealDelayMS
		}
	}
	codes := make([]string, 0, len(best))
	for c := range best {
		codes = append(codes, c)
	}
	sort.Slice(codes, func(i, j int) bool {
		if best[codes[i]] != best[codes[j]] {
			return best[codes[i]] < best[codes[j]]
		}
		return codes[i] < codes[j]
	})
	out := make(map[string]float64, len(codes))
	for i, c := range codes {
		out[c] = 1.0 - float64(i)/float64(len(codes))
	}
	return out
}

func lowerParams(n model.Node) map[string]string {
	out := make(map[string]string, len(n.Params))
	for k, v := range n.Params {
		out[strings.ToLower(k)] = strings.ToLower(strings.TrimSpace(v))
	}
	return out
}

func truthyParam(n model.Node, key string) bool {
	switch strings.ToLower(strings.TrimSpace(n.Params[key])) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// qualityForMode re-weights the measured quality sample per user profile
// (wave 1.3.0): gaming cares about jitter/stability, streaming about
// throughput. Unmeasured samples stay neutral (0.5) exactly as
// QualityScore, so ordering without samples is unchanged.
func qualityForMode(mode model.EngineMode, q QualitySample) float64 {
	if !q.Measured() {
		return 0.5
	}
	switch mode {
	case model.EngineModeProfileGaming:
		return clamp01(0.20*ThroughputScore(q.ThroughputMbps) + 0.80*StabilityScore(q))
	case model.EngineModeProfileStreaming:
		return clamp01(0.70*ThroughputScore(q.ThroughputMbps) + 0.30*StabilityScore(q))
	default:
		return QualityScore(q)
	}
}
