package parser

import (
	"encoding/base64"
	"net/url"
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func wgKey(b byte) string {
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = b
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func TestParseAmneziaWG(t *testing.T) {
	uri := "amneziawg://" + url.QueryEscape(wgKey(1)) + "@awg.example.com:51820?publickey=" +
		url.QueryEscape(wgKey(2)) + "&address=10.8.0.2/32&jc=4&jmin=40&jmax=70&s1=15&s2=20&h1=111&h2=222&h3=333&h4=444#AWG-DE"
	n, err := ParseURI(uri)
	if err != nil {
		t.Fatalf("amneziawg parse: %v", err)
	}
	if n.Engine != model.CoreAmneziaWG || n.Protocol != "amneziawg" || n.Port != 51820 {
		t.Fatalf("unexpected node: %+v", n)
	}
	if n.Params["jc"] != "4" || n.Params["h4"] != "444" || n.Params["address"] != "10.8.0.2/32" {
		t.Fatalf("obfuscation params lost: %v", n.Params)
	}
	if n.Params["privatekey"] != wgKey(1) || n.Params["publickey"] != wgKey(2) {
		t.Fatalf("keys lost: %v", n.Params)
	}
}

func TestParseAmneziaWGRejectsBadObfuscation(t *testing.T) {
	base := "awg://" + url.QueryEscape(wgKey(1)) + "@h.example.com:51820?publickey=" +
		url.QueryEscape(wgKey(2)) + "&address=10.0.0.2/32"
	for _, suffix := range []string{"&jc=999", "&jmin=80&jmax=40", "&h1=5&h2=5", "&s1=-1"} {
		if _, err := ParseURI(base + suffix); err == nil {
			t.Fatalf("expected rejection for %s", suffix)
		}
	}
	if _, err := ParseURI("amneziawg://notakey@h.example.com:51820?publickey=x&address=10.0.0.2/32"); err == nil {
		t.Fatal("invalid keys must be rejected")
	}
	if _, err := ParseURI("wireguard://" + url.QueryEscape(wgKey(1)) + "@h.example.com:51820?publickey=" + url.QueryEscape(wgKey(2))); err == nil {
		t.Fatal("missing interface address must be rejected")
	}
}

func TestParseWaveProtocols(t *testing.T) {
	cases := []struct {
		uri      string
		protocol string
		engine   model.CoreKind
		check    func(model.Node) bool
	}{
		{"masque://user:pass@masque.example.com:443?sni=masque.example.com#M", "masque", model.CoreMASQUE,
			func(n model.Node) bool { return n.Params["path"] == "/.well-known/masque/ip/*/*/" }},
		{"naive://user:pass@naive.example.com:443?quic=1#N", "naive", model.CoreSingBox,
			func(n model.Node) bool { return n.Params["username"] == "user" && n.Params["quic"] == "1" }},
		{"shadowtls://pw@st.example.com:443?sni=www.microsoft.com&version=3&inner=shadowsocks&inner_method=aes-256-gcm&inner_password=innerpw#ST",
			"shadowtls", model.CoreSingBox,
			func(n model.Node) bool { return n.Params["sni"] == "www.microsoft.com" && n.Params["version"] == "3" }},
		{"anytls://pw@any.example.com:443?sni=any.example.com#A", "anytls", model.CoreSingBox,
			func(n model.Node) bool { return n.Params["password"] == "pw" }},
		{"byedpi://local?split=1&disorder=1+s&tlsrec=1+s#B", "byedpi", model.CoreByeDPI,
			func(n model.Node) bool { return n.Address == "local" && n.Params["split"] == "1" }},
		{"dnstt://t.example.com?pubkey=" + strings.Repeat("ab", 32) + "&resolver_type=udp&resolver=8.8.8.8:53#D",
			"dnstt", model.CoreDNSTT,
			func(n model.Node) bool { return n.Params["domain"] == "t.example.com" && n.Port == 53 }},
		{"slipstream://t.example.com?resolver=8.8.8.8:53&congestion_control=bbr#S", "slipstream", model.CoreSlipstream,
			func(n model.Node) bool { return n.Params["domain"] == "t.example.com" }},
		{"webtunnel://192.0.2.1:443?url=https%3A%2F%2Fwt.example.com%2Fsecret&ver=0.0.3#W", "webtunnel", model.CoreWebTunnel,
			func(n model.Node) bool { return strings.HasPrefix(n.Params["url"], "https://") }},
		{"snowflake://192.0.2.3:80?url=https%3A%2F%2Fbroker.example.com%2F&fronts=cdn.example.com&ice=stun%3Astun.example.com%3A3478#SF",
			"snowflake", model.CoreSnowflake,
			func(n model.Node) bool { return n.Params["fronts"] == "cdn.example.com" }},
		{"conjure://192.0.2.1:443?registrar=https%3A%2F%2Freg.example.com%2Fregister#C", "conjure", model.CoreConjure,
			func(n model.Node) bool { return strings.HasPrefix(n.Params["registrar"], "https://") }},
	}
	for _, c := range cases {
		n, err := ParseURI(c.uri)
		if err != nil {
			t.Fatalf("%s: %v", c.protocol, err)
		}
		if n.Protocol != c.protocol || n.Engine != c.engine {
			t.Fatalf("%s: got %s/%s", c.protocol, n.Protocol, n.Engine)
		}
		if !c.check(n) {
			t.Fatalf("%s: params wrong: %v", c.protocol, n.Params)
		}
	}
}

func TestParseWaveRejectsIncomplete(t *testing.T) {
	for _, uri := range []string{
		"naive://@h.example.com:443",
		"shadowtls://@203.0.113.9:443", // v3 without password and without sni
		"shadowtls://pw@h.example.com:443?version=9",
		"anytls://@h.example.com:443",
		"dnstt://t.example.com?pubkey=xyz",
		"slipstream://t.example.com?congestion_control=fast",
		"webtunnel://192.0.2.1:443?url=http://insecure.example.com/",
		"snowflake://192.0.2.3:80",
		"conjure://?registrar=http://reg.example.com/",
		"byedpi://local?split=1%3Brm",
	} {
		if _, err := ParseURI(uri); err == nil {
			t.Fatalf("expected rejection: %s", uri)
		}
	}
}
