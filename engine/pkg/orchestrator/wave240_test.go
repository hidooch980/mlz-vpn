package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/resilience"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/usage"
)

func candidate(engine model.CoreKind, id string) probe.ProbeResult {
	return probe.ProbeResult{Node: model.Node{ID: id, Engine: engine, Protocol: string(engine)}}
}

func candidateIDs(in []probe.ProbeResult) []string {
	out := make([]string, len(in))
	for i, c := range in {
		out[i] = c.Node.ID
	}
	return out
}

func TestOrderShutdownCandidatesWhitelistAndIntranet(t *testing.T) {
	in := []probe.ProbeResult{
		candidate(model.CoreAmneziaWG, "awg"),
		candidate(model.CoreDNSTT, "dnstt"),
		candidate(model.CoreMASQUE, "masque"),
		candidate(model.CoreConjure, "conjure"),
		candidate(model.CoreSlipstream, "slip"),
		candidate(model.CoreUsque, "usque"),
	}
	// Intranet: DNS tunnel first, then conjure, ordinary sidecars last
	// in their original relative order.
	got := candidateIDs(orderShutdownCandidates(in, resilience.ModeIntranet))
	want := []string{"dnstt", "slip", "conjure", "awg", "masque", "usque"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("intranet order = %v, want %v", got, want)
	}
	// Whitelist: conjure before the slow DNS tunnel, still ahead of the
	// ordinary untested sidecars.
	got = candidateIDs(orderShutdownCandidates(in, resilience.ModeWhitelist))
	want = []string{"conjure", "slip", "dnstt", "awg", "masque", "usque"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("whitelist order = %v, want %v", got, want)
	}
	// Other modes keep the incoming order untouched.
	for _, mode := range []resilience.Mode{resilience.ModeOpen, resilience.ModeHeavyDPI, resilience.ModeUnknown} {
		got = candidateIDs(orderShutdownCandidates(in, mode))
		if strings.Join(got, ",") != "awg,dnstt,masque,conjure,slip,usque" {
			t.Fatalf("mode %s order changed: %v", mode, got)
		}
	}
}

