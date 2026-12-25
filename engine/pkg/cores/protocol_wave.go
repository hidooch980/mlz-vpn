package cores

// Wave 1.2.0 sidecar config generators. Transports that sing-box cannot run
// natively (AmneziaWG obfuscation, MASQUE CONNECT-IP, Slipstream, Conjure)
// get a faithful, validated config/argument rendering here and fail closed
// at start time when their binary or server is absent — labelled in Persian
// as «نیازمند باینری/سرور» instead of pretending to connect.

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// ErrAdapterReady marks a protocol whose parser/config/ranking are complete
// but whose live path needs a binary or server this build does not ship.
var ErrAdapterReady = fmt.Errorf("adapter-ready: نیازمند باینری/سرور")

func adapterReadyErr(what string) error {
	return fmt.Errorf("%w: %s", ErrAdapterReady, what)
}

// BuildAmneziaWGConfig renders an AmneziaWG client .conf (WireGuard INI plus
// the Jc/Jmin/Jmax/S1/S2/H1-H4/I1-I5 obfuscation keys) from a parsed node.
// sing-box's WireGuard endpoint has no obfuscation knobs, so this config is
// consumed by the amneziawg-go/awg-quick sidecar; without that binary the
// node fails closed and the obfuscation is never silently dropped.
func BuildAmneziaWGConfig(n model.Node) (string, error) {
	p := n.Params
	if !validWireGuardKey(p["privatekey"]) || !validWireGuardKey(p["publickey"]) {
		return "", fmt.Errorf("amneziawg node requires valid privatekey and publickey")
	}
	if p["address"] == "" || n.Address == "" || n.Port == 0 {
		return "", fmt.Errorf("amneziawg node requires address and endpoint")
	}
	if err := validateAmneziaJunk(p); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("[Interface]\n")
	fmt.Fprintf(&b, "PrivateKey = %s\n", p["privatekey"])
	fmt.Fprintf(&b, "Address = %s\n", p["address"])
	if dns := p["dns"]; dns != "" {
		fmt.Fprintf(&b, "DNS = %s\n", dns)
	}
	if mtu := p["mtu"]; mtu != "" {
		fmt.Fprintf(&b, "MTU = %s\n", mtu)
	}
	for _, kv := range [][2]string{
		{"Jc", "jc"}, {"Jmin", "jmin"}, {"Jmax", "jmax"},
		{"S1", "s1"}, {"S2", "s2"},
		{"H1", "h1"}, {"H2", "h2"}, {"H3", "h3"}, {"H4", "h4"},
		{"I1", "i1"}, {"I2", "i2"}, {"I3", "i3"}, {"I4", "i4"}, {"I5", "i5"},
	} {
		if v := strings.TrimSpace(p[kv[1]]); v != "" {
			fmt.Fprintf(&b, "%s = %s\n", kv[0], v)
		}
	}
	b.WriteString("\n[Peer]\n")
	fmt.Fprintf(&b, "PublicKey = %s\n", p["publickey"])
	if psk := p["presharedkey"]; psk != "" {
		fmt.Fprintf(&b, "PresharedKey = %s\n", psk)
	}
	fmt.Fprintf(&b, "Endpoint = %s\n", net.JoinHostPort(n.Address, strconv.Itoa(n.Port)))
	allowed := p["allowed_ips"]
	if allowed == "" {
		allowed = "0.0.0.0/0, ::/0"
	}
	fmt.Fprintf(&b, "AllowedIPs = %s\n", allowed)
	keepalive := p["persistent_keepalive"]
	if keepalive == "" {
		keepalive = "25"
	}
	fmt.Fprintf(&b, "PersistentKeepalive = %s\n", keepalive)
	return b.String(), nil
}

// MASQUEConfig is the client config handed to the usque-style MASQUE sidecar
// (RFC 9298 CONNECT-UDP / RFC 9484 CONNECT-IP over HTTP/3). It is also the
// documented SHAH feed contract for masque:// nodes.
type MASQUEConfig struct {
	Server            string `json:"server"`
	ServerPort        int    `json:"server_port"`
	SNI               string `json:"sni,omitempty"`
	Path              string `json:"path"`
	Username          string `json:"username,omitempty"`
	Password          string `json:"password,omitempty"`
	CongestionControl string `json:"congestion_control,omitempty"`
	MTU               int    `json:"mtu,omitempty"`
	Provider          string `json:"provider,omitempty"`
}

