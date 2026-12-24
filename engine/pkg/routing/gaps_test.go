package routing

import (
	"strings"
	"testing"
)

// Competitor-gap wave locks: ad/malware block lists stay conservative
// (never a domestic/banking suffix), streaming/P2P rules have the exact
// shape the sing-box config relies on.

func TestAdBlockListsConservative(t *testing.T) {
	seen := map[string]bool{}
	for _, list := range [][]string{AdBlockSuffixes, MalwareBlockSuffixes} {
		for _, s := range list {
			if s != strings.ToLower(s) || strings.Contains(s, " ") || !strings.Contains(s, ".") {
				t.Fatalf("bad block suffix %q", s)
			}
			if seen[s] {
				t.Fatalf("duplicate block suffix %q", s)
			}
			seen[s] = true
			if strings.HasSuffix(s, ".ir") {
				t.Fatalf("domestic suffix must never be blocked: %q", s)
			}
			for _, bank := range BankingDirectSuffixes {
				if s == bank || strings.HasSuffix(bank, "."+s) {
					t.Fatalf("block suffix %q would break banking domain %q", s, bank)
				}
			}
		}
	}
	if len(AdBlockSuffixes) < 40 || len(MalwareBlockSuffixes) < 5 {
		t.Fatal("built-in block lists shrank unexpectedly")
	}
}

func TestAdBlockRulesShape(t *testing.T) {
	dns := AdBlockDNSRules(nil)
	if len(dns) != 2 {
		t.Fatalf("want 2 built-in DNS reject rules, got %d", len(dns))
	}
	for _, r := range dns {
		if r.Action != "reject" || r.Server != "" || len(r.DomainSuffix) == 0 {
			t.Fatalf("bad DNS reject rule: %+v", r)
		}
	}
	withSet := AdBlockDNSRules([]string{"geosite-category-ads-all"})
	if len(withSet) != 3 || withSet[2].Action != "reject" ||
		len(withSet[2].RuleSet) != 1 || withSet[2].RuleSet[0] != "geosite-category-ads-all" {
		t.Fatalf("ruleset reject rule missing: %+v", withSet)
	}
	route := AdBlockRouteRules([]string{"mlz-adblock"})
	if len(route) != 3 || route[0].Action != "reject" || route[2].RuleSet[0] != "mlz-adblock" {
		t.Fatalf("bad route reject rules: %+v", route)
	}
}

func TestStreamingAndP2PRulesShape(t *testing.T) {
	sr := StreamingRouteRule("proxy-out")
	if sr.Outbound != "proxy-out" || len(sr.DomainSuffix) < 20 {
		t.Fatalf("bad streaming route rule: %+v", sr)
	}
	for _, want := range []string{"netflix.com", "youtube.com", "googlevideo.com", "disneyplus.com"} {
		found := false
		for _, s := range sr.DomainSuffix {
			if s == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("streaming suffix %q missing", want)
		}
	}
	if StreamingDNSRule().Server != "dns-remote" {
		t.Fatal("streaming DNS must resolve inside the tunnel")
	}

	p2p := P2PRouteRules("proxy-out")
	if len(p2p) != 4 {
		t.Fatalf("want 4 p2p rules, got %d", len(p2p))
	}
	if !p2p[0].IPIsPrivate || p2p[0].Outbound != "direct" {
		t.Fatalf("LAN must stay direct first: %+v", p2p[0])
	}
	if p2p[1].Protocol != "bittorrent" || p2p[1].Outbound != "proxy-out" {
		t.Fatalf("bittorrent must tunnel: %+v", p2p[1])
	}
	if len(p2p[3].Network) != 1 || p2p[3].Network[0] != "udp" || p2p[3].Outbound != "proxy-out" {
		t.Fatalf("UDP must tunnel in p2p profile: %+v", p2p[3])
	}
	if P2PDNSRule().Server != "dns-remote" {
		t.Fatal("tracker DNS must resolve inside the tunnel")
	}
}
