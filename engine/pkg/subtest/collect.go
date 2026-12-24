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
	Sources     []SourceStat `json:"sources"`
	Parsed      int          `json:"parsed"`
	Duplicates  int          `json:"duplicates"`
	Insecure    int          `json:"insecure"`
	IRDomain    int          `json:"ir_domain"`    // entry hosts on .ir TLDs
	NoTLS       int          `json:"no_tls"`       // transport has no TLS at all
	SameIdent   int          `json:"same_ident"`   // over the per-identity cap
	WeakCrypto  int          `json:"weak_crypto"`  // weak SS cipher / zero UUID / known-weak password
	PrivateHost int          `json:"private_host"` // private/reserved entry IP literal
	SameHost    int          `json:"same_host"`    // over the per-entry-host cap
	SameSource  int          `json:"same_source"`  // over the per-source candidate cap
	Unsupported int          `json:"unsupported"`
	Candidates  int          `json:"candidates"`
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
			for j := range nodes {
				nodes[j].Source = src.Repo
				nodes[j].SourceTier = src.Tier
				nodes[j].SourceCountry = src.CountryHint()
			}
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
// connects to) is under an .ir TLD, including the second-level public
// suffixes (.co.ir, .net.ir and friends). Those names are registered with
// Iran's NIC, so the entry point of a circumvention tunnel would sit under
// domestic administrative control. Raw IP literals are left alone: only the
// registry matters here, not the hosting location.
//
// Wave 2.5.0: the TLS SNI / Host header names are checked too. Aggregators
// (morpheusadam's iran bundle in the 2026-12-22 research) publish nodes
// whose entry IP is foreign but whose SNI is an .ir domain; that SNI is
// exactly what DPI sees and what domestic administration controls.
func IsIREntryDomain(n model.Node) bool {
	if isIRName(n.Address) {
		return true
	}
	for k, v := range n.Params {
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "sni", "host", "peer", "servername", "server_name":
			// Host may carry a comma-separated list (WS/gRPC fronting).
			for _, name := range strings.Split(v, ",") {
				if isIRName(name) {
					return true
				}
			}
		}
	}
	return false
}

func isIRName(raw string) bool {
	host := strings.ToLower(strings.TrimSpace(strings.Trim(raw, "[]")))
	// Strip an explicit :port (but keep bare IPv6 literals intact).
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(host, ".")
	if host == "" || net.ParseIP(host) != nil {
		return false
	}
	return host == "ir" || strings.HasSuffix(host, ".ir")
}

// IsPrivateOrReservedHost reports whether the entry address is an IP
// literal that can never be a public circumvention endpoint: private,
// loopback, link-local, multicast, unspecified, CGNAT (100.64/10) or a
// documentation range. Such entries in public lists are placeholders or
// traps that would route the client into its own LAN.
func IsPrivateOrReservedHost(n model.Node) bool {
	ip := net.ParseIP(strings.Trim(strings.TrimSpace(n.Address), "[]"))
	if ip == nil {
		return false
	}
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		switch {
		case ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127: // CGNAT
			return true
		case ip4[0] == 192 && ip4[1] == 0 && ip4[2] == 2: // TEST-NET-1
			return true
		case ip4[0] == 198 && ip4[1] == 51 && ip4[2] == 100: // TEST-NET-2
			return true
		case ip4[0] == 203 && ip4[1] == 0 && ip4[2] == 113: // TEST-NET-3
			return true
		case ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19): // benchmarking
			return true
		case ip4[0] >= 240: // reserved / broadcast
			return true
		}
	}
	return false
}

// strongSSMethods are the Shadowsocks ciphers with authenticated
// encryption. Everything else (rc4, aes-*-cfb/ofb/ctr, camellia, salsa20,
// plain chacha20, "none") is fingerprintable or unauthenticated and is
// never published (wave 2.5.0 research filter).
var strongSSMethods = map[string]bool{
	"aes-128-gcm": true, "aes-192-gcm": true, "aes-256-gcm": true,
	"chacha20-ietf-poly1305": true, "xchacha20-ietf-poly1305": true,
	"2022-blake3-aes-128-gcm": true, "2022-blake3-aes-256-gcm": true,
	"2022-blake3-chacha20-poly1305": true,
}

