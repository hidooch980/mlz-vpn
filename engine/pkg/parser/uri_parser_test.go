package parser

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func TestParseURIs(t *testing.T) {
	vless := "vless://11111111-1111-1111-1111-111111111111@de.example.com:443?type=xhttp&security=reality&sni=cdn.example.com&pbk=abc&sid=12#DE-Xray"
	node, err := ParseURI(vless)
	if err != nil {
		t.Fatalf("unexpected error parsing vless xhttp: %v", err)
	}
	if node.Engine != model.CoreXray || node.Port != 443 || node.Name != "DE-Xray" {
		t.Fatalf("unexpected parsed vless node: %+v", node)
	}
	if node.Params["uuid"] != "11111111-1111-1111-1111-111111111111" {
		t.Fatalf("vless uuid lost: %+v", node.Params)
	}

	hy2 := "hysteria2://secret@nl.example.com:8443?sni=example.com#NL-HY2"
	hyNode, err := ParseURI(hy2)
	if err != nil {
		t.Fatalf("unexpected error parsing hy2: %v", err)
	}
	if hyNode.Engine != model.CoreSingBox || hyNode.Protocol != "hysteria2" {
		t.Fatalf("unexpected parsed hy2 node: %+v", hyNode)
	}
	if hyNode.Params["password"] != "secret" {
		t.Fatalf("hy2 password lost: %+v", hyNode.Params)
	}

	vmessRaw := `{"v":"2","ps":"VMess-Test","add":"fi.example.com","port":"443","id":"22222222-2222-2222-2222-222222222222","net":"ws","tls":"tls","sni":"fi.example.com","path":"/ws"}`
	vmessURI := "vmess://" + base64.StdEncoding.EncodeToString([]byte(vmessRaw))
	vmNode, err := ParseURI(vmessURI)
	if err != nil {
		t.Fatalf("unexpected error parsing vmess: %v", err)
	}
	if vmNode.Protocol != "vmess" || vmNode.Address != "fi.example.com" || vmNode.Port != 443 {
		t.Fatalf("unexpected parsed vmess node: %+v", vmNode)
	}
	if vmNode.Params["uuid"] != "22222222-2222-2222-2222-222222222222" || vmNode.Params["path"] != "/ws" {
		t.Fatalf("vmess params lost: %+v", vmNode.Params)
	}

	tuic := "tuic://33333333-3333-3333-3333-333333333333:pass@tu.example.com:443?congestion_control=bbr&alpn=h3#TU"
	tuicNode, err := ParseURI(tuic)
	if err != nil {
		t.Fatalf("unexpected error parsing tuic: %v", err)
	}
	if tuicNode.Params["uuid"] == "" || tuicNode.Params["password"] != "pass" {
		t.Fatalf("tuic credentials lost: %+v", tuicNode.Params)
	}

	trojan := "trojan://p%3Ass%40word@tr.example.com:443?sni=tr.example.com#TR"
	trojanNode, err := ParseURI(trojan)
	if err != nil {
		t.Fatalf("unexpected error parsing trojan: %v", err)
	}
	if trojanNode.Params["password"] != "p:ss@word" {
		t.Fatalf("trojan password not decoded: %+v", trojanNode.Params)
	}

	sub := base64.StdEncoding.EncodeToString([]byte(vless + "\n" + hy2))
	list := ParseSubscriptionText(sub)
	if len(list) != 2 {
		t.Fatalf("expected 2 nodes from base64 subscription, got %d", len(list))
	}
}

func TestParseShadowsocksCredentials(t *testing.T) {
	userInfo := base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:p@ss:word"))
	sip002 := "ss://" + userInfo + "@ss.example.com:8388#SS-SIP002"
	node, err := ParseURI(sip002)
	if err != nil {
		t.Fatalf("unexpected error parsing SIP002 ss: %v", err)
	}
	if node.Params["method"] != "aes-256-gcm" || node.Params["password"] != "p@ss:word" {
		t.Fatalf("SIP002 credentials lost: %+v", node.Params)
	}

	plain := "ss://chacha20-ietf-poly1305:secret@ss2.example.com:8389#SS-Plain"
	plainNode, err := ParseURI(plain)
	if err != nil {
		t.Fatalf("unexpected error parsing plain ss: %v", err)
	}
	if plainNode.Params["method"] != "chacha20-ietf-poly1305" || plainNode.Params["password"] != "secret" {
		t.Fatalf("plain credentials lost: %+v", plainNode.Params)
	}

	legacyPayload := base64.StdEncoding.EncodeToString([]byte("aes-128-gcm:legacy@pass@ss3.example.com:8390"))
	legacy := "ss://" + legacyPayload + "#SS-Legacy"
	legacyNode, err := ParseURI(legacy)
	if err != nil {
		t.Fatalf("unexpected error parsing legacy ss: %v", err)
	}
	if legacyNode.Params["password"] != "legacy@pass" {
		t.Fatalf("legacy password lost: %+v", legacyNode.Params)
	}
}

