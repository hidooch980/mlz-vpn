package orchestrator

import (
	"context"
	"errors"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
)

// Wave 2.7.0 regression: the default ranking dialer must test the node
// itself (TCP to its endpoint), never direct internet reachability.
// DirectDialer made Android ranking blind: when generate_204 was
// filtered, every server was dropped before a single real attempt.
func TestDefaultDialerTestsNodeItself(t *testing.T) {
	orch := New(Config{CacheDir: t.TempDir()}, &stubRunner{})
	if _, ok := orch.dialer.(probe.TCPDialer); !ok {
		t.Fatalf("default dialer = %T, want probe.TCPDialer", orch.dialer)
	}
}

type failingDialer struct{}

func (failingDialer) ProbeGenerate204(_ context.Context, _ model.Node, _ string) (int, error) {
	return 0, errors.New("probe blocked")
}

// Wave 2.7.0 regression: ranking is ordering only, never a gate. When
// every probe fails, connect must still really try the servers.
func TestConnectAttemptsServersWhenRankingEmpty(t *testing.T) {
	runner := &stubRunner{}
	orch := New(Config{
		CacheDir:           t.TempDir(),
		DisableHealthCheck: true,
		DisableFallback:    true,
		FeedSource: subscription.FeedSourceConfig{
			EmbeddedSeeds: []model.FeedNode{
				{
					ID:        "de-1",
					Engine:    model.CoreSingBox,
					Protocol:  "vless",
					Region:    "DE",
					Weight:    0.9,
					ConfigURI: "vless://11111111-1111-1111-1111-111111111111@de.example.com:443?type=tcp&security=reality&pbk=jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0&sid=0123&sni=www.microsoft.com#DE",
				},
			},
		},
	}, runner)
	orch.dialer = failingDialer{}
	orch.prober = stubProber{}

	err := orch.Connect(context.Background(), ConnectRequest{
		TunnelMode: model.TunnelModeTUN,
		EngineMode: model.EngineModeAuto,
		Country:    model.CountryPreference{Auto: true},
	})
	if err != nil {
		t.Fatalf("connect must attempt servers even when ranking is empty: %v", err)
	}
	if !runner.singBoxStarted {
		t.Fatal("expected sing-box started for the unranked candidate")
	}
	if snap := orch.Snapshot(); snap.State != model.StateConnected {
		t.Fatalf("state = %s, want connected", snap.State)
	}
}