var knownWeakPasswords = map[string]bool{
	"password": true, "123456": true, "12345678": true, "admin": true,
	"test": true, "none": true, "changeme": true, "letmein": true,
}

// HasWeakCrypto reports credentials/ciphers that must never be published:
// a non-AEAD Shadowsocks method, the all-zero UUID (a placeholder every
// scanner knows), or a known-weak shared password.
func HasWeakCrypto(n model.Node) bool {
	if strings.EqualFold(strings.TrimSpace(n.Protocol), "shadowsocks") {
		method := strings.ToLower(strings.TrimSpace(n.Params["method"]))
		if method != "" && !strongSSMethods[method] {
			return true
		}
	}
	for k, v := range n.Params {
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "uuid", "id":
			if strings.Trim(strings.ReplaceAll(strings.TrimSpace(v), "-", ""), "0") == "" && strings.TrimSpace(v) != "" {
				return true
			}
		case "password":
			if knownWeakPasswords[strings.ToLower(strings.TrimSpace(v))] {
				return true
			}
		}
	}
	return false
}

// HasNoTLS reports whether the node carries its proxy handshake in clear
// text, so DPI can fingerprint it on sight.
//
// The decision is made from the URI parameters rather than from Transport(),
// because Transport() returns the same "xhttp" string for an XHTTP node with
// TLS and one without, which let clear-text XHTTP through. Shadowsocks,
// Hysteria2 and TUIC encrypt at the protocol layer and are never flagged;
// Trojan is TLS by definition unless it explicitly says otherwise.
func HasNoTLS(n model.Node) bool {
	proto := strings.ToLower(strings.TrimSpace(n.Protocol))
	switch proto {
	case "shadowsocks", "hysteria2", "tuic",
		// Wave 1.2.0: encrypted at the protocol layer or TLS by definition.
		"amneziawg", "wireguard", "masque", "naive", "shadowtls", "anytls",
		"dnstt", "slipstream", "webtunnel", "snowflake", "conjure", "byedpi":
		return false
	}
	switch strings.ToLower(strings.TrimSpace(n.Params["security"])) {
	case "tls", "reality", "xtls":
		return false
	case "none":
		return true
	}
	// vmess carries the flag in "tls" instead of "security".
	if strings.EqualFold(strings.TrimSpace(n.Params["tls"]), "tls") {
		return false
	}
	return proto != "trojan"
}

// IdentityKey returns a stable fingerprint of the credential a node hands to
// its server, so the feed can stop one operator from occupying most of the
// list. Two signals are used:
//
//   - the user identity (vless/vmess/tuic UUID, trojan/hysteria2 password);
//   - the Reality public key ("pbk"), which belongs to the server's private
//     key and is therefore shared by every host of the same operator.
//
// The Reality key is checked first: in the current feed one pbk appears on
// hosts that carry different UUIDs, so keying only on the UUID would miss it.
// An empty string means "no identity found", and the node is never capped.
func IdentityKey(n model.Node) string {
	get := func(keys ...string) string {
		for _, k := range keys {
			if v := strings.TrimSpace(n.Params[k]); v != "" {
				return v
			}
		}
		return ""
	}
	if pbk := get("pbk", "public-key", "publickey"); pbk != "" {
		return "pbk:" + pbk
	}
	switch strings.ToLower(n.Protocol) {
	case "vless", "vmess", "tuic":
		if id := get("uuid", "id"); id != "" {
			return "uuid:" + strings.ToLower(id)
		}
	case "trojan", "hysteria2", "shadowtls", "anytls", "naive", "masque":
		if pw := get("password"); pw != "" {
			return "pw:" + pw
		}
	case "shadowsocks", "ss":
		// Wave 2.5.0 live-feed finding: 91 of 103 published
		// shadowsocks nodes shared ONE credential because this case
		// was missing, so the per-identity cap never applied to ss
		// and one operator was half the feed. Method is part of the
		// identity: same password under another cipher is a
		// different server configuration.
		if pw := get("password"); pw != "" {
			return "ss:" + strings.ToLower(get("method")) + ":" + pw
		}
	case "amneziawg", "wireguard":
		if pub := get("publickey", "public_key"); pub != "" {
			return "wgpub:" + pub
		}
	case "dnstt", "slipstream":
		if d := get("domain"); d != "" {
			return "dnsdomain:" + strings.ToLower(d)
		}
	}
	return ""
}

