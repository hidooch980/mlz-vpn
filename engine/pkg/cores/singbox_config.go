package cores

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/routing"
)

// SingBoxBuildOptions controls the unified sing-box master configuration.
type SingBoxBuildOptions struct {
	TunnelMode       model.TunnelMode
	LocalMixedPort   int
	EnableLANShare   bool
	LANSharePort     int
	LANUsername      string
	LANPassword      string
	ClashAPIPort     int
	ClashSecret      string
	RuleSetDir       string
	UpstreamSocks    string
	UpstreamUser     string
	UpstreamPassword string
	PrimaryNode      model.Node
	AutoInterface    bool
	Android          bool
	TUNMTU           int
	// WARP, when set, replaces the proxy outbound with a Cloudflare WARP
	// WireGuard endpoint (emergency fallback when no feed server works).
	WARP *WARPProfile
	// SecondaryNode + Multipath (wave 1.2.0): two sing-box servers are kept
	// up together behind a urltest group tagged proxy-out. sing-box probes
	// both paths and moves new connections to the healthier one without
	// interrupting existing connections; it is failover, not packet bonding.
	SecondaryNode *model.Node
	Multipath     bool
	// DialerSocks chains the proxy outbound's own dial through a local
	// SOCKS5 desync sidecar (ByeDPI): the ClientHello is fragmented on the
	// way to the proxy server instead of replacing the proxy.
	DialerSocks    string
	DialerUser     string
	DialerPassword string
	// PreferDoQ makes encrypted DNS-over-QUIC the final resolver instead of
	// DoH (both are always configured; see routing.BuildIranSplitDNSOptions).
	PreferDoQ bool
	// SplitTunnel (wave 1.3.0) is the per-app routing choice; the zero
	// value is off, so existing callers keep the pre-1.3.0 behaviour.
	SplitTunnel routing.SplitTunnelConfig
	// BankingDirect (wave 1.3.0 banking profile) forces domestic
	// banking/payment domains direct while everything else tunnels.
	BankingDirect bool
	// BlockAds (competitor-gap wave) rejects known ad/tracker/malware
	// domains at DNS and route level, plus the optional local adblock
	// rule-set files when present in RuleSetDir. The orchestrator owns
	// the user setting and its default (on, persisted opt-out — see
	// routing/adblock.go for the reasoning); the zero value here is off
	// so direct callers/tests opt in explicitly.
	BlockAds bool
	// MultihopNode (competitor-gap wave) is the exit (second) hop of a
	// real two-hop chain: traffic dials PrimaryNode first, then exits
	// through MultihopNode, whose outbound detours through the entry.
	// Mutually exclusive with WARP, UpstreamSocks and Multipath;
	// WireGuard/AmneziaWG hops are rejected with a clear error.
	MultihopNode *model.Node
	// StreamingProfile forces known streaming domains through the
	// tunnel (DNS + route) for a consistent geo-unblock exit.
	StreamingProfile bool
	// P2PProfile routes BitTorrent + UDP through the tunnel and lifts
	// the TUN UDP/443 QUIC reject so DHT/uTP/trackers work.
	P2PProfile bool
}

// tunAddresses are always dual-stack: with only an IPv4 address the desktop
// TUN installs no IPv6 default route, so IPv6 traffic on dual-stack networks
// bypasses the tunnel (leak). With both, IPv6 is captured and either proxied
// or fails inside the tunnel; it never goes out directly.
var tunAddresses = []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"}

