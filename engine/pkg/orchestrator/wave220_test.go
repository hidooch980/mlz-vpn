package orchestrator

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
)

// Wave 2.2.0: the operator hint is normalised to the canonical carrier ID
// and the snapshot honestly reports the detected operator and its profile.
func TestOperatorHintNormalisedAndInSnapshot(t *testing.T) {
	orch := wave110Orchestrator(t, &stubRunner{})
	orch.SetOperatorHint("IR-MCI")
	snap := orch.Snapshot()
	if snap.OperatorID != "mci" {
		t.Fatalf("operator id = %q, want mci", snap.OperatorID)
	}
	if snap.OperatorTitleFA != "همراه اول" {
		t.Fatalf("operator title = %q", snap.OperatorTitleFA)
	}
	if snap.OperatorProfileFA == "" {
		t.Fatal("operator profile summary must be present")
	}
	// Unknown operators stay honest, never mapped to a known carrier.
	orch.SetOperatorHint("Some Local ISP")
	snap = orch.Snapshot()
	if snap.OperatorID != "unknown" {
		t.Fatalf("unknown operator id = %q", snap.OperatorID)
	}
}

// Wave 2.2.0: per-server learning on one operator prefers the server that
// actually worked there, and the learned best family is reported only
// after real samples.
func TestPerServerLearningAndBestFamily(t *testing.T) {
	orch := wave110Orchestrator(t, &stubRunner{})
	orch.SetOperatorHint("Irancell")
	good := model.Node{ID: "good", Protocol: "vless", Address: "good.example.com", Port: 443,
		Params: map[string]string{"security": "reality"}}
	bad := model.Node{ID: "bad", Protocol: "vless", Address: "bad.example.com", Port: 443,
		Params: map[string]string{"security": "reality"}}
	for i := 0; i < 3; i++ {
		orch.recordWaveLearning(good, true)
		orch.recordWaveLearning(bad, false)
	}
	bonus := orch.waveNodeBonus([]model.Node{good, bad})
	if bonus[probe.NodeKey(good)] <= 0 {
		t.Fatalf("proven server must get a positive bonus, got %v", bonus)
	}
	if bonus[probe.NodeKey(bad)] >= 0 {
		t.Fatalf("failing server must sink, got %v", bonus)
	}
	snap := orch.Snapshot()
	if snap.LearnedBestFamilyFA == "" {
		t.Fatal("learned best family must be reported after real samples")
	}
	// Learning is per-operator: another carrier starts clean.
	orch.SetOperatorHint("همراه اول")
	if b := orch.waveNodeBonus([]model.Node{good}); len(b) != 0 {
		t.Fatalf("learning leaked across operators: %v", b)
	}
}

// Wave 2.2.0: the speed test refuses honestly while disconnected instead
// of reporting direct-connection numbers as tunnel speed.
func TestSpeedTestRefusesWhileDisconnected(t *testing.T) {
	orch := wave110Orchestrator(t, &stubRunner{})
	report := orch.RunSpeedTest(context.Background())
	if report.OK {
		t.Fatal("speed test must not claim success while disconnected")
	}
	if report.ErrorFA == "" {
		t.Fatal("disconnected speed test must explain itself in Persian")
	}
	if report.DownloadMeasured || report.UploadMeasured || report.PingMeasured {
		t.Fatal("nothing may be marked measured while disconnected")
	}
}

// Wave 2.2.0: the auto-reconnect loop guard caps network-change failovers
// in its window and the accounting reaches the snapshot.
func TestAutoReconnectLoopGuard(t *testing.T) {
	oldSettle, oldMax := networkSettleDelay, autoReconnectMaxPer
	networkSettleDelay = 0
	autoReconnectMaxPer = 2
	defer func() { networkSettleDelay, autoReconnectMaxPer = oldSettle, oldMax }()

	orch := wave110Orchestrator(t, &stubRunner{})
	if err := orch.Connect(context.Background(), ConnectRequest{
		TunnelMode: model.TunnelModeTUN, EngineMode: model.EngineModeAuto,
		Country: model.CountryPreference{Auto: true},
	}); err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = orch.Disconnect() }()

	failovers := 0
	orch.live.failover = func(_ context.Context, _ ConnectRequest, _ model.Node) { failovers++ }
	orch.live.check = func(context.Context) error { return errors.New("tunnel dead") }

	now := time.Now()
	for i := 0; i < 2; i++ {
		if !orch.networkChanged(context.Background(), now.Add(time.Duration(i)*10*time.Second)) {
			t.Fatalf("failover %d inside the cap must run", i+1)
		}
	}
	if orch.networkChanged(context.Background(), now.Add(30*time.Second)) {
		t.Fatal("loop guard must stop failovers past the cap")
	}
	if failovers != 2 {
		t.Fatalf("failovers = %d, want 2", failovers)
	}
	snap := orch.Snapshot()
	if snap.AutoReconnectCount != 2 || snap.LastAutoReconnectUnix == 0 {
		t.Fatalf("auto-reconnect accounting missing: %+v", snap)
	}
}
