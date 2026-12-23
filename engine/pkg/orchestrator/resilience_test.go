package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/resilience"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
)

// regimeProbes fakes the network for resilience.Detector.
type regimeProbes struct{ mode resilience.Mode }

func (r regimeProbes) TCP(_ context.Context, addr string) bool {
	return r.mode == resilience.ModeHeavyDPI || r.mode == resilience.ModeOpen
}
func (r regimeProbes) TLS(_ context.Context, addr, sni string) bool {
	cdn := strings.HasPrefix(addr, "104.16.") || strings.HasPrefix(addr, "1.1.1.1") || strings.HasPrefix(addr, "151.101.")
	switch r.mode {
	case resilience.ModeWhitelist:
		return cdn
	case resilience.ModeIntranet:
		return false
	case resilience.ModeHeavyDPI:
		return sni != resilience.DefaultBlockedSNI.SNI
	}
	return true
}
func (r regimeProbes) UDPDNS(context.Context) bool              { return r.mode == resilience.ModeOpen }
func (r regimeProbes) QUIC(context.Context, string) bool        { return r.mode == resilience.ModeOpen }
func (r regimeProbes) DNSPoisoned(context.Context) (bool, bool) { return false, true }
func (r regimeProbes) Domestic(context.Context) bool            { return true }

type resRecordingRunner struct {
	stubRunner
	configs [][]byte
}

func (r *resRecordingRunner) StartSingBox(ctx context.Context, b []byte) error {
	r.configs = append(r.configs, b)
	return r.stubRunner.StartSingBox(ctx, b)
}

// failRunner makes every real attempt fail (wave 2.7.0: ranking no
// longer gates attempts, so failure tests must fail the attempt itself).
type failRunner struct{ stubRunner }

func (r *failRunner) StartSingBox(context.Context, []byte) error {
	return errors.New("core start failed")
}

type failDialer struct{}

func (failDialer) ProbeGenerate204(context.Context, model.Node, string) (int, error) {
	return 0, errors.New("blocked")
}

func seedOrch(t *testing.T, runner CoreRunner, seeds []model.FeedNode) *Orchestrator {
	t.Helper()
	o := New(Config{CacheDir: t.TempDir(), DisableHealthCheck: true, DisableFallback: true,
		FeedSource: subscription.FeedSourceConfig{EmbeddedSeeds: seeds}}, runner)
	o.dialer = stubDialer{}
	o.prober = stubProber{}
	return o
}

var resilienceSeeds = []model.FeedNode{
	{ID: "reality-1", Engine: model.CoreSingBox, Protocol: "vless", Region: "DE", Weight: 1,
		ConfigURI: "vless://11111111-1111-1111-1111-111111111111@203.0.113.7:443?security=reality&pbk=jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0&sni=www.microsoft.com&flow=xtls-rprx-vision#R"},
	{ID: "cdn-1", Engine: model.CoreSingBox, Protocol: "vless", Region: "NL", Weight: 0.5,
		ConfigURI: "vless://11111111-1111-1111-1111-111111111111@cdn.example.com:443?security=tls&type=ws&path=%2Fws&sni=cdn.example.com#C"},
}

