package probe

import (
	"context"
	"errors"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

type fakeDialer struct {
	latencies map[string]int
}

func (f fakeDialer) ProbeGenerate204(_ context.Context, node model.Node, _ string) (int, error) {
	ms, ok := f.latencies[node.ID]
	if !ok || ms <= 0 {
		return 0, errors.New("timeout")
	}
	return ms, nil
}

func TestRankNodes(t *testing.T) {
	nodes := []model.Node{
		{ID: "de-slow", Region: "DE", Engine: model.CoreSingBox, Protocol: "hysteria2", Weight: 0.8},
		{ID: "de-fast", Region: "DE", Engine: model.CoreSingBox, Protocol: "hysteria2", Weight: 0.9},
		{ID: "nl-dead", Region: "NL", Engine: model.CoreSingBox, Protocol: "tuic", Weight: 0.9},
		{ID: "nl-xray", Region: "NL", Engine: model.CoreXray, Protocol: "vless", Weight: 0.85},
	}

	dialer := fakeDialer{
		latencies: map[string]int{
			"de-slow": 250,
			"de-fast": 40,
			"nl-xray": 75,
		},
	}

	ranked := RankNodes(context.Background(), nodes, model.EngineModeAuto, model.CountryPreference{Auto: true}, dialer)
	if len(ranked) != 3 {
		t.Fatalf("expected 3 healthy nodes, got %d", len(ranked))
	}
	if ranked[0].Node.ID != "de-fast" {
		t.Fatalf("expected de-fast to rank first, got %s", ranked[0].Node.ID)
	}

	deOnly := RankNodes(context.Background(), nodes, model.EngineModeAuto, model.CountryPreference{Auto: false, Code: "DE"}, dialer)
	if len(deOnly) != 2 {
		t.Fatalf("expected 2 DE nodes, got %d", len(deOnly))
	}

	// A manual country with no matching node must not leave zero candidates.
	fallback := RankNodes(context.Background(), nodes, model.EngineModeAuto, model.CountryPreference{Auto: false, Code: "JP"}, dialer)
	if len(fallback) != 3 {
		t.Fatalf("expected unmatched country to fall back to all 3 healthy nodes, got %d", len(fallback))
	}
}

func TestCountryNameFA(t *testing.T) {
	cases := map[string]string{
		"IT": "ایتالیا",
		"it": "ایتالیا",
		"DE": "آلمان",
		"IR": "ایران",
		"US": "آمریکا",
		"ZZ": "ZZ",
		"":   "نامشخص",
	}
	for code, want := range cases {
		if got := CountryNameFA(code); got != want {
			t.Fatalf("CountryNameFA(%q) = %q, want %q", code, got, want)
		}
	}
}

func TestRankNodesPrefersVerifiedTLS(t *testing.T) {
	insecure := model.Node{ID: "fast-insecure", Engine: model.CoreSingBox, Protocol: "hysteria2", Weight: 0.9, Params: map[string]string{"insecure": "1"}}
	secure := model.Node{ID: "slow-secure", Engine: model.CoreSingBox, Protocol: "hysteria2", Weight: 0.9, Params: map[string]string{"insecure": "0"}}
	dialer := fakeDialer{latencies: map[string]int{"fast-insecure": 20, "slow-secure": 400}}

	ranked := RankNodes(context.Background(), []model.Node{insecure, secure}, model.EngineModeAuto, model.CountryPreference{Auto: true}, dialer)
	if len(ranked) != 1 || ranked[0].Node.ID != "slow-secure" {
		t.Fatalf("insecure node must be excluded while a verified node is healthy, got %+v", ranked)
	}

	onlyInsecure := RankNodes(context.Background(), []model.Node{insecure}, model.EngineModeAuto, model.CountryPreference{Auto: true}, dialer)
	if len(onlyInsecure) != 1 || onlyInsecure[0].Node.ID != "fast-insecure" {
		t.Fatalf("insecure node must remain a last resort when nothing else is reachable, got %+v", onlyInsecure)
	}

	deadSecure := fakeDialer{latencies: map[string]int{"fast-insecure": 20}}
	fallback := RankNodes(context.Background(), []model.Node{insecure, secure}, model.EngineModeAuto, model.CountryPreference{Auto: true}, deadSecure)
	if len(fallback) != 1 || fallback[0].Node.ID != "fast-insecure" {
		t.Fatalf("expected insecure fallback when the verified node is unreachable, got %+v", fallback)
	}
}
