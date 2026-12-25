package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
)

// Wave 3.1.1 locking test with the owner's exact evidence (3.0.1 report):
// fresh feed, UDP restricted, ranking measured nothing and the app reported
// "هیچ‌کدام از 0 مسیر برتر" — zero servers really tried. Now the feed
// servers must be attempted end to end, TCP/Xray first, UDP-only last, and
// the filtering verdict must agree with the UDP check.

type udpBlockedProber struct{ stubProber }

func (udpBlockedProber) TestUDPReachable(_ context.Context) bool { return false }

type deadDialer struct{}

func (deadDialer) ProbeGenerate204(_ context.Context, _ model.Node, _ string) (int, error) {
	return 0, errors.New("timeout")
}

// wave311Runner fails every core start and records the attempt order.
type wave311Runner struct{ starts []string }

func (r *wave311Runner) StartSingBox(_ context.Context, cfg []byte) error {
	r.starts = append(r.starts, "sing-box:"+string(cfg))
	return errors.New("core start failed")
}
func (r *wave311Runner) StopSingBox() error { return nil }
func (r *wave311Runner) StartXray(_ context.Context, cfg []byte) error {
	r.starts = append(r.starts, "xray:"+string(cfg))
	return errors.New("core start failed")
}
func (r *wave311Runner) StopXray() error { return nil }

func TestEmptyRankingUDPRestrictedStillTriesTCPXrayFirst(t *testing.T) {
	runner := &wave311Runner{}
	orch := New(Config{
		CacheDir:           t.TempDir(),
		DisableHealthCheck: true,
		DisableFallback:    true,
		FeedSource: subscription.FeedSourceConfig{
			EmbeddedSeeds: []model.FeedNode{
				{ID: "hy2", Engine: model.CoreSingBox, Protocol: "hysteria2", Region: "NL", Weight: 0.99,
					ConfigURI: "hysteria2://pass1234@hy2.example.com:443?sni=hy2.example.com#NL"},
				{ID: "xray", Engine: model.CoreXray, Protocol: "vless", Region: "DE", Weight: 0.8,
					ConfigURI: "vless://11111111-1111-1111-1111-111111111111@xray.example.com:443?type=xhttp&security=reality&pbk=jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0&sid=0123&sni=www.microsoft.com#DE"},
				{ID: "ss", Engine: model.CoreSingBox, Protocol: "shadowsocks", Region: "FR", Weight: 0.9,
					ConfigURI: "ss://YWVzLTI1Ni1nY206cGFzcw@ss.example.com:8388#FR"},
			},
		},
	}, runner)
	orch.dialer = deadDialer{} // ranking measures nothing
	orch.prober = udpBlockedProber{}

	err := orch.Connect(context.Background(), ConnectRequest{
		TunnelMode: model.TunnelModeTUN, EngineMode: model.EngineModeAuto,
		Country: model.CountryPreference{Auto: true},
	})
	if err == nil {
		t.Fatal("all cores fail in this test; connect must fail honestly")
	}
	if len(runner.starts) == 0 {
		t.Fatal("zero servers tried: the 3.0.1 bug is back")
	}
	if !strings.HasPrefix(runner.starts[0], "xray:") {
		t.Fatalf("UDP restricted: first attempt must be TCP/Xray, got %q (all: %v)", runner.starts[0][:40], runner.starts)
	}
	for i, s := range runner.starts {
		if strings.Contains(s, "hy2.example.com") && i != len(runner.starts)-1 {
			t.Fatalf("UDP-only hysteria2 must be tried last under UDP restriction, order %v", runner.starts)
		}
	}
	snap := orch.Snapshot()
	if strings.Contains(snap.ErrorMessageFA, "از 0 مسیر") || strings.Contains(snap.LastAttemptFA, "از 0 مسیر") {
		t.Fatalf("must never report 0 paths tried: %q / %q", snap.ErrorMessageFA, snap.LastAttemptFA)
	}
	if !orch.udpBlocked() {
		t.Fatal("measured UDP restriction must be recorded")
	}
}

func TestUnrankedFallbackOrderAndBoundedStage(t *testing.T) {
	nodes := []model.Node{
		{ID: "hy2", Engine: model.CoreSingBox, Protocol: "hysteria2", Address: "h.example.com", Port: 443, Weight: 0.99},
		{ID: "ss", Engine: model.CoreSingBox, Protocol: "shadowsocks", Address: "s.example.com", Port: 8388, Weight: 0.9},
		{ID: "xray", Engine: model.CoreXray, Protocol: "vless", Address: "x.example.com", Port: 443, Weight: 0.8},
	}
	out := unrankedFallbackAttempts(nodes, true)
	if len(out) != 3 || out[0].Node.ID != "xray" || out[2].Node.ID != "hy2" {
		t.Fatalf("UDP-blocked fallback order wrong: %v", []string{out[0].Node.ID, out[1].Node.ID, out[2].Node.ID})
	}
	// Pre-attempt stages keep the reserve for real attempts.
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Second)
	defer cancel()
	stage, stageCancel := boundedStageCtx(ctx, 15*time.Second, 75*time.Second)
	defer stageCancel()
	if d, _ := stage.Deadline(); time.Until(d) > 6*time.Second {
		t.Fatalf("stage ctx must respect reserve, deadline in %v", time.Until(d))
	}
	_ = probe.IsUDPProtocol // keep probe import if assertions change
}

func TestFilteringVerdictAgreesWithUDPCheck(t *testing.T) {
	orch := wave110Orchestrator(t, &stubRunner{})
	orch.prober = udpBlockedProber{}
	report := orch.RunSmartDiagnostics(context.Background())
	var dpiFailed, filteringOK bool
	for _, st := range report.Steps {
		if st.ID == "dpi" && st.Status == "failed" {
			dpiFailed = true
		}
		if st.ID == "filtering_mode" {
			if strings.Contains(st.TitleFA, "شبکه آزاد") || strings.Contains(st.DetailFA, "UDP به خارج سالم") {
				t.Fatalf("filtering verdict contradicts UDP check: %q / %q", st.TitleFA, st.DetailFA)
			}
			filteringOK = true
		}
	}
	if !dpiFailed || !filteringOK {
		t.Fatalf("diagnostics missing dpi/filtering steps: %+v", report.Steps)
	}
}
