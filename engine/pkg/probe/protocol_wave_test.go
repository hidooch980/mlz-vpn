package probe

import (
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func waveRes(id, proto string, delay int, params map[string]string) ProbeResult {
	return ProbeResult{
		Node:        model.Node{ID: id, Protocol: proto, Address: id + ".example.com", Port: 443, Weight: 0.8, Params: params},
		RealDelayMS: delay,
	}
}

func TestWaveFamiliesAndRanking(t *testing.T) {
	for proto, family := range map[string]string{
		"amneziawg": "amneziawg", "masque": "masque", "naive": "naive",
		"shadowtls": "shadowtls", "anytls": "anytls", "dnstt": "dnstt",
		"slipstream": "slipstream", "webtunnel": "webtunnel",
		"snowflake": "snowflake", "conjure": "conjure",
	} {
		if got := ProtocolFamily(model.Node{Protocol: proto}); got != family {
			t.Fatalf("family(%s) = %s", proto, got)
		}
	}
	if !IsUDPProtocol(model.Node{Protocol: "amneziawg"}) || !IsUDPProtocol(model.Node{Protocol: "masque"}) {
		t.Fatal("amneziawg/masque must be UDP protocols")
	}
	if IsUDPProtocol(model.Node{Protocol: "naive"}) {
		t.Fatal("naive over TCP must not be UDP")
	}
	if !IsUDPProtocol(model.Node{Protocol: "naive", Params: map[string]string{"quic": "1"}}) {
		t.Fatal("naive over QUIC must be UDP")
	}

	// Under SNI interference ShadowTLS (borrowed handshake) beats plain TLS
	// at the same delay; burned families rotate below healthy ones.
	results := []ProbeResult{
		waveRes("trojan", "trojan", 100, map[string]string{"password": "p"}),
		waveRes("shadow", "shadowtls", 100, map[string]string{"password": "p", "sni": "www.microsoft.com"}),
	}
	ranked := Prioritize(results, PriorityInput{
		Mode:       model.EngineModeProfileAntiFilter,
		Conditions: NetworkConditions{SNIInterference: true},
		Now:        time.Now(),
	})
	if ranked[0].Node.ID != "shadow" {
		t.Fatalf("shadowtls must win under SNI interference: %v", ranked[0].Node.ID)
	}
	ranked = Prioritize(results, PriorityInput{
		Mode:           model.EngineModeAuto,
		BurnedFamilies: map[string]bool{"shadowtls": true},
		Now:            time.Now(),
	})
	if ranked[0].Node.ID != "trojan" {
		t.Fatalf("burned family must rotate away: %v", ranked[0].Node.ID)
	}
	// Learned bonus can lift a proven family.
	ranked = Prioritize(results, PriorityInput{
		Mode:        model.EngineModeAuto,
		FamilyBonus: map[string]float64{"shadowtls": 0.2, "trojan": -0.2},
		Now:         time.Now(),
	})
	if ranked[0].Node.ID != "shadow" {
		t.Fatalf("learned bonus must apply: %v", ranked[0].Node.ID)
	}
}

func TestProfileScoringDiffers(t *testing.T) {
	// Gaming prefers the low-latency node; emergency prefers the resilient
	// slow one over a fast fragile one.
	results := []ProbeResult{
		waveRes("fast-ss", "shadowsocks", 40, map[string]string{"method": "aes-256-gcm", "password": "p"}),
		waveRes("slow-shadow", "shadowtls", 600, map[string]string{"password": "p", "sni": "www.microsoft.com"}),
	}
	gaming := Prioritize(results, PriorityInput{Mode: model.EngineModeProfileGaming, Now: time.Now()})
	if gaming[0].Node.ID != "fast-ss" {
		t.Fatalf("gaming must prefer latency: %v", gaming[0].Node.ID)
	}
	emergency := Prioritize(results, PriorityInput{
		Mode:       model.EngineModeProfileEmergency,
		Conditions: NetworkConditions{SNIInterference: true},
		Now:        time.Now(),
	})
	if emergency[0].Node.ID != "slow-shadow" {
		t.Fatalf("emergency must prefer resilience: %v", emergency[0].Node.ID)
	}
}
