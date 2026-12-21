package orchestrator

import (
	"context"
	"encoding/base64"
	"net/url"
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
)

func waveKey(b byte) string {
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = b
	}
	return base64.StdEncoding.EncodeToString(raw)
}

// A sidecar protocol without its binary must fail closed: the candidate is
// rejected with a labelled error and no sing-box is started pretending the
// protocol ran. The next healthy candidate still connects.
func TestSidecarCandidateFailsClosedWithoutBinary(t *testing.T) {
	runner := &stubRunner{}
	awgURI := "amneziawg://" + url.QueryEscape(waveKey(1)) +
		"@awg.example.com:51820?publickey=" + url.QueryEscape(waveKey(2)) +
		"&address=10.8.0.2/32&jc=4&jmin=40&jmax=70#AWG"
	orch := New(Config{
		CacheDir:           t.TempDir(),
		DisableHealthCheck: true,
		DisableFallback:    true,
		FeedSource: subscription.FeedSourceConfig{
			EmbeddedSeeds: []model.FeedNode{
				{ID: "awg", Engine: model.CoreAmneziaWG, Protocol: "amneziawg", Region: "DE", Weight: 0.9, ConfigURI: awgURI},
				{ID: "ss", Engine: model.CoreSingBox, Protocol: "shadowsocks", Region: "NL", Weight: 0.9,
					ConfigURI: "ss://YWVzLTI1Ni1nY206cGFzcw@good.example.com:8388#NL"},
			},
		},
	}, runner)
	orch.dialer = mapDialer{"good.example.com": 80}
	orch.prober = stubProber{}

	// Direct start of the AWG node must error, not fall through.
	err := orch.startCoresForNode(context.Background(), model.Node{
		Engine: model.CoreAmneziaWG, Protocol: "amneziawg",
		Address: "awg.example.com", Port: 51820,
		Params: map[string]string{
			"privatekey": waveKey(1), "publickey": waveKey(2), "address": "10.8.0.2/32",
		},
	}, ConnectRequest{TunnelMode: model.TunnelModeProxy, EngineMode: model.EngineModeAuto})
	if err == nil || !strings.Contains(err.Error(), "amneziawg") {
		t.Fatalf("sidecar without binary must fail closed, got %v", err)
	}

	// Full connect still succeeds through the healthy candidate, and the
	// selector learned the AWG failure.
	if err := orch.Connect(context.Background(), ConnectRequest{
		TunnelMode: model.TunnelModeProxy, EngineMode: model.EngineModeAuto,
		Country: model.CountryPreference{Auto: true},
	}); err != nil {
		t.Fatalf("connect via healthy candidate: %v", err)
	}
	if snap := orch.Snapshot(); snap.State != model.StateConnected {
		t.Fatalf("expected connected, got %s (%s)", snap.State, snap.ErrorMessageFA)
	}
	_ = orch.Disconnect()
}

// Speed profile keeps two servers up (multipath) and reports it honestly.
func TestSpeedProfileMultipathConnect(t *testing.T) {
	runner := &stubRunner{}
	orch := New(Config{
		CacheDir:           t.TempDir(),
		DisableHealthCheck: true,
		DisableFallback:    true,
		FeedSource: subscription.FeedSourceConfig{
			EmbeddedSeeds: []model.FeedNode{
				{ID: "a", Engine: model.CoreSingBox, Protocol: "shadowsocks", Region: "DE", Weight: 0.9,
					ConfigURI: "ss://YWVzLTI1Ni1nY206cGFzcw@a.example.com:8388#DE-A"},
				{ID: "b", Engine: model.CoreSingBox, Protocol: "trojan", Region: "NL", Weight: 0.9,
					ConfigURI: "trojan://pw@b.example.com:443?sni=b.example.com#NL-B"},
			},
		},
	}, runner)
	orch.dialer = mapDialer{"a.example.com": 50, "b.example.com": 70}
	orch.prober = stubProber{}
	orch.SetOperatorHint("irancell")

	if err := orch.Connect(context.Background(), ConnectRequest{
		TunnelMode: model.TunnelModeProxy, EngineMode: model.EngineModeProfileSpeed,
		Country: model.CountryPreference{Auto: true},
	}); err != nil {
		t.Fatalf("speed profile connect: %v", err)
	}
	snap := orch.Snapshot()
	if snap.State != model.StateConnected || !snap.Multipath || snap.SecondaryNodeName == "" {
		t.Fatalf("multipath must be reported: %+v", snap)
	}
	_ = orch.Disconnect()
}

// Anti-filter profile without the ciadpi binary connects but labels it.
func TestAntiFilterProfileLabelsMissingByeDPI(t *testing.T) {
	runner := &stubRunner{}
	orch := New(Config{
		CacheDir:           t.TempDir(),
		DisableHealthCheck: true,
		DisableFallback:    true,
		FeedSource: subscription.FeedSourceConfig{
			EmbeddedSeeds: []model.FeedNode{
				{ID: "a", Engine: model.CoreSingBox, Protocol: "trojan", Region: "DE", Weight: 0.9,
					ConfigURI: "trojan://pw@a.example.com:443?sni=a.example.com#DE"},
			},
		},
	}, runner)
	orch.dialer = mapDialer{"a.example.com": 50}
	orch.prober = stubProber{}

	if err := orch.Connect(context.Background(), ConnectRequest{
		TunnelMode: model.TunnelModeProxy, EngineMode: model.EngineModeProfileAntiFilter,
		Country: model.CountryPreference{Auto: true},
	}); err != nil {
		t.Fatalf("antifilter connect: %v", err)
	}
	snap := orch.Snapshot()
	if snap.State != model.StateConnected {
		t.Fatalf("expected connected, got %s", snap.State)
	}
	if !strings.Contains(snap.ProtocolStatusFA, "ByeDPI") {
		t.Fatalf("missing ByeDPI binary must be labelled, got %q", snap.ProtocolStatusFA)
	}
	_ = orch.Disconnect()
}
