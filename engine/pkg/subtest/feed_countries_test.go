package subtest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// 2026-12-24: per-country/per-protocol sources are in the tested pipeline
// with honest tiers, TR/AE have dedicated live files, and the dead Au1rxx
// TR/AE by-country files (404) are gone.
func TestFeedCountriesSources(t *testing.T) {
	want := map[string]string{
		"lagzian/SS-Collector":               TierStrict,
		"miladtahanian/V2RayScrapeByCountry": TierRaw,
		"rzashakeri/v2ray-configs":           TierRaw,
		"AmirVoid12/Free-Configs":            TierRaw,
	}
	found := map[string]bool{}
	tr, ae := 0, 0
	for _, src := range DefaultSources {
		if tier, ok := want[src.Repo]; ok {
			if src.Tier != tier {
				t.Errorf("%s tier = %q, want %q", src.Repo, src.Tier, tier)
			}
			found[src.Repo] = true
		}
		if strings.Contains(src.URL, "Au1rxx") &&
			(strings.Contains(src.URL, "-TR") || strings.Contains(src.URL, "-AE")) {
			t.Errorf("dead Au1rxx country file still listed: %s", src.URL)
		}
		u := strings.ToLower(src.URL)
		if strings.Contains(u, "/tr/") || strings.Contains(u, "turkey") ||
			strings.Contains(u, "t%c3%bcrkiye") || strings.Contains(u, "/tr.txt") {
			tr++
		}
		if strings.Contains(u, "/ae/") || strings.Contains(u, "emirates") ||
			strings.Contains(u, "/uae") || strings.Contains(u, "/ae.txt") {
			ae++
		}
	}
	for repo := range want {
		if !found[repo] {
			t.Errorf("default sources missing %s", repo)
		}
	}
	if tr < 4 || ae < 4 {
		t.Errorf("dedicated TR/AE sources: TR=%d AE=%d, want >=4 each", tr, ae)
	}
	// Per-protocol diversity bundles.
	for _, frag := range []string{"Splitted-By-Protocol/Hysteria2", "Splitted-By-Protocol/Tuic",
		"bundles/verified-iran", "bundles/tuic", "bundles/hysteria2"} {
		ok := false
		for _, src := range DefaultSources {
			if strings.Contains(src.URL, frag) {
				ok = true
			}
		}
		if !ok {
			t.Errorf("protocol bundle missing: %s", frag)
		}
	}
}

// Near-Iran countries lead the feed order.
func TestFeedCountriesPreferredOrder(t *testing.T) {
	if len(PreferredCountries) < 2 || PreferredCountries[0] != "TR" || PreferredCountries[1] != "AE" {
		t.Fatalf("PreferredCountries = %v, want TR, AE first", PreferredCountries)
	}
}

// Global caps: no country over 20%, no transport over 40%, no protocol
// over 45% of the published feed; TR/AE keep their share.
func TestFeedCountriesShareCaps(t *testing.T) {
	var results []Result
	add := func(cc, transport, proto string, n int, base float64) {
		for i := 0; i < n; i++ {
			r := res(cc, transport, fmt.Sprintf("3.0.%d.%d", len(results), i), base-float64(i)*0.001)
			r.Node = model.Node{Protocol: proto, Params: map[string]string{
				"uuid": fmt.Sprintf("22222222-2222-2222-2222-%012d", len(results)*100+i),
			}}
			results = append(results, r)
		}
	}
	// Order mirrors SelectPerCountry output: TR, AE first, then the rest.
	add("TR", "reality", "vless", 10, 0.99)
	add("AE", "ws-tls", "vless", 10, 0.98)
	add("DE", "reality", "vless", 60, 0.97)
	add("NL", "hysteria2", "hysteria2", 20, 0.90)
	out := CapFeedShare(results, 100)
	perCountry := map[string]int{}
	perTransport := map[string]int{}
	perProtocol := map[string]int{}
	for _, r := range out {
		perCountry[r.Country]++
		perTransport[r.Transport]++
		perProtocol[r.Node.Protocol]++
	}
	if perCountry["DE"] > 20 || perTransport["reality"] > 40 || perProtocol["vless"] > 45 {
		t.Fatalf("caps: country=%v transport=%v protocol=%v", perCountry, perTransport, perProtocol)
	}
	if perCountry["TR"] == 0 || perCountry["AE"] == 0 {
		t.Fatalf("TR/AE starved: %v", perCountry)
	}
}