func TestSnapshotCarriesShutdownPlanAndAnonymousFlag(t *testing.T) {
	o := seedOrch(t, &stubRunner{}, resilienceSeeds)
	o.res.mu.Lock()
	o.res.last = resilience.Result{Mode: resilience.ModeIntranet}
	o.res.mu.Unlock()
	snap := o.Snapshot()
	if !strings.Contains(snap.ShutdownPlanFA, "\n1. تونل DNS") {
		t.Fatalf("snapshot plan must lead with DNS tunnel in intranet:\n%s", snap.ShutdownPlanFA)
	}
	if snap.AnonymousMode {
		t.Fatal("anonymous must default off")
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"shutdown_plan_fa"`, `"anonymous_mode":false`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("snapshot JSON missing %s", key)
		}
	}
}

// Intranet with a configured DNS tunnel: the tunnel is attempted first
// and fails closed without its binary (no fake success); the ranked
// candidates still get their chance afterwards.
func TestIntranetDNSTunnelFailsClosedThenRankedStillTried(t *testing.T) {
	runner := &resRecordingRunner{}
	o := seedOrch(t, runner, resilienceSeeds)
	o.res.detector = resilience.NewDetector(regimeProbes{mode: resilience.ModeIntranet})
	o.res.dnsttAnyOS = true
	if err := o.SetDNSTunnelSettings(resilience.DNSTunnelSettings{Enabled: true, Domain: "t.example.com",
		PubKey: strings.Repeat("ab", 32), ResolverType: "udp", Resolver: "127.0.0.1:5353"}); err != nil {
		t.Fatal(err)
	}
	if err := o.Connect(context.Background(), ConnectRequest{TunnelMode: model.TunnelModeTUN,
		EngineMode: model.EngineModeAuto, Country: model.CountryPreference{Auto: true}}); err != nil {
		t.Fatalf("connect after fail-closed DNS tunnel: %v", err)
	}
	snap := o.Snapshot()
	if snap.State != model.StateConnected || snap.ActiveNodeName == "تونل DNS (آخرین راه)" {
		t.Fatalf("must connect via a real candidate, not a faked DNS tunnel: %+v", snap)
	}
	if !strings.Contains(snap.ShutdownPlanFA, "تونل DNS") {
		t.Fatalf("snapshot must show the intranet plan:\n%s", snap.ShutdownPlanFA)
	}
	_ = o.Disconnect()
}

func TestAnonymousModeClearsAndRecordsNothing(t *testing.T) {
	dir := t.TempDir()
	o := New(Config{CacheDir: dir, DisableHealthCheck: true, DisableFallback: true,
		FeedSource: subscription.FeedSourceConfig{EmbeddedSeeds: resilienceSeeds}}, &stubRunner{})
	o.dialer = stubDialer{}
	o.prober = stubProber{}
	node := model.Node{ID: "n1", Name: "N1", Protocol: "vless", Address: "203.0.113.7", Port: 443}

	// Pre-existing records on disk and in memory.
	o.history.RecordConnect(node, true, 50)
	o.saveHistory()
	o.recordWaveLearning(node, true)
	now := time.Now().Unix()
	o.user.usage.Record(usage.Session{ID: "s1", StartedUnix: now - 60, EndedUnix: now, UploadBytes: 10, DownloadBytes: 20})
	o.recordHealth([]probe.ProbeResult{{Node: node, RealDelayMS: 50}}, map[string]int{probe.NodeKey(node): 50}, time.Now())
	if err := os.WriteFile(filepath.Join(dir, "active-singbox.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	files := []string{"node-history.json", "protocol-learning.json", "usage-history.json", "active-singbox.json"}
	for _, f := range files[:3] {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Fatalf("setup: %s should exist: %v", f, err)
		}
	}

	o.SetAnonymousMode(true)
	if !o.AnonymousMode() || !o.Snapshot().AnonymousMode {
		t.Fatal("anonymous flag must be on in state and snapshot")
	}
	for _, f := range files {
		if _, err := os.Stat(filepath.Join(dir, f)); !os.IsNotExist(err) {
			t.Fatalf("enabling anonymous mode must delete %s (err=%v)", f, err)
		}
	}
	if _, ok := o.history.Stats(node); ok {
		t.Fatal("history must be cleared")
	}
	if got := o.user.usage.Sessions(); len(got) != 0 {
		t.Fatalf("usage must be cleared, got %v", got)
	}
	if o.Snapshot().LastProbeUnix != 0 || o.Snapshot().Usage.TotalSessions != 0 {
		t.Fatal("health/usage snapshot data must be cleared")
	}

	// New activity records nothing: outcomes, learning, health, usage.
	o.recordConnectOutcome(node, true, 40)
	o.saveHistory()
	o.recordHealth([]probe.ProbeResult{{Node: node, RealDelayMS: 40}}, map[string]int{probe.NodeKey(node): 40}, time.Now())
	o.startUsageSession(&node)
	o.recordUsageBytes(100, 200)
	o.finishUsageSession()
	if _, ok := o.history.Stats(node); ok {
		t.Fatal("anonymous mode must not record history")
	}
	if got := o.user.usage.Sessions(); len(got) != 0 {
		t.Fatalf("anonymous mode must not record usage, got %v", got)
	}

	// Connecting still works from in-hand probe results, and leaves no
	// record files behind.
	if err := o.Connect(context.Background(), ConnectRequest{TunnelMode: model.TunnelModeTUN,
		EngineMode: model.EngineModeAuto, Country: model.CountryPreference{Auto: true}}); err != nil {
		t.Fatalf("anonymous connect: %v", err)
	}
	if o.Snapshot().State != model.StateConnected {
		t.Fatal("anonymous connect must reach connected state")
	}
	_ = o.Disconnect()
	for _, f := range files {
		if _, err := os.Stat(filepath.Join(dir, f)); !os.IsNotExist(err) {
			t.Fatalf("anonymous connect must not create %s (err=%v)", f, err)
		}
	}

	// Turning it off resumes recording.
	o.SetAnonymousMode(false)
	if o.AnonymousMode() {
		t.Fatal("anonymous flag must turn off")
	}
	o.recordConnectOutcome(node, true, 40)
	o.saveHistory()
	if _, ok := o.history.Stats(node); !ok {
		t.Fatal("recording must resume after anonymous mode is off")
	}
	if _, err := os.Stat(filepath.Join(dir, "node-history.json")); err != nil {
		t.Fatalf("history file must be written again: %v", err)
	}
	o.startUsageSession(&node)
	o.recordUsageBytes(100, 200)
	o.user.mu.Lock()
	o.user.sessionStart = time.Now().Add(-2 * time.Second)
	o.user.mu.Unlock()
	o.finishUsageSession()
	if got := o.user.usage.Sessions(); len(got) != 1 {
		t.Fatalf("usage recording must resume, got %v", got)
	}
}

func TestKillSwitchSelfTestSupportedAndUnsupported(t *testing.T) {
	// Supported: desktop runner with liveness. The test must not start
	// or stop any core.
	o, runner := newKillSwitchOrch(t)
	res := o.KillSwitchSelfTest()
	if !res.OK || !res.Supported {
		t.Fatalf("self-test on supported runner: %+v", res)
	}
	if !strings.Contains(res.DetailFA, "قطع نشد") {
		t.Fatalf("detail must say the connection was not cut: %q", res.DetailFA)
	}
	if n, _ := runner.starts(); n != 0 || runner.SingBoxRunning() {
		t.Fatal("self-test must not start a core")
	}
	raw, _ := json.Marshal(res)
	for _, key := range []string{`"ok":true`, `"supported":true`, `"detail_fa"`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("self-test JSON missing %s: %s", key, raw)
		}
	}

	// Unsupported: runner without liveness reporting.
	o2 := seedOrch(t, &stubRunner{}, resilienceSeeds)
	res = o2.KillSwitchSelfTest()
	if res.Supported || !res.OK {
		t.Fatalf("unsupported runner: config/logic verified, supported=false expected: %+v", res)
	}
	if !strings.Contains(res.DetailFA, "پشتیبانی نمی‌شود") {
		t.Fatalf("detail must honestly say unsupported: %q", res.DetailFA)
	}

	// Android: point at the system Always-on VPN setting.
	o3 := New(Config{CacheDir: t.TempDir(), AndroidLibDir: t.TempDir(), DisableFallback: true,
		DisableHealthCheck: true}, &liveRunner{})
	res = o3.KillSwitchSelfTest()
	if res.Supported || !strings.Contains(res.DetailFA, "Always-on VPN") {
		t.Fatalf("android self-test must name the system setting: %+v", res)
	}
}

func TestCoreWatchdogDeathDetection(t *testing.T) {
	w := coreWatchdog{maxMisses: 2}
	seq := []struct {
		alive bool
		want  bool
	}{{true, false}, {false, false}, {true, false}, {false, false}, {false, true}}
	for i, step := range seq {
		if got := w.observe(step.alive); got != step.want {
			t.Fatalf("step %d alive=%v: got %v want %v", i, step.alive, got, step.want)
		}
	}
	if !verifyCoreWatchdog() {
		t.Fatal("watchdog verification must pass with production threshold")
	}
	if ok, detail := verifyLockdownConfig(); !ok {
		t.Fatalf("lockdown config verification: %s", detail)
	}
}

func TestLeakCheckDisconnectedRefusesHonestly(t *testing.T) {
	o := seedOrch(t, &stubRunner{}, resilienceSeeds)
	res := o.LeakCheck(context.Background())
	if res.OK || res.Connected || res.DNSOK || res.ExitIP != "" || res.ErrorFA == "" || res.CheckedAtUnix == 0 {
		t.Fatalf("disconnected leak check must refuse, got %+v", res)
	}
}

func TestLeakCheckConnectedMeasuredOutcomes(t *testing.T) {
	o := seedOrch(t, &stubRunner{}, resilienceSeeds)
	o.mu.Lock()
	o.state = model.StateConnected
	o.mu.Unlock()

	oldIP, oldDNS := leakExitIPFn, leakDNSFn
	t.Cleanup(func() { leakExitIPFn, leakDNSFn = oldIP, oldDNS })

	// Clean measured exit + encrypted DNS answer.
	leakExitIPFn = func(context.Context, int) (model.IPTestResult, error) {
		return model.IPTestResult{PublicIP: "203.0.113.9", CountryCode: "DE", CountryName: "آلمان"}, nil
	}
	leakDNSFn = func(context.Context, int) (bool, string) { return true, "dns ok fa" }
	res := o.LeakCheck(context.Background())
	if !res.OK || !res.Connected || !res.DNSOK || res.ExitIP != "203.0.113.9" || res.ErrorFA != "" {
		t.Fatalf("clean leak check: %+v", res)
	}
	raw, _ := json.Marshal(res)
	for _, key := range []string{`"ok":true`, `"connected":true`, `"exit_ip"`, `"dns_ok":true`,
		`"dns_detail_fa"`, `"ip_detail_fa"`, `"checked_at_unix"`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("leak JSON missing %s: %s", key, raw)
		}
	}

	// Iranian exit: not called clean.
	leakExitIPFn = func(context.Context, int) (model.IPTestResult, error) {
		return model.IPTestResult{PublicIP: "198.51.100.4", CountryCode: "IR", CountryName: "ایران"}, nil
	}
	res = o.LeakCheck(context.Background())
	if res.OK || !strings.Contains(res.IPDetailFA, "نشت") {
		t.Fatalf("IR exit must warn, got %+v", res)
	}

	// DNS unmeasured/failing: dns_ok=false, overall not ok, explained.
	leakExitIPFn = func(context.Context, int) (model.IPTestResult, error) {
		return model.IPTestResult{PublicIP: "203.0.113.9", CountryCode: "DE"}, nil
	}
	leakDNSFn = func(context.Context, int) (bool, string) { return false, "dns fail fa" }
	res = o.LeakCheck(context.Background())
	if res.OK || res.DNSOK || res.ErrorFA == "" || res.DNSDetailFA != "dns fail fa" {
		t.Fatalf("dns failure must not pass: %+v", res)
	}

	// Exit IP measurement failure: not ok, no invented IP.
	leakExitIPFn = func(context.Context, int) (model.IPTestResult, error) {
		return model.IPTestResult{}, errors.New("boom")
	}
	leakDNSFn = func(context.Context, int) (bool, string) { return true, "dns ok fa" }
	res = o.LeakCheck(context.Background())
	if res.OK || res.ExitIP != "" || res.ErrorFA == "" {
		t.Fatalf("IP failure must not pass: %+v", res)
	}
}