// BuildMASQUEConfig validates and renders the MASQUE sidecar config.
func BuildMASQUEConfig(n model.Node) ([]byte, error) {
	p := n.Params
	if n.Address == "" || n.Port == 0 {
		return nil, fmt.Errorf("masque node requires server host and port")
	}
	path := p["path"]
	if path == "" {
		path = "/.well-known/masque/ip/*/*/"
	}
	if !strings.HasPrefix(path, "/") {
		return nil, fmt.Errorf("masque path must start with /")
	}
	cfg := MASQUEConfig{
		Server:            n.Address,
		ServerPort:        n.Port,
		SNI:               firstNonEmpty(p["sni"], p["server_name"]),
		Path:              path,
		Username:          p["username"],
		Password:          p["password"],
		CongestionControl: strings.ToLower(p["congestion_control"]),
		Provider:          strings.ToLower(p["provider"]),
	}
	if v, err := strconv.Atoi(p["mtu"]); err == nil && v >= 576 && v <= 1500 {
		cfg.MTU = v
	}
	return json.MarshalIndent(cfg, "", "  ")
}

// byeDPIArgs renders ciadpi flags from a strategy node (byedpi://) or from
// byedpi_* params on a proxy node. Only bounded knobs are forwarded; the
// parser already rejected anything outside the position syntax.
func byeDPIArgs(host, port string, p map[string]string) []string {
	get := func(key string) string {
		if v := strings.TrimSpace(p["byedpi_"+key]); v != "" {
			return v
		}
		return strings.TrimSpace(p[key])
	}
	args := []string{"--ip", host, "--port", port}
	split := get("split")
	if split == "" {
		split = "1"
	}
	disorder := get("disorder")
	if disorder == "" {
		disorder = "1+s"
	}
	tlsrec := get("tlsrec")
	if tlsrec == "" {
		tlsrec = "1+s"
	}
	args = append(args, "--split", split, "--disorder", disorder, "--tlsrec", tlsrec)
	if v := get("oob"); v != "" {
		args = append(args, "--oob", v)
	}
	if v := get("fake"); v != "" {
		args = append(args, "--fake", v)
	}
	if v := get("ttl"); v != "" {
		args = append(args, "--ttl", v)
	}
	if truthy(get("udp_fake")) {
		args = append(args, "--udp-fake", "1")
	}
	return args
}

