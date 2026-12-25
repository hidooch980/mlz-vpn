package parser

// Wave 1.2.0 protocol-wave URI schemes. Every scheme here is a real,
// documented SHAH feed format: the signed feed (or a user subscription) may
// carry these URIs, the parser validates the credentials/keys the transport
// cannot work without, and the config builders / sidecar adapters consume
// exactly the Params produced here. A node whose server or binary is absent
// still parses — it fails closed at connect time with a labelled error,
// never as a fabricated success.

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// waveSchemes maps a URI scheme to its normalized protocol and engine.
var waveSchemes = map[string]struct {
	protocol string
	engine   model.CoreKind
}{
	"amneziawg":  {"amneziawg", model.CoreAmneziaWG},
	"awg":        {"amneziawg", model.CoreAmneziaWG},
	"wireguard":  {"wireguard", model.CoreSingBox},
	"wg":         {"wireguard", model.CoreSingBox},
	"masque":     {"masque", model.CoreMASQUE},
	"naive":      {"naive", model.CoreSingBox},
	"naiveproxy": {"naive", model.CoreSingBox},
	"shadowtls":  {"shadowtls", model.CoreSingBox},
	"anytls":     {"anytls", model.CoreSingBox},
	"byedpi":     {"byedpi", model.CoreByeDPI},
	"dnstt":      {"dnstt", model.CoreDNSTT},
	"slipstream": {"slipstream", model.CoreSlipstream},
	"webtunnel":  {"webtunnel", model.CoreWebTunnel},
	"snowflake":  {"snowflake", model.CoreSnowflake},
	"conjure":    {"conjure", model.CoreConjure},
	// Plain SOCKS5 / HTTP proxy servers (personal configs, Clash imports).
	"socks":  {"socks", model.CoreSingBox},
	"socks5": {"socks", model.CoreSingBox},
	"http":   {"http", model.CoreSingBox},
}

// IsWaveScheme reports whether scheme belongs to the 1.2.0 protocol wave.
func IsWaveScheme(scheme string) bool {
	_, ok := waveSchemes[strings.ToLower(strings.TrimSpace(scheme))]
	return ok
}