func TestConnectInWhitelistModeDialsScannedCleanIP(t *testing.T) {
	runner := &resRecordingRunner{}
	o := seedOrch(t, runner, resilienceSeeds)
	o.res.detector = resilience.NewDetector(regimeProbes{mode: resilience.ModeWhitelist})
	if err := o.resCache().Put(o.NetworkKey(), resilience.ScanReport{Results: []resilience.CleanIP{
		{IP: "104.17.9.9", Port: 443, Successes: 2, Attempts: 2, SuccessRate: 1, LatencyMS: 40},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := o.Connect(context.Background(), ConnectRequest{TunnelMode: model.TunnelModeProxy, EngineMode: model.EngineModeAuto,
		Country: model.CountryPreference{Auto: true}}); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if got := o.FilteringStatus().Detection.Mode; got != resilience.ModeWhitelist {
		t.Fatalf("detected %s", got)
	}
	var cfg struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	_ = json.Unmarshal(runner.configs[0], &cfg)
	ob := cfg.Outbounds[0]
	if ob["server"] != "104.17.9.9" {
		t.Fatalf("first attempt must dial the clean IP, got %v", ob["server"])
	}
	tls := ob["tls"].(map[string]any)
	if tls["server_name"] != "cdn.example.com" || tls["fragment"] != true {
		t.Fatalf("clean-IP clone must keep SNI and get TLS fragmentation: %v", tls)
	}
	if snap := o.Snapshot(); snap.State != model.StateConnected || !strings.Contains(snap.ActiveNodeName, "IP تمیز") {
		t.Fatalf("snapshot: %+v", snap)
	}
}

func TestConnectInHeavyDPIPrefersReality(t *testing.T) {
	runner := &resRecordingRunner{}
	reality := resilienceSeeds[0]
	reality.Weight = 0.05
	seeds := []model.FeedNode{
		{ID: "hy2-1", Engine: model.CoreSingBox, Protocol: "hysteria2", Region: "DE", Weight: 5,
			ConfigURI: "hysteria2://pw@203.0.113.9:443?sni=h.example.com#H"}, resilienceSeeds[1], reality}
	legacy := seedOrch(t, &resRecordingRunner{}, seeds)
	_ = legacy.Connect(context.Background(), ConnectRequest{TunnelMode: model.TunnelModeProxy, EngineMode: model.EngineModeAuto,
		Country: model.CountryPreference{Auto: true}})
	if legacy.Snapshot().ActiveNodeName == "R" {
		t.Fatal("test setup: legacy ranking should not already pick Reality")
	}
	o := seedOrch(t, runner, seeds)
	o.res.detector = resilience.NewDetector(regimeProbes{mode: resilience.ModeHeavyDPI})
	if err := o.Connect(context.Background(), ConnectRequest{TunnelMode: model.TunnelModeProxy, EngineMode: model.EngineModeAuto,
		Country: model.CountryPreference{Auto: true}}); err != nil {
		t.Fatal(err)
	}
	if o.Snapshot().ActiveNodeName != "R" {
		t.Fatalf("heavy DPI must try Reality first, got %q", o.Snapshot().ActiveNodeName)
	}
}

func TestIntranetOnlyShowsPersianShutdownMessage(t *testing.T) {
	o := seedOrch(t, &failRunner{}, resilienceSeeds)
	o.dialer = failDialer{}
	o.res.detector = resilience.NewDetector(regimeProbes{mode: resilience.ModeIntranet})
	err := o.Connect(context.Background(), ConnectRequest{TunnelMode: model.TunnelModeProxy, EngineMode: model.EngineModeAuto,
		Country: model.CountryPreference{Auto: true}})
	if err == nil {
		t.Fatal("expected failure")
	}
	if msg := o.Snapshot().ErrorMessageFA; msg != resilience.IntranetMessageFA {
		t.Fatalf("expected intranet message, got %q", msg)
	}
}

func TestNoDetectorKeepsLegacyRanking(t *testing.T) {
	o := seedOrch(t, &resRecordingRunner{}, resilienceSeeds)
	if err := o.Connect(context.Background(), ConnectRequest{TunnelMode: model.TunnelModeProxy, EngineMode: model.EngineModeAuto,
		Country: model.CountryPreference{Auto: true}}); err != nil {
		t.Fatal(err)
	}
	if o.FilteringStatus().Detection.Mode != "" {
		t.Fatal("without auto mode Connect must not run live probes")
	}
}

func TestDNSTunnelLastResortIsTriedAfterEverythingFails(t *testing.T) {
	o := seedOrch(t, &failRunner{}, resilienceSeeds)
	o.dialer = failDialer{}
	o.res.dnsttAnyOS = true
	if err := o.SetDNSTunnelSettings(resilience.DNSTunnelSettings{Enabled: true, Domain: "t.example.com",
		PubKey: strings.Repeat("ab", 32), ResolverType: "udp", Resolver: "127.0.0.1:5353"}); err != nil {
		t.Fatal(err)
	}
	if !o.resilienceHasLastResort() {
		t.Fatal("dns tunnel should be available")
	}
	_ = o.Connect(context.Background(), ConnectRequest{TunnelMode: model.TunnelModeProxy, EngineMode: model.EngineModeAuto,
		Country: model.CountryPreference{Auto: true}})
	// The dnstt binary is not installed in tests, so the attempt must fail
	// cleanly (no panic, error state) after being tried.
	if o.Snapshot().State != model.StateError {
		t.Fatalf("state %s", o.Snapshot().State)
	}
	if !o.FilteringStatus().DNSTunnel {
		t.Fatal("status should report the configured tunnel")
	}
}
