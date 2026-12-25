package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
)

// Wave 3.3.1 locking test with the owner's exact SHAH 3.2.0 evidence
// (2026-12-25): fresh feed, health 56, disconnected, and the failure
// "زمان اتصال پیش از امتحان‌کردن سرورها تمام شد" with the emergency chain
// also failing. Feed servers must now be tried directly and early — before
// ranking/diagnostics — and pre-attempt stages must never eat the attempt
// or emergency reserve.

// blockingDialer simulates a ranking probe that hangs until its context
// expires, the stage that used to spend the whole connect budget.
type blockingDialer struct{}

func (blockingDialer) ProbeGenerate204(ctx context.Context, _ model.Node, _ string) (int, error) {
	<-ctx.Done()
	return 0, ctx.Err()
}

func TestDirectFirstTriesFeedServersBeforeRanking(t *testing.T) {
	runner := &wave311Runner{}
	orch := New(Config{
		CacheDir:           t.TempDir(),
		DisableHealthCheck: true,
		DisableFallback:    true,
		FeedSource: subscription.FeedSourceConfig{
			EmbeddedSeeds: []model.FeedNode{
				{ID: "xray", Engine: model.CoreXray, Protocol: "vless", Region: "DE", Weight: 0.9,
					ConfigURI: "vless://11111111-1111-1111-1111-111111111111@xray.example.com:443?type=xhttp&security=reality&pbk=jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0&sid=0123&sni=www.microsoft.com#DE"},
				{ID: "ss", Engine: model.CoreSingBox, Protocol: "shadowsocks", Region: "FR", Weight: 0.8,
					ConfigURI: "ss://YWVzLTI1Ni1nY206cGFzcw@ss.example.com:8388#FR"},
			},
		},
	}, runner)
	orch.dialer = blockingDialer{} // ranking would hang if it ran first
	orch.prober = stubProber{}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start := time.Now()
	err := orch.Connect(ctx, ConnectRequest{
		TunnelMode: model.TunnelModeTUN, EngineMode: model.EngineModeAuto,
		Country: model.CountryPreference{Auto: true},
	})
	if err == nil {
		t.Fatal("all cores fail in this test; connect must fail honestly")
	}
	if len(runner.starts) == 0 {
		t.Fatal("zero feed servers tried: the SHAH 3.2.0 bug is back")
	}
	// Direct attempts happen before the hanging ranking stage, so the
	// first core start is immediate, not after a probe timeout.
	if elapsed := time.Since(start); elapsed > 18*time.Second {
		t.Fatalf("connect took %v; pre-attempt stages are eating the budget again", elapsed)
	}
	snap := orch.Snapshot()
	if strings.Contains(snap.ErrorMessageFA, "پیش از امتحان‌کردن سرورها") ||
		strings.Contains(snap.LastAttemptFA, "پیش از امتحان‌کردن سرورها") {
		t.Fatalf("must never report time expired before trying servers: %q / %q",
			snap.ErrorMessageFA, snap.LastAttemptFA)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("connect must finish inside its budget, got %v", err)
	}
}

func TestPreStageReserveAndFallbackShare(t *testing.T) {
	// A pre-attempt stage gets no time once only the reserve remains;
	// the old 2 s minimum ate into real attempts.
	ctx, cancel := context.WithTimeout(context.Background(), preStageReserve)
	defer cancel()
	stage, stageCancel := boundedStageCtx(ctx, 12*time.Second, preStageReserve)
	defer stageCancel()
	if d, _ := stage.Deadline(); time.Until(d) > time.Second {
		t.Fatalf("stage must respect the full reserve, deadline in %v", time.Until(d))
	}

	// Emergency sharing: with the 80 s reserve and 4 transports, WARP
	// cannot consume the time Psiphon/Tor need for a real try.
	chain, chainCancel := context.WithTimeout(context.Background(), fallbackReserve)
	defer chainCancel()
	warp := fallbackShare(chain, 35*time.Second, 3)
	if warp > 35*time.Second || warp < 20*time.Second {
		t.Fatalf("WARP share wrong: %v", warp)
	}
	if left := fallbackReserve - warp; left < 45*time.Second {
		t.Fatalf("later transports starved: only %v left after WARP", left)
	}
	tor := fallbackShare(chain, 150*time.Second, 0)
	if tor > fallbackReserve {
		t.Fatalf("last transport share exceeds chain: %v", tor)
	}
	// No deadline (desktop): the transport's own budget stands.
	if got := fallbackShare(context.Background(), 90*time.Second, 2); got != 90*time.Second {
		t.Fatalf("desktop share must keep own budget, got %v", got)
	}
}
