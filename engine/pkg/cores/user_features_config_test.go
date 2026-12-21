package cores

// Wave 1.3.0: split tunneling and banking profile in the generated
// sing-box config.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/routing"
)

func userFeatureNode() model.Node {
	return model.Node{Address: "de.example.com", Port: 443, Protocol: "trojan",
		Params: map[string]string{"password": "secret", "sni": "de.example.com"}}
}

func buildUserConfig(t *testing.T, opts SingBoxBuildOptions) map[string]any {
	t.Helper()
	opts.TunnelMode = model.TunnelModeTUN
	opts.PrimaryNode = userFeatureNode()
	raw, err := BuildSingBoxConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func routeRulesOf(cfg map[string]any) []map[string]any {
	route := cfg["route"].(map[string]any)
	var out []map[string]any
	for _, r := range route["rules"].([]any) {
		out = append(out, r.(map[string]any))
	}
	return out
}

func TestSingBoxSplitBypassProcess(t *testing.T) {
	cfg := buildUserConfig(t, SingBoxBuildOptions{
		SplitTunnel: routing.SplitTunnelConfig{
			Mode: routing.SplitBypass, Apps: []string{"chrome.exe"},
		},
	})
	route := cfg["route"].(map[string]any)
	if route["final"] != "proxy-out" {
		t.Fatalf("bypass final = %v", route["final"])
	}
	found := false
	for _, r := range routeRulesOf(cfg) {
		if names, ok := r["process_name"].([]any); ok && len(names) == 1 &&
			names[0] == "chrome.exe" && r["outbound"] == "direct" {
			found = true
		}
	}
	if !found {
		t.Fatalf("process bypass rule missing: %v", routeRulesOf(cfg))
	}
}

func TestSingBoxSplitOnlyAndroidPackageFinalDirect(t *testing.T) {
	cfg := buildUserConfig(t, SingBoxBuildOptions{
		Android: true,
		SplitTunnel: routing.SplitTunnelConfig{
			Mode: routing.SplitOnly, Apps: []string{"org.telegram.messenger"},
		},
	})
	route := cfg["route"].(map[string]any)
	if route["final"] != "direct" {
		t.Fatalf("only final = %v, want direct", route["final"])
	}
	found := false
	for _, r := range routeRulesOf(cfg) {
		if names, ok := r["package_name"].([]any); ok && len(names) == 1 &&
			r["outbound"] == "proxy-out" {
			found = true
		}
		// The unconditional trailing proxy rule must be gone, or
		// non-selected apps would tunnel anyway.
		if len(r) == 1 && r["outbound"] == "proxy-out" {
			t.Fatalf("unconditional proxy rule survived only-mode: %v", r)
		}
	}
	if !found {
		t.Fatal("package only rule missing")
	}
	dns := cfg["dns"].(map[string]any)
	rules := dns["rules"].([]any)
	first := rules[0].(map[string]any)
	if first["invert"] != true || first["server"] != "dns-iran-direct" {
		t.Fatalf("only-mode DNS invert rule missing: %v", first)
	}
}

func TestSingBoxBankingDirect(t *testing.T) {
	cfg := buildUserConfig(t, SingBoxBuildOptions{BankingDirect: true})
	route := cfg["route"].(map[string]any)
	if route["final"] != "proxy-out" {
		t.Fatalf("banking final = %v, want tunnel for the rest", route["final"])
	}
	found := false
	for _, r := range routeRulesOf(cfg) {
		suffixes, ok := r["domain_suffix"].([]any)
		if !ok || r["outbound"] != "direct" {
			continue
		}
		for _, s := range suffixes {
			if s == "shaparak.ir" || s == "shepa.com" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("banking direct rule missing")
	}
	raw, _ := json.Marshal(cfg["dns"])
	if !strings.Contains(string(raw), "shaparak.ir") {
		t.Fatal("banking DNS rule missing")
	}
}

func TestSingBoxSplitOffUnchanged(t *testing.T) {
	cfg := buildUserConfig(t, SingBoxBuildOptions{})
	route := cfg["route"].(map[string]any)
	if route["final"] != "proxy-out" {
		t.Fatalf("default final = %v", route["final"])
	}
	for _, r := range routeRulesOf(cfg) {
		if _, ok := r["process_name"]; ok {
			t.Fatal("split rule leaked into default config")
		}
		if _, ok := r["package_name"]; ok {
			t.Fatal("split rule leaked into default config")
		}
	}
}
