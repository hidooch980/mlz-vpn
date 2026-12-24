package parser

// Competitor-gap wave locks: subscription format auto-detection and
// parsing for Clash YAML, sing-box JSON, V2Ray base64 and raw URI lists,
// all normalized to the same Node/Params shape.

import (
	"encoding/base64"
	"strings"
	"testing"
)

const clashYAML = `
port: 7890
proxies:
  - name: "🇩🇪 DE Reality"
    type: vless
    server: de.example.com
    port: 443
    uuid: 11111111-1111-1111-1111-111111111111
    network: tcp
    tls: true
    servername: www.microsoft.com
    flow: xtls-rprx-vision
    client-fingerprint: chrome
    reality-opts:
      public-key: jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0
      short-id: "0123"
  - name: SS Node
    type: ss
    server: ss.example.com
    port: 8388
    cipher: aes-256-gcm
    password: secret
  - {name: Trojan WS, type: trojan, server: tr.example.com, port: 443, password: pw, sni: tr.example.com, network: ws, ws-opts: {path: /tr, headers: {Host: cdn.example.com}}}
  - name: Hy2
    type: hysteria2
    server: hy.example.com
    port: 443
    password: pw
    obfs: salamander
    obfs-password: obfspw
    sni: hy.example.com
  - name: Insecure Trojan
    type: trojan
    server: bad.example.com
    port: 443
    password: pw
    skip-cert-verify: true
  - name: WG
    type: wireguard
    server: wg.example.com
    port: 51820
    private-key: AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=
    public-key: AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=
    ip: 10.0.0.2/32
  - name: Broken
    type: vless
    server: ""
    port: 443
proxy-groups:
  - name: AUTO
    type: url-test
    proxies: [SS Node]
`

const singBoxJSON = `{
  "log": {"level": "warn"},
  "outbounds": [
    {"type": "vless", "tag": "🇳🇱 NL", "server": "nl.example.com", "server_port": 443,
     "uuid": "11111111-1111-1111-1111-111111111111", "flow": "xtls-rprx-vision",
     "tls": {"enabled": true, "server_name": "www.microsoft.com",
             "utls": {"enabled": true, "fingerprint": "chrome"},
             "reality": {"enabled": true, "public_key": "jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0", "short_id": "0123"}}},
    {"type": "shadowsocks", "tag": "SS", "server": "ss.example.com", "server_port": 8388,
     "method": "aes-256-gcm", "password": "secret"},
    {"type": "selector", "tag": "proxy", "outbounds": ["SS"]},
    {"type": "direct", "tag": "direct"},
    {"type": "trojan", "tag": "chained", "server": "ch.example.com", "server_port": 443,
     "password": "pw", "detour": "SS",
     "tls": {"enabled": true, "server_name": "ch.example.com"}}
  ],
  "endpoints": [
    {"type": "wireguard", "tag": "wg", "mtu": 1280, "address": ["10.0.0.2/32"],
     "private_key": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
     "peers": [{"address": "wg.example.com", "port": 51820,
                "public_key": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}]}
  ]
}`

const uriList = "vless://11111111-1111-1111-1111-111111111111@de.example.com:443?security=tls&sni=de.example.com#DE\n" +
	"trojan://pw@tr.example.com:443?sni=tr.example.com#TR\n"

func TestDetectSubscriptionFormat(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want SubscriptionFormat
	}{
		{"clash", clashYAML, FormatClashYAML},
		{"singbox", singBoxJSON, FormatSingBoxJSON},
		{"uri", uriList, FormatURIList},
		{"b64-uri", base64.StdEncoding.EncodeToString([]byte(uriList)), FormatV2RayB64},
		{"b64-clash", base64.StdEncoding.EncodeToString([]byte(clashYAML)), FormatClashYAML},
		{"b64-singbox", base64.StdEncoding.EncodeToString([]byte(singBoxJSON)), FormatSingBoxJSON},
		{"empty", "  ", FormatUnknown},
		{"junk", "hello world", FormatUnknown},
	}
	for _, tc := range cases {
		if got := DetectSubscriptionFormat(tc.raw); got != tc.want {
			t.Fatalf("%s: detect=%s want %s", tc.name, got, tc.want)
		}
	}
}

