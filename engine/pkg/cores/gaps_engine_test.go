package cores

// Competitor-gap wave locks: ad/malware DNS block, real multihop chain,
// streaming/P2P routing in the generated config, and honest protocol
// behaviour (Naive, AmneziaWG junk, Conjure/Slipstream adapter-ready).

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func gapsNode(protocol, addr string, port int, params map[string]string) model.Node {
	return model.Node{Protocol: protocol, Address: addr, Port: port, Params: params}
}

var gapsVLESS = gapsNode("vless", "entry.example.com", 443, map[string]string{
	"uuid": "11111111-1111-1111-1111-111111111111", "security": "tls", "sni": "entry.example.com",
})
var gapsTrojan = gapsNode("trojan", "exit.example.com", 8443, map[string]string{
	"password": "secret", "sni": "exit.example.com",
})

func buildCfg(t *testing.T, opts SingBoxBuildOptions) map[string]any {
	t.Helper()
	raw, err := BuildSingBoxConfig(opts)
	if err != nil {
		t.Fatalf("BuildSingBoxConfig: %v", err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("config is not JSON: %v", err)
	}
	return cfg
}

func outboundsByTag(cfg map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, raw := range cfg["outbounds"].([]any) {
		ob := raw.(map[string]any)
		out[ob["tag"].(string)] = ob
	}
	return out
}

func dnsRules(cfg map[string]any) []map[string]any {
	var out []map[string]any
	for _, raw := range cfg["dns"].(map[string]any)["rules"].([]any) {
		out = append(out, raw.(map[string]any))
	}
	return out
}

func routeRules(cfg map[string]any) []map[string]any {
	var out []map[string]any
	for _, raw := range cfg["route"].(map[string]any)["rules"].([]any) {
		out = append(out, raw.(map[string]any))
	}
	return out
}

func TestBlockAdsInConfig(t *testing.T) {
	off := buildCfg(t, SingBoxBuildOptions{PrimaryNode: gapsVLESS})
	for _, r := range dnsRules(off) {
		if r["action"] == "reject" {
			t.Fatal("BlockAds off must not emit DNS reject rules")
		}
	}

	on := buildCfg(t, SingBoxBuildOptions{PrimaryNode: gapsVLESS, BlockAds: true})
	rules := dnsRules(on)
	if len(rules) < 3 || rules[0]["action"] != "reject" || rules[1]["action"] != "reject" {
		t.Fatalf("adblock DNS reject must come first: %v", rules[:2])
	}
	suffixes, _ := json.Marshal(rules[0]["domain_suffix"])
	if !strings.Contains(string(suffixes), "doubleclick.net") {
		t.Fatalf("ad suffixes missing: %s", suffixes)
	}
	// Route reject after sniff/hijack-dns, before direct decisions.
	rr := routeRules(on)
	idxReject, idxDirect := -1, -1
	for i, r := range rr {
		if r["action"] == "reject" && idxReject < 0 {
			idxReject = i
		}
		if r["outbound"] == "direct" && idxDirect < 0 {
			idxDirect = i
		}
	}
	if idxReject < 0 || idxDirect < 0 || idxReject > idxDirect {
		t.Fatalf("route reject must precede direct rules: reject=%d direct=%d", idxReject, idxDirect)
	}
	if rr[0]["action"] != "sniff" {
		t.Fatalf("sniff must stay first: %v", rr[0])
	}
}

func TestBlockAdsOptionalRuleSetFile(t *testing.T) {
	dir := t.TempDir()
	// No file: no rule-set reference, built-in lists still block.
	cfg := buildCfg(t, SingBoxBuildOptions{PrimaryNode: gapsVLESS, BlockAds: true, RuleSetDir: dir})
	for _, r := range dnsRules(cfg) {
		if _, ok := r["rule_set"]; ok {
			t.Fatalf("missing ruleset file must not be referenced: %v", r)
		}
	}
	// File present: referenced as a local binary rule-set.
	if err := os.WriteFile(filepath.Join(dir, "geosite-category-ads-all.srs"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg = buildCfg(t, SingBoxBuildOptions{PrimaryNode: gapsVLESS, BlockAds: true, RuleSetDir: dir})
	found := false
	for _, r := range dnsRules(cfg) {
		if sets, ok := r["rule_set"].([]any); ok && len(sets) == 1 && sets[0] == "geosite-category-ads-all" && r["action"] == "reject" {
			found = true
		}
	}
	if !found {
		t.Fatal("present adblock ruleset file must be referenced by a DNS reject rule")
	}
	sets := cfg["route"].(map[string]any)["rule_set"].([]any)
	declared := false
	for _, raw := range sets {
		if raw.(map[string]any)["tag"] == "geosite-category-ads-all" {
			declared = true
		}
	}
	if !declared {
		t.Fatal("adblock ruleset must be declared in route.rule_set")
	}
}

func TestMultihopChain(t *testing.T) {
	exit := gapsTrojan
	cfg := buildCfg(t, SingBoxBuildOptions{PrimaryNode: gapsVLESS, MultihopNode: &exit})
	obs := outboundsByTag(cfg)
	entry, ok := obs["multihop-entry"]
	if !ok || entry["type"] != "vless" || entry["server"] != "entry.example.com" {
		t.Fatalf("entry hop missing/wrong: %v", obs)
	}
	proxy := obs["proxy-out"]
	if proxy["type"] != "trojan" || proxy["server"] != "exit.example.com" {
		t.Fatalf("exit hop must carry proxy-out: %v", proxy)
	}
	if proxy["detour"] != "multihop-entry" {
		t.Fatalf("exit must detour through entry (real chain): %v", proxy)
	}
	if _, chained := entry["detour"]; chained {
		t.Fatalf("entry must dial directly: %v", entry)
	}
}

func TestMultihopShadowTLSBothHops(t *testing.T) {
	shadowEntry := gapsNode("shadowtls", "entry.example.com", 443, map[string]string{
		"password": "pw", "sni": "www.microsoft.com", "version": "3",
		"inner": "shadowsocks", "inner_method": "aes-256-gcm", "inner_password": "innerpw",
	})
	exit := gapsTrojan
	cfg := buildCfg(t, SingBoxBuildOptions{PrimaryNode: shadowEntry, MultihopNode: &exit})
	obs := outboundsByTag(cfg)
	if obs["proxy-out"]["detour"] != "multihop-entry" {
		t.Fatalf("exit must detour through shadowtls inner entry: %v", obs["proxy-out"])
	}
	if obs["multihop-entry"]["detour"] != "multihop-entry-shadowtls" {
		t.Fatalf("shadowtls inner detour broken: %v", obs["multihop-entry"])
	}

	shadowExit := gapsNode("shadowtls", "exit.example.com", 443, map[string]string{
		"password": "pw", "sni": "www.microsoft.com", "version": "3",
		"inner": "shadowsocks", "inner_method": "aes-256-gcm", "inner_password": "innerpw",
	})
	cfg = buildCfg(t, SingBoxBuildOptions{PrimaryNode: gapsVLESS, MultihopNode: &shadowExit})
	obs = outboundsByTag(cfg)
	if obs["proxy-out"]["detour"] != "proxy-out-shadowtls" {
		t.Fatalf("inner must keep detouring through shadowtls: %v", obs["proxy-out"])
	}
	if obs["proxy-out-shadowtls"]["detour"] != "multihop-entry" {
		t.Fatalf("shadowtls exit must detour through entry: %v", obs["proxy-out-shadowtls"])
	}
}

func TestMultihopConflictsFailClearly(t *testing.T) {
	exit := gapsTrojan
	wg := gapsNode("wireguard", "wg.example.com", 51820, map[string]string{})
	awg := gapsNode("amneziawg", "awg.example.com", 51820, map[string]string{})
	secondary := gapsTrojan
	cases := []struct {
		name string
		opts SingBoxBuildOptions
		want string
	}{
		{"wireguard exit", SingBoxBuildOptions{PrimaryNode: gapsVLESS, MultihopNode: &wg}, "wireguard"},
		{"amneziawg entry", SingBoxBuildOptions{PrimaryNode: awg, MultihopNode: &exit}, "amneziawg"},
		{"same server", SingBoxBuildOptions{PrimaryNode: gapsVLESS, MultihopNode: &gapsVLESS}, "same server"},
		{"multipath", SingBoxBuildOptions{PrimaryNode: gapsVLESS, MultihopNode: &exit, Multipath: true, SecondaryNode: &secondary}, "mutually exclusive"},
		{"upstream socks", SingBoxBuildOptions{PrimaryNode: gapsVLESS, MultihopNode: &exit, UpstreamSocks: "127.0.0.1:1080"}, "upstream SOCKS"},
		{"warp", SingBoxBuildOptions{PrimaryNode: gapsVLESS, MultihopNode: &exit, WARP: &WARPProfile{}}, "WARP"},
	}
	for _, tc := range cases {
		if _, err := BuildSingBoxConfig(tc.opts); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: want clear error containing %q, got %v", tc.name, tc.want, err)
		}
	}
}

func TestStreamingAndP2PProfilesInConfig(t *testing.T) {
	cfg := buildCfg(t, SingBoxBuildOptions{
		PrimaryNode: gapsVLESS, TunnelMode: model.TunnelModeTUN, StreamingProfile: true,
	})
	foundStream := false
	for _, r := range routeRules(cfg) {
		if suffixes, ok := r["domain_suffix"].([]any); ok && r["outbound"] == "proxy-out" {
			for _, s := range suffixes {
				if s == "netflix.com" {
					foundStream = true
				}
			}
		}
	}
	if !foundStream {
		t.Fatal("streaming domains must route through the tunnel")
	}

	// Default TUN rejects UDP/443 (QUIC guard); P2P lifts it and tunnels UDP.
	hasQUICReject := func(c map[string]any) bool {
		for _, r := range routeRules(c) {
			if r["action"] == "reject" {
				if ports, ok := r["port"].([]any); ok && len(ports) == 1 && ports[0] == float64(443) {
					return true
				}
			}
		}
		return false
	}
	if !hasQUICReject(cfg) {
		t.Fatal("default TUN config must keep the QUIC guard")
	}
	p2p := buildCfg(t, SingBoxBuildOptions{
		PrimaryNode: gapsVLESS, TunnelMode: model.TunnelModeTUN, P2PProfile: true,
	})
	if hasQUICReject(p2p) {
		t.Fatal("P2P profile must lift the UDP/443 reject")
	}
	foundBT, foundUDP := false, false
	for _, r := range routeRules(p2p) {
		if r["protocol"] == "bittorrent" && r["outbound"] == "proxy-out" {
			foundBT = true
		}
		if nets, ok := r["network"].([]any); ok && len(nets) == 1 && nets[0] == "udp" && r["outbound"] == "proxy-out" {
			foundUDP = true
		}
	}
	if !foundBT || !foundUDP {
		t.Fatalf("P2P must tunnel bittorrent+UDP: bt=%v udp=%v", foundBT, foundUDP)
	}
}

func TestNaiveOutboundAndAndroidGuard(t *testing.T) {
	naive := gapsNode("naive", "naive.example.com", 443, map[string]string{
		"username": "u", "password": "p", "quic": "1", "quic_congestion_control": "bbr",
		"udp_over_tcp": "1", "sni": "naive.example.com",
	})
	cfg := buildCfg(t, SingBoxBuildOptions{PrimaryNode: naive})
	ob := outboundsByTag(cfg)["proxy-out"]
	if ob["type"] != "naive" || ob["username"] != "u" || ob["quic"] != true ||
		ob["quic_congestion_control"] != "bbr" {
		t.Fatalf("naive outbound wrong: %v", ob)
	}
	if _, err := BuildSingBoxConfig(SingBoxBuildOptions{PrimaryNode: naive, Android: true}); err == nil ||
		!strings.Contains(err.Error(), "Cronet") {
		t.Fatalf("android naive must fail honestly, got %v", err)
	}
	bad := gapsNode("naive", "naive.example.com", 443, map[string]string{
		"username": "u", "password": "p", "quic": "1", "quic_congestion_control": "vegas",
	})
	if _, err := BuildSingBoxConfig(SingBoxBuildOptions{PrimaryNode: bad}); err == nil {
		t.Fatal("invalid naive congestion control must be rejected")
	}
}

func TestWireGuardEndpointRejectsAmneziaJunk(t *testing.T) {
	// Valid-shaped keys (32 zero bytes, base64).
	key := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	node := gapsNode("wireguard", "wg.example.com", 51820, map[string]string{
		"privatekey": key, "publickey": key, "address": "10.0.0.2/32",
		"jc": "4", "jmin": "40", "jmax": "70",
	})
	if _, err := BuildSingBoxConfig(SingBoxBuildOptions{PrimaryNode: node}); err == nil ||
		!strings.Contains(err.Error(), "AmneziaWG") {
		t.Fatalf("junk params must fail closed, got %v", err)
	}
	delete(node.Params, "jc")
	delete(node.Params, "jmin")
	delete(node.Params, "jmax")
	cfg := buildCfg(t, SingBoxBuildOptions{PrimaryNode: node})
	if _, ok := cfg["endpoints"]; !ok {
		t.Fatal("plain wireguard must still build an endpoint")
	}
}

func TestAmneziaWGConfigJunkValidation(t *testing.T) {
	key := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	node := gapsNode("amneziawg", "awg.example.com", 51820, map[string]string{
		"privatekey": key, "publickey": key, "address": "10.0.0.2/32",
		"jc": "4", "jmin": "40", "jmax": "70", "s1": "15", "s2": "20",
		"h1": "1", "h2": "2", "h3": "3", "h4": "4",
	})
	conf, err := BuildAmneziaWGConfig(node)
	if err != nil {
		t.Fatalf("valid amneziawg config: %v", err)
	}
	for _, want := range []string{"Jc = 4", "Jmin = 40", "Jmax = 70", "S1 = 15", "H4 = 4"} {
		if !strings.Contains(conf, want) {
			t.Fatalf("conf missing %q:\n%s", want, conf)
		}
	}
	node.Params["jc"] = "999"
	if _, err := BuildAmneziaWGConfig(node); err == nil {
		t.Fatal("out-of-range Jc must be rejected")
	}
	node.Params["jc"] = "4"
	node.Params["h2"] = "1" // duplicates h1
	if _, err := BuildAmneziaWGConfig(node); err == nil {
		t.Fatal("duplicate H values must be rejected")
	}
}

func TestConjureSlipstreamConfigAndAdapterReady(t *testing.T) {
	// No registrar/domain: honest adapter-ready, never a fake command.
	if _, err := BuildSidecarCommand(model.CoreConjure, "127.0.0.1:20801", "u", "p",
		model.Node{Protocol: "conjure", Params: map[string]string{}}); !errors.Is(err, ErrAdapterReady) {
		t.Fatalf("conjure without registrar must be adapter-ready, got %v", err)
	}
	if _, err := BuildSidecarCommand(model.CoreSlipstream, "127.0.0.1:20801", "u", "p",
		model.Node{Protocol: "slipstream", Params: map[string]string{}}); !errors.Is(err, ErrAdapterReady) {
		t.Fatalf("slipstream without domain must be adapter-ready, got %v", err)
	}

	conjure := model.Node{Protocol: "conjure", Params: map[string]string{
		"registrar": "https://registrar.example.com", "phantom": "203.0.113.9", "transport": "tls",
	}}
	cfg, err := BuildConjureConfig(conjure)
	if err != nil || cfg.Registrar == "" || cfg.Transport != "tls" {
		t.Fatalf("conjure config: %+v %v", cfg, err)
	}
	args, err := BuildSidecarCommand(model.CoreConjure, "127.0.0.1:20801", "u", "p", conjure)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--registrar https://registrar.example.com", "--socks 127.0.0.1:20801", "--phantom 203.0.113.9", "--transport tls"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("conjure args missing %q: %s", want, joined)
		}
	}
	conjure.Params["registrar"] = "http://registrar.example.com"
	if _, err := BuildConjureConfig(conjure); err == nil {
		t.Fatal("non-https registrar must be rejected")
	}

	slip := model.Node{Protocol: "slipstream", Address: "tunnel.example.com", Params: map[string]string{
		"domain": "tunnel.example.com", "resolver": "1.1.1.1:53", "congestion_control": "bbr",
	}}
	scfg, err := BuildSlipstreamConfig(slip)
	if err != nil || scfg.Domain != "tunnel.example.com" {
		t.Fatalf("slipstream config: %+v %v", scfg, err)
	}
	args, err = BuildSidecarCommand(model.CoreSlipstream, "127.0.0.1:20801", "u", "p", slip)
	if err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(args, " ")
	for _, want := range []string{"--tcp-listen-host 127.0.0.1", "--tcp-listen-port 20801",
		"--resolver 1.1.1.1:53", "--domain tunnel.example.com", "--congestion-control bbr"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("slipstream args missing %q: %s", want, joined)
		}
	}
	slip.Params["resolver"] = "not-a-hostport"
	if _, err := BuildSlipstreamConfig(slip); err == nil {
		t.Fatal("invalid resolver must be rejected")
	}
}

func TestSocksAndHTTPOutbounds(t *testing.T) {
	socks := gapsNode("socks", "socks.example.com", 1080, map[string]string{
		"username": "u", "password": "p",
	})
	ob := outboundsByTag(buildCfg(t, SingBoxBuildOptions{PrimaryNode: socks}))["proxy-out"]
	if ob["type"] != "socks" || ob["version"] != "5" || ob["username"] != "u" {
		t.Fatalf("socks outbound wrong: %v", ob)
	}
	httpNode := gapsNode("http", "http.example.com", 8080, map[string]string{
		"username": "u", "password": "p", "security": "tls", "sni": "http.example.com",
	})
	ob = outboundsByTag(buildCfg(t, SingBoxBuildOptions{PrimaryNode: httpNode}))["proxy-out"]
	if ob["type"] != "http" || ob["tls"] == nil {
		t.Fatalf("http outbound wrong: %v", ob)
	}
}