// BuildSingBoxConfig produces a full sing-box 1.12+ JSON configuration where sing-box
// owns TUN/Proxy inbounds, Split-DNS, .ir direct routing, LAN sharing, and Clash stats API.
func BuildSingBoxConfig(opts SingBoxBuildOptions) ([]byte, error) {
	if runtime.GOOS == "android" {
		opts.Android = true
	}
	if opts.LocalMixedPort == 0 {
		opts.LocalMixedPort = 10809
	}
	if opts.LANSharePort == 0 {
		opts.LANSharePort = 10808
	}
	if opts.TUNMTU == 0 {
		opts.TUNMTU = 1360
	}

	if err := validateSingBoxOptions(opts); err != nil {
		return nil, err
	}

	proxyTag := "proxy-out"
	inbounds := []map[string]any{
		{
			"type":        "mixed",
			"tag":         "mixed-local",
			"listen":      "127.0.0.1",
			"listen_port": opts.LocalMixedPort,
		},
	}

	if opts.TunnelMode == model.TunnelModeTUN {
		tun := map[string]any{
			"type":    "tun",
			"tag":     "tun-in",
			"address": tunAddresses,
			"mtu":     opts.TUNMTU,
			"stack":   "mixed",
		}
		if opts.Android {
			tun["auto_route"] = false
			tun["strict_route"] = false
			tun["stack"] = "gvisor"
			tun["dns_mode"] = "hijack"
		} else {
			tun["interface_name"] = "mlz0"
			tun["auto_route"] = true
			tun["strict_route"] = true
		}
		inbounds = append(inbounds, tun)
	}

	if opts.EnableLANShare {
		lanInbound := map[string]any{
			"type":        "mixed",
			"tag":         "mixed-lan",
			"listen":      "0.0.0.0",
			"listen_port": opts.LANSharePort,
		}
		if opts.LANUsername != "" && opts.LANPassword != "" {
			lanInbound["users"] = []map[string]string{
				{
					"username": opts.LANUsername,
					"password": opts.LANPassword,
				},
			}
		}
		inbounds = append(inbounds, lanInbound)
	}

	outbounds := make([]map[string]any, 0, 4)
	var endpoints []map[string]any
	switch {
	case opts.WARP != nil:
		warp, err := buildWARPEndpoint(proxyTag, *opts.WARP)
		if err != nil {
			return nil, err
		}
		endpoints = append(endpoints, warp)
	case opts.MultihopNode != nil:
		obs, err := buildMultihopOutbounds(proxyTag, opts)
		if err != nil {
			return nil, err
		}
		outbounds = append(outbounds, obs...)
	case opts.UpstreamSocks == "" && strings.EqualFold(opts.PrimaryNode.Protocol, "wireguard"):
		ep, err := buildWireGuardEndpoint(proxyTag, opts.PrimaryNode)
		if err != nil {
			return nil, err
		}
		endpoints = append(endpoints, ep)
	case opts.Multipath && opts.SecondaryNode != nil && opts.UpstreamSocks == "":
		obs, err := buildMultipathOutbounds(proxyTag, opts)
		if err != nil {
			return nil, err
		}
		outbounds = append(outbounds, obs...)
	default:
		obs, err := buildSingBoxOutbounds(proxyTag, opts)
		if err != nil {
			return nil, err
		}
		outbounds = append(outbounds, obs...)
	}
	if opts.DialerSocks != "" && len(outbounds) > 0 {
		dialer, err := buildSocksOutbound("dpi-dialer-out", opts.DialerSocks, opts.DialerUser, opts.DialerPassword)
		if err != nil {
			return nil, err
		}
		for _, ob := range outbounds {
			// Chain every real proxy path through the desync dialer; the
			// urltest group and inner ShadowTLS detour keep their own tags.
			if ob["type"] != "urltest" && ob["detour"] == nil {
				ob["detour"] = "dpi-dialer-out"
			}
		}
		outbounds = append(outbounds, dialer)
	}
	outbounds = append(outbounds, map[string]any{"type": "direct", "tag": "direct", "domain_resolver": "dns-iran-direct"})

	available := availableRuleSets(opts.RuleSetDir)
	ruleSets := make([]map[string]any, 0, 4)
	if available["geosite-ir"] {
		ruleSets = append(ruleSets, localRuleSet("geosite-ir", opts.RuleSetDir, "geosite-ir.srs"))
	}
	if available["geoip-ir"] {
		ruleSets = append(ruleSets, localRuleSet("geoip-ir", opts.RuleSetDir, "geoip-ir.srs"))
	}
	// Optional adblock rule-sets: referenced only when the file is
	// actually shipped in the rule-set directory; never downloaded.
	adBlockRuleSets := []string{}
	if opts.BlockAds {
		for _, tag := range routing.AdBlockRuleSetTags {
			if available[tag] {
				ruleSets = append(ruleSets, localRuleSet(tag, opts.RuleSetDir, tag+".srs"))
				adBlockRuleSets = append(adBlockRuleSets, tag)
			}
		}
	}

	dnsConfig := routing.BuildIranSplitDNSOptions(proxyTag, routing.SplitDNSOptions{PreferDoQ: opts.PreferDoQ})
	dnsConfig.Rules = filterDNSRules(dnsConfig.Rules, available)
	// Wave 1.3.0: banking domains resolve domestically, and split-tunnel
	// apps resolve consistently with their routing choice. Both rules go
	// first so they win over the geosite rule.
	if opts.BankingDirect {
		dnsConfig.Rules = append([]routing.DNSRule{routing.BankingDNSRule()}, dnsConfig.Rules...)
	}
	if rule, ok := routing.SplitDNSRule(opts.SplitTunnel, opts.Android); ok {
		dnsConfig.Rules = append([]routing.DNSRule{rule}, dnsConfig.Rules...)
	}
	// Competitor-gap profiles: streaming/tracker names resolve inside
	// the tunnel; ad/malware reject wins over every other DNS rule.
	if opts.P2PProfile {
		dnsConfig.Rules = append([]routing.DNSRule{routing.P2PDNSRule()}, dnsConfig.Rules...)
	}
	if opts.StreamingProfile {
		dnsConfig.Rules = append([]routing.DNSRule{routing.StreamingDNSRule()}, dnsConfig.Rules...)
	}
	if opts.BlockAds {
		dnsConfig.Rules = append(routing.AdBlockDNSRules(adBlockRuleSets), dnsConfig.Rules...)
	}

	routeRules := make([]any, 0, 8)
	if opts.TunnelMode == model.TunnelModeTUN && !opts.P2PProfile {
		// Many public upstreams carry TCP but silently drop UDP/443. If QUIC is
		// allowed through TUN, Chrome/Edge latch onto it and show ERR_QUIC_*
		// without falling back. Reject QUIC on the tunnel inbound so browsers
		// immediately use TCP; the mixed proxy inbound keeps QUIC for clients
		// that can use it. The P2P profile lifts this reject: DHT/uTP and
		// UDP trackers need UDP through the tunnel (routing.P2PRouteRules).
		routeRules = append(routeRules, map[string]any{
			"action":  "reject",
			"inbound": []string{"tun-in"},
			"network": []string{"udp"},
			"port":    []int{443},
		})
	}
	// Wave 1.3.0 split tunneling + banking profile. IranRouteRules ends
	// with an unconditional proxy rule; when the split/banking rules need
	// to decide after it (only-mode final=direct, banking direct), that
	// trailing rule is dropped and route.final carries the decision.
	splitPre, splitPost, routeFinal := routing.SplitRules(opts.SplitTunnel, proxyTag, opts.Android)
	iranRules := filterRouteRules(routing.BuildIranRouteRules(proxyTag), available)
	if len(splitPost) > 0 || opts.BankingDirect {
		if n := len(iranRules); n > 0 && iranRules[n-1].Outbound == proxyTag &&
			len(iranRules[n-1].DomainSuffix) == 0 && len(iranRules[n-1].RuleSet) == 0 {
			iranRules = iranRules[:n-1]
		}
	}
	for _, rule := range splitPre {
		routeRules = append(routeRules, rule)
	}
	// Competitor-gap profiles decide before the Iran direct rules so
	// streaming/tracker/UDP traffic can never fall direct.
	if opts.StreamingProfile {
		routeRules = append(routeRules, routing.StreamingRouteRule(proxyTag))
	}
	if opts.P2PProfile {
		for _, rule := range routing.P2PRouteRules(proxyTag) {
			routeRules = append(routeRules, rule)
		}
	}
	for i, rule := range iranRules {
		routeRules = append(routeRules, rule)
		// Ad/malware route reject goes right after sniff + hijack-dns
		// (the first iran rules) so SNI/domain matching has run, but
		// before any direct/proxy decision.
		if opts.BlockAds && rule.Action == "hijack-dns" &&
			(i+1 >= len(iranRules) || iranRules[i+1].Action != "hijack-dns") {
			for _, block := range routing.AdBlockRouteRules(adBlockRuleSets) {
				routeRules = append(routeRules, block)
			}
		}
	}
	if opts.BankingDirect {
		routeRules = append(routeRules, routing.BankingRouteRule())
	}
	for _, rule := range splitPost {
		routeRules = append(routeRules, rule)
	}
	route := map[string]any{
		"final":                   routeFinal,
		"rule_set":                ruleSets,
		"rules":                   routeRules,
		"default_domain_resolver": map[string]any{"server": "dns-remote", "strategy": "prefer_ipv4"},
	}
	if opts.Android {
		route["auto_detect_interface"] = false
	} else {
		route["auto_detect_interface"] = opts.AutoInterface
	}

	experimental := map[string]any{}
	if opts.ClashAPIPort > 0 {
		experimental["clash_api"] = map[string]any{
			"external_controller": fmt.Sprintf("127.0.0.1:%d", opts.ClashAPIPort),
			"secret":              opts.ClashSecret,
			"default_mode":        "rule",
		}
	}

	cfg := map[string]any{
		"log":          map[string]any{"level": "warn", "timestamp": true},
		"dns":          dnsConfig,
		"inbounds":     inbounds,
		"outbounds":    outbounds,
		"route":        route,
		"experimental": experimental,
	}
	if len(endpoints) > 0 {
		cfg["endpoints"] = endpoints
	}

	return json.MarshalIndent(cfg, "", "  ")
}

