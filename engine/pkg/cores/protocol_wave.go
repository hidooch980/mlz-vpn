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
// documented MLZ feed contract for masque:// nodes.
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

// slipstreamArgs renders slipstream-client flags: QUIC-over-DNS tunnel to
// the delegated domain through a recursive resolver.
func slipstreamArgs(host, port string, n model.Node) ([]string, error) {
	p := n.Params
	domain := firstNonEmpty(p["domain"], n.Address)
	if domain == "" {
		return nil, adapterReadyErr("Slipstream بدون دامنهٔ تونل و سرور Slipstream کار نمی‌کند")
	}
	resolver := firstNonEmpty(p["resolver"], "8.8.8.8:53")
	args := []string{
		"--tcp-listen-host", host,
		"--tcp-listen-port", port,
		"--resolver", resolver,
		"--domain", domain,
	}
	if cc := strings.ToLower(p["congestion_control"]); cc != "" {
		args = append(args, "--congestion-control", cc)
	}
	return args, nil
}

// conjureArgs renders the Conjure client adapter flags. Conjure needs a
// registrar and a refraction-networking station; without a registrar URL in
// the node there is nothing honest to dial.
func conjureArgs(listenAddr string, n model.Node) ([]string, error) {
	registrar := firstNonEmpty(n.Params["registrar"], n.Params["registrar_url"])
	if registrar == "" {
		return nil, adapterReadyErr("Conjure نیازمند سرور ثبت‌کننده (registrar) است و در این کانفیگ نیست")
	}
	args := []string{"--registrar", registrar, "--socks", listenAddr}
	if phantom := n.Params["phantom"]; phantom != "" {
		args = append(args, "--phantom", phantom)
	}
	return args, nil
}