func parseWaveURI(u *url.URL, scheme, rawURI string) (model.Node, error) {
	spec := waveSchemes[scheme]
	params := make(map[string]string)
	for k, v := range u.Query() {
		if len(v) > 0 {
			key := strings.ToLower(strings.TrimSpace(k))
			params[key] = normalizeParamValue(key, v[0])
		}
	}
	host := u.Hostname()
	port := parsePortOrDefault(u.Port(), 0)
	user, pass, hasPass := "", "", false
	if u.User != nil {
		user = u.User.Username()
		pass, hasPass = u.User.Password()
	}

	node := model.Node{
		Engine:   spec.engine,
		Protocol: spec.protocol,
		Address:  host,
		Port:     port,
		RawURI:   rawURI,
		Params:   params,
	}

	switch spec.protocol {
	case "amneziawg", "wireguard":
		if err := parseWireGuardLike(&node, user, params, spec.protocol == "amneziawg"); err != nil {
			return model.Node{}, err
		}
	case "masque":
		if host == "" {
			return model.Node{}, errors.New("masque requires a server host")
		}
		if node.Port == 0 {
			node.Port = 443
		}
		if user != "" {
			params["username"] = user
		}
		if hasPass {
			params["password"] = pass
		}
		if params["path"] == "" {
			// RFC 9484 CONNECT-IP well-known URI template.
			params["path"] = "/.well-known/masque/ip/*/*/"
		}
		if params["sni"] == "" && net.ParseIP(host) == nil {
			params["sni"] = host
		}
	case "naive":
		if host == "" {
			return model.Node{}, errors.New("naive requires a server host")
		}
		if node.Port == 0 {
			node.Port = 443
		}
		if user == "" {
			return model.Node{}, errors.New("naive requires username:password userinfo")
		}
		params["username"] = user
		if hasPass {
			params["password"] = pass
		}
		if params["sni"] == "" && net.ParseIP(host) == nil {
			params["sni"] = host
		}
	case "shadowtls":
		if host == "" {
			return model.Node{}, errors.New("shadowtls requires a server host")
		}
		if node.Port == 0 {
			node.Port = 443
		}
		pw := firstParam(params, "password")
		if pw == "" {
			pw = user
			if hasPass {
				pw = user + ":" + pass
			}
		}
		version := 3
		if v := params["version"]; v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 3 {
				return model.Node{}, errors.New("shadowtls version must be 1, 2 or 3")
			}
			version = n
		}
		params["version"] = strconv.Itoa(version)
		if version >= 2 && pw == "" {
			return model.Node{}, errors.New("shadowtls v2/v3 requires a password")
		}
		if pw != "" {
			params["password"] = pw
		}
		sni := firstParam(params, "sni", "handshake", "server_name")
		if sni == "" && net.ParseIP(host) == nil {
			sni = host
		}
		if sni == "" {
			return model.Node{}, errors.New("shadowtls requires an sni (handshake) host")
		}
		params["sni"] = sni
		if inner := strings.ToLower(params["inner"]); inner != "" && inner != "shadowsocks" && inner != "ss" {
			return model.Node{}, fmt.Errorf("shadowtls inner protocol %q is not supported (shadowsocks only)", inner)
		}
		if strings.ToLower(params["inner"]) != "" {
			if params["inner_method"] == "" || params["inner_password"] == "" {
				return model.Node{}, errors.New("shadowtls inner shadowsocks requires inner_method and inner_password")
			}
		}
	case "anytls":
		if host == "" {
			return model.Node{}, errors.New("anytls requires a server host")
		}
		if node.Port == 0 {
			node.Port = 443
		}
		pw := firstParam(params, "password")
		if pw == "" {
			pw = user
			if hasPass {
				pw = user + ":" + pass
			}
		}
		if pw == "" {
			return model.Node{}, errors.New("anytls requires a password")
		}
		params["password"] = pw
		if params["sni"] == "" && net.ParseIP(host) == nil {
			params["sni"] = host
		}
	case "byedpi":
		// ByeDPI is a local DPI-desync strategy, not a remote server. The
		// URI carries the strategy; the engine chains it in front of the
		// chosen proxy outbound (or fails closed without the ciadpi binary).
		node.Address = "local"
		node.Port = 0
		if err := validateByeDPIStrategy(params); err != nil {
			return model.Node{}, err
		}
	case "dnstt":
		domain := firstParam(params, "domain")
		if domain == "" {
			domain = host
		}
		if domain == "" || domain == "local" {
			return model.Node{}, errors.New("dnstt requires a tunnel domain")
		}
		pubkey := strings.ToLower(firstParam(params, "pubkey", "publickey", "public_key"))
		if len(pubkey) != 64 {
			return model.Node{}, errors.New("dnstt pubkey must be 64 hex characters")
		}
		if _, err := hex.DecodeString(pubkey); err != nil {
			return model.Node{}, errors.New("dnstt pubkey must be hex")
		}
		params["domain"] = domain
		params["pubkey"] = pubkey
		node.Address = domain
		node.Port = 53
	case "socks", "http":
		if host == "" {
			return model.Node{}, errors.New(spec.protocol + " requires a server host")
		}
		if node.Port == 0 {
			if spec.protocol == "socks" {
				node.Port = 1080
			} else {
				node.Port = 8080
			}
		}
		if user != "" {
			params["username"] = user
		}
		if hasPass {
			params["password"] = pass
		}
	case "slipstream":
		domain := firstParam(params, "domain")
		if domain == "" {
			domain = host
		}
		if domain == "" {
			return model.Node{}, errors.New("slipstream requires a tunnel domain")
		}
		params["domain"] = domain
		node.Address = domain
		node.Port = 53
		if cc := strings.ToLower(params["congestion_control"]); cc != "" && cc != "bbr" && cc != "cubic" && cc != "reno" {
			return model.Node{}, errors.New("slipstream congestion_control must be bbr, cubic or reno")
		}
	case "webtunnel":
		bridgeURL := firstParam(params, "url")
		if !strings.HasPrefix(strings.ToLower(bridgeURL), "https://") {
			return model.Node{}, errors.New("webtunnel requires an https:// bridge url")
		}
		if node.Address == "" {
			node.Address = "192.0.2.1" // bridge placeholder, as in Tor bridge lines
		}
		if node.Port == 0 {
			node.Port = 443
		}
		if params["ver"] == "" {
			params["ver"] = "0.0.3"
		}
	case "snowflake":
		if firstParam(params, "url") == "" && firstParam(params, "fronts") == "" {
			return model.Node{}, errors.New("snowflake requires a broker url or fronts")
		}
		if node.Address == "" {
			node.Address = "192.0.2.3"
		}
		if node.Port == 0 {
			node.Port = 80
		}
	case "conjure":
		registrar := firstParam(params, "registrar", "registrar_url")
		if registrar != "" && !strings.HasPrefix(strings.ToLower(registrar), "https://") {
			return model.Node{}, errors.New("conjure registrar must be an https:// URL")
		}
		if registrar == "" && host == "" {
			return model.Node{}, errors.New("conjure requires a registrar URL (نیازمند سرور/ثبت‌کننده Conjure)")
		}
		if node.Address == "" {
			node.Address = "192.0.2.1"
		}
		if node.Port == 0 {
			node.Port = 443
		}
	}

	node.Name = fallbackName(u.Fragment, net.JoinHostPort(node.Address, strconv.Itoa(node.Port)))
	return node, nil
}

func firstParam(p map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(p[k]); v != "" {
			return v
		}
	}
	return ""
}

