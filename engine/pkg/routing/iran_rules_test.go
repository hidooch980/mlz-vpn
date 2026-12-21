package routing

import "testing"

func TestBuildIranRules(t *testing.T) {
	dns := BuildIranSplitDNS("proxy-out")
	// Wave 1.2.0: DoH + DoQ (both inside the tunnel) + Iranian direct = 3.
	if dns.Final != "dns-remote" || len(dns.Servers) != 3 || len(dns.Rules) < 2 {
		t.Fatalf("unexpected split-dns config: %+v", dns)
	}
	types := map[string]string{}
	for _, srv := range dns.Servers {
		types[srv.Tag] = srv.Type
		if srv.Tag != "dns-iran-direct" && srv.Detour != "proxy-out" {
			t.Fatalf("encrypted DNS must detour through the tunnel: %+v", srv)
		}
	}
	if types["dns-remote"] != "https" || types["dns-remote-doq"] != "quic" {
		t.Fatalf("expected DoH and DoQ servers, got %v", types)
	}
	if doq := BuildIranSplitDNSOptions("proxy-out", SplitDNSOptions{PreferDoQ: true}); doq.Final != "dns-remote-doq" {
		t.Fatalf("PreferDoQ must make DoQ final, got %q", doq.Final)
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