// BuildSingBoxLockdownConfig produces the kill-switch configuration used on
// desktop when the TUN core dies unexpectedly: the same dual-stack TUN with
// auto_route + strict_route stays up, LAN/private destinations stay reachable,
// and every other connection and DNS query is rejected, so nothing leaks onto
// the physical interface until the user disconnects or reconnects.
func BuildSingBoxLockdownConfig(mtu int) ([]byte, error) {
	if mtu == 0 {
		mtu = 1360
	}
	cfg := map[string]any{
		"log": map[string]any{"level": "warn", "timestamp": true},
		"inbounds": []map[string]any{{
			"type":           "tun",
			"tag":            "tun-in",
			"interface_name": "mlz0",
			"address":        tunAddresses,
			"mtu":            mtu,
			"stack":          "mixed",
			"auto_route":     true,
			"strict_route":   true,
		}},
		"outbounds": []map[string]any{
			{"type": "direct", "tag": "direct"},
		},
		"route": map[string]any{
			"auto_detect_interface": true,
			"final":                 "direct",
			"rules": []map[string]any{
				{"ip_is_private": true, "outbound": "direct"},
				// Unconditional reject: TCP, UDP (including DNS) and ICMP.
				{"action": "reject"},
			},
		},
	}
	return json.MarshalIndent(cfg, "", "  ")
}