// validateAmneziaJunk mirrors the parser's AmneziaWG ranges so a node
// that bypassed the parser (feed artifact, imported config) still cannot
// render a broken .conf the sidecar would reject or misread.
func validateAmneziaJunk(p map[string]string) error {
	ranges := map[string][2]int{
		"jc": {1, 128}, "jmin": {0, 1280}, "jmax": {0, 1280},
		"s1": {0, 1280}, "s2": {0, 1280},
		"h1": {1, 2147483647}, "h2": {1, 2147483647},
		"h3": {1, 2147483647}, "h4": {1, 2147483647},
	}
	seenH := map[string]string{}
	for key, r := range ranges {
		v := strings.TrimSpace(p[key])
		if v == "" {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < r[0] || n > r[1] {
			return fmt.Errorf("amneziawg %s must be an integer in [%d,%d]", strings.ToUpper(key), r[0], r[1])
		}
		if strings.HasPrefix(key, "h") {
			if prev, dup := seenH[v]; dup {
				return fmt.Errorf("amneziawg %s and %s must differ", strings.ToUpper(prev), strings.ToUpper(key))
			}
			seenH[v] = key
		}
	}
	if a, err1 := strconv.Atoi(p["jmin"]); err1 == nil {
		if b, err2 := strconv.Atoi(p["jmax"]); err2 == nil && a > b {
			return fmt.Errorf("amneziawg Jmin must not exceed Jmax")
		}
	}
	return nil
}

// SlipstreamConfig is the validated client config for the slipstream
// sidecar (QUIC-over-DNS tunnel to a delegated domain). It is also the
// documented SHAH feed contract for slipstream:// nodes. The live path
// needs the slipstream-client binary and a Slipstream server owning the
// tunnel domain; without either, start fails with ErrAdapterReady.
type SlipstreamConfig struct {
	Domain            string `json:"domain"`
	Resolver          string `json:"resolver"`
	CongestionControl string `json:"congestion_control,omitempty"`
	ListenHost        string `json:"listen_host,omitempty"`
	ListenPort        int    `json:"listen_port,omitempty"`
}

// BuildSlipstreamConfig validates and renders the Slipstream config.
func BuildSlipstreamConfig(n model.Node) (SlipstreamConfig, error) {
	p := n.Params
	domain := firstNonEmpty(p["domain"], n.Address)
	if domain == "" || !strings.Contains(domain, ".") || net.ParseIP(domain) != nil {
		return SlipstreamConfig{}, adapterReadyErr("Slipstream بدون دامنهٔ تونل و سرور Slipstream کار نمی‌کند")
	}
	resolver := firstNonEmpty(p["resolver"], "8.8.8.8:53")
	if _, _, err := net.SplitHostPort(resolver); err != nil {
		return SlipstreamConfig{}, fmt.Errorf("slipstream resolver must be host:port, got %q", resolver)
	}
	cc := strings.ToLower(p["congestion_control"])
	switch cc {
	case "", "bbr", "cubic", "reno":
	default:
		return SlipstreamConfig{}, fmt.Errorf("slipstream congestion_control must be bbr, cubic or reno")
	}
	return SlipstreamConfig{Domain: domain, Resolver: resolver, CongestionControl: cc}, nil
}

// slipstreamArgs renders the full slipstream-client command line from the
// validated config: QUIC-over-DNS tunnel to the delegated domain through
// a recursive resolver, exposed as a local TCP (SOCKS) listener.
func slipstreamArgs(host, port string, n model.Node) ([]string, error) {
	cfg, err := BuildSlipstreamConfig(n)
	if err != nil {
		return nil, err
	}
	args := []string{
		"--tcp-listen-host", host,
		"--tcp-listen-port", port,
		"--resolver", cfg.Resolver,
		"--domain", cfg.Domain,
	}
	if cfg.CongestionControl != "" {
		args = append(args, "--congestion-control", cfg.CongestionControl)
	}
	return args, nil
}

// ConjureConfig is the validated client config for the Conjure sidecar
// (refraction networking). It is also the documented SHAH feed contract
// for conjure:// nodes. The live path needs the conjure-client binary, a
// registrar and a refraction station; without a registrar in the node
// there is nothing honest to dial, so start fails with ErrAdapterReady.
type ConjureConfig struct {
	Registrar string `json:"registrar"`
	Phantom   string `json:"phantom,omitempty"`
	Transport string `json:"transport,omitempty"` // tcp | tls
	Socks     string `json:"socks,omitempty"`
}

// BuildConjureConfig validates and renders the Conjure config.
func BuildConjureConfig(n model.Node) (ConjureConfig, error) {
	registrar := firstNonEmpty(n.Params["registrar"], n.Params["registrar_url"])
	if registrar == "" {
		return ConjureConfig{}, adapterReadyErr("Conjure نیازمند سرور ثبت‌کننده (registrar) است و در این کانفیگ نیست")
	}
	u, err := url.Parse(registrar)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
		return ConjureConfig{}, fmt.Errorf("conjure registrar must be an https:// URL")
	}
	transport := strings.ToLower(n.Params["transport"])
	switch transport {
	case "", "tcp", "tls":
	default:
		return ConjureConfig{}, fmt.Errorf("conjure transport must be tcp or tls")
	}
	return ConjureConfig{
		Registrar: registrar,
		Phantom:   n.Params["phantom"],
		Transport: transport,
	}, nil
}

// conjureArgs renders the full conjure-client command line from the
// validated config.
func conjureArgs(listenAddr string, n model.Node) ([]string, error) {
	cfg, err := BuildConjureConfig(n)
	if err != nil {
		return nil, err
	}
	args := []string{"--registrar", cfg.Registrar, "--socks", listenAddr}
	if cfg.Phantom != "" {
		args = append(args, "--phantom", cfg.Phantom)
	}
	if cfg.Transport != "" {
		args = append(args, "--transport", cfg.Transport)
	}
	return args, nil
}
