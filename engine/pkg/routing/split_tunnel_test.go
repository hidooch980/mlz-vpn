package routing

import "testing"

func TestSplitDefaultOffInert(t *testing.T) {
	cfg := DefaultSplitTunnel()
	if cfg.Active() {
		t.Fatal("default must be inactive")
	}
	pre, post, final := SplitRules(cfg, "proxy-out", false)
	if pre != nil || post != nil || final != "proxy-out" {
		t.Fatalf("off must generate no rules, got %v %v %q", pre, post, final)
	}
	// Mode with no apps is inert too: "only" with empty selection must
	// never silently disable the tunnel.
	empty := SplitTunnelConfig{Mode: SplitOnly}
	if empty.Active() {
		t.Fatal("only+empty must be inactive")
	}
	if _, _, final := SplitRules(empty, "proxy-out", false); final != "proxy-out" {
		t.Fatalf("only+empty final = %q, want proxy-out", final)
	}
}

func TestSplitBypassDesktopProcessRule(t *testing.T) {
	cfg, err := SplitTunnelConfig{Mode: SplitBypass, Apps: []string{"chrome.exe", "Chrome.exe", " bank.exe "}}.Normalize(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Apps) != 2 {
		t.Fatalf("dedupe/trim failed: %v", cfg.Apps)
	}
	pre, post, final := SplitRules(cfg, "proxy-out", false)
	if len(pre) != 1 || len(post) != 0 || final != "proxy-out" {
		t.Fatalf("bypass rules wrong: %v %v %q", pre, post, final)
	}
	if pre[0].Outbound != "direct" || len(pre[0].ProcessName) != 2 || len(pre[0].PackageName) != 0 {
		t.Fatalf("bypass rule wrong: %+v", pre[0])
	}
	dns, ok := SplitDNSRule(cfg, false)
	if !ok || dns.Server != "dns-iran-direct" || dns.Invert {
		t.Fatalf("bypass DNS rule wrong: %+v %v", dns, ok)
	}
}

func TestSplitOnlyAndroidPackageRule(t *testing.T) {
	cfg, err := SplitTunnelConfig{Mode: SplitOnly, Apps: []string{"org.telegram.messenger"}}.Normalize(true)
	if err != nil {
		t.Fatal(err)
	}
	pre, post, final := SplitRules(cfg, "proxy-out", true)
	if len(pre) != 0 || len(post) != 1 || final != "direct" {
		t.Fatalf("only rules wrong: %v %v %q", pre, post, final)
	}
	if post[0].Outbound != "proxy-out" || len(post[0].PackageName) != 1 {
		t.Fatalf("only rule wrong: %+v", post[0])
	}
	dns, ok := SplitDNSRule(cfg, true)
	if !ok || !dns.Invert || dns.Server != "dns-iran-direct" {
		t.Fatalf("only DNS must invert to direct: %+v", dns)
	}
}

func TestSplitValidationFailClosed(t *testing.T) {
	bad := []SplitTunnelConfig{
		{Mode: "sometimes", Apps: []string{"chrome.exe"}},
		{Mode: SplitBypass, Apps: []string{"../../evil.exe"}},
		{Mode: SplitBypass, Apps: []string{"*.exe"}},
		{Mode: SplitBypass, Apps: []string{"mlz-engine.exe"}},
		{Mode: SplitBypass, Apps: []string{""}},
	}
	for _, cfg := range bad {
		if _, err := cfg.Normalize(false); err == nil {
			t.Fatalf("expected rejection: %+v", cfg)
		}
	}
	if _, err := (SplitTunnelConfig{Mode: SplitOnly, Apps: []string{"not a package"}}).Normalize(true); err == nil {
		t.Fatal("invalid android package must be rejected")
	}
	if _, err := (SplitTunnelConfig{Mode: SplitOnly, Apps: []string{"com.mlzvpn.app"}}).Normalize(true); err == nil {
		t.Fatal("own package must be rejected")
	}
}

func TestBankingRules(t *testing.T) {
	route := BankingRouteRule()
	if route.Outbound != "direct" || len(route.DomainSuffix) == 0 {
		t.Fatalf("banking route wrong: %+v", route)
	}
	found := map[string]bool{}
	for _, d := range route.DomainSuffix {
		found[d] = true
	}
	for _, want := range []string{"shaparak.ir", "shepa.com", "zarinpal.com", "bankmellat.ir"} {
		if !found[want] {
			t.Fatalf("banking suffix missing %s", want)
		}
	}
	dns := BankingDNSRule()
	if dns.Server != "dns-iran-direct" || len(dns.DomainSuffix) != len(route.DomainSuffix) {
		t.Fatalf("banking DNS wrong: %+v", dns)
	}
}
