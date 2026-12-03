package subtest

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/parser"
)

// MaxSourceBytes caps one downloaded subscription file.
const MaxSourceBytes = 8 << 20

// SourceStat reports what one source contributed.
type SourceStat struct {
	Source
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Parsed int    `json:"parsed"`
}

// CollectStats summarizes the fetch/parse/filter stages.
type CollectStats struct {
	Sources        []SourceStat `json:"sources"`
	Parsed         int          `json:"parsed"`
	Duplicates     int          `json:"duplicates"`
	Insecure       int          `json:"insecure"`
	IRDomain       int          `json:"ir_domain"` // entry hosts on .ir TLDs
	NoTLS          int          `json:"no_tls"`    // transport has no TLS at all
	Unsupported    int          `json:"unsupported"`
	Candidates     int          `json:"candidates"`
}

// Fetch downloads every source in parallel and parses each one with the
// engine's own URI parser (plain or base64 subscription text).
func Fetch(ctx context.Context, client *http.Client, sources []Source) ([]model.Node, []SourceStat) {
	stats := make([]SourceStat, len(sources))
	parsed := make([][]model.Node, len(sources))
	var wg sync.WaitGroup
	for i, src := range sources {
		wg.Add(1)
		go func(i int, src Source) {
			defer wg.Done()
			stats[i].Source = src
			body, err := fetchOne(ctx, client, src.URL)
			if err != nil {
				stats[i].Error = err.Error()
				return
			}
			nodes := parser.ParseSubscriptionText(body)
			stats[i].OK = true
			stats[i].Parsed = len(nodes)
			parsed[i] = nodes
		}(i, src)
	}
	wg.Wait()
	var all []model.Node
	for _, p := range parsed {
		all = append(all, p...)
	}
	return all, stats
}

func fetchOne(ctx context.Context, client *http.Client, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxSourceBytes))
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// EndpointKey identifies a server endpoint independent of its display name
// and transport options: protocol, lowercase host and port.
func EndpointKey(n model.Node) string {
	return strings.ToLower(n.Protocol) + "://" + net.JoinHostPort(strings.ToLower(strings.Trim(n.Address, "[]")), strconv.Itoa(n.Port))
}

// Dedupe keeps the first node per EndpointKey and returns how many were
// dropped. Collectors repost the same server under many names.
func Dedupe(nodes []model.Node) ([]model.Node, int) {
	seen := make(map[string]struct{}, len(nodes))
	out := make([]model.Node, 0, len(nodes))
	for _, n := range nodes {
		k := EndpointKey(n)
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, n)
	}
	return out, len(nodes) - len(out)
}

// IsInsecureTLS reports whether the node disables certificate verification
// (insecure / allowInsecure / skip-cert-verify truthy, keys matched
// case-insensitively). Matches the feed policy of PR #2: such servers can be
// impersonated by anyone on the path and are never published.
func IsInsecureTLS(n model.Node) bool {
	for k, v := range n.Params {
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "insecure", "allowinsecure", "allow_insecure", "skip-cert-verify", "skip_cert_verify", "skipcertverify":
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "1", "true", "yes", "on":
				return true
			}
		}
	}
	return false
}

// IsIREntryDomain reports whether the entry host (the address the client
// connects to) is under an .ir TLD. These are domains registered with
// Iran's NIC, so the entry point is under domestic control, which is
// inappropriate for a censorship-circumvention tool.
func IsIREntryDomain(n model.Node) bool {
	host := strings.ToLower(strings.Trim(n.Address, "[]"))
	// Raw IPs are fine; only domain names are checked.
	if net.ParseIP(host) != nil {
		return false
	}
	return strings.HasSuffix(host, ".ir")
}

// HasNoTLS reports whether the node's transport provides no encryption at all.
// Transport() returns "tcp" or bare "ws"/"grpc"/"httpupgrade" (without -tls)
// for unencrypted channels; shadowsocks has its own cipher so it passes.
func HasNoTLS(n model.Node) bool {
	t := Transport(n)
	switch t {
	case "tcp", "ws", "grpc", "httpupgrade":
		return true
	}
	return false
}

// UUIDKey extracts the UUID from a VLESS/VMESS/TUIC node so the feed can
// limit the number of servers sharing the same user identity, which would
// indicate the same operator.
func UUIDKey(n model.Node) string {
	proto := strings.ToLower(n.Protocol)
	switch proto {
	case "vless", "vmess", "tuic":
		// Address is host:port; UUID is in the userinfo of the original URI.
		// The parser stores it in n.UserID if present, otherwise n.Password.
		if n.UserID != "" {
			return strings.ToLower(n.UserID)
		}
		if n.Password != "" {
			return strings.ToLower(n.Password)
		}
	}
	return ""
}

