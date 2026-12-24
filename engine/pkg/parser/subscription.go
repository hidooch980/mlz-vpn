package parser

// Competitor-gap wave: subscription format parity. Personal subscriptions
// (and pasted configs) may arrive as Clash/mihomo YAML, sing-box JSON, a
// V2Ray base64 blob, or a raw URI list; the format is auto-detected and
// every entry is normalized into the same model.Node/Params shape the URI
// parser produces, so probing, ranking, insecure-TLS filtering and the
// config builders need no format-specific paths. Invalid or unsupported
// entries are skipped, never guessed; credentials are never logged.

import (
	"encoding/json"
	"net"
	"strconv"
	"strings"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"go.yaml.in/yaml/v3"
)

// SubscriptionFormat names a detected subscription payload format.
type SubscriptionFormat string

const (
	FormatUnknown     SubscriptionFormat = "unknown"
	FormatURIList     SubscriptionFormat = "uri-list"
	FormatV2RayB64    SubscriptionFormat = "v2ray-base64"
	FormatClashYAML   SubscriptionFormat = "clash-yaml"
	FormatSingBoxJSON SubscriptionFormat = "singbox-json"
)

// DetectSubscriptionFormat classifies a subscription body. A base64 blob
// wrapping Clash YAML or sing-box JSON reports the inner format (that is
// what will be parsed); base64 wrapping URIs reports FormatV2RayB64.
func DetectSubscriptionFormat(raw string) SubscriptionFormat {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return FormatUnknown
	}
	if f := detectPlainFormat(trimmed); f != FormatUnknown {
		return f
	}
	if decoded, err := decodeBase64Flexible(trimmed); err == nil {
		inner := strings.TrimSpace(string(decoded))
		switch detectPlainFormat(inner) {
		case FormatClashYAML, FormatSingBoxJSON:
			return detectPlainFormat(inner)
		case FormatURIList:
			return FormatV2RayB64
		}
	}
	return FormatUnknown
}

func detectPlainFormat(trimmed string) SubscriptionFormat {
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		if looksLikeSingBoxJSON(trimmed) {
			return FormatSingBoxJSON
		}
		return FormatUnknown
	}
	if looksLikeClashYAML(trimmed) {
		return FormatClashYAML
	}
	if strings.Contains(trimmed, "://") {
		return FormatURIList
	}
	return FormatUnknown
}

func looksLikeClashYAML(s string) bool {
	for _, line := range strings.Split(s, "\n") {
		t := strings.TrimSpace(line)
		if t == "proxies:" || strings.HasPrefix(t, "proxies: [") || strings.HasPrefix(t, "proxies: {") {
			return true
		}
	}
	return false
}

func looksLikeSingBoxJSON(s string) bool {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &probe); err == nil {
		_, hasOut := probe["outbounds"]
		_, hasEnd := probe["endpoints"]
		return hasOut || hasEnd
	}
	var arr []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &arr); err == nil && len(arr) > 0 {
		_, hasType := arr[0]["type"]
		_, hasServer := arr[0]["server"]
		return hasType && hasServer
	}
	return false
}

// parseSubscriptionBody is ParseSubscriptionText's format dispatch; it
// returns nil,false when the body is not a structured format so the
// caller falls back to the URI-list path.
func parseSubscriptionBody(raw string) ([]model.Node, bool) {
	trimmed := strings.TrimSpace(raw)
	switch DetectSubscriptionFormat(trimmed) {
	case FormatClashYAML:
		return ParseClashYAML(unwrapBase64(trimmed)), true
	case FormatSingBoxJSON:
		return ParseSingBoxJSON(unwrapBase64(trimmed)), true
	}
	return nil, false
}

func unwrapBase64(s string) string {
	if strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[") || looksLikeClashYAML(s) {
		return s
	}
	if decoded, err := decodeBase64Flexible(s); err == nil {
		return string(decoded)
	}
	return s
}

// ---- Clash / mihomo YAML ----

type clashConfig struct {
	Proxies []clashProxy `yaml:"proxies"`
}