func buildSocksOutbound(tag, addr, user, pass string) (map[string]any, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("invalid socks address %q: %w", addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, err
	}
	ob := map[string]any{
		"type":        "socks",
		"tag":         tag,
		"server":      host,
		"server_port": port,
		"version":     "5",
	}
	if user != "" {
		ob["username"] = user
		ob["password"] = pass
	}
	return ob, nil
}

// buildSingBoxOutbounds returns the proxy outbound(s): one normally, two for
// ShadowTLS with an inner Shadowsocks outbound detouring through it.
func buildSingBoxOutbounds(tag string, opts SingBoxBuildOptions) ([]map[string]any, error) {
	if opts.UpstreamSocks != "" {
		ob, err := buildSocksOutbound(tag, opts.UpstreamSocks, opts.UpstreamUser, opts.UpstreamPassword)
		if err != nil {
			return nil, err
		}
		return []map[string]any{ob}, nil
	}
	return buildSingBoxNodeOutbounds(tag, opts.PrimaryNode)
}

// buildMultipathOutbounds keeps two servers up behind one urltest group.
// The group carries the proxy-out tag so routing, DNS detours and the Clash
// health check are unchanged. interrupt_exist_connections stays false: when
// the active path slows or dies, new connections move, live ones are not cut.
func buildMultipathOutbounds(tag string, opts SingBoxBuildOptions) ([]map[string]any, error) {
	primary, err := buildSingBoxNodeOutbounds("proxy-a", opts.PrimaryNode)
	if err != nil {
		return nil, err
	}
	secondary, err := buildSingBoxNodeOutbounds("proxy-b", *opts.SecondaryNode)
	if err != nil {
		return nil, fmt.Errorf("multipath secondary: %w", err)
	}
	group := map[string]any{
		"type":                        "urltest",
		"tag":                         tag,
		"outbounds":                   []string{"proxy-a", "proxy-b"},
		"url":                         "https://www.gstatic.com/generate_204",
		"interval":                    "10s",
		"tolerance":                   50,
		"interrupt_exist_connections": false,
	}
	return append(append(primary, secondary...), group), nil
}

// buildSingBoxNodeOutbounds is buildSingBoxNodeOutbound plus the extra
// outbound ShadowTLS needs when an inner Shadowsocks rides through it.
func buildSingBoxNodeOutbounds(tag string, n model.Node) ([]map[string]any, error) {
	if strings.EqualFold(n.Protocol, "shadowtls") && strings.ToLower(n.Params["inner"]) != "" {
		shadow, err := buildSingBoxNodeOutbound(tag+"-shadowtls", n)
		if err != nil {
			return nil, err
		}
		inner := map[string]any{
			"type":            "shadowsocks",
			"tag":             tag,
			"server":          n.Address,
			"server_port":     n.Port,
			"method":          n.Params["inner_method"],
			"password":        n.Params["inner_password"],
			"detour":          tag + "-shadowtls",
			"domain_resolver": "dns-iran-direct",
		}
		if inner["method"] == "" || inner["password"] == "" {
			return nil, fmt.Errorf("shadowtls inner shadowsocks requires inner_method and inner_password")
		}
		return []map[string]any{inner, shadow}, nil
	}
	ob, err := buildSingBoxNodeOutbound(tag, n)
	if err != nil {
		return nil, err
	}
	return []map[string]any{ob}, nil
}

// buildWireGuardEndpoint renders a plain WireGuard node as a sing-box
// endpoint (the legacy wireguard outbound was removed in sing-box 1.13).
// AmneziaWG obfuscation is NOT expressible here and never silently dropped:
// those nodes run through the amneziawg sidecar or fail closed.
// amneziaJunkKeys are the AmneziaWG obfuscation params. sing-box's
// WireGuard endpoint (option.WireGuardEndpointOptions) has no field for
// them, so a node carrying them must fail closed here — silently
// dropping the junk would connect as plain WireGuard and leak the
// handshake fingerprint the user asked to obfuscate.
var amneziaJunkKeys = []string{
	"jc", "jmin", "jmax", "s1", "s2",
	"h1", "h2", "h3", "h4",
	"i1", "i2", "i3", "i4", "i5",
}

func hasAmneziaJunk(p map[string]string) bool {
	for _, k := range amneziaJunkKeys {
		if strings.TrimSpace(p[k]) != "" {
			return true
		}
	}
	return false
}

