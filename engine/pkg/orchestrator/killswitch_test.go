package orchestrator

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
)

// liveRunner is a thread-safe runner stub that can simulate a sing-box crash.
type liveRunner struct {
	mu      sync.Mutex
	alive   bool
	configs []string
}

func (r *liveRunner) StartSingBox(_ context.Context, cfg []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.alive = true
	r.configs = append(r.configs, string(cfg))
	return nil
}
func (r *liveRunner) StopSingBox() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.alive = false
	return nil
}
func (r *liveRunner) StartXray(_ context.Context, _ []byte) error { return nil }
func (r *liveRunner) StopXray() error                             { return nil }
func (r *liveRunner) SingBoxRunning() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.alive
}
func (r *liveRunner) crash() {
	r.mu.Lock()
	r.alive = false
	r.mu.Unlock()
}
func (r *liveRunner) starts() (int, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.configs) == 0 {
		return 0, ""
	}
	return len(r.configs), r.configs[len(r.configs)-1]
}

func newKillSwitchOrch(t *testing.T) (*Orchestrator, *liveRunner) {
	t.Helper()
	oldInterval := killSwitchPollInterval
	killSwitchPollInterval = 5 * time.Millisecond
	t.Cleanup(func() { killSwitchPollInterval = oldInterval })
	runner := &liveRunner{}
	orch := New(Config{
		CacheDir:           t.TempDir(),
		DisableHealthCheck: true,
		FeedSource: subscription.FeedSourceConfig{
			EmbeddedSeeds: []model.FeedNode{{
				ID: "nl-1", Engine: model.CoreSingBox, Protocol: "hysteria2", Weight: 0.9,
				ConfigURI: "hysteria2://pw@nl.example.com:443?sni=nl.example.com#NL",
			}},
		},
	}, runner)
	orch.dialer = stubDialer{}
	orch.prober = stubProber{}
	return orch, runner
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestKillSwitchLocksDownWhenTunCoreDies(t *testing.T) {
	orch, runner := newKillSwitchOrch(t)
	if err := orch.Connect(context.Background(), ConnectRequest{TunnelMode: model.TunnelModeTUN, EngineMode: model.EngineModeAuto, Country: model.CountryPreference{Auto: true}, KillSwitch: true}); err != nil {
		t.Fatal(err)
	}
	if snap := orch.Snapshot(); !snap.KillSwitch || snap.KillSwitchActive {
		t.Fatalf("unexpected snapshot after connect: %+v", snap)
	}
	before, _ := runner.starts()

	runner.crash()
	waitFor(t, "lockdown", func() bool { return orch.Snapshot().KillSwitchActive })

	n, cfg := runner.starts()
	if n != before+1 || !strings.Contains(cfg, `"action": "reject"`) || !strings.Contains(cfg, `"strict_route": true`) || !strings.Contains(cfg, "fdfe:dcba:9876::1/126") {
		t.Fatalf("expected the block-all dual-stack lockdown core to start, got %d starts:\n%s", n, cfg)
	}
	snap := orch.Snapshot()
	if snap.State != model.StateError || snap.ErrorMessageFA == "" {
		t.Fatalf("lockdown must surface an error state, got %+v", snap)
	}

	if err := orch.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if runner.SingBoxRunning() || orch.Snapshot().KillSwitchActive {
		t.Fatal("disconnect must release the lockdown core")
	}
}

func TestKillSwitchReleasedOnReconnect(t *testing.T) {
	orch, runner := newKillSwitchOrch(t)
	req := ConnectRequest{TunnelMode: model.TunnelModeTUN, EngineMode: model.EngineModeAuto, Country: model.CountryPreference{Auto: true}, KillSwitch: true}
	if err := orch.Connect(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	runner.crash()
	waitFor(t, "lockdown", func() bool { return orch.Snapshot().KillSwitchActive })
	if err := orch.Connect(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	snap := orch.Snapshot()
	if snap.State != model.StateConnected || snap.KillSwitchActive {
		t.Fatalf("reconnect must replace the lockdown, got %+v", snap)
	}
	_, cfg := runner.starts()
	if strings.Contains(cfg, `"action": "reject"`) && !strings.Contains(cfg, "proxy-out") {
		t.Fatal("last started core is still the lockdown config")
	}
	_ = orch.Disconnect()
}

func TestKillSwitchDisabledOrProxyModeDoesNotLockDown(t *testing.T) {
	for name, req := range map[string]ConnectRequest{
		"disabled":   {TunnelMode: model.TunnelModeTUN, EngineMode: model.EngineModeAuto, Country: model.CountryPreference{Auto: true}, KillSwitch: false},
		"proxy mode": {TunnelMode: model.TunnelModeProxy, EngineMode: model.EngineModeAuto, Country: model.CountryPreference{Auto: true}, KillSwitch: true},
	} {
		t.Run(name, func(t *testing.T) {
			orch, runner := newKillSwitchOrch(t)
			if req.TunnelMode == model.TunnelModeProxy {
				// Proxy mode touches the OS system proxy; skip the connect path
				// and assert the arming guard directly.
				orch.mu.Lock()
				orch.state = model.StateConnected
				orch.tunnelMode = model.TunnelModeProxy
				orch.killSwitch = true
				orch.mu.Unlock()
				runner.alive = true
				orch.armKillSwitch()
			} else if err := orch.Connect(context.Background(), req); err != nil {
				t.Fatal(err)
			}
			before, _ := runner.starts()
			runner.crash()
			time.Sleep(50 * time.Millisecond)
			if n, _ := runner.starts(); n != before || orch.Snapshot().KillSwitchActive {
				t.Fatal("lockdown must not engage")
			}
		})
	}
}

func TestDisconnectThenCrashDoesNotLockDown(t *testing.T) {
	orch, runner := newKillSwitchOrch(t)
	if err := orch.Connect(context.Background(), ConnectRequest{TunnelMode: model.TunnelModeTUN, EngineMode: model.EngineModeAuto, Country: model.CountryPreference{Auto: true}, KillSwitch: true}); err != nil {
		t.Fatal(err)
	}
	if err := orch.Disconnect(); err != nil {
		t.Fatal(err)
	}
	before, _ := runner.starts()
	time.Sleep(50 * time.Millisecond)
	if n, _ := runner.starts(); n != before || runner.SingBoxRunning() {
		t.Fatal("watchdog must be disarmed by Disconnect")
	}
}
