package resilience

import (
	"net"
	"sort"
	"strings"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// TransportClass groups nodes by how well they survive filtering regimes.
type TransportClass string

const (
	ClassReality   TransportClass = "reality"    // VLESS+Reality (direct, borrowed SNI)
	ClassStealth   TransportClass = "stealth"    // ShadowTLS/AnyTLS/Naive: real-TLS cover (wave 1.2.0)
	ClassCDNClean  TransportClass = "cdn_clean"  // CDN-fronted with a scanned clean Cloudflare IP
	ClassCDN       TransportClass = "cdn"        // CDN-fronted (WS/gRPC/XHTTP/HTTPUpgrade over TLS)
	ClassTLS       TransportClass = "tls"        // plain TLS over TCP (Trojan/VLESS/VMess TLS)
	ClassUDP       TransportClass = "udp"        // Hysteria2/TUIC/QUIC/WireGuard-like
	ClassPlain     TransportClass = "plain"      // no TLS (Shadowsocks, raw TCP)
	ClassTor       TransportClass = "tor"        // Tor/Snowflake/obfs4 (lyrebird, arti)
	ClassFallback  TransportClass = "fallback"   // WARP/Psiphon style fallbacks
	ClassDNSTunnel TransportClass = "dns_tunnel" // dnstt last resort
)

// Tags set on nodes produced by this package.
const (
	TagCleanIP   = "clean-ip"
	TagCDN       = "cdn"
	TagDNSTunnel = "dns-tunnel"
)

func hasTag(n model.Node, tag string) bool {
	for _, t := range n.Tags {
		if strings.EqualFold(t, tag) {
			return true
		}
	}
	return false
}

func param(n model.Node, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(n.Params[k]); v != "" {
			return v
		}
	}
	return ""
}

func network(n model.Node) string {
	return strings.ToLower(param(n, "type", "net"))
}

func tlsEnabled(n model.Node) bool {
	sec := strings.ToLower(param(n, "security", "tls"))
	return sec == "tls" || sec == "true" || sec == "1" || strings.EqualFold(n.Protocol, "trojan")
}

// IsCDNFronted reports whether a node is (very likely) a TLS server behind a
// CDN whose edge IP can be swapped for a scanned clean IP.
func IsCDNFronted(n model.Node) bool {
	if hasTag(n, TagCDN) || hasTag(n, "cloudflare") || strings.EqualFold(param(n, "cdn"), "cloudflare") {
		return true
	}
	if strings.EqualFold(param(n, "security"), "reality") {
		return false
	}
	switch strings.ToLower(n.Protocol) {
	case "vless", "vmess", "trojan":
	default:
		return false
	}
	switch network(n) {
	case "ws", "websocket", "grpc", "xhttp", "splithttp", "httpupgrade":
	default:
		return false
	}
	if !tlsEnabled(n) {
		return false
	}
	if ip := net.ParseIP(n.Address); ip != nil {
		return InCloudflareRanges(ip)
	}
	return true
}

// ClassOf returns the transport class for a node.
func ClassOf(n model.Node) TransportClass {
	switch n.Engine {
	case model.CoreDNSTT, model.CoreSlipstream:
		return ClassDNSTunnel
	case model.CoreLyrebird, model.CoreArti, model.CoreWebTunnel, model.CoreSnowflake:
		return ClassTor
	case model.CorePsiphon, model.CoreLantern:
		return ClassFallback
	case model.CoreAmneziaWG, model.CoreMASQUE, model.CoreUsque, model.CoreConjure:
		return ClassUDP
	}
	if hasTag(n, TagDNSTunnel) {
		return ClassDNSTunnel
	}
	proto := strings.ToLower(n.Protocol)
	switch proto {
	case "hysteria2", "hy2", "tuic", "hysteria", "wireguard", "juicity",
		"amneziawg", "masque", "conjure":
		return ClassUDP
	case "shadowtls", "anytls", "naive":
		return ClassStealth
	case "dnstt", "slipstream":
		return ClassDNSTunnel
	case "webtunnel", "snowflake":
		return ClassTor
	case "warp":
		return ClassFallback
	}
	if network(n) == "quic" || network(n) == "kcp" || network(n) == "h3" {
		return ClassUDP
	}
	if strings.EqualFold(param(n, "security"), "reality") {
		return ClassReality
	}
	if hasTag(n, TagCleanIP) {
		return ClassCDNClean
	}
	if IsCDNFronted(n) {
		return ClassCDN
	}
	if tlsEnabled(n) {
		return ClassTLS
	}
	return ClassPlain
}

// classRank returns the priority of a class under a result (lower = earlier)
// and whether the class is allowed at all.
func classRank(c TransportClass, r Result) (int, bool) {
	var order []TransportClass
	switch r.Mode {
	case ModeOpen:
		order = []TransportClass{ClassReality, ClassStealth, ClassUDP, ClassCDNClean, ClassCDN, ClassTLS, ClassPlain, ClassFallback, ClassTor, ClassDNSTunnel}
	case ModeUDPBlocked:
		order = []TransportClass{ClassReality, ClassStealth, ClassCDNClean, ClassCDN, ClassTLS, ClassPlain, ClassFallback, ClassTor, ClassUDP, ClassDNSTunnel}
	case ModeWhitelist:
		order = []TransportClass{ClassCDNClean, ClassCDN, ClassStealth, ClassTor, ClassFallback, ClassDNSTunnel}
	case ModeIntranet:
		order = []TransportClass{ClassDNSTunnel}
	default: // heavy DPI and unknown
		order = []TransportClass{ClassReality, ClassStealth, ClassCDNClean, ClassCDN, ClassTLS, ClassFallback, ClassUDP, ClassPlain, ClassTor, ClassDNSTunnel}
		if r.UDPBlocked {
			order = []TransportClass{ClassReality, ClassStealth, ClassCDNClean, ClassCDN, ClassTLS, ClassFallback, ClassPlain, ClassTor, ClassUDP, ClassDNSTunnel}
		}
	}
	for i, oc := range order {
		if oc == c {
			return i, true
		}
	}
	return len(order), false
}

// OrderForMode reorders items for the detected mode with a stable sort, so the
// incoming order (Real Delay ranking today, #4's Prioritize later) is kept
// inside each transport class. In whitelist/intranet mode classes that cannot
// work are dropped; if that would leave nothing (detector wrong, or the feed has
// no matching servers) the full list is returned in class order so the user is
// never left without candidates.
func OrderForMode[T any](items []T, r Result, nodeOf func(T) model.Node) []T {
	type ranked struct {
		item    T
		rank    int
		allowed bool
	}
	rs := make([]ranked, len(items))
	allowedCount := 0
	for i, it := range items {
		rank, ok := classRank(ClassOf(nodeOf(it)), r)
		rs[i] = ranked{item: it, rank: rank, allowed: ok}
		if ok {
			allowedCount++
		}
	}
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].rank < rs[j].rank })
	strict := (r.Mode == ModeWhitelist || r.Mode == ModeIntranet) && allowedCount > 0
	out := make([]T, 0, len(rs))
	for _, x := range rs {
		if strict && !x.allowed {
			continue
		}
		out = append(out, x.item)
	}
	return out
}

// OrderNodes is OrderForMode specialised to plain nodes.
func OrderNodes(nodes []model.Node, r Result) []model.Node {
	return OrderForMode(nodes, r, func(n model.Node) model.Node { return n })
}

func isIPLiteral(s string) bool { return net.ParseIP(s) != nil }