func buildWireGuardEndpoint(tag string, n model.Node) (map[string]any, error) {
	p := n.Params
	if hasAmneziaJunk(p) {
		return nil, fmt.Errorf("wireguard node carries AmneziaWG obfuscation (Jc/Jmin/Jmax/S1/S2/H1-H4) that the sing-box endpoint cannot express; it must run through the amneziawg sidecar (adapter-ready: نیازمند باینری amneziawg-go)")
	}
	if !validWireGuardKey(p["privatekey"]) || !validWireGuardKey(p["publickey"]) {
		return nil, fmt.Errorf("wireguard node requires valid privatekey and publickey")
	}
	addresses := splitList(p["address"])
	if len(addresses) == 0 {
		return nil, fmt.Errorf("wireguard node requires an interface address")
	}
	for i, a := range addresses {
		if !strings.Contains(a, "/") {
			if strings.Contains(a, ":") {
				addresses[i] = a + "/128"
			} else {
				addresses[i] = a + "/32"
			}
		}
	}
	peer := map[string]any{
		"address":                       n.Address,
		"port":                          n.Port,
		"public_key":                    p["publickey"],
		"allowed_ips":                   []string{"0.0.0.0/0", "::/0"},
		"persistent_keepalive_interval": 25,
	}
	if psk := p["presharedkey"]; psk != "" {
		peer["pre_shared_key"] = psk
	}
	mtu := 1280
	if v, err := strconv.Atoi(p["mtu"]); err == nil && v >= 576 && v <= 1500 {
		mtu = v
	}
	return map[string]any{
		"type":        "wireguard",
		"tag":         tag,
		"system":      false,
		"mtu":         mtu,
		"address":     addresses,
		"private_key": p["privatekey"],
		"peers":       []map[string]any{peer},
	}, nil
}

