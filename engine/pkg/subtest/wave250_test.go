package subtest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// Wave 2.5.0: the researched top sources are in the tested pipeline with
// the right tier, and raw reserves are never marked primary.
func TestWave250DefaultSources(t *testing.T) {
	want := map[string]string{
		"CNT-Cafe/Public-Configs":       TierPrimary,
		"0xRadikal/Free-v2ray-Configs":  TierPrimary,
		"Au1rxx/free-vpn-subscriptions": TierPrimary,
		"itsyebekhe/PSG":                TierStrict,
		"morpheusadam/v2ray-config":     TierStrict,
		"Alirewa/V2ray-Configs":         TierRaw,
		"MatinGhanbari/v2ray-configs":   TierRaw,
		"barry-far/V2ray-Config":        TierRaw,
	}
	found := map[string]bool{}
	for _, src := range DefaultSources {
		if tier, ok := want[src.Repo]; ok {
			if src.Tier != tier {
				t.Errorf("%s tier = %q, want %q", src.Repo, src.Tier, tier)
			}
			found[src.Repo] = true
		}
		if !strings.HasPrefix(src.URL, "https://") {
			t.Errorf("source %s is not https: %s", src.Repo, src.URL)
		}
	}
	for repo := range want {
		if !found[repo] {
			t.Errorf("default sources missing %s", repo)
		}
	}
	// 0xRadikal must be the verified tier, not the raw firehose.
	verified := false
	for _, src := range DefaultSources {
		if src.Repo == "0xRadikal/Free-v2ray-Configs" && strings.Contains(src.URL, "/verified/") {
			verified = true
		}
	}
	if !verified {
		t.Error("0xRadikal verified list missing")
	}
}