// parseWireGuardLike validates WireGuard / AmneziaWG nodes. The private key
// arrives as URI userinfo (URL-escaped base64) or ?privatekey=; the peer
// public key and the interface address are mandatory — without them no
// config can handshake, so the node is rejected here instead of at runtime.
func parseWireGuardLike(node *model.Node, user string, params map[string]string, amnezia bool) error {
	if node.Address == "" {
		return errors.New(node.Protocol + " requires a server host")
	}
	if node.Port == 0 {
		node.Port = 51820
	}
	priv := firstParam(params, "privatekey", "private_key")
	if priv == "" {
		priv = user
	}
	if !validWGKey(priv) {
		return errors.New(node.Protocol + " requires a valid base64 private key")
	}
	pub := firstParam(params, "publickey", "public_key", "peer_public_key")
	if !validWGKey(pub) {
		return errors.New(node.Protocol + " requires a valid base64 peer public key (publickey=)")
	}
	addr := firstParam(params, "address", "interface_address", "ip")
	if addr == "" {
		return errors.New(node.Protocol + " requires an interface address (address=10.x.x.x/32)")
	}
	for _, a := range strings.Split(addr, ",") {
		a = strings.TrimSpace(a)
		if ip, _, err := net.ParseCIDR(a); err != nil || ip == nil {
			if net.ParseIP(a) == nil {
				return fmt.Errorf("%s interface address %q is not an IP or CIDR", node.Protocol, a)
			}
		}
	}
	params["privatekey"] = priv
	params["publickey"] = pub
	params["address"] = addr
	if psk := firstParam(params, "presharedkey", "preshared_key", "psk"); psk != "" {
		if !validWGKey(psk) {
			return errors.New(node.Protocol + " preshared key is not valid base64")
		}
		params["presharedkey"] = psk
	}
	if amnezia {
		if err := validateAmneziaParams(params); err != nil {
			return err
		}
	}
	return nil
}

func validWGKey(k string) bool {
	k = strings.TrimSpace(k)
	if k == "" {
		return false
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if raw, err := enc.DecodeString(k); err == nil && len(raw) == 32 {
			return true
		}
	}
	return false
}

// AmneziaWG obfuscation ranges (amneziawg-go / AmneziaVPN client):
// Jc junk packets 1..128, Jmin/Jmax junk sizes, S1/S2 handshake padding,
// H1..H4 magic header values (must be distinct), I1..I5 signature packets.
var amneziaRanges = map[string][2]int{
	"jc": {1, 128}, "jmin": {0, 1280}, "jmax": {0, 1280},
	"s1": {0, 1280}, "s2": {0, 1280},
	"h1": {1, 2147483647}, "h2": {1, 2147483647},
	"h3": {1, 2147483647}, "h4": {1, 2147483647},
}

func validateAmneziaParams(params map[string]string) error {
	seenH := map[string]string{}
	for key, r := range amneziaRanges {
		v := strings.TrimSpace(params[key])
		if v == "" {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < r[0] || n > r[1] {
			return fmt.Errorf("amneziawg %s must be an integer in [%d,%d]", strings.ToUpper(key), r[0], r[1])
		}
		params[key] = strconv.Itoa(n)
		if strings.HasPrefix(key, "h") {
			if prev, dup := seenH[params[key]]; dup {
				return fmt.Errorf("amneziawg %s and %s must differ", strings.ToUpper(prev), strings.ToUpper(key))
			}
			seenH[params[key]] = key
		}
	}
	jmin, jmax := params["jmin"], params["jmax"]
	if jmin != "" && jmax != "" {
		a, _ := strconv.Atoi(jmin)
		b, _ := strconv.Atoi(jmax)
		if a > b {
			return errors.New("amneziawg Jmin must not exceed Jmax")
		}
	}
	return nil
}

// validateByeDPIStrategy bounds the ciadpi desync knobs a feed may set, so a
// hostile or broken feed cannot pass arbitrary flags to the binary.
func validateByeDPIStrategy(params map[string]string) error {
	for _, key := range []string{"split", "disorder", "tlsrec", "oob", "fake"} {
		// In a URI query "+" decodes to a space; ciadpi positions are
		// written "1+s", so restore the plus instead of rejecting them.
		v := strings.ReplaceAll(strings.TrimSpace(params[key]), " ", "+")
		params[key] = v
		if v == "" {
			continue
		}
		// ciadpi position syntax: digits with optional +s/+h/+n suffixes.
		for _, r := range v {
			if !(r >= '0' && r <= '9') && r != '+' && r != 's' && r != 'h' && r != 'n' && r != '-' {
				return fmt.Errorf("byedpi %s has an invalid position %q", key, v)
			}
		}
	}
	if ttl := strings.TrimSpace(params["ttl"]); ttl != "" {
		n, err := strconv.Atoi(ttl)
		if err != nil || n < 1 || n > 255 {
			return errors.New("byedpi ttl must be in [1,255]")
		}
	}
	return nil
}