type clashProxy struct {
	Name              string   `yaml:"name"`
	Type              string   `yaml:"type"`
	Server            string   `yaml:"server"`
	Port              int      `yaml:"port"`
	UUID              string   `yaml:"uuid"`
	Password          string   `yaml:"password"`
	Username          string   `yaml:"username"`
	Cipher            string   `yaml:"cipher"`
	AlterID           int      `yaml:"alterId"`
	Network           string   `yaml:"network"`
	Flow              string   `yaml:"flow"`
	TLS               bool     `yaml:"tls"`
	ServerName        string   `yaml:"servername"`
	SNI               string   `yaml:"sni"`
	SkipCertVerify    bool     `yaml:"skip-cert-verify"`
	ClientFingerprint string   `yaml:"client-fingerprint"`
	ALPN              []string `yaml:"alpn"`
	Obfs              string   `yaml:"obfs"`
	ObfsPassword      string   `yaml:"obfs-password"`
	Congestion        string   `yaml:"congestion-controller"`
	UDPRelayMode      string   `yaml:"udp-relay-mode"`
	Plugin            string   `yaml:"plugin"`
	// WireGuard (clash) fields.
	PrivateKey   string `yaml:"private-key"`
	PublicKey    string `yaml:"public-key"`
	PreSharedKey string `yaml:"pre-shared-key"`
	IP           string `yaml:"ip"`
	IPv6         string `yaml:"ipv6"`
	MTU          int    `yaml:"mtu"`
	WSOpts       *struct {
		Path    string            `yaml:"path"`
		Headers map[string]string `yaml:"headers"`
	} `yaml:"ws-opts"`
	GRPCOpts *struct {
		ServiceName string `yaml:"grpc-service-name"`
	} `yaml:"grpc-opts"`
	RealityOpts *struct {
		PublicKey string `yaml:"public-key"`
		ShortID   string `yaml:"short-id"`
	} `yaml:"reality-opts"`
}

