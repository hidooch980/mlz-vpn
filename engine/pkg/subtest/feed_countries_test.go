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
	tr, ae, us, ca, gb := 0, 0, 0, 0, 0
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
		if strings.Contains(u, "/us/") || strings.Contains(u, "united_states") ||
			strings.Contains(u, "/usa") || strings.Contains(u, "/us.txt") {
			us++
		}
		if strings.Contains(u, "/ca/") || strings.Contains(u, "canada") ||
			strings.Contains(u, "/ca.txt") {
			ca++
		}
		if strings.Contains(u, "/gb/") || strings.Contains(u, "united_kingdom") ||
			strings.Contains(u, "/uk.txt") || strings.Contains(u, "/gb.txt") {
			gb++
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
	if us < 5 || ca < 5 || gb < 5 {
		t.Errorf("dedicated US/CA/GB sources: US=%d CA=%d GB=%d, want >=5 each", us, ca, gb)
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

// 2026-12-24 live feed regression: 126 published, 90 VLESS (71%) with a
// 45% protocol cap, because caps were computed against maxNodes=200.
// Caps must hold as shares of the published output itself.
func TestCapFeedShareAgainstPublishedSize(t *testing.T) {
	var results []Result
	add := func(cc, transport, proto string, n int) {
		for i := 0; i < n; i++ {
			r := res(cc, transport, fmt.Sprintf("4.0.%d.%d", len(results), i), 0.9)
			r.Node = model.Node{Protocol: proto, Params: map[string]string{
				"uuid":     fmt.Sprintf("33333333-3333-3333-3333-%012d", len(results)*100+i),
				"method":   "aes-256-gcm",
				"password": fmt.Sprintf("cred-%d-%d", len(results), i),
			}}
			results = append(results, r)
		}
	}
	add("TR", "reality", "vless", 1)
	add("DE", "reality", "vless", 89)
	add("NL", "shadowsocks", "shadowsocks", 22)
	add("FI", "hysteria2", "hysteria2", 7)
	add("GB", "tcp-tls", "trojan", 4)
	add("US", "ws-tls", "vmess", 2)
	add("CA", "tuic", "tuic", 1)
	// The passed pool behind the selection is diverse (hundreds pass in
	// CI); backfill must keep the feed size while shares hold.
	pool := append([]Result{}, results...)
	for _, cc := range []string{"DE", "NL", "FI", "FR", "GB", "SE", "SG", "JP", "US", "CA", "PL", "CH"} {
		add2 := func(transport, proto string, n int) {
			for i := 0; i < n; i++ {
				r := res(cc, transport, fmt.Sprintf("6.0.%d.%d", len(pool), i), 0.8)
				r.Node = model.Node{Protocol: proto, Params: map[string]string{
					"uuid":     fmt.Sprintf("66666666-6666-6666-6666-%012d", len(pool)*100+i),
					"method":   "aes-256-gcm",
					"password": fmt.Sprintf("pool-%d-%d", len(pool), i),
				}}
				pool = append(pool, r)
			}
		}
		add2("hysteria2", "hysteria2", 4)
		add2("tcp-tls", "trojan", 4)
		add2("shadowsocks", "shadowsocks", 4)
	}
	out := CapAndFillFeed(results, pool, 200, 16)
	if len(out) < 110 {
		t.Fatalf("published feed shrank to %d, want >=110", len(out))
	}
	perProtocol := map[string]int{}
	for _, r := range out {
		perProtocol[r.Node.Protocol]++
	}
	if float64(perProtocol["vless"]) > 0.45*float64(len(out))+1 {
		t.Fatalf("vless %d of %d published, over 45%% share", perProtocol["vless"], len(out))
	}
}

// Backfill: slots freed by the caps go to other passed protocols instead
// of shrinking the feed.
func TestCapAndFillFeedBackfills(t *testing.T) {
	var selected, pool []Result
	add := func(dst *[]Result, cc, transport, proto string, n int) {
		for i := 0; i < n; i++ {
			r := res(cc, transport, fmt.Sprintf("5.0.%d.%d", len(*dst), i), 0.9)
			r.Node = model.Node{Protocol: proto, Params: map[string]string{
				"uuid":     fmt.Sprintf("44444444-4444-4444-4444-%012d", len(*dst)*100+i),
				"method":   "aes-256-gcm",
				"password": fmt.Sprintf("fill-%d-%d", len(*dst), i),
			}}
			*dst = append(*dst, r)
		}
	}
	for _, cc := range []string{"DE", "NL", "FI", "FR", "GB", "SE", "SG", "JP", "US", "CA"} {
		add(&selected, cc, "reality", "vless", 9)
	}
	for _, cc := range []string{"DE", "NL", "FI", "FR", "GB", "SE", "SG", "JP", "US", "CA", "PL", "CH"} {
		add(&selected, cc, "shadowsocks", "shadowsocks", 3)
	}
	pool = append(pool, selected...)
	for _, cc := range []string{"DE", "NL", "FI", "FR", "GB", "SE", "SG", "JP", "US", "CA", "PL", "CH"} {
		add(&pool, cc, "hysteria2", "hysteria2", 4)
		add(&pool, cc, "tcp-tls", "trojan", 4)
	}
	out := CapAndFillFeed(selected, pool, 200, 16)
	perProtocol := map[string]int{}
	for _, r := range out {
		perProtocol[r.Node.Protocol]++
	}
	if len(out) < 120 {
		t.Fatalf("backfill shrank feed to %d proto=%v, want >=120", len(out), perProtocol)
	}
	if float64(perProtocol["vless"]) > 0.45*float64(len(out))+1 {
		t.Fatalf("vless %d of %d published, over 45%% share", perProtocol["vless"], len(out))
	}
}

// TR/AE country-file nodes win dedupe over the same endpoint arriving
// earlier from a mixed source, so near-Iran candidates reach the tester.
func TestPrepareNearIranPriority(t *testing.T) {
	mixed := model.Node{Protocol: "vless", Address: "203.0.113.9", Port: 443,
		Source: "mixed/repo", Params: map[string]string{"security": "reality", "uuid": "55555555-5555-5555-5555-555555555555"}}
	// 203.0.113.0/24 is TEST-NET-3 (dropped as private/reserved); use a
	// public literal for the shared endpoint.
	mixed.Address = "45.90.10.9"
	trae := mixed
	trae.Source = "lagzian/SS-Collector"
	trae.SourceCountry = "AE"
	kept, _ := Prepare([]model.Node{mixed, trae}, 6000)
	if len(kept) != 1 || kept[0].SourceCountry != "AE" {
		t.Fatalf("kept %+v, want the AE country-file copy", kept)
	}
	if hint := (Source{URL: "https://raw.githubusercontent.com/lagzian/SS-Collector/main/configs/ae/all.b64"}).CountryHint(); hint != "AE" {
		t.Fatalf("CountryHint = %q, want AE", hint)
	}
}