// adMarkers are substrings left behind by the Telegram channels that
// republish these configs. Collectors already strip them from the display
// name, but they also sit inside query values such as "host" and "path",
// where they leak the channel name into every request the client makes.
//
// Only strings that cannot plausibly belong to a working config are listed:
// "join" and "channel" were tried and removed, because they also appear in
// legitimate paths ("/joinus") and gRPC service names.
var adMarkers = []string{"telegram", "t.me", "@", "تلگرام", "کانال"}

// protectedParams never have advertising stripped from them: an "@" inside a
// password is legitimate, and rewriting a Reality key breaks the handshake.
var protectedParams = map[string]bool{
	"uuid": true, "id": true, "password": true, "pbk": true, "sid": true,
	"public-key": true, "publickey": true, "method": true, "spx": true,
	// Wave 1.2.0 credentials/keys that ad-stripping must never touch.
	"privatekey": true, "private_key": true, "presharedkey": true,
	"pubkey": true, "inner_password": true, "inner_method": true,
	"ech_config": true, "fingerprint": true, "registrar": true,
}

// CleanAdParams removes advertising text from URI parameter values. A value
// that is nothing but an advertisement is dropped; one that merely carries a
// trailing banner (for example "/path/?Telegram---PLANB_NET") keeps the part
// before the banner.
//
// This cleans the parsed representation only. The feed publishes RawURI, so
// SanitizeURI must be applied to that string as well.
func CleanAdParams(n model.Node) model.Node {
	if len(n.Params) == 0 {
		return n
	}
	cleaned := make(map[string]string, len(n.Params))
	for k, v := range n.Params {
		if protectedParams[k] {
			cleaned[k] = v
			continue
		}
		cleaned[k] = stripAdText(v)
	}
	n.Params = cleaned
	return n
}

func stripAdText(v string) string {
	lower := strings.ToLower(v)
	cut := -1
	for _, m := range adMarkers {
		if i := strings.Index(lower, m); i >= 0 && (cut < 0 || i < cut) {
			cut = i
		}
	}
	if cut < 0 {
		return v
	}
	// Keep the functional prefix (a real path or host) and drop the banner.
	// "/" stays in place: trimming it would move "/?Telegram---X" from the
	// server's root to an empty path.
	return strings.TrimRight(v[:cut], "-_?&= ")
}

var supportedProtocols = map[string]bool{
	"vless": true, "vmess": true, "trojan": true, "shadowsocks": true, "hysteria2": true, "tuic": true,
	// Wave 1.2.0 protocol wave. The tester still rejects what it cannot
	// really measure (sidecar transports) instead of publishing untested.
	"amneziawg": true, "wireguard": true, "masque": true, "naive": true,
	"shadowtls": true, "anytls": true, "byedpi": true, "dnstt": true,
	"slipstream": true, "webtunnel": true, "snowflake": true, "conjure": true,
}

// maxPerIdentity caps how many servers may share one IdentityKey. A single
// credential spread over many hosts means one operator sees that share of all
// user traffic; two keeps the operator represented without letting them crowd
// out unrelated ones. MaxPerExitIP in score.go does the same job for exits,
// but cannot catch an operator who fronts many different exit addresses.
const maxPerIdentity = 2

// maxPerEntryHost caps nodes sharing one entry host/IP (wave 2.5.0): one
// box reposted on many ports must not fill the candidate pool. The exit
// side has MaxPerExitIP in score.go; this is the entry-side twin and the
// closest ASN proxy available without a GeoIP/ASN database in the feed
// pipeline (identity + source caps cover the operator dimension).
const maxPerEntryHost = 5