var supportedProtocols = map[string]bool{
	"vless": true, "vmess": true, "trojan": true, "shadowsocks": true, "hysteria2": true, "tuic": true,
}

// Prepare dedupes, drops insecure-TLS, .ir-entry, no-TLS and unsupported
// nodes, limits UUID repetition, then caps the pool at maxCandidates by
// taking nodes round-robin across transport families so a cap never wipes out
// a whole family (e.g. all Reality or all UDP).
//
// UUID diversity: at most maxPerUUID nodes from any single UUID are kept.
// A UUID appearing on many servers strongly suggests a single operator; we
// keep at most 2 to give that operator some representation while preventing
// them from crowding out unrelated operators.
const maxPerUUID = 2

func Prepare(nodes []model.Node, maxCandidates int) ([]model.Node, CollectStats) {
	var st CollectStats
	st.Parsed = len(nodes)
	nodes, st.Duplicates = Dedupe(nodes)
	uuidCount := map[string]int{}
	kept := make([]model.Node, 0, len(nodes))
	for _, n := range nodes {
		if !supportedProtocols[strings.ToLower(n.Protocol)] {
			st.Unsupported++
			continue
		}
		if IsInsecureTLS(n) {
			st.Insecure++
			continue
		}
		if IsIREntryDomain(n) {
			st.IRDomain++
			continue
		}
		if HasNoTLS(n) {
			st.NoTLS++
			continue
		}
		if uid := UUIDKey(n); uid != "" {
			uuidCount[uid]++
			if uuidCount[uid] > maxPerUUID {
				continue
			}
		}
		kept = append(kept, n)
	}
	if maxCandidates > 0 && len(kept) > maxCandidates {
		kept = roundRobinByFamily(kept, maxCandidates)
	}
	st.Candidates = len(kept)
	return kept, st
}

func roundRobinByFamily(nodes []model.Node, limit int) []model.Node {
	buckets := map[string][]model.Node{}
	for _, n := range nodes {
		f := Family(Transport(n))
		buckets[f] = append(buckets[f], n)
	}
	families := make([]string, 0, len(buckets))
	for f := range buckets {
		families = append(families, f)
	}
	sort.Strings(families)
	out := make([]model.Node, 0, limit)
	for i := 0; len(out) < limit; i++ {
		progressed := false
		for _, f := range families {
			if i < len(buckets[f]) && len(out) < limit {
				out = append(out, buckets[f][i])
				progressed = true
			}
		}
		if !progressed {
			break
		}
	}
	return out
}

// Transport classifies a node by its anti-censorship profile.
func Transport(n model.Node) string {
	p := n.Params
	proto := strings.ToLower(n.Protocol)
	switch proto {
	case "hysteria2":
		return "hysteria2"
	case "tuic":
		return "tuic"
	case "shadowsocks":
		return "shadowsocks"
	}
	network := strings.ToLower(firstNonEmpty(p["type"], p["net"]))
	security := strings.ToLower(p["security"])
	tls := security == "tls" || strings.EqualFold(p["tls"], "tls") || (proto == "trojan" && security != "none" && security != "reality")
	switch {
	case network == "xhttp" || network == "splithttp":
		if security == "reality" {
			return "xhttp-reality"
		}
		return "xhttp"
	case security == "reality":
		return "reality"
	case network == "ws" || network == "websocket" || network == "grpc" || network == "httpupgrade":
		name := network
		if name == "websocket" {
			name = "ws"
		}
		if tls {
			return name + "-tls"
		}
		return name
	case tls:
		return "tcp-tls"
	default:
		return "tcp"
	}
}

// Family groups transports for per-country diversity.
func Family(transport string) string {
	switch transport {
	case "reality":
		return "reality"
	case "xhttp", "xhttp-reality":
		return "xhttp"
	case "ws-tls", "grpc-tls", "httpupgrade-tls":
		return "cdn"
	case "hysteria2", "tuic":
		return "udp"
	default:
		return "other"
	}
}

// IsUDP reports transports that run over QUIC/UDP (no TCP pre-check).
func IsUDP(transport string) bool { return transport == "hysteria2" || transport == "tuic" }

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