// Wave 2.5.0: an .ir SNI/Host is rejected even when the entry host is
// foreign (morpheusadam-style nodes), and vice versa clean names pass.
func TestWave250IRSNIRejected(t *testing.T) {
	cases := map[string]bool{
		"vless://" + uuid + "@203.0.113.9:443?security=reality&pbk=k&sni=cdn.example.ir":   true,
		"vless://" + uuid + "@de.example.com:443?security=tls&type=ws&host=front.co.ir":    true,
		"trojan://pw@de.example.com:443?sni=www.example.com":                               false,
		"vless://" + uuid + "@de.example.com:443?security=reality&pbk=k&sni=www.apple.com": false,
	}
	for raw, want := range cases {
		if got := IsIREntryDomain(mustParse(t, raw)); got != want {
			t.Errorf("IsIREntryDomain(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestWave250WeakCryptoAndPrivateHost(t *testing.T) {
	weak := []string{
		"ss://cmM0OnB3@de.example.com:8388",            // rc4:pw
		"ss://YWVzLTI1Ni1jZmI6cHc@de.example.com:8388", // aes-256-cfb:pw
		"vless://00000000-0000-0000-0000-000000000000@de.example.com:443?security=tls",
		"trojan://password@de.example.com:443?sni=de.example.com",
	}
	for _, raw := range weak {
		if !HasWeakCrypto(mustParse(t, raw)) {
			t.Errorf("HasWeakCrypto(%q) = false, want true", raw)
		}
	}
	strong := []string{
		"ss://YWVzLTI1Ni1nY206cHc@de.example.com:8388", // aes-256-gcm
		"vless://" + uuid + "@de.example.com:443?security=reality&pbk=k&sni=a.com",
	}
	for _, raw := range strong {
		if HasWeakCrypto(mustParse(t, raw)) {
			t.Errorf("HasWeakCrypto(%q) = true, want false", raw)
		}
	}
	for _, addr := range []string{"10.0.0.5", "192.168.1.1", "127.0.0.1", "169.254.1.1", "100.64.0.1", "203.0.113.9", "::1", "fd00::1"} {
		if !IsPrivateOrReservedHost(model.Node{Address: addr}) {
			t.Errorf("IsPrivateOrReservedHost(%s) = false, want true", addr)
		}
	}
	for _, addr := range []string{"8.8.8.8", "de.example.com", "2606:4700:4700::1111"} {
		if IsPrivateOrReservedHost(model.Node{Address: addr}) {
			t.Errorf("IsPrivateOrReservedHost(%s) = true, want false", addr)
		}
	}
}

// Prepare enforces the per-entry-host cap and the per-source candidate cap.
func TestWave250PrepareCaps(t *testing.T) {
	var nodes []model.Node
	for i := 0; i < 9; i++ {
		nodes = append(nodes, model.Node{
			Protocol: "trojan", Address: "same.example.com", Port: 1000 + i,
			Params: map[string]string{"password": fmt.Sprintf("pw-%d", i)},
		})
	}
	kept, st := Prepare(nodes, 0)
	if len(kept) != maxPerEntryHost || st.SameHost != 9-maxPerEntryHost {
		t.Fatalf("per-host cap: kept %d same_host %d", len(kept), st.SameHost)
	}

	nodes = nil
	for i := 0; i < 400; i++ {
		nodes = append(nodes, model.Node{
			Protocol: "trojan", Address: fmt.Sprintf("h%d.example.com", i), Port: 443,
			Params: map[string]string{"password": fmt.Sprintf("pw-%d", i)},
			Source: "one/collector",
		})
	}
	for i := 0; i < 10; i++ {
		nodes = append(nodes, model.Node{
			Protocol: "trojan", Address: fmt.Sprintf("o%d.example.com", i), Port: 443,
			Params: map[string]string{"password": fmt.Sprintf("pw-o%d", i)},
			Source: "other/collector",
		})
	}
	kept, st = Prepare(nodes, 200)
	fromOne := 0
	for _, n := range kept {
		if n.Source == "one/collector" {
			fromOne++
		}
	}
	if fromOne > 50 || st.SameSource == 0 {
		t.Fatalf("per-source cap: from one collector %d, same_source %d", fromOne, st.SameSource)
	}
}

// Selection keeps at most half of a country's slots from one collector.
func TestWave250SelectPerSourceCap(t *testing.T) {
	var results []Result
	for i := 0; i < 8; i++ {
		r := res("DE", "reality", fmt.Sprintf("2.0.1.%d", i), 0.99-float64(i)*0.01)
		r.Node.Source = "one/collector"
		results = append(results, r)
	}
	for i := 0; i < 8; i++ {
		r := res("DE", "tcp-tls", fmt.Sprintf("2.0.2.%d", i), 0.80-float64(i)*0.01)
		r.Node.Source = "other/collector"
		results = append(results, r)
	}
	out := SelectPerCountry(results, 8)
	fromOne := 0
	for _, r := range out {
		if r.Node.Source == "one/collector" {
			fromOne++
		}
	}
	if len(out) != 8 || fromOne > 4 {
		t.Fatalf("select per-source cap: kept %d, from one %d", len(out), fromOne)
	}
}

// The tester always runs 2-3 real HTTPS rounds, at least 2 must pass.
func TestWave250AttemptsClamped(t *testing.T) {
	for _, in := range []Config{{Attempts: 1, MinSuccess: 1}, {Attempts: 9, MinSuccess: 9}, {}} {
		cfg := in.withDefaults()
		if cfg.Attempts < 2 || cfg.Attempts > 3 || cfg.MinSuccess < 2 || cfg.MinSuccess > cfg.Attempts {
			t.Fatalf("attempts clamp: %+v -> attempts %d min %d", in, cfg.Attempts, cfg.MinSuccess)
		}
		if !strings.HasPrefix(cfg.ProbeURL, "https://") {
			t.Fatalf("probe URL must be HTTPS: %s", cfg.ProbeURL)
		}
	}
}

// Live-feed finding (wave 2.5.0): shadowsocks had no IdentityKey case, so
// 91 published ss nodes shared one credential past the per-identity cap.
func TestWave250ShadowsocksIdentityCap(t *testing.T) {
	a := mustParse(t, "ss://YWVzLTI1Ni1nY206c2hhcmVk@a.example.com:8388")
	b := mustParse(t, "ss://YWVzLTI1Ni1nY206c2hhcmVk@b.example.com:8388")
	if ka, kb := IdentityKey(a), IdentityKey(b); ka == "" || ka != kb {
		t.Fatalf("ss identity = %q vs %q, want equal non-empty", ka, kb)
	}
	var nodes []model.Node
	for i := 0; i < 10; i++ {
		n := mustParse(t, fmt.Sprintf("ss://YWVzLTI1Ni1nY206c2hhcmVk@h%d.example.com:8388", i))
		nodes = append(nodes, n)
	}
	kept, st := Prepare(nodes, 0)
	if len(kept) != maxPerIdentity || st.SameIdent != 10-maxPerIdentity {
		t.Fatalf("ss identity cap: kept %d same_ident %d", len(kept), st.SameIdent)
	}
}

// Final selection: one transport/operator can never be half the feed.
func TestWave250ProtocolAndOperatorShareCaps(t *testing.T) {
	var results []Result
	for i := 0; i < 20; i++ {
		r := res("DE", "shadowsocks", fmt.Sprintf("2.0.3.%d", i), 0.99-float64(i)*0.01)
		r.Node = model.Node{Protocol: "shadowsocks", Params: map[string]string{
			"method": "aes-256-gcm", "password": "shared-cred",
		}}
		results = append(results, r)
	}
	for i := 0; i < 20; i++ {
		r := res("DE", "reality", fmt.Sprintf("2.0.4.%d", i), 0.90-float64(i)*0.01)
		r.Node = model.Node{Protocol: "vless", Params: map[string]string{
			"uuid": fmt.Sprintf("11111111-1111-1111-1111-%012d", i),
		}}
		results = append(results, r)
	}
	out := SelectPerCountry(results, 8)
	ss := 0
	for _, r := range out {
		if r.Transport == "shadowsocks" {
			ss++
		}
	}
	if ss > maxPerIdentity {
		t.Fatalf("one ss operator kept %d slots in one country", ss)
	}
	capped := CapFeedShare(results, 20)
	ss = 0
	for _, r := range capped {
		if r.Transport == "shadowsocks" {
			ss++
		}
	}
	if ss > maxPerIdentity || len(capped) > 20 {
		t.Fatalf("global cap: ss %d of %d", ss, len(capped))
	}
	// Protocol share alone (distinct operators) is also capped at half.
	var many []Result
	for i := 0; i < 30; i++ {
		r := res("DE", "shadowsocks", fmt.Sprintf("2.0.5.%d", i), 0.99-float64(i)*0.01)
		r.Node = model.Node{Protocol: "shadowsocks", Params: map[string]string{
			"method": "aes-256-gcm", "password": fmt.Sprintf("cred-%d", i),
		}}
		many = append(many, r)
	}
	if got := CapFeedShare(many, 20); len(got) > 11 {
		t.Fatalf("protocol share cap: kept %d ss of a 20-node feed", len(got))
	}
}