// Prepare dedupes, drops insecure-TLS, .ir-entry, clear-text and unsupported
// nodes, caps how many servers share one credential, strips advertising from
// the remaining parameters, then caps the pool at maxCandidates by taking
// nodes round-robin across transport families so a cap never wipes out a whole
// family (e.g. all Reality or all UDP).
func Prepare(nodes []model.Node, maxCandidates int) ([]model.Node, CollectStats) {
	var st CollectStats
	st.Parsed = len(nodes)
	// Near-Iran country-file nodes first (2026-12-24: TR/AE files parsed
	// 925 nodes but only ~42 TR/AE-flagged ones survived the full pool,
	// because dedupe and the identity/host caps are first-come and the
	// same endpoints arrive earlier from mixed sources). Stable-sort by
	// preferred-country hint (source file claim, then flag region) so
	// TR/AE candidates win dedupe/caps and are never evicted by the
	// candidate cap. Seed nodes (no source) keep their head position.
	nodeRank := func(n model.Node) int {
		if n.Source == "" {
			return -1
		}
		// Only the two near-Iran countries get pool priority; every
		// other source keeps its listed order.
		for _, cc := range []string{n.SourceCountry, n.Region} {
			switch cc {
			case "TR":
				return 0
			case "AE":
				return 1
			}
		}
		return 2
	}
	sort.SliceStable(nodes, func(i, j int) bool { return nodeRank(nodes[i]) < nodeRank(nodes[j]) })
	nodes, st.Duplicates = Dedupe(nodes)
	identCount := make(map[string]int, len(nodes))
	hostCount := make(map[string]int, len(nodes))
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
		if HasWeakCrypto(n) {
			st.WeakCrypto++
			continue
		}
		if IsPrivateOrReservedHost(n) {
			st.PrivateHost++
			continue
		}
		hostKey := strings.ToLower(strings.Trim(strings.TrimSpace(n.Address), "[]"))
		if hostKey != "" {
			if hostCount[hostKey] >= maxPerEntryHost {
				st.SameHost++
				continue
			}
			hostCount[hostKey]++
		}
		if id := IdentityKey(n); id != "" {
			if identCount[id] >= maxPerIdentity {
				st.SameIdent++
				continue
			}
			identCount[id]++
		}
		kept = append(kept, CleanAdParams(n))
	}
	if maxCandidates > 0 && len(kept) > maxCandidates {
		// Source diversity (wave 2.5.0): no single upstream collector may
		// occupy more than a quarter of the tested pool, so one poisoned
		// or dying source cannot crowd out the rest. Primary sources are
		// listed first, so their nodes survive the cap first. Seed nodes
		// (Source == "") are exempt: they already proved themselves.
		perSourceCap := max(50, maxCandidates/4)
		srcCount := make(map[string]int)
		capped := kept[:0]
		for _, n := range kept {
			if n.Source != "" {
				if srcCount[n.Source] >= perSourceCap {
					st.SameSource++
					continue
				}
				srcCount[n.Source]++
			}
			capped = append(capped, n)
		}
		kept = capped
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
	case "hysteria2", "tuic", "shadowsocks",
		"amneziawg", "wireguard", "masque", "naive", "shadowtls", "anytls",
		"byedpi", "dnstt", "slipstream", "webtunnel", "snowflake", "conjure":
		return proto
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
	case "shadowtls", "anytls", "naive":
		return "stealth"
	case "hysteria2", "tuic", "amneziawg", "masque", "wireguard", "conjure":
		return "udp"
	case "dnstt", "slipstream":
		return "dns"
	case "webtunnel", "snowflake":
		return "tor"
	default:
		return "other"
	}
}

// IsUDP reports transports that run over QUIC/UDP or DNS (no TCP pre-check).
func IsUDP(transport string) bool {
	switch transport {
	case "hysteria2", "tuic", "amneziawg", "masque", "wireguard", "conjure",
		"dnstt", "slipstream":
		return true
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