func buildSingBoxNodeOutbound(tag string, n model.Node) (map[string]any, error) {
	if n.Address == "" || n.Port <= 0 || n.Port > 65535 {
		return nil, fmt.Errorf("missing node server address or port")
	}
	p := n.Params
	ob := map[string]any{
		"tag":             tag,
		"server":          n.Address,
		"server_port":     n.Port,
		"domain_resolver": "dns-iran-direct",
	}

	switch strings.ToLower(n.Protocol) {
	case "vless":
		if p["uuid"] == "" {
			return nil, fmt.Errorf("vless node is missing uuid")
		}
		ob["type"] = "vless"
		ob["uuid"] = p["uuid"]
		if flow := p["flow"]; flow != "" {
			ob["flow"] = flow
		}
		if pe := p["packet_encoding"]; pe != "" {
			ob["packet_encoding"] = pe
		}
		if err := applyTLSAndTransport(ob, n.Protocol, p); err != nil {
			return nil, err
		}
	case "vmess":
		if p["uuid"] == "" {
			return nil, fmt.Errorf("vmess node is missing uuid")
		}
		ob["type"] = "vmess"
		ob["uuid"] = p["uuid"]
		ob["security"] = defaultString(p["security"], "auto")
		if alter, err := strconv.Atoi(defaultString(p["alterid"], "0")); err == nil && alter > 0 {
			ob["alter_id"] = alter
		}
		if pe := p["packet_encoding"]; pe != "" {
			ob["packet_encoding"] = pe
		}
		if err := applyTLSAndTransport(ob, n.Protocol, p); err != nil {
			return nil, err
		}
	case "trojan":
		if p["password"] == "" {
			return nil, fmt.Errorf("trojan node is missing password")
		}
		ob["type"] = "trojan"
		ob["password"] = p["password"]
		if err := applyTLSAndTransport(ob, n.Protocol, p); err != nil {
			return nil, err
		}
	case "hysteria2", "hy2":
		if p["password"] == "" {
			return nil, fmt.Errorf("hysteria2 node is missing password")
		}
		ob["type"] = "hysteria2"
		ob["password"] = p["password"]
		if obfs := p["obfs"]; obfs != "" && obfs != "none" {
			ob["obfs"] = map[string]any{"type": obfs, "password": p["obfs-password"]}
		}
		if ports := p["server_ports"]; ports != "" {
			ob["server_ports"] = strings.Split(ports, ",")
		}
		tls, err := buildTLS("hysteria2", p, n.Address)
		if err != nil {
			return nil, err
		}
		ob["tls"] = tls
	case "tuic":
		if p["uuid"] == "" || p["password"] == "" {
			return nil, fmt.Errorf("tuic node is missing uuid or password")
		}
		ob["type"] = "tuic"
		ob["uuid"] = p["uuid"]
		ob["password"] = p["password"]
		if cc := p["congestion_control"]; cc != "" {
			ob["congestion_control"] = cc
		}
		if mode := p["udp_relay_mode"]; mode != "" {
			ob["udp_relay_mode"] = mode
		}
		tls, err := buildTLS("tuic", p, n.Address)
		if err != nil {
			return nil, err
		}
		ob["tls"] = tls
	case "shadowsocks", "ss":
		if p["method"] == "" || p["password"] == "" {
			return nil, fmt.Errorf("shadowsocks node is missing method or password")
		}
		ob["type"] = "shadowsocks"
		ob["method"] = p["method"]
		ob["password"] = p["password"]
		if plugin := p["plugin"]; plugin != "" {
			ob["plugin"] = plugin
			if pluginOpts := p["plugin_opts"]; pluginOpts != "" {
				ob["plugin_opts"] = pluginOpts
			}
		}
	case "shadowtls":
		version := 3
		if v, err := strconv.Atoi(defaultString(p["version"], "3")); err == nil {
			version = v
		}
		if version < 1 || version > 3 {
			return nil, fmt.Errorf("shadowtls version must be 1, 2 or 3")
		}
		if version >= 2 && p["password"] == "" {
			return nil, fmt.Errorf("shadowtls v2/v3 node is missing password")
		}
		ob["type"] = "shadowtls"
		ob["version"] = version
		if p["password"] != "" {
			ob["password"] = p["password"]
		}
		tls, err := buildTLS("shadowtls", p, n.Address)
		if err != nil {
			return nil, err
		}
		if tls == nil {
			return nil, fmt.Errorf("shadowtls requires TLS handshake options (sni)")
		}
		ob["tls"] = tls
	case "anytls":
		if p["password"] == "" {
			return nil, fmt.Errorf("anytls node is missing password")
		}
		ob["type"] = "anytls"
		ob["password"] = p["password"]
		if v := p["idle_session_check_interval"]; v != "" {
			ob["idle_session_check_interval"] = v
		}
		if v := p["idle_session_timeout"]; v != "" {
			ob["idle_session_timeout"] = v
		}
		if v, err := strconv.Atoi(p["min_idle_session"]); err == nil && v > 0 {
			ob["min_idle_session"] = v
		}
		tls, err := buildTLS("anytls", p, n.Address)
		if err != nil {
			return nil, err
		}
		if tls == nil {
			return nil, fmt.Errorf("anytls requires TLS options (sni)")
		}
		ob["tls"] = tls
	case "naive":
		// sing-box naive outbound needs a build with -tags
		// with_naive_outbound (Cronet). The config is generated faithfully;
		// a core built without it rejects the config and the candidate
		// fails closed instead of silently using another protocol.
		if p["username"] == "" {
			return nil, fmt.Errorf("naive node is missing username")
		}
		ob["type"] = "naive"
		ob["username"] = p["username"]
		ob["password"] = p["password"]
		if truthy(p["quic"]) {
			ob["quic"] = true
			if cc := strings.ToLower(p["quic_congestion_control"]); cc != "" {
				// option.NaiveOutboundOptions enum: bbr,bbr2,cubic,reno.
				switch cc {
				case "bbr", "bbr2", "cubic", "reno":
					ob["quic_congestion_control"] = cc
				default:
					return nil, fmt.Errorf("naive quic_congestion_control must be bbr, bbr2, cubic or reno")
				}
			}
		}
		if v, err := strconv.Atoi(p["insecure_concurrency"]); err == nil && v > 0 {
			ob["insecure_concurrency"] = v
		}
		if truthy(p["udp_over_tcp"]) {
			ob["udp_over_tcp"] = map[string]any{"enabled": true}
		}
		sni := firstNonEmpty(p["sni"], p["server_name"], n.Address)
		ob["tls"] = map[string]any{"enabled": true, "server_name": sni}
	case "socks", "socks5":
		ob["type"] = "socks"
		ob["version"] = "5"
		if p["username"] != "" {
			ob["username"] = p["username"]
			ob["password"] = p["password"]
		}
	case "http":
		ob["type"] = "http"
		if p["username"] != "" {
			ob["username"] = p["username"]
			ob["password"] = p["password"]
		}
		if err := applyTLSAndTransport(ob, n.Protocol, p); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported sing-box protocol %q", n.Protocol)
	}

	return ob, nil
}

func applyTLSAndTransport(ob map[string]any, protocol string, p map[string]string) error {
	server, _ := ob["server"].(string)
	tls, err := buildTLS(protocol, p, server)
	if err != nil {
		return err
	}
	if tls != nil {
		ob["tls"] = tls
	}
	transport, err := buildTransport(p)
	if err != nil {
		return err
	}
	if transport != nil {
		ob["transport"] = transport
	}
	return nil
}