// ParseClashYAML parses the proxies: list of a Clash/mihomo config.
// Proxy-groups, rules and providers are ignored by design: only concrete
// servers become nodes.
func ParseClashYAML(raw string) []model.Node {
	var cfg clashConfig
	if err := yaml.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil
	}
	nodes := make([]model.Node, 0, len(cfg.Proxies))
	for _, p := range cfg.Proxies {
		if n, ok := clashProxyToNode(p); ok {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

func clashProxyToNode(p clashProxy) (model.Node, bool) {
	typ := strings.ToLower(strings.TrimSpace(p.Type))
	server := strings.TrimSpace(p.Server)
	if server == "" || p.Port <= 0 || p.Port > 65535 {
		return model.Node{}, false
	}
	params := map[string]string{}
	set := func(k, v string) {
		if strings.TrimSpace(v) != "" {
			params[k] = strings.TrimSpace(v)
		}
	}
	protocol := typ
	switch typ {
	case "ss", "shadowsocks":
		protocol = "shadowsocks"
		set("method", strings.ToLower(p.Cipher))
		set("password", p.Password)
		set("plugin", p.Plugin)
		if params["method"] == "" || params["password"] == "" {
			return model.Node{}, false
		}
	case "vmess", "vless":
		set("uuid", p.UUID)
		if params["uuid"] == "" {
			return model.Node{}, false
		}
		if typ == "vmess" {
			set("security", strings.ToLower(p.Cipher))
			if p.AlterID > 0 {
				params["alterid"] = strconv.Itoa(p.AlterID)
			}
		}
		set("flow", p.Flow)
	case "trojan":
		set("password", p.Password)
		if params["password"] == "" {
			return model.Node{}, false
		}
	case "hysteria2", "hy2":
		protocol = "hysteria2"
		set("password", p.Password)
		set("obfs", strings.ToLower(p.Obfs))
		set("obfs-password", p.ObfsPassword)
		if params["password"] == "" {
			return model.Node{}, false
		}
	case "tuic":
		set("uuid", p.UUID)
		set("password", p.Password)
		set("congestion_control", strings.ToLower(p.Congestion))
		set("udp_relay_mode", strings.ToLower(p.UDPRelayMode))
		if params["uuid"] == "" || params["password"] == "" {
			return model.Node{}, false
		}
	case "wireguard":
		set("privatekey", p.PrivateKey)
		set("publickey", p.PublicKey)
		set("presharedkey", p.PreSharedKey)
		addr := p.IP
		if p.IPv6 != "" {
			if addr != "" {
				addr += ","
			}
			addr += p.IPv6
		}
		set("address", addr)
		if p.MTU > 0 {
			params["mtu"] = strconv.Itoa(p.MTU)
		}
		if params["privatekey"] == "" || params["publickey"] == "" || params["address"] == "" {
			return model.Node{}, false
		}
	case "socks5", "socks":
		protocol = "socks"
		set("username", p.Username)
		set("password", p.Password)
	case "http":
		set("username", p.Username)
		set("password", p.Password)
	default:
		return model.Node{}, false
	}

	// Transport + TLS, normalized to the URI parser's param keys.
	network := strings.ToLower(strings.TrimSpace(p.Network))
	if network != "" && network != "tcp" {
		params["type"] = network
		params["net"] = network
	}
	if p.WSOpts != nil {
		set("path", p.WSOpts.Path)
		for k, v := range p.WSOpts.Headers {
			if strings.EqualFold(k, "host") {
				set("host", v)
			}
		}
		if params["type"] == "" {
			params["type"] = "ws"
			params["net"] = "ws"
		}
	}
	if p.GRPCOpts != nil {
		set("servicename", p.GRPCOpts.ServiceName)
		if params["type"] == "" {
			params["type"] = "grpc"
			params["net"] = "grpc"
		}
	}
	sni := p.SNI
	if sni == "" {
		sni = p.ServerName
	}
	set("sni", sni)
	set("fp", strings.ToLower(p.ClientFingerprint))
	if len(p.ALPN) > 0 {
		params["alpn"] = strings.Join(p.ALPN, ",")
	}
	switch {
	case p.RealityOpts != nil && p.RealityOpts.PublicKey != "":
		params["security"] = "reality"
		set("pbk", p.RealityOpts.PublicKey)
		set("sid", p.RealityOpts.ShortID)
	case p.TLS || protocol == "trojan" || protocol == "hysteria2" || protocol == "tuic":
		if protocol == "vmess" {
			params["tls"] = "tls"
		} else {
			params["security"] = "tls"
		}
	}
	if p.SkipCertVerify {
		// Kept explicit so IsInsecureTLS drops it in personal/feed paths.
		params["insecure"] = "1"
	}

	engine := model.CoreSingBox
	if params["type"] == "xhttp" || params["type"] == "splithttp" {
		engine = model.CoreXray
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = net.JoinHostPort(server, strconv.Itoa(p.Port))
	}
	return model.Node{
		Name: name, Engine: engine, Protocol: protocol,
		Address: server, Port: p.Port, Params: params,
		Region: RegionFromName(name),
	}, true
}

// ---- sing-box JSON ----

type singBoxOutbound struct {
	Type       string `json:"type"`
	Tag        string `json:"tag"`
	Server     string `json:"server"`
	ServerPort int    `json:"server_port"`
	Detour     string `json:"detour"`
	UUID       string `json:"uuid"`
	Password   string `json:"password"`
	Username   string `json:"username"`
	Method     string `json:"method"`
	Plugin     string `json:"plugin"`
	PluginOpts string `json:"plugin_opts"`
	Flow       string `json:"flow"`
	Security   string `json:"security"`
	AlterID    int    `json:"alter_id"`
	Version    int    `json:"version"`
	QUIC       bool   `json:"quic"`
	QUICCC     string `json:"quic_congestion_control"`
	Congestion string `json:"congestion_control"`
	UDPRelay   string `json:"udp_relay_mode"`
	Obfs       *struct {
		Type     string `json:"type"`
		Password string `json:"password"`
	} `json:"obfs"`
	ServerPorts []string `json:"server_ports"`
	TLS         *struct {
		Enabled    bool     `json:"enabled"`
		ServerName string   `json:"server_name"`
		Insecure   bool     `json:"insecure"`
		ALPN       []string `json:"alpn"`
		UTLS       *struct {
			Enabled     bool   `json:"enabled"`
			Fingerprint string `json:"fingerprint"`
		} `json:"utls"`
		Reality *struct {
			Enabled   bool   `json:"enabled"`
			PublicKey string `json:"public_key"`
			ShortID   string `json:"short_id"`
		} `json:"reality"`
	} `json:"tls"`
	Transport *struct {
		Type        string            `json:"type"`
		Path        string            `json:"path"`
		Host        json.RawMessage   `json:"host"`
		Headers     map[string]string `json:"headers"`
		ServiceName string            `json:"service_name"`
	} `json:"transport"`
}

type singBoxEndpoint struct {
	Type       string   `json:"type"`
	Tag        string   `json:"tag"`
	MTU        int      `json:"mtu"`
	Address    []string `json:"address"`
	PrivateKey string   `json:"private_key"`
	Peers      []struct {
		Address      string `json:"address"`
		Port         int    `json:"port"`
		PublicKey    string `json:"public_key"`
		PreSharedKey string `json:"pre_shared_key"`
	} `json:"peers"`
}

// ParseSingBoxJSON parses outbounds/endpoints from a sing-box config (or a
// bare outbound array). Groups (selector/urltest), direct/block/dns and
// detoured chain members are skipped: importing only the exit of a chain
// would silently change the path the user configured.
func ParseSingBoxJSON(raw string) []model.Node {
	var outbounds []singBoxOutbound
	var endpoints []singBoxEndpoint
	var cfg struct {
		Outbounds []singBoxOutbound `json:"outbounds"`
		Endpoints []singBoxEndpoint `json:"endpoints"`
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err == nil && (cfg.Outbounds != nil || cfg.Endpoints != nil) {
		outbounds, endpoints = cfg.Outbounds, cfg.Endpoints
	} else if err := json.Unmarshal([]byte(raw), &outbounds); err != nil {
		return nil
	}
	nodes := make([]model.Node, 0, len(outbounds)+len(endpoints))
	for _, ob := range outbounds {
		if n, ok := singBoxOutboundToNode(ob); ok {
			nodes = append(nodes, n)
		}
	}
	for _, ep := range endpoints {
		if n, ok := singBoxEndpointToNode(ep); ok {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

func singBoxOutboundToNode(ob singBoxOutbound) (model.Node, bool) {
	typ := strings.ToLower(strings.TrimSpace(ob.Type))
	if ob.Detour != "" {
		return model.Node{}, false // chain member; see ParseSingBoxJSON
	}
	if ob.Server == "" || ob.ServerPort <= 0 || ob.ServerPort > 65535 {
		return model.Node{}, false
	}
	params := map[string]string{}
	set := func(k, v string) {
		if strings.TrimSpace(v) != "" {
			params[k] = strings.TrimSpace(v)
		}
	}
	protocol := typ
	switch typ {
	case "vless", "vmess":
		set("uuid", ob.UUID)
		set("flow", ob.Flow)
		if typ == "vmess" {
			set("security", strings.ToLower(ob.Security))
			if ob.AlterID > 0 {
				params["alterid"] = strconv.Itoa(ob.AlterID)
			}
		}
		if params["uuid"] == "" {
			return model.Node{}, false
		}
	case "trojan", "hysteria2", "anytls":
		set("password", ob.Password)
		if params["password"] == "" {
			return model.Node{}, false
		}
		if typ == "hysteria2" {
			if ob.Obfs != nil {
				set("obfs", strings.ToLower(ob.Obfs.Type))
				set("obfs-password", ob.Obfs.Password)
			}
			if len(ob.ServerPorts) > 0 {
				params["server_ports"] = strings.Join(ob.ServerPorts, ",")
			}
		}
	case "tuic":
		set("uuid", ob.UUID)
		set("password", ob.Password)
		set("congestion_control", strings.ToLower(ob.Congestion))
		set("udp_relay_mode", strings.ToLower(ob.UDPRelay))
		if params["uuid"] == "" || params["password"] == "" {
			return model.Node{}, false
		}
	case "shadowsocks":
		set("method", strings.ToLower(ob.Method))
		set("password", ob.Password)
		set("plugin", ob.Plugin)
		set("plugin_opts", ob.PluginOpts)
		if params["method"] == "" || params["password"] == "" {
			return model.Node{}, false
		}
	case "shadowtls":
		set("password", ob.Password)
		if ob.Version > 0 {
			params["version"] = strconv.Itoa(ob.Version)
		}
	case "naive":
		set("username", ob.Username)
		set("password", ob.Password)
		if ob.QUIC {
			params["quic"] = "1"
			set("quic_congestion_control", strings.ToLower(ob.QUICCC))
		}
		if params["username"] == "" {
			return model.Node{}, false
		}
	case "socks":
		set("username", ob.Username)
		set("password", ob.Password)
	case "http":
		set("username", ob.Username)
		set("password", ob.Password)
	default:
		return model.Node{}, false
	}

	if ob.Transport != nil && ob.Transport.Type != "" {
		network := strings.ToLower(ob.Transport.Type)
		params["type"] = network
		params["net"] = network
		set("path", ob.Transport.Path)
		set("servicename", ob.Transport.ServiceName)
		for k, v := range ob.Transport.Headers {
			if strings.EqualFold(k, "host") {
				set("host", v)
			}
		}
		if len(ob.Transport.Host) > 0 && params["host"] == "" {
			var hostStr string
			var hostList []string
			if json.Unmarshal(ob.Transport.Host, &hostStr) == nil {
				set("host", hostStr)
			} else if json.Unmarshal(ob.Transport.Host, &hostList) == nil && len(hostList) > 0 {
				set("host", strings.Join(hostList, ","))
			}
		}
	}
	if ob.TLS != nil && ob.TLS.Enabled {
		set("sni", ob.TLS.ServerName)
		if len(ob.TLS.ALPN) > 0 {
			params["alpn"] = strings.Join(ob.TLS.ALPN, ",")
		}
		if ob.TLS.UTLS != nil && ob.TLS.UTLS.Enabled {
			set("fp", strings.ToLower(ob.TLS.UTLS.Fingerprint))
		}
		if ob.TLS.Insecure {
			params["insecure"] = "1"
		}
		switch {
		case ob.TLS.Reality != nil && ob.TLS.Reality.Enabled && ob.TLS.Reality.PublicKey != "":
			params["security"] = "reality"
			set("pbk", ob.TLS.Reality.PublicKey)
			set("sid", ob.TLS.Reality.ShortID)
		case protocol == "vmess":
			params["tls"] = "tls"
		default:
			params["security"] = "tls"
		}
	}

	engine := model.CoreSingBox
	if params["type"] == "xhttp" || params["type"] == "splithttp" {
		engine = model.CoreXray
	}
	name := strings.TrimSpace(ob.Tag)
	if name == "" || name == "proxy-out" || name == "proxy" {
		name = net.JoinHostPort(ob.Server, strconv.Itoa(ob.ServerPort))
	}
	return model.Node{
		Name: name, Engine: engine, Protocol: protocol,
		Address: ob.Server, Port: ob.ServerPort, Params: params,
		Region: RegionFromName(name),
	}, true
}

func singBoxEndpointToNode(ep singBoxEndpoint) (model.Node, bool) {
	if !strings.EqualFold(ep.Type, "wireguard") || len(ep.Peers) == 0 {
		return model.Node{}, false
	}
	peer := ep.Peers[0]
	if peer.Address == "" || peer.Port <= 0 || peer.Port > 65535 ||
		ep.PrivateKey == "" || peer.PublicKey == "" || len(ep.Address) == 0 {
		return model.Node{}, false
	}
	params := map[string]string{
		"privatekey": ep.PrivateKey,
		"publickey":  peer.PublicKey,
		"address":    strings.Join(ep.Address, ","),
	}
	if peer.PreSharedKey != "" {
		params["presharedkey"] = peer.PreSharedKey
	}
	if ep.MTU > 0 {
		params["mtu"] = strconv.Itoa(ep.MTU)
	}
	name := strings.TrimSpace(ep.Tag)
	if name == "" || name == "proxy-out" {
		name = net.JoinHostPort(peer.Address, strconv.Itoa(peer.Port))
	}
	return model.Node{
		Name: name, Engine: model.CoreSingBox, Protocol: "wireguard",
		Address: peer.Address, Port: peer.Port, Params: params,
		Region: RegionFromName(name),
	}, true
}
