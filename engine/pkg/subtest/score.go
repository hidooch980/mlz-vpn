package subtest

import (
	"math"
	"sort"
	"strings"
)

// ProtocolBonus rewards transports that survive Iranian DPI best, in the
// same order the app's in-Iran ranking prefers them (PR #4 / #5): Reality and
// XHTTP first, then TLS WebSocket/gRPC/HTTPUpgrade that can sit behind a CDN,
// then QUIC transports that die first when UDP is throttled.
func ProtocolBonus(transport string) float64 {
	switch transport {
	case "xhttp-reality":
		return 0.22
	case "reality":
		return 0.20
	case "xhttp":
		return 0.18
	case "ws-tls", "grpc-tls", "httpupgrade-tls":
		return 0.14
	case "shadowtls":
		return 0.20
	case "anytls", "webtunnel":
		return 0.18
	case "naive", "masque", "amneziawg", "conjure":
		return 0.16
	case "snowflake":
		return 0.14
	case "hysteria2":
		return 0.10
	case "tuic":
		return 0.08
	case "tcp-tls":
		return 0.06
	case "ws", "grpc", "httpupgrade":
		return 0.03
	case "dnstt", "slipstream":
		return 0.06
	case "shadowsocks":
		return 0.02
	default:
		return 0
	}
}

// Score combines latency, stability (successful attempts), throughput and
// the protocol bonus into roughly 0..1.
func Score(r Result) float64 {
	if r.Attempts <= 0 || r.Successes <= 0 {
		return 0
	}
	latency := clamp01(1 - float64(r.DelayMS-50)/1450)
	stability := float64(r.Successes) / float64(r.Attempts)
	// log scale: 64 KiB/s ~ 0.25, 512 KiB/s ~ 0.75, >=1.5 MiB/s = 1.
	throughput := 0.0
	if r.ThroughputKBps > 0 {
		throughput = clamp01(math.Log2(r.ThroughputKBps/16) / 6.6)
	}
	return round3(0.40*latency + 0.25*stability + 0.15*throughput + ProtocolBonus(r.Transport))
}

// PreferredCountries come first in the feed, in this order; every other
// country found follows, ordered by how many servers passed.
// Near-Iran exits first (2026-12-24): TR/AE were starved (1 and 0 nodes)
// while DE led the list.
var PreferredCountries = []string{"TR", "AE", "DE", "NL", "FI", "FR", "GB", "SE", "SG", "JP", "US", "CA"}

// ExcludedCountries are exits that defeat the purpose (an Iranian exit is
// still behind the national filter).
var ExcludedCountries = map[string]bool{"IR": true}

// MaxPerExitIP limits how many entries may share one exit IP in a country so
// one box reposted on many ports cannot fill the list.
const MaxPerExitIP = 2

// SelectPerCountry keeps the best perCountry passing results per exit
// country. It first takes the best server of each transport family present
// (Reality, XHTTP, CDN, UDP, other), then fills by score. Output is grouped by
// country in feed order, best first inside each country.
func SelectPerCountry(results []Result, perCountry int) []Result {
	byCountry := map[string][]Result{}
	for _, r := range results {
		if !r.OK || r.Country == "" || ExcludedCountries[r.Country] {
			continue
		}
		byCountry[r.Country] = append(byCountry[r.Country], r)
	}
	var out []Result
	for _, cc := range CountryOrder(byCountry) {
		out = append(out, pickDiverse(byCountry[cc], perCountry)...)
	}
	return out
}

// CountryOrder returns preferred countries present first, then the rest by
// descending count, then code.
func CountryOrder(byCountry map[string][]Result) []string {
	rank := map[string]int{}
	for i, c := range PreferredCountries {
		rank[c] = i
	}
	codes := make([]string, 0, len(byCountry))
	for c := range byCountry {
		codes = append(codes, c)
	}
	sort.Slice(codes, func(i, j int) bool {
		ri, iok := rank[codes[i]]
		rj, jok := rank[codes[j]]
		switch {
		case iok && jok:
			return ri < rj
		case iok != jok:
			return iok
		case len(byCountry[codes[i]]) != len(byCountry[codes[j]]):
			return len(byCountry[codes[i]]) > len(byCountry[codes[j]])
		default:
			return codes[i] < codes[j]
		}
	})
	return codes
}

