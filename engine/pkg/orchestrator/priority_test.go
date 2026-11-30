package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
)

// failingRunner refuses to start sing-box for configs that mention badHost.
type failingRunner struct {
	stubRunner
	badHost string
	starts  []string
}

func (f *failingRunner) StartSingBox(ctx context.Context, cfg []byte) error {
	host := "good"
	if strings.Contains(string(cfg), f.badHost) {
		host = "bad"
	}
	f.starts = append(f.starts, host)
	if host == "bad" {
		return errors.New("core crashed")
	}
	return f.stubRunner.StartSingBox(ctx, cfg)
}

type mapDialer map[string]int

func (m mapDialer) ProbeGenerate204(_ context.Context, n model.Node, _ string) (int, error) {
	if ms := m[n.Address]; ms > 0 {
		return ms, nil
	}
	return 0, errors.New("timeout")
}

func TestConnectLearnsFromFailuresAndReportsCountries(t *testing.T) {
	runner := &failingRunner{badHost: "bad.example.com"}
	orch := New(Config{
		CacheDir:           t.TempDir(),
		DisableHealthCheck: true,
		FeedSource: subscription.FeedSourceConfig{
			EmbeddedSeeds: []model.FeedNode{
				{ID: "bad", Engine: model.CoreSingBox, Protocol: "shadowsocks", Weight: 0.9,
					ConfigURI: "ss://YWVzLTI1Ni1nY206cGFzcw@bad.example.com:8388#%F0%9F%87%A9%F0%9F%87%AA%20bad"},
				{ID: "good", Engine: model.CoreSingBox, Protocol: "shadowsocks", Weight: 0.9,
					ConfigURI: "ss://YWVzLTI1Ni1nY206cGFzcw@good.example.com:8388#%F0%9F%87%B3%F0%9F%87%B1%20good"},
				{ID: "noflag", Engine: model.CoreSingBox, Protocol: "shadowsocks", Weight: 0.9,
					ConfigURI: "ss://YWVzLTI1Ni1nY206cGFzcw@noflag.example.com:8388#plain"},
			},
		},
	}, runner)
	orch.dialer = mapDialer{"bad.example.com": 30, "good.example.com": 90}
	orch.prober = stubProber{}

	// TUN with a stub runner keeps the test free of system-proxy side effects.
	req := ConnectRequest{TunnelMode: model.TunnelModeTUN, EngineMode: model.EngineModeAuto, Country: model.CountryPreference{Auto: true}}
	if err := orch.Connect(context.Background(), req); err != nil {
		t.Fatalf("first connect: %v", err)
	}
	if strings.Join(runner.starts, ",") != "bad,good" {
		t.Fatalf("first connect should try the faster server first, got %v", runner.starts)
	}
	_ = orch.Disconnect()

	runner.starts = nil
	if err := orch.Connect(context.Background(), req); err != nil {
		t.Fatalf("second connect: %v", err)
	}
	if runner.starts[0] != "good" {
		t.Fatalf("server that just failed must be tried after the working one, got %v", runner.starts)
	}

	snap := orch.Snapshot()
	if len(snap.Countries) != 3 {
		t.Fatalf("expected NL, DE, unknown rows, got %+v", snap.Countries)
	}
	if snap.Countries[0].Code != "DE" || snap.Countries[0].BestPingMS != 30 {
		t.Fatalf("fastest measured country first, got %+v", snap.Countries)
	}
	if snap.Countries[2].Code != probe.UnknownCountryCode {
		t.Fatalf("unknown group must be last, got %+v", snap.Countries)
	}

	// History survives an engine restart.
	reloaded := probe.NewHistory(orch.cfg.CacheDir + "/node-history.json")
	if s, ok := reloaded.Stats(model.Node{Protocol: "shadowsocks", Address: "bad.example.com", Port: 8388}); !ok || s.ConsecutiveFailures == 0 {
		t.Fatalf("connection history was not persisted: %+v ok=%v", s, ok)
	}
}