func TestParseRejectsMissingCredentials(t *testing.T) {
	for _, uri := range []string{
		"vless://@de.example.com:443",
		"trojan://@tr.example.com:443",
		"ss://@ss.example.com:8388",
		"tuic://uuid@tu.example.com:443",
	} {
		if _, err := ParseURI(uri); err == nil {
			t.Fatalf("expected error for missing credentials: %s", uri)
		}
	}
}

func TestParseSubscriptionFiltersInvalid(t *testing.T) {
	text := strings.Join([]string{
		"vless://11111111-1111-1111-1111-111111111111@a.example.com:443#A",
		"ss://broken",
		"trojan://pass@b.example.com:443#B",
	}, "\n")
	nodes := ParseSubscriptionText(text)
	if len(nodes) != 2 {
		t.Fatalf("expected 2 valid nodes, got %d", len(nodes))
	}
}

func TestRegionFromName(t *testing.T) {
	cases := map[string]string{
		"🇩🇪 Germany 1":          "DE",
		"fast 🇺🇸 24@channel":    "US",
		"🇬🇧🇫🇷 multi":            "GB",
		"no flag here":          "",
		"":                      "",
		"🇩 lone indicator":      "",
		"Telegram @x 🎃 pumpkin": "",
	}
	for name, want := range cases {
		if got := RegionFromName(name); got != want {
			t.Errorf("RegionFromName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestParseURIFillsRegionFromFlag(t *testing.T) {
	n, err := ParseURI("hysteria2://pw@nl.example.com:443?sni=a#%F0%9F%87%B3%F0%9F%87%B1%20NL-1")
	if err != nil {
		t.Fatal(err)
	}
	if n.Region != "NL" {
		t.Fatalf("expected region NL from flag emoji, got %q (name %q)", n.Region, n.Name)
	}
	n, err = ParseURI("hysteria2://pw@x.example.com:443#plain")
	if err != nil {
		t.Fatal(err)
	}
	if n.Region != "" {
		t.Fatalf("expected empty region without a flag, got %q", n.Region)
	}
}

func TestIsInsecureTLS(t *testing.T) {
	cases := map[string]bool{
		"hysteria2://pw@a.example.com:443?insecure=1&sni=a":                                           true,
		"hy2://pw@a.example.com:443/?insecure=1":                                                      true,
		"vless://11111111-1111-1111-1111-111111111111@a.example.com:443?security=tls&allowInsecure=1": true,
		"trojan://pw@a.example.com:443?allowInsecure=true":                                            true,
		"hysteria2://pw@a.example.com:443?insecure=0&sni=a":                                           false,
		"vless://11111111-1111-1111-1111-111111111111@a.example.com:443?security=tls&sni=a":           false,
		"ss://YWVzLTI1Ni1nY206cHc@1.2.3.4:8388#x":                                                     false,
	}
	for raw, want := range cases {
		n, err := ParseURI(raw)
		if err != nil {
			t.Fatalf("parse %q: %v", raw, err)
		}
		if got := IsInsecureTLS(n); got != want {
			t.Errorf("IsInsecureTLS(%q) = %v, want %v", raw, got, want)
		}
	}
}

// Wave 2.8.0: credential-less standard URIs must be rejected at parse
// time instead of burning a connect attempt in config building.
func TestParseStandardRejectsMissingCredentials(t *testing.T) {
	for _, uri := range []string{
		"vless://host.example:443?security=reality",
		"trojan://host.example:443",
		"hysteria2://host.example:443",
		"tuic://host.example:443",
		"ssconf://:443",
		"ssconf://host.example:99999",
	} {
		if _, err := ParseURI(uri); err == nil {
			t.Errorf("expected error for %s", uri)
		}
	}
}
