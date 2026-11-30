package routing

import "testing"

func TestBuildIranRules(t *testing.T) {
	dns := BuildIranSplitDNS("proxy-out")
	if dns.Final != "dns-remote" || len(dns.Servers) != 2 || len(dns.Rules) < 2 {
		t.Fatalf("unexpected split-dns config: %+v", dns)
	}

	routes := BuildIranRouteRules("proxy-out")
	if len(routes) < 5 {
		t.Fatalf("expected at least 5 route rules, got %d", len(routes))
	}
	privateDirect := false
	for _, rule := range routes {
		if rule.IPIsPrivate && rule.Outbound == "direct" {
			privateDirect = true
			break
		}
	}
	if !privateDirect {
		t.Fatalf("expected a private-IP direct bypass rule: %+v", routes)
	}
	if routes[len(routes)-1].Outbound != "proxy-out" {
		t.Fatalf("expected final fallback rule to route through proxy-out")
	}
}

func containsAll(have []string, want []string) bool {
	set := make(map[string]bool, len(have))
	for _, h := range have {
		set[h] = true
	}
	for _, w := range want {
		if !set[w] {
			return false
		}
	}
	return true
}

func TestIranPriorityDomainsAreSuffixMatches(t *testing.T) {
	dns := BuildIranSplitDNS("proxy-out")
	foundDNS := false
	for _, r := range dns.Rules {
		if len(r.Domain) != 0 {
			t.Fatalf("priority domains must not be exact-match domain rules: %+v", r)
		}
		if r.Server == "dns-iran-direct" && containsAll(r.DomainSuffix, IranPriorityDomains) && containsAll(r.DomainSuffix, IranDirectSuffixes) {
			foundDNS = true
		}
	}
	if !foundDNS {
		t.Fatalf("split DNS must send all Iran suffixes and priority domains to dns-iran-direct: %+v", dns.Rules)
	}

	foundRoute := false
	for _, r := range BuildIranRouteRules("proxy-out") {
		if len(r.Domain) != 0 {
			t.Fatalf("priority domains must not be exact-match route rules: %+v", r)
		}
		if r.Outbound == "direct" && containsAll(r.DomainSuffix, IranPriorityDomains) && containsAll(r.DomainSuffix, IranDirectSuffixes) {
			foundRoute = true
		}
	}
	if !foundRoute {
		t.Fatal("route rules must send all Iran suffixes and priority domains direct")
	}
}

func TestIranDirectDomainSuffixesDeduplicated(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range IranDirectDomainSuffixes() {
		if seen[d] {
			t.Fatalf("duplicate suffix %q", d)
		}
		seen[d] = true
	}
}
