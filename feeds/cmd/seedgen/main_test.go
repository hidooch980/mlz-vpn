package main

import (
	"strings"
	"testing"
	"time"
)

func TestPickSeedsDiverseAndSafe(t *testing.T) {
	nodes := []feedNode{
		{ID: "a", Engine: "sing-box", Protocol: "vless", Region: "DE", Weight: 0.9, ConfigURI: "vless://u@h1.example:443?security=reality"},
		{ID: "b", Engine: "sing-box", Protocol: "vless", Region: "DE", Weight: 0.8, ConfigURI: "vless://u@h1.example:8443?security=reality"},
		{ID: "c", Engine: "xray", Protocol: "vless", Region: "DE", Weight: 1, ConfigURI: "vless://u@h2.example:443"},
		{ID: "d", Engine: "sing-box", Protocol: "trojan", Region: "NL", Weight: 0.7, ConfigURI: "trojan://p@h3.example:443?allowInsecure=1"},
		{ID: "e", Engine: "sing-box", Protocol: "trojan", Region: "NL", Weight: 0.6, ConfigURI: "trojan://p@h4.example:443"},
		{ID: "g", Engine: "sing-box", Protocol: "trojan", Region: "NL", Weight: 0.65, ConfigURI: "trojan://p@h6.example:443?skip-cert-verify=true"},
		{ID: "f", Engine: "sing-box", Protocol: "hysteria2", Region: "FI", Weight: 0.5, ConfigURI: "hysteria2://p@h5.example:443"},
	}
	seeds := pickSeeds(nodes, 13)
	if len(seeds) != 3 {
		t.Fatalf("expected 3 seeds (xray/insecure/dup-host filtered), got %d: %+v", len(seeds), seeds)
	}
	out := render(seeds, time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
	for _, want := range []string{`SeedsGeneratedAt = "2026-12-22"`, `SeedsExpireAt    = "2027-01-21"`, `"seed-a"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("render missing %q:\n%s", want, out)
		}
	}
}