func buildTLS(protocol string, p map[string]string, server string) (map[string]any, error) {
	security := strings.ToLower(p["security"])
	switch security {
	case "", "none", "tls", "reality", "auto":
	default:
		return nil, fmt.Errorf("unknown security %q", security)
	}
	if security == "none" {
		// Trojan/Hysteria2/TUIC are TLS-native: security=none must not
		// silently downgrade them to plaintext (wave 2.8.0).
		if protocol == "trojan" || protocol == "hysteria2" || protocol == "tuic" {
			return nil, fmt.Errorf("%s requires TLS; security=none rejected", protocol)
		}
		return nil, nil
	}
	enabled := security == "tls" || security == "reality" ||
		protocol == "trojan" || protocol == "hysteria2" || protocol == "tuic" ||
		protocol == "shadowtls" || protocol == "anytls" ||
		truthy(p["tls"]) || strings.EqualFold(strings.TrimSpace(p["tls"]), "tls")
	if !enabled {
		return nil, nil
	}
	tls := map[string]any{"enabled": true}
	sni := firstNonEmpty(p["sni"], p["server_name"], p["host"], server)
	if sni != "" {
		tls["server_name"] = sni
	}
	// OWASP/MASVS audit (3.4.0): certificate verification is never
	// disabled, even if an imported personal config asks for
	// insecure/allowInsecure/skip-cert-verify. The public feed already
	// rejects such nodes; personal configs now get the same guarantee.
	if alpn := firstNonEmpty(p["alpn"]); alpn != "" {
		tls["alpn"] = splitList(alpn)
	}
	fp := firstNonEmpty(p["fp"], p["fingerprint"])
	if fp == "" && security == "reality" {
		fp = "chrome"
	}
	if fp != "" {
		tls["utls"] = map[string]any{"enabled": true, "fingerprint": fp}
	}
	if security == "reality" {
		if p["pbk"] == "" {
			return nil, fmt.Errorf("reality node is missing public key")
		}
		reality := map[string]any{"enabled": true, "public_key": p["pbk"]}
		if sid := p["sid"]; sid != "" {
			reality["short_id"] = sid
		}
		tls["reality"] = reality
	}
	if err := applyECH(tls, p, security); err != nil {
		return nil, err
	}
	applySingBoxTLSFragment(tls, p) // singbox_antidpi.go (feat/shutdown-resilience)
	return tls, nil
}

func buildTransport(p map[string]string) (map[string]any, error) {
	network := strings.ToLower(firstNonEmpty(p["type"], p["net"]))
	switch network {
	case "", "tcp":
		if strings.EqualFold(p["headertype"], "http") {
			return buildHTTPTransport(p, false), nil
		}
		return nil, nil
	case "ws", "websocket":
		tr := map[string]any{"type": "ws", "path": defaultString(p["path"], "/")}
		if host := cdnHostHeader(p); host != "" {
			tr["headers"] = map[string]any{"Host": host}
		}
		applyWSEarlyData(tr, p)
		return tr, nil
	case "grpc":
		service := firstNonEmpty(p["servicename"], strings.TrimPrefix(p["path"], "/"))
		tr := map[string]any{"type": "grpc"}
		if service != "" {
			tr["service_name"] = service
		}
		return tr, nil
	case "httpupgrade":
		tr := map[string]any{"type": "httpupgrade", "path": defaultString(p["path"], "/")}
		if host := cdnHostHeader(p); host != "" {
			tr["host"] = host
		}
		return tr, nil
	case "http", "h2", "h3":
		return buildHTTPTransport(p, true), nil
	case "quic":
		return map[string]any{"type": "quic"}, nil
	case "xhttp", "splithttp":
		// sing-box 1.14.4 has no XHTTP transport ("unknown transport type: xhttp");
		// the parser routes these nodes to Xray-core (Windows).
		return nil, fmt.Errorf("xhttp transport requires Xray-core")
	default:
		return nil, fmt.Errorf("unsupported sing-box transport %q", network)
	}
}

func buildHTTPTransport(p map[string]string, withHost bool) map[string]any {
	tr := map[string]any{"type": "http", "path": defaultString(p["path"], "/")}
	if withHost && p["host"] != "" {
		tr["host"] = splitList(p["host"])
	}
	return tr
}

func localRuleSet(tag, dir, file string) map[string]any {
	return map[string]any{
		"tag":    tag,
		"type":   "local",
		"format": "binary",
		"path":   filepath.ToSlash(filepath.Join(dir, file)),
	}
}

func availableRuleSets(dir string) map[string]bool {
	available := map[string]bool{}
	if dir == "" {
		return available
	}
	names := []string{"geosite-ir", "geoip-ir"}
	names = append(names, routing.AdBlockRuleSetTags...)
	for _, name := range names {
		if info, err := os.Stat(filepath.Join(dir, name+".srs")); err == nil && !info.IsDir() {
			available[name] = true
		}
	}
	return available
}

func filterDNSRules(rules []routing.DNSRule, available map[string]bool) []routing.DNSRule {
	filtered := make([]routing.DNSRule, 0, len(rules))
	for _, rule := range rules {
		if len(rule.RuleSet) > 0 {
			rule.RuleSet = filterNames(rule.RuleSet, available)
			if len(rule.RuleSet) == 0 {
				continue
			}
		}
		filtered = append(filtered, rule)
	}
	return filtered
}