func pickDiverse(rs []Result, limit int) []Result {
	sort.SliceStable(rs, func(i, j int) bool {
		if rs[i].Score != rs[j].Score {
			return rs[i].Score > rs[j].Score
		}
		return rs[i].Endpoint < rs[j].Endpoint
	})
	picked := make([]Result, 0, limit)
	used := make([]bool, len(rs))
	perIP := map[string]int{}
	// Source diversity (wave 2.5.0): at most half of one country's slots
	// may come from a single upstream collector, so the published feed
	// never depends on one source per country. Seed/unknown-source
	// results are exempt.
	perSource := map[string]int{}
	perSourceCap := max(2, (limit+1)/2)
	// Protocol/operator share caps (wave 2.5.0 live-feed finding): at
	// most half of one country's slots may be one transport, and at
	// most maxPerIdentity slots may share one credential/operator, so
	// half the feed can never be a single operator again (the ss
	// identity hole let 91 nodes share one credential).
	perTransport := map[string]int{}
	perTransportCap := max(2, (limit+1)/2)
	perIdentity := map[string]int{}
	take := func(i int) bool {
		if used[i] || len(picked) >= limit || (rs[i].ExitIP != "" && perIP[rs[i].ExitIP] >= MaxPerExitIP) {
			return false
		}
		if src := rs[i].Node.Source; src != "" && perSource[src] >= perSourceCap {
			return false
		}
		if perTransport[rs[i].Transport] >= perTransportCap {
			return false
		}
		if id := IdentityKey(rs[i].Node); id != "" && perIdentity[id] >= maxPerIdentity {
			return false
		}
		used[i] = true
		perIP[rs[i].ExitIP]++
		perTransport[rs[i].Transport]++
		if src := rs[i].Node.Source; src != "" {
			perSource[src]++
		}
		if id := IdentityKey(rs[i].Node); id != "" {
			perIdentity[id]++
		}
		picked = append(picked, rs[i])
		return true
	}
	seenFamily := map[string]bool{}
	for i := range rs {
		f := Family(rs[i].Transport)
		if !seenFamily[f] && take(i) {
			seenFamily[f] = true
		}
	}
	for i := range rs {
		take(i)
	}
	sort.SliceStable(picked, func(i, j int) bool { return picked[i].Score > picked[j].Score })
	return picked
}

