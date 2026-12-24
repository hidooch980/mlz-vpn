package cores

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func waveWGKey(b byte) string {
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = b
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func decodeCfg(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	return cfg
}

func outboundsOf(cfg map[string]any) []map[string]any {
	raw, _ := cfg["outbounds"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		if m, ok := r.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func findOutbound(cfg map[string]any, tag string) map[string]any {
	for _, ob := range outboundsOf(cfg) {
		if ob["tag"] == tag {
			return ob
		}
	}
	return nil
}

func TestAmneziaWGConfigAndFailClosed(t *testing.T) {
	node := model.Node{
		Engine: model.CoreAmneziaWG, Protocol: "amneziawg",
		Address: "awg.example.com", Port: 51820,
		Params: map[string]string{
			"privatekey": waveWGKey(1), "publickey": waveWGKey(2),
			"address": "10.8.0.2/32", "jc": "4", "jmin": "40", "jmax": "70",
			"s1": "15", "s2": "20", "h1": "111", "h2": "222", "h3": "333", "h4": "444",
		},
	}
	conf, err := BuildAmneziaWGConfig(node)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	for _, want := range []string{"Jc = 4", "Jmin = 40", "S1 = 15", "H4 = 444",
		"Endpoint = awg.example.com:51820", "AllowedIPs = 0.0.0.0/0, ::/0"} {
		if !strings.Contains(conf, want) {
			t.Fatalf("amneziawg conf missing %q:\n%s", want, conf)
		}
	}
	// Without the TUN sidecar adapter the command must fail closed, labelled.
	if _, err := BuildSidecarCommand(model.CoreAmneziaWG, "127.0.0.1:20801", "u", "p", node); !errors.Is(err, ErrAdapterReady) {
		t.Fatalf("amneziawg must fail closed adapter-ready, got %v", err)
	}
	// Catalog label is honest about the missing binary.
	if d := AllInCatalog()[model.CoreAmneziaWG]; !strings.Contains(d.StatusFA, "نیازمند باینری") {
		t.Fatalf("catalog status must label missing binary: %+v", d)
	}
}

func TestMASQUEConfigAndFailClosed(t *testing.T) {
	node := model.Node{
		Engine: model.CoreMASQUE, Protocol: "masque",
		Address: "masque.example.com", Port: 443,
		Params: map[string]string{"username": "u", "password": "p", "sni": "masque.example.com"},
	}
	data, err := BuildMASQUEConfig(node)
	if err != nil {
		t.Fatalf("masque config: %v", err)
	}
	var cfg MASQUEConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Path != "/.well-known/masque/ip/*/*/" || cfg.Server != "masque.example.com" {
		t.Fatalf("unexpected masque config: %+v", cfg)
	}
	if _, err := BuildSidecarCommand(model.CoreMASQUE, "127.0.0.1:20801", "u", "p", node); !errors.Is(err, ErrAdapterReady) {
		t.Fatalf("masque without binary config must fail closed, got %v", err)
	}
	node.Params["config_path"] = "/tmp/masque.json"
	args, err := BuildSidecarCommand(model.CoreMASQUE, "127.0.0.1:20801", "u", "p", node)
	if err != nil || len(args) != 7 || args[0] != "-c" || args[2] != "socks" {
		t.Fatalf("masque args: %v %v", args, err)
	}
}

func TestShadowTLSAnyTLSNaiveOutbounds(t *testing.T) {
	shadow := model.Node{
		Engine: model.CoreSingBox, Protocol: "shadowtls",
		Address: "st.example.com", Port: 443,
		Params: map[string]string{
			"password": "pw", "version": "3", "sni": "www.microsoft.com",
			"inner": "shadowsocks", "inner_method": "aes-256-gcm", "inner_password": "innerpw",
		},
	}
	data, err := BuildSingBoxConfig(SingBoxBuildOptions{TunnelMode: model.TunnelModeProxy, PrimaryNode: shadow})
	if err != nil {
		t.Fatalf("shadowtls config: %v", err)
	}
	cfg := decodeCfg(t, data)
	inner := findOutbound(cfg, "proxy-out")
	outer := findOutbound(cfg, "proxy-out-shadowtls")
	if inner == nil || outer == nil {
		t.Fatalf("shadowtls needs inner+outer outbounds: %v", outboundsOf(cfg))
	}
	if inner["type"] != "shadowsocks" || inner["detour"] != "proxy-out-shadowtls" {
		t.Fatalf("inner must detour through shadowtls: %v", inner)
	}
	if outer["type"] != "shadowtls" || outer["version"] != float64(3) {
		t.Fatalf("outer shadowtls wrong: %v", outer)
	}
	if tls, _ := outer["tls"].(map[string]any); tls["server_name"] != "www.microsoft.com" {
		t.Fatalf("shadowtls handshake SNI wrong: %v", outer["tls"])
	}

	anytls := model.Node{
		Engine: model.CoreSingBox, Protocol: "anytls",
		Address: "any.example.com", Port: 443,
		Params: map[string]string{"password": "pw", "sni": "any.example.com", "min_idle_session": "2"},
	}
	data, err = BuildSingBoxConfig(SingBoxBuildOptions{TunnelMode: model.TunnelModeProxy, PrimaryNode: anytls})
	if err != nil {
		t.Fatalf("anytls config: %v", err)
	}
	ob := findOutbound(decodeCfg(t, data), "proxy-out")
	if ob["type"] != "anytls" || ob["password"] != "pw" || ob["min_idle_session"] != float64(2) {
		t.Fatalf("anytls outbound wrong: %v", ob)
	}

	naive := model.Node{
		Engine: model.CoreSingBox, Protocol: "naive",
		Address: "naive.example.com", Port: 443,
		Params: map[string]string{"username": "u", "password": "p", "quic": "1", "sni": "naive.example.com"},
	}
	data, err = BuildSingBoxConfig(SingBoxBuildOptions{TunnelMode: model.TunnelModeProxy, PrimaryNode: naive})
	if err != nil {
		t.Fatalf("naive config: %v", err)
	}
	ob = findOutbound(decodeCfg(t, data), "proxy-out")
	if ob["type"] != "naive" || ob["quic"] != true || ob["username"] != "u" {
		t.Fatalf("naive outbound wrong: %v", ob)
	}
	// Sidecar form must use the node's credentials upstream, not local ones.
	args, err := BuildSidecarCommand(model.CoreNaiveProxy, "127.0.0.1:20801", "localu", "localp", naive)
	if err != nil || !strings.Contains(strings.Join(args, " "), "quic://u:p@naive.example.com:443") {
		t.Fatalf("naive sidecar args wrong: %v %v", args, err)
	}
}

func TestMultipathURLTestConfig(t *testing.T) {
	primary := model.Node{Engine: model.CoreSingBox, Protocol: "trojan", Address: "a.example.com", Port: 443,
		Params: map[string]string{"password": "pw", "sni": "a.example.com"}}
	secondary := model.Node{Engine: model.CoreSingBox, Protocol: "hysteria2", Address: "b.example.com", Port: 443,
		Params: map[string]string{"password": "pw", "sni": "b.example.com"}}
	data, err := BuildSingBoxConfig(SingBoxBuildOptions{
		TunnelMode: model.TunnelModeProxy, PrimaryNode: primary,
		SecondaryNode: &secondary, Multipath: true,
	})
	if err != nil {
		t.Fatalf("multipath config: %v", err)
	}
	cfg := decodeCfg(t, data)
	group := findOutbound(cfg, "proxy-out")
	if group == nil || group["type"] != "urltest" {
		t.Fatalf("proxy-out must be the urltest group: %v", group)
	}
	if group["interrupt_exist_connections"] != false {
		t.Fatalf("multipath must not interrupt live connections: %v", group)
	}
	if findOutbound(cfg, "proxy-a") == nil || findOutbound(cfg, "proxy-b") == nil {
		t.Fatalf("both paths must be configured: %v", outboundsOf(cfg))
	}
}

func TestECHAndFragmentAndRotation(t *testing.T) {
	node := model.Node{Engine: model.CoreSingBox, Protocol: "trojan", Address: "a.example.com", Port: 443,
		Params: map[string]string{
			"password": "pw", "sni": "a.example.com", "ech": "1",
			"tls_fragment": "1", "tls_record_fragment": "1", "fp": "firefox",
		}}
	data, err := BuildSingBoxConfig(SingBoxBuildOptions{TunnelMode: model.TunnelModeProxy, PrimaryNode: node, PreferDoQ: true})
	if err != nil {
		t.Fatalf("ech config: %v", err)
	}
	cfg := decodeCfg(t, data)
	ob := findOutbound(cfg, "proxy-out")
	tls, _ := ob["tls"].(map[string]any)
	ech, _ := tls["ech"].(map[string]any)
	if ech["enabled"] != true || ech["query_server_name"] != "a.example.com" {
		t.Fatalf("ech wrong: %v", tls)
	}
	if tls["fragment"] != true || tls["record_fragment"] != true {
		t.Fatalf("fragmentation wrong: %v", tls)
	}
	dns, _ := cfg["dns"].(map[string]any)
	if dns["final"] != "dns-remote-doq" {
		t.Fatalf("PreferDoQ must make DoQ final: %v", dns["final"])
	}
	// ECH + insecure is rejected, never silently dropped.
	node.Params["insecure"] = "1"
	if _, err := BuildSingBoxConfig(SingBoxBuildOptions{PrimaryNode: node}); err == nil {
		t.Fatal("ech+insecure must be rejected")
	}
	// Rotation never repeats the previous fingerprint.
	prev := ""
	for seed := uint64(0); seed < 50; seed++ {
		fp := RotateUTLSFingerprint(seed, prev)
		if fp == prev {
			t.Fatalf("rotation repeated %q at seed %d", fp, seed)
		}
		prev = fp
	}
}

func TestByeDPIChainAndStrategyArgs(t *testing.T) {
	args, err := BuildSidecarCommand(model.CoreByeDPI, "127.0.0.1:20801", "u", "p",
		model.Node{Protocol: "byedpi", Params: map[string]string{"split": "2", "disorder": "1+s", "ttl": "8"}})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--split 2", "--disorder 1+s", "--ttl 8"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("byedpi args missing %q: %s", want, joined)
		}
	}
	// Dialer chain: proxy outbound detours through the desync socks.
	primary := model.Node{Engine: model.CoreSingBox, Protocol: "trojan", Address: "a.example.com", Port: 443,
		Params: map[string]string{"password": "pw", "sni": "a.example.com"}}
	data, err := BuildSingBoxConfig(SingBoxBuildOptions{
		TunnelMode: model.TunnelModeProxy, PrimaryNode: primary,
		DialerSocks: "127.0.0.1:20801",
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := decodeCfg(t, data)
	if findOutbound(cfg, "proxy-out")["detour"] != "dpi-dialer-out" {
		t.Fatalf("proxy must detour through byedpi dialer: %v", outboundsOf(cfg))
	}
	if findOutbound(cfg, "dpi-dialer-out") == nil {
		t.Fatal("dpi dialer outbound missing")
	}
}

func TestSlipstreamConjureAndBridges(t *testing.T) {
	args, err := BuildSidecarCommand(model.CoreSlipstream, "127.0.0.1:20801", "u", "p",
		model.Node{Protocol: "slipstream", Address: "t.example.com",
			Params: map[string]string{"domain": "t.example.com", "resolver": "8.8.8.8:53", "congestion_control": "bbr"}})
	if err != nil || !strings.Contains(strings.Join(args, " "), "--domain t.example.com") {
		t.Fatalf("slipstream args: %v %v", args, err)
	}
	if _, err := BuildSidecarCommand(model.CoreConjure, "127.0.0.1:20801", "u", "p",
		model.Node{Protocol: "conjure", Params: map[string]string{}}); !errors.Is(err, ErrAdapterReady) {
		t.Fatalf("conjure without registrar must fail closed, got %v", err)
	}
	args, err = BuildSidecarCommand(model.CoreConjure, "127.0.0.1:20801", "u", "p",
		model.Node{Protocol: "conjure", Params: map[string]string{"registrar": "https://reg.example.com/"}})
	if err != nil || !strings.Contains(strings.Join(args, " "), "--registrar https://reg.example.com/") {
		t.Fatalf("conjure args: %v %v", args, err)
	}

	wt, err := BuildWebTunnelBridgeLine(model.Node{Protocol: "webtunnel", Address: "192.0.2.1", Port: 443,
		Params: map[string]string{"url": "https://wt.example.com/secret", "ver": "0.0.3"}})
	if err != nil || !strings.HasPrefix(wt, "webtunnel 192.0.2.1:443") || !strings.Contains(wt, "url=https://wt.example.com/secret") {
		t.Fatalf("webtunnel bridge line: %q %v", wt, err)
	}
	torrc, err := BuildTorrc(TorOptions{SocksPort: 40124, DataDir: "data", LyrebirdPath: "lyrebird.exe",
		WebTunnel: []string{wt}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(torrc, "ClientTransportPlugin webtunnel exec lyrebird.exe") ||
		!strings.Contains(torrc, "Bridge webtunnel ") {
		t.Fatalf("torrc missing webtunnel:\n%s", torrc)
	}
	// Healthy bridge selection: proven first, burned dropped.
	now := time.Now()
	picked := SelectHealthyBridges([]BridgeCandidate{
		{Line: "burned", SuccessEWMA: 0.1, Samples: 5, ConsecutiveFails: 4},
		{Line: "unknown"},
		{Line: "proven", SuccessEWMA: 0.95, Samples: 5, LastSuccess: now},
	}, 4, now)
	if len(picked) != 2 || picked[0] != "proven" || picked[1] != "unknown" {
		t.Fatalf("bridge selection wrong: %v", picked)
	}
}

func TestWireGuardEndpointConfig(t *testing.T) {
	node := model.Node{Engine: model.CoreSingBox, Protocol: "wireguard",
		Address: "wg.example.com", Port: 51820,
		Params: map[string]string{
			"privatekey": waveWGKey(1), "publickey": waveWGKey(2), "address": "10.0.0.2/32",
		}}
	data, err := BuildSingBoxConfig(SingBoxBuildOptions{TunnelMode: model.TunnelModeProxy, PrimaryNode: node})
	if err != nil {
		t.Fatalf("wireguard config: %v", err)
	}
	cfg := decodeCfg(t, data)
	eps, _ := cfg["endpoints"].([]any)
	if len(eps) != 1 {
		t.Fatalf("wireguard must be an endpoint: %v", cfg["endpoints"])
	}
	ep, _ := eps[0].(map[string]any)
	if ep["type"] != "wireguard" || ep["tag"] != "proxy-out" {
		t.Fatalf("wireguard endpoint wrong: %v", ep)
	}
}
