package orchestrator

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
)

// qualityRunner reports fixed quality samples per node ID.
type qualityRunner struct {
	stubRunner
	samples map[string]probe.QualitySample
	asked   []string
}

func (q *qualityRunner) ProbeNodeQuality(_ context.Context, nodes []model.Node) (map[string]probe.QualitySample, error) {
	for _, n := range nodes {
		q.asked = append(q.asked, n.ID)
	}
	return q.samples, nil
}

func wave110Orchestrator(t *testing.T, runner CoreRunner) *Orchestrator {
	t.Helper()
	orch := New(Config{
		CacheDir:           t.TempDir(),
		DisableHealthCheck: true,
		DisableFallback:    true,
		FeedSource: subscription.FeedSourceConfig{
			EmbeddedSeeds: []model.FeedNode{
				{ID: "flaky", Engine: model.CoreSingBox, Protocol: "shadowsocks", Region: "DE", Weight: 0.9,
					ConfigURI: "ss://YWVzLTI1Ni1nY206cGFzcw@flaky.example.com:8388#DE"},
				{ID: "steady", Engine: model.CoreSingBox, Protocol: "shadowsocks", Region: "NL", Weight: 0.9,
					ConfigURI: "ss://YWVzLTI1Ni1nY206cGFzcw@steady.example.com:8388#NL"},
			},
		},
	}, runner)
	orch.dialer = mapDialer{"flaky.example.com": 50, "steady.example.com": 100}
	orch.prober = stubProber{}
	return orch
}

// Wave 1.1.0: ranking samples throughput/stability for the shortlist and a
// fast steady server beats a lower-ping flaky one; the health report in the
// snapshot carries healthy counts, last-tested time and measured quality.
func TestConnectRanksByMeasuredQualityAndReportsHealth(t *testing.T) {
	runner := &qualityRunner{samples: map[string]probe.QualitySample{
		"flaky":  {ThroughputMbps: 0.3, JitterMS: 140, Successes: 1, Attempts: 3, TestedAt: time.Now()},
		"steady": {ThroughputMbps: 50, JitterMS: 2, Successes: 3, Attempts: 3, TestedAt: time.Now()},
	}}
	orch := wave110Orchestrator(t, runner)
	err := orch.Connect(context.Background(), ConnectRequest{
		TunnelMode: model.TunnelModeTUN, EngineMode: model.EngineModeAuto,
		Country: model.CountryPreference{Auto: true},
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = orch.Disconnect() }()
	if len(runner.asked) != 2 {
		t.Fatalf("quality shortlist should sample both candidates, asked %v", runner.asked)
	}
	snap := orch.Snapshot()
	if snap.ActiveRegion != "NL" {
		t.Fatalf("steady NL server should win over flaky DE, active region %q", snap.ActiveRegion)
	}
	if snap.LastProbeUnix == 0 {
		t.Fatal("snapshot must carry last probe time for the health report")
	}
	byCode := map[string]probe.CountrySummary{}
	for _, row := range snap.Countries {
		byCode[row.Code] = row
	}
	nl := byCode["NL"]
	if nl.HealthyCount != 1 || nl.ServerCount != 1 || nl.LastTestedUnix == 0 {
		t.Fatalf("bad NL health row %+v", nl)
	}
	if nl.BestThroughputMbps != 50 || nl.BestJitterMS != 2 {
		t.Fatalf("measured quality missing from health row %+v", nl)
	}
	if de := byCode["DE"]; de.HealthyCount != 1 || de.BestThroughputMbps != 0.3 {
		t.Fatalf("bad DE health row %+v", de)
	}
}

// Wave 1.1.0 auto-reconnect: only while connected and enabled, debounced,
// and only when the tunnel actually stopped carrying traffic.
func TestAutoReconnectAfterNetworkChange(t *testing.T) {
	orch := wave110Orchestrator(t, &stubRunner{})
	if !orch.AutoReconnect() {
		t.Fatal("auto-reconnect must default on (it only acts while connected)")
	}
	now := time.Now()
	// Disconnected: never connects on its own.
	if orch.networkChanged(context.Background(), now) {
		t.Fatal("disconnected app must not auto-connect on network change")
	}

	err := orch.Connect(context.Background(), ConnectRequest{
		TunnelMode: model.TunnelModeTUN, EngineMode: model.EngineModeAuto,
		Country: model.CountryPreference{Auto: true},
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = orch.Disconnect() }()

	failovers := 0
	orch.live.failover = func(_ context.Context, _ ConnectRequest, _ model.Node) { failovers++ }

	// Healthy tunnel on the new network: left alone.
	orch.live.check = func(context.Context) error { return nil }
	if orch.networkChanged(context.Background(), now) {
		t.Fatal("healthy tunnel must not reconnect")
	}
	if failovers != 0 {
		t.Fatal("healthy tunnel must not fail over")
	}

	// Dead tunnel: fail over exactly once; a burst inside the debounce
	// window does not retrigger.
	orch.live.check = func(context.Context) error { return errors.New("tunnel dead") }
	if !orch.networkChanged(context.Background(), now.Add(10*time.Second)) {
		t.Fatal("dead tunnel after network change must reconnect")
	}
	if failovers != 1 {
		t.Fatalf("expected one failover, got %d", failovers)
	}
	if orch.networkChanged(context.Background(), now.Add(11*time.Second)) {
		t.Fatal("debounce window must swallow interface flaps")
	}
	if failovers != 1 {
		t.Fatalf("debounced flap must not fail over again, got %d", failovers)
	}

	// Disabled by the user: no reconnect even when the tunnel is dead.
	orch.SetAutoReconnect(false)
	if orch.networkChanged(context.Background(), now.Add(time.Minute)) {
		t.Fatal("disabled auto-reconnect must not reconnect")
	}
	if failovers != 1 {
		t.Fatalf("disabled auto-reconnect must not fail over, got %d", failovers)
	}
}
