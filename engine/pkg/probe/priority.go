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
}

// Priority tiers: lower is tried first regardless of score.
const (
	tierPreferred   = 0
	tierUDPBlocked  = 1 // UDP-only protocols on a network where UDP is blocked
	tierInsecureTLS = 2 // certificate verification disabled: always last
)

// ProtocolFamily classifies a node by the transport property that matters for
// censorship resilience.
func ProtocolFamily(n model.Node) string {
	p := lowerParams(n)
	proto := strings.ToLower(n.Protocol)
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
	case "hysteria2", "tuic", "wireguard", "juicity":
		return true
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
	case "reality", "hysteria2", "tuic", "wireguard", "juicity", "shadowsocks":
		return false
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
	}
	return 0.4
}

func priorityTier(n model.Node, c NetworkConditions) int {
	if IsInsecureTLS(n) {
		return tierInsecureTLS
	}
	if c.UDPKnown && c.UDPBlocked && IsUDPProtocol(n) {
		return tierUDPBlocked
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
		score := blendScore(n, out[i].RealDelayMS, success, in, regionRank) - in.History.failurePenalty(n, now)
		score = math.Round(score*1e6) / 1e6
		out[i].SuccessRate = success
		out[i].FinalScore = score
		out[i].Node.RealDelay = out[i].RealDelayMS
		out[i].Node.Score = score
		tiers[i] = priorityTier(n, in.Conditions)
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

func blendScore(n model.Node, delayMS int, success float64, in PriorityInput, regionRank map[string]float64) float64 {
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

	switch in.Mode {
	case model.EngineModeSingBoxFast:
		return 0.50*latency + 0.25*success + 0.10*res + 0.10*weight + 0.05*region
	case model.EngineModeXrayAntiDPI:
		bonus := 0.0
		if n.Engine == model.CoreXray {
			bonus = 0.15
		}
		return 0.30*latency + 0.25*success + 0.25*res + 0.10*weight + 0.05*region + bonus
	default:
		return 0.35*latency + 0.30*success + 0.20*res + 0.10*weight + 0.05*region
	}
}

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
