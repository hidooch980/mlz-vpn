package cores

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

const testUUID = "11111111-1111-1111-1111-111111111111"
const testPBK = "jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0"

func singBoxOutbound(t *testing.T, n model.Node) (map[string]any, []byte) {
	t.Helper()
	data, err := BuildSingBoxConfig(SingBoxBuildOptions{TunnelMode: model.TunnelModeProxy, PrimaryNode: n})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	var cfg struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg.Outbounds[0], data
}

func checkWithSingBox(t *testing.T, name string, data []byte) {
	bin := os.Getenv("SINGBOX_BIN")
	if bin == "" {
		return
	}
	p := filepath.Join(t.TempDir(), name+".json")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(bin, "check", "-c", p).CombinedOutput(); err != nil {
		t.Fatalf("sing-box check failed: %v\n%s\n%s", err, out, data)
	}
}

func TestSingBoxRealityVisionUTLS(t *testing.T) {
	ob, data := singBoxOutbound(t, model.Node{Address: "203.0.113.10", Port: 443, Protocol: "vless", Params: map[string]string{
		"uuid": testUUID, "security": "reality", "flow": "xtls-rprx-vision", "pbk": testPBK, "sid": "0123abcd",
		"sni": "www.microsoft.com", "fp": "firefox",
	}})
	if ob["flow"] != "xtls-rprx-vision" {
		t.Fatalf("flow missing: %v", ob["flow"])
	}
	tls := ob["tls"].(map[string]any)
	if tls["server_name"] != "www.microsoft.com" {
		t.Fatalf("reality SNI: %v", tls["server_name"])
	}
	utls := tls["utls"].(map[string]any)
	if utls["fingerprint"] != "firefox" || utls["enabled"] != true {
		t.Fatalf("utls: %v", utls)
	}
	reality := tls["reality"].(map[string]any)
	if reality["public_key"] != testPBK || reality["short_id"] != "0123abcd" {
		t.Fatalf("reality: %v", reality)
	}
	if _, frag := tls["fragment"]; frag {
		t.Fatal("reality must not get TLS fragmentation")
	}
	// default fingerprint when none given
	ob2, _ := singBoxOutbound(t, model.Node{Address: "203.0.113.10", Port: 443, Protocol: "vless", Params: map[string]string{
		"uuid": testUUID, "security": "reality", "pbk": testPBK, "sni": "www.microsoft.com", "tls_fragment": "1",
	}})
	if fp := ob2["tls"].(map[string]any)["utls"].(map[string]any)["fingerprint"]; fp != "chrome" {
		t.Fatalf("default reality fingerprint = %v", fp)
	}
	if _, frag := ob2["tls"].(map[string]any)["fragment"]; frag {
		t.Fatal("reality must ignore tls_fragment")
	}
	checkWithSingBox(t, "reality", data)
}

func TestSingBoxCDNWebSocketSNIAndHostSeparate(t *testing.T) {
	ob, data := singBoxOutbound(t, model.Node{Address: "104.18.1.1", Port: 2053, Protocol: "vless", Params: map[string]string{
		"uuid": testUUID, "security": "tls", "type": "ws", "path": "/ws", "sni": "front.example.com", "host": "origin.example.com",
		"fp": "chrome", "ed": "2048", "tls_fragment": "1", "tls_fragment_delay": "300ms", "tls_record_fragment": "true",
	}})
	tls := ob["tls"].(map[string]any)
	if tls["server_name"] != "front.example.com" {
		t.Fatalf("sni: %v", tls["server_name"])
	}
	if tls["fragment"] != true || tls["record_fragment"] != true || tls["fragment_fallback_delay"] != "300ms" {
		t.Fatalf("fragment options: %v", tls)
	}
	tr := ob["transport"].(map[string]any)
	if tr["headers"].(map[string]any)["Host"] != "origin.example.com" {
		t.Fatalf("host header: %v", tr)
	}
	if tr["max_early_data"] != float64(2048) {
		t.Fatalf("early data: %v", tr)
	}
	checkWithSingBox(t, "cdn-ws", data)

	// Clean-IP clone with only SNI: SNI doubles as Host.
	ob2, data2 := singBoxOutbound(t, model.Node{Address: "104.18.1.1", Port: 443, Protocol: "trojan", Params: map[string]string{
		"password": "x", "type": "ws", "path": "/t", "sni": "cdn.example.com",
	}})
	if h := ob2["transport"].(map[string]any)["headers"].(map[string]any)["Host"]; h != "cdn.example.com" {
		t.Fatalf("sni fallback host = %v", h)
	}
	checkWithSingBox(t, "cdn-ws-sni", data2)

	ob3, data3 := singBoxOutbound(t, model.Node{Address: "104.18.1.1", Port: 443, Protocol: "vless", Params: map[string]string{
		"uuid": testUUID, "security": "tls", "type": "grpc", "servicename": "gun", "sni": "cdn.example.com",
	}})
	if ob3["transport"].(map[string]any)["service_name"] != "gun" {
		t.Fatalf("grpc: %v", ob3["transport"])
	}
	checkWithSingBox(t, "cdn-grpc", data3)
}