func TestParseClashYAMLSubscription(t *testing.T) {
	nodes := ParseSubscriptionText(clashYAML)
	if len(nodes) != 6 {
		t.Fatalf("want 6 clash nodes (broken skipped), got %d: %+v", len(nodes), nodes)
	}
	byName := map[string]int{}
	for i, n := range nodes {
		byName[n.Name] = i
	}
	reality := nodes[byName["🇩🇪 DE Reality"]]
	if reality.Protocol != "vless" || reality.Params["security"] != "reality" ||
		reality.Params["pbk"] == "" || reality.Params["sid"] != "0123" ||
		reality.Params["flow"] != "xtls-rprx-vision" || reality.Region != "DE" {
		t.Fatalf("clash reality node wrong: %+v", reality)
	}
	ss := nodes[byName["SS Node"]]
	if ss.Protocol != "shadowsocks" || ss.Params["method"] != "aes-256-gcm" {
		t.Fatalf("clash ss node wrong: %+v", ss)
	}
	trojan := nodes[byName["Trojan WS"]]
	if trojan.Params["type"] != "ws" || trojan.Params["path"] != "/tr" ||
		trojan.Params["host"] != "cdn.example.com" || trojan.Params["security"] != "tls" {
		t.Fatalf("clash trojan ws node wrong: %+v", trojan)
	}
	hy2 := nodes[byName["Hy2"]]
	if hy2.Protocol != "hysteria2" || hy2.Params["obfs"] != "salamander" {
		t.Fatalf("clash hy2 node wrong: %+v", hy2)
	}
	insecure := nodes[byName["Insecure Trojan"]]
	if !IsInsecureTLS(insecure) {
		t.Fatal("skip-cert-verify must surface as insecure for filtering")
	}
	wg := nodes[byName["WG"]]
	if wg.Protocol != "wireguard" || wg.Params["address"] != "10.0.0.2/32" ||
		wg.Params["privatekey"] == "" || wg.Params["publickey"] == "" {
		t.Fatalf("clash wireguard node wrong: %+v", wg)
	}
}

func TestParseSingBoxJSONSubscription(t *testing.T) {
	nodes := ParseSubscriptionText(singBoxJSON)
	if len(nodes) != 3 {
		t.Fatalf("want 3 sing-box nodes (selector/direct/detoured skipped), got %d: %+v", len(nodes), nodes)
	}
	var vless, wgFound bool
	for _, n := range nodes {
		switch n.Protocol {
		case "vless":
			vless = true
			if n.Params["security"] != "reality" || n.Params["pbk"] == "" ||
				n.Params["fp"] != "chrome" || n.Region != "NL" {
				t.Fatalf("singbox vless wrong: %+v", n)
			}
		case "wireguard":
			wgFound = true
			if n.Address != "wg.example.com" || n.Params["address"] != "10.0.0.2/32" {
				t.Fatalf("singbox wg endpoint wrong: %+v", n)
			}
		case "trojan":
			t.Fatal("detoured chain member must be skipped, not imported bare")
		}
	}
	if !vless || !wgFound {
		t.Fatal("singbox vless/wireguard missing")
	}
}

func TestParseBase64AndRawURIListStillWork(t *testing.T) {
	for _, raw := range []string{
		uriList,
		base64.StdEncoding.EncodeToString([]byte(uriList)),
		base64.RawURLEncoding.EncodeToString([]byte(uriList)),
	} {
		nodes := ParseSubscriptionText(raw)
		if len(nodes) != 2 || nodes[0].Protocol != "vless" || nodes[1].Protocol != "trojan" {
			t.Fatalf("uri list parse broke: %+v", nodes)
		}
	}
	// Base64-wrapped Clash also parses end to end.
	nodes := ParseSubscriptionText(base64.StdEncoding.EncodeToString([]byte(clashYAML)))
	if len(nodes) != 6 {
		t.Fatalf("b64 clash: want 6 nodes, got %d", len(nodes))
	}
	if !strings.Contains(nodes[0].Address, "example.com") {
		t.Fatalf("unexpected node: %+v", nodes[0])
	}
}

func TestSocksAndHTTPProxyURIs(t *testing.T) {
	n, err := ParseURI("socks5://user:pass@socks.example.com:1080#S")
	if err != nil || n.Protocol != "socks" || n.Params["username"] != "user" || n.Port != 1080 {
		t.Fatalf("socks5 uri: %+v %v", n, err)
	}
	n, err = ParseURI("http://user:pass@http.example.com:8080#H")
	if err != nil || n.Protocol != "http" || n.Params["password"] != "pass" {
		t.Fatalf("http uri: %+v %v", n, err)
	}
}