// FlagEmoji renders an ISO 3166-1 alpha-2 code as a flag emoji.
func FlagEmoji(cc string) string {
	cc = strings.ToUpper(cc)
	if len(cc) != 2 || cc[0] < 'A' || cc[0] > 'Z' || cc[1] < 'A' || cc[1] > 'Z' {
		return ""
	}
	return string([]rune{rune(cc[0]-'A') + 0x1F1E6, rune(cc[1]-'A') + 0x1F1E6})
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

// CapFeedShare applies the global share caps to the final selected feed:
// no transport over 40%, no protocol over 45%, no exit country over 20%
// and no single credential/operator over maxPerIdentity of the published
// nodes (2026-12-24: tightened from "half the feed", which let
// VLESS/Reality dominate and starved TR/AE). If healthy nodes are scarce
// the feed is simply smaller and balanced; nothing is padded. Order is
// preserved (near-Iran countries first, best first inside each country),
// so TR/AE keep their share before the caps bind.
func CapFeedShare(selected []Result, limit int) []Result {
	if limit <= 0 || limit > len(selected) {
		limit = len(selected)
	}
	// Caps are shares of the selected feed, not of the size cap: the
	// 2026-12-24 live feed had 126 nodes with 90 VLESS (71%) because the
	// 45% protocol cap was computed against maxNodes=200 (cap 90) while
	// only 126 nodes were selected. CapAndFillFeed additionally
	// backfills from the passed pool so the shares hold for the
	// published output without shrinking it.
	return capFeedShareOnce(selected, limit)
}

func capFeedShareOnce(selected []Result, target int) []Result {
	return capFeedShareOnceCountry(selected, target, 0)
}

func capFeedShareOnceCountry(selected []Result, target, perCountry int) []Result {
	perTransportCap := max(2, target*2/5)
	perProtocolCap := max(2, target*9/20)
	perCountryCap := max(4, target/5)
	perTransport := map[string]int{}
	perProtocol := map[string]int{}
	perCountryCount := map[string]int{}
	perIdentity := map[string]int{}
	out := make([]Result, 0, min(target, len(selected)))
	for _, r := range selected {
		if len(out) >= target {
			break
		}
		if perTransport[r.Transport] >= perTransportCap {
			continue
		}
		if r.Node.Protocol != "" && perProtocol[r.Node.Protocol] >= perProtocolCap {
			continue
		}
		if r.Country != "" && perCountryCount[r.Country] >= perCountryCap {
			continue
		}
		if perCountry > 0 && perCountryCount[r.Country] >= perCountry {
			continue
		}
		id := IdentityKey(r.Node)
		if id != "" && perIdentity[id] >= maxPerIdentity {
			continue
		}
		perTransport[r.Transport]++
		perProtocol[r.Node.Protocol]++
		perCountryCount[r.Country]++
		if id != "" {
			perIdentity[id]++
		}
		out = append(out, r)
	}
	return out
}

// CapAndFillFeed applies CapFeedShare to the per-country selection, then
// backfills the slots the caps freed from the remaining passed pool
// (near-Iran country order first, best score first), respecting the same
// share caps and the per-country kept limit. Without backfill, enforcing
// the 45% protocol share on a VLESS-heavy selection would simply shrink
// the feed; with it, other protocols/countries that already passed the
// end-to-end test take the freed slots. Nothing untested is ever added:
// pool must contain only passed results.
func CapAndFillFeed(selected, pool []Result, limit, perCountry int) []Result {
	if limit <= 0 {
		limit = len(selected)
	}
	// Candidate order: the selection first (already country-ordered),
	// then the rest of the passed pool in the same country order.
	inSelected := map[string]bool{}
	for _, r := range selected {
		inSelected[r.Endpoint] = true
	}
	byCountry := map[string][]Result{}
	for _, r := range pool {
		if !r.OK || r.Country == "" || ExcludedCountries[r.Country] || inSelected[r.Endpoint] {
			continue
		}
		byCountry[r.Country] = append(byCountry[r.Country], r)
	}
	candidates := append([]Result{}, selected...)
	for _, cc := range CountryOrder(byCountry) {
		rs := byCountry[cc]
		sort.SliceStable(rs, func(i, j int) bool { return rs[i].Score > rs[j].Score })
		candidates = append(candidates, rs...)
	}
	// Round-robin by protocol so one protocol's block cannot fill the
	// per-country slots before diverse backfill is even considered
	// (selection order inside each protocol is preserved, TR/AE first).
	buckets := map[string][]Result{}
	var protocols []string
	for _, r := range candidates {
		if _, ok := buckets[r.Node.Protocol]; !ok {
			protocols = append(protocols, r.Node.Protocol)
		}
		buckets[r.Node.Protocol] = append(buckets[r.Node.Protocol], r)
	}
	ordered := make([]Result, 0, len(candidates))
	for i := 0; len(ordered) < len(candidates); i++ {
		for _, proto := range protocols {
			if i < len(buckets[proto]) {
				ordered = append(ordered, buckets[proto][i])
			}
		}
	}
	target := min(limit, len(ordered))
	for {
		out := capFeedShareOnceCountry(ordered, target, perCountry)
		if len(out) >= target || len(out) == 0 {
			return out
		}
		target = len(out)
	}
}