func xrayStream(t *testing.T, n model.Node) map[string]any {
	t.Helper()
	data, err := BuildXrayChainConfig(XrayChainOptions{ListenAddr: "127.0.0.1:20808", SocksUser: "u", SocksPass: "p", Node: n, EnableFragment: true})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	var cfg struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if bin := os.Getenv("XRAY_BIN"); bin != "" {
		p := filepath.Join(t.TempDir(), "x.json")
		_ = os.WriteFile(p, data, 0o600)
		if out, err := exec.Command(bin, "run", "-test", "-c", p).CombinedOutput(); err != nil {
			t.Fatalf("xray test failed: %v\n%s\n%s", err, out, data)
		}
	}
	return cfg.Outbounds[0]
}

func TestXrayXHTTPBehindCDNWithPadding(t *testing.T) {
	ob := xrayStream(t, model.Node{Address: "104.18.2.2", Port: 443, Protocol: "vless", Engine: model.CoreXray, Params: map[string]string{
		"uuid": testUUID, "security": "tls", "type": "xhttp", "path": "/xh", "mode": "packet-up",
		"sni": "front.example.com", "host": "origin.example.com", "fp": "chrome", "x_padding": "100-1000",
	}})
	st := ob["streamSettings"].(map[string]any)
	if st["network"] != "xhttp" {
		t.Fatalf("network: %v", st["network"])
	}
	x := st["xhttpSettings"].(map[string]any)
	if x["host"] != "origin.example.com" || x["mode"] != "packet-up" || x["path"] != "/xh" {
		t.Fatalf("xhttp: %v", x)
	}
	if x["extra"].(map[string]any)["xPaddingBytes"] != "100-1000" {
		t.Fatalf("padding: %v", x["extra"])
	}
	if st["tlsSettings"].(map[string]any)["serverName"] != "front.example.com" {
		t.Fatalf("sni: %v", st["tlsSettings"])
	}
	if st["sockopt"].(map[string]any)["dialerProxy"] != "fragment-out" {
		t.Fatal("xray fragment chain missing")
	}
}

func TestXrayRealityVisionXHTTP(t *testing.T) {
	ob := xrayStream(t, model.Node{Address: "203.0.113.10", Port: 443, Protocol: "vless", Engine: model.CoreXray, Params: map[string]string{
		"uuid": testUUID, "security": "reality", "flow": "xtls-rprx-vision", "pbk": testPBK, "sid": "ab", "sni": "www.microsoft.com", "fp": "safari",
	}})
	user := ob["settings"].(map[string]any)["vnext"].([]any)[0].(map[string]any)["users"].([]any)[0].(map[string]any)
	if user["flow"] != "xtls-rprx-vision" {
		t.Fatalf("flow: %v", user)
	}
	r := ob["streamSettings"].(map[string]any)["realitySettings"].(map[string]any)
	if r["fingerprint"] != "safari" || r["serverName"] != "www.microsoft.com" || r["publicKey"] != testPBK {
		t.Fatalf("reality: %v", r)
	}
	ob2 := xrayStream(t, model.Node{Address: "203.0.113.10", Port: 443, Protocol: "vless", Engine: model.CoreXray, Params: map[string]string{
		"uuid": testUUID, "security": "reality", "type": "xhttp", "pbk": testPBK, "sni": "www.microsoft.com",
		"extra": `{"xmux":{"maxConcurrency":"16-32"}}`,
	}})
	x := ob2["streamSettings"].(map[string]any)["xhttpSettings"].(map[string]any)
	if _, ok := x["extra"].(map[string]any)["xmux"]; !ok {
		t.Fatalf("extra passthrough: %v", x)
	}
}

func TestDNSTTArgs(t *testing.T) {
	key := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	cases := []struct {
		params map[string]string
		want   []string
	}{
		{map[string]string{"domain": "t.example.com", "pubkey": key, "resolver_type": "udp", "resolver": "178.22.122.100:53"},
			[]string{"-udp", "178.22.122.100:53", "-pubkey", key, "t.example.com", "127.0.0.1:7000"}},
		{map[string]string{"domain": "t.example.com", "pubkey": key, "resolver_type": "dot", "resolver": "dns.example:853"},
			[]string{"-dot", "dns.example:853", "-pubkey", key, "t.example.com", "127.0.0.1:7000"}},
		{map[string]string{"domain": "t.example.com", "pubkey": key},
			[]string{"-doh", "https://dns.google/dns-query", "-pubkey", key, "t.example.com", "127.0.0.1:7000"}},
	}
	for _, c := range cases {
		got, err := BuildSidecarCommand(model.CoreDNSTT, "127.0.0.1:7000", "u", "p", model.Node{Params: c.params})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(c.want) {
			t.Fatalf("got %v want %v", got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("got %v want %v", got, c.want)
			}
		}
	}
	if _, err := BuildSidecarCommand(model.CoreDNSTT, "127.0.0.1:7000", "u", "p", model.Node{Params: map[string]string{"domain": "t.example.com"}}); err == nil {
		t.Fatal("missing pubkey must fail")
	}
	if d, ok := AllInCatalog()[model.CoreDNSTT]; !ok || d.BinaryBase != "dnstt-client" || d.Tier != TierOnDemandBinary {
		t.Fatalf("dnstt catalog entry: %+v", d)
	}
}