func filterRouteRules(rules []routing.RouteRule, available map[string]bool) []routing.RouteRule {
	filtered := make([]routing.RouteRule, 0, len(rules))
	for _, rule := range rules {
		if len(rule.RuleSet) > 0 {
			rule.RuleSet = filterNames(rule.RuleSet, available)
			if len(rule.RuleSet) == 0 {
				continue
			}
		}
		filtered = append(filtered, rule)
	}
	return filtered
}

func filterNames(names []string, available map[string]bool) []string {
	out := make([]string, 0, len(names))
	for _, name := range names {
		if available[name] {
			out = append(out, name)
		}
	}
	return out
}

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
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

func splitList(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func defaultString(val, fallback string) string {
	if strings.TrimSpace(val) == "" {
		return fallback
	}
	return val
}

// validateSingBoxOptions fails closed on option combinations that cannot
// be expressed honestly in one sing-box config, with a clear reason
// instead of silently ignoring one of them.
func validateSingBoxOptions(opts SingBoxBuildOptions) error {
	if opts.MultihopNode != nil {
		switch {
		case opts.WARP != nil:
			return fmt.Errorf("multihop cannot combine with the WARP fallback endpoint; choose one path")
		case opts.UpstreamSocks != "":
			return fmt.Errorf("multihop cannot combine with an upstream SOCKS sidecar; the chain already has two hops")
		case opts.Multipath && opts.SecondaryNode != nil:
			return fmt.Errorf("multihop (chain) and multipath (failover pair) are mutually exclusive; choose one")
		}
		for _, hop := range []struct {
			name string
			node model.Node
		}{{"entry (first hop)", opts.PrimaryNode}, {"exit (second hop)", *opts.MultihopNode}} {
			switch strings.ToLower(hop.node.Protocol) {
			case "wireguard", "amneziawg", "awg":
				// A WireGuard endpoint's UDP peer dial through another
				// outbound (and AmneziaWG junk on top) is unproven in
				// this build; refuse instead of pretending the chain
				// obfuscates/relays it.
				return fmt.Errorf("multihop %s: %s cannot be a multihop hop in this build (WireGuard endpoint detour unproven, AmneziaWG needs its sidecar); pick a TCP/QUIC proxy protocol for both hops", hop.name, hop.node.Protocol)
			}
			if hop.node.Address == "" || hop.node.Port <= 0 || hop.node.Port > 65535 {
				return fmt.Errorf("multihop %s is missing a valid server address or port", hop.name)
			}
		}
		if strings.EqualFold(opts.PrimaryNode.Address, opts.MultihopNode.Address) &&
			opts.PrimaryNode.Port == opts.MultihopNode.Port &&
			strings.EqualFold(opts.PrimaryNode.Protocol, opts.MultihopNode.Protocol) {
			return fmt.Errorf("multihop entry and exit are the same server; a two-hop chain needs two different servers")
		}
	}
	if opts.Android {
		// The Android libbox build does not link Cronet
		// (with_naive_outbound), so a naive outbound would be rejected
		// by the core. Fail this candidate with a clear, honest reason
		// instead of a core parse error. Desktop ships the official
		// sing-box binary, whose default build tags include
		// with_naive_outbound, so naive runs there.
		for _, n := range []*model.Node{&opts.PrimaryNode, opts.SecondaryNode, opts.MultihopNode} {
			if n != nil && strings.EqualFold(n.Protocol, "naive") {
				return fmt.Errorf("naive: NaiveProxy در نسخهٔ اندروید نیازمند build با Cronet است و در این نسخه فعال نیست (adapter-ready)")
			}
		}
	}
	return nil
}

// buildMultihopOutbounds builds a real two-hop chain: the exit outbound
// (tagged proxyTag, so routing/DNS/Clash are unchanged) detours through
// the entry outbound. ShadowTLS on either hop keeps its inner
// Shadowsocks detour: as entry, the inner outbound is the usable hop
// endpoint; as exit, the ShadowTLS outbound itself detours through the
// entry while the inner keeps detouring through ShadowTLS.
func buildMultihopOutbounds(tag string, opts SingBoxBuildOptions) ([]map[string]any, error) {
	entry, err := buildSingBoxNodeOutbounds("multihop-entry", opts.PrimaryNode)
	if err != nil {
		return nil, fmt.Errorf("multihop entry: %w", err)
	}
	exit, err := buildSingBoxNodeOutbounds(tag, *opts.MultihopNode)
	if err != nil {
		return nil, fmt.Errorf("multihop exit: %w", err)
	}
	// The exit hop's dialing outbound is the one without its own detour
	// (plain node: itself; ShadowTLS exit: the shadowtls outbound, since
	// the inner Shadowsocks already detours through it).
	dialing := -1
	for i, ob := range exit {
		if ob["detour"] == nil {
			dialing = i
		}
	}
	if dialing < 0 {
		return nil, fmt.Errorf("multihop exit has no dialing outbound to chain through the entry")
	}
	exit[dialing]["detour"] = "multihop-entry"
	return append(entry, exit...), nil
}
