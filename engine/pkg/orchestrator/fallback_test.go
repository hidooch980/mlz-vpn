package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/fallback"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/subscription"
)

// recordingRunner accepts or rejects each sing-box config via accept and
// records every config it was asked to start.
type recordingRunner struct {
	mu      sync.Mutex
	accept  func(cfg map[string]any) bool
	configs []map[string]any
	running bool
}

func (r *recordingRunner) StartSingBox(_ context.Context, data []byte) error {
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.configs = append(r.configs, cfg)
	if r.accept != nil && !r.accept(cfg) {
		return errors.New("server unreachable")
	}
	r.running = true
	return nil
}
func (r *recordingRunner) StopSingBox() error {
	r.mu.Lock()
	r.running = false
	r.mu.Unlock()
	return nil
}
func (r *recordingRunner) StartXray(context.Context, []byte) error { return nil }
func (r *recordingRunner) StopXray() error                         { return nil }
func (r *recordingRunner) last() map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.configs[len(r.configs)-1]
}

// isFallbackConfig reports whether cfg routes through a fallback (WARP
// endpoint or loopback SOCKS sidecar) rather than a feed server.
func isFallbackConfig(cfg map[string]any) bool {
	if _, ok := cfg["endpoints"]; ok {
		return true
	}
	obs, _ := cfg["outbounds"].([]any)
	for _, ob := range obs {
		m, _ := ob.(map[string]any)
		if m["tag"] == "proxy-out" && m["type"] == "socks" && m["server"] == "127.0.0.1" {
			return true
		}
	}
	return false
}

type fakeTransport struct {
	kind    model.CoreKind
	route   fallback.Route
	err     error
	log     *[]string
	mu      sync.Mutex
	stopped int
}

func (f *fakeTransport) Kind() model.CoreKind  { return f.kind }
func (f *fakeTransport) Budget() time.Duration { return time.Second }
func (f *fakeTransport) Prepare(context.Context) (fallback.Route, error) {
	*f.log = append(*f.log, string(f.kind))
	return f.route, f.err
}
func (f *fakeTransport) Stop() { f.mu.Lock(); f.stopped++; f.mu.Unlock() }

func testWARPRoute() fallback.Route {
	return fallback.Route{WARP: &cores.WARPProfile{
		PrivateKey:    "aFQ8Q0gk1t6GEKNl1C0Wc3y8L5bRk3nLAfUeTObnNmc=",
		PeerPublicKey: cores.WARPPeerPublicKey,
		AddressV4:     "172.16.0.2",
		Reserved:      [3]byte{1, 2, 3},
		Endpoint:      netip.MustParseAddrPort("162.159.192.1:2408"),
	}}
}

func seedNode() []model.FeedNode {
	return []model.FeedNode{{
		ID: "de-1", Engine: model.CoreSingBox, Protocol: "vless", Region: "DE", Weight: 0.9,
		ConfigURI: "vless://11111111-1111-1111-1111-111111111111@de.example.com:443?security=tls&sni=de.example.com#DE",
	}}
}

func newFallbackOrch(t *testing.T, seeds []model.FeedNode, runner CoreRunner, chain ...fallback.Transport) *Orchestrator {
	t.Helper()
	o := New(Config{
		CacheDir:           t.TempDir(),
		DisableHealthCheck: true,
		FeedSource:         subscription.FeedSourceConfig{EmbeddedSeeds: seeds},
	}, runner)
	o.dialer = stubDialer{}
	o.prober = stubProber{}
	o.fallbacks = chain
	return o
}

func TestFallbackChainRunsInOrderAfterFeedServersFail(t *testing.T) {
	var order []string
	warp := &fakeTransport{kind: model.CoreWARP, err: errors.New("udp blocked"), log: &order}
	psiphon := &fakeTransport{kind: model.CorePsiphon, route: fallback.Route{UpstreamSocks: "127.0.0.1:40001"}, log: &order}
	tor := &fakeTransport{kind: model.CoreTor, route: fallback.Route{UpstreamSocks: "127.0.0.1:40002"}, log: &order}
	runner := &recordingRunner{accept: isFallbackConfig}
	o := newFallbackOrch(t, seedNode(), runner, warp, psiphon, tor)

	if err := o.Connect(context.Background(), ConnectRequest{TunnelMode: model.TunnelModeTUN, EngineMode: model.EngineModeAuto, Country: model.CountryPreference{Auto: true}}); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if strings.Join(order, ",") != "warp,psiphon" {
		t.Fatalf("fallback order = %v, want warp then psiphon (tor untouched)", order)
	}
	if isFallbackConfig(runner.configs[0]) {
		t.Fatal("feed servers must be attempted before any fallback")
	}
	snap := o.Snapshot()
	if snap.State != model.StateConnected || snap.Fallback != model.CorePsiphon || snap.ActiveCore != model.CorePsiphon {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if !strings.Contains(snap.FallbackStatusFA, "سایفون") {
		t.Fatalf("missing Persian status: %q", snap.FallbackStatusFA)
	}
	obs := runner.last()["outbounds"].([]any)
	if ob := obs[0].(map[string]any); ob["server_port"] != float64(40001) {
		t.Fatalf("sing-box not chained into psiphon socks: %v", ob)
	}
	if warp.stopped == 0 {
		t.Fatal("failed warp attempt was not cleaned up")
	}

	if err := o.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if psiphon.stopped == 0 {
		t.Fatal("disconnect must stop the active fallback sidecar")
	}
	if snap := o.Snapshot(); snap.Fallback != "" || snap.FallbackStatusFA != "" {
		t.Fatalf("fallback state not cleared: %+v", snap)
	}
}

func TestFallbackWARPWhenFeedIsEmpty(t *testing.T) {
	var order []string
	warp := &fakeTransport{kind: model.CoreWARP, route: testWARPRoute(), log: &order}
	runner := &recordingRunner{}
	o := newFallbackOrch(t, nil, runner, warp)

	if err := o.Connect(context.Background(), ConnectRequest{TunnelMode: model.TunnelModeTUN, EngineMode: model.EngineModeAuto, Country: model.CountryPreference{Auto: true}}); err != nil {
		t.Fatalf("connect: %v", err)
	}
	if len(order) != 1 {
		t.Fatalf("warp not attempted: %v", order)
	}
	eps, ok := runner.last()["endpoints"].([]any)
	if !ok || len(eps) != 1 {
		t.Fatalf("warp endpoint missing from sing-box config: %v", runner.last())
	}
	ep := eps[0].(map[string]any)
	if ep["type"] != "wireguard" || ep["tag"] != "proxy-out" {
		t.Fatalf("unexpected endpoint: %v", ep)
	}
}

func TestFallbackNotUsedWhenFeedServerWorks(t *testing.T) {
	var order []string
	warp := &fakeTransport{kind: model.CoreWARP, route: testWARPRoute(), log: &order}
	runner := &recordingRunner{}
	o := newFallbackOrch(t, seedNode(), runner, warp)
	if err := o.Connect(context.Background(), ConnectRequest{TunnelMode: model.TunnelModeTUN, EngineMode: model.EngineModeAuto, Country: model.CountryPreference{Auto: true}}); err != nil {
		t.Fatal(err)
	}
	if len(order) != 0 {
		t.Fatalf("fallback attempted although a feed server worked: %v", order)
	}
	if snap := o.Snapshot(); snap.Fallback != "" || snap.FallbackStatusFA != "" {
		t.Fatalf("unexpected fallback state: %+v", snap)
	}
}

func TestFallbackAllFailReportsError(t *testing.T) {
	var order []string
	chain := []fallback.Transport{
		&fakeTransport{kind: model.CoreWARP, err: errors.New("udp blocked"), log: &order},
		&fakeTransport{kind: model.CorePsiphon, err: errors.New("no tunnel"), log: &order},
		&fakeTransport{kind: model.CoreTor, err: errors.New("bootstrap stuck"), log: &order},
	}
	runner := &recordingRunner{accept: func(map[string]any) bool { return false }}
	o := newFallbackOrch(t, seedNode(), runner, chain...)
	err := o.Connect(context.Background(), ConnectRequest{TunnelMode: model.TunnelModeTUN, EngineMode: model.EngineModeAuto, Country: model.CountryPreference{Auto: true}})
	if err == nil {
		t.Fatal("expected failure")
	}
	if strings.Join(order, ",") != "warp,psiphon,tor" {
		t.Fatalf("order = %v", order)
	}
	snap := o.Snapshot()
	if snap.State != model.StateError || snap.Fallback != "" {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if !strings.Contains(snap.ErrorMessageFA, "مسیرهای اضطراری") {
		t.Fatalf("error message does not mention fallbacks: %q", snap.ErrorMessageFA)
	}
}

func TestReconnectStopsActiveFallback(t *testing.T) {
	var order []string
	warp := &fakeTransport{kind: model.CoreWARP, route: testWARPRoute(), log: &order}
	feedUp := false
	runner := &recordingRunner{accept: func(cfg map[string]any) bool { return feedUp || isFallbackConfig(cfg) }}
	o := newFallbackOrch(t, seedNode(), runner, warp)
	req := ConnectRequest{TunnelMode: model.TunnelModeTUN, EngineMode: model.EngineModeAuto, Country: model.CountryPreference{Auto: true}}
	if err := o.Connect(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if o.Snapshot().Fallback != model.CoreWARP {
		t.Fatal("expected warp fallback")
	}
	feedUp = true
	if err := o.Connect(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if snap := o.Snapshot(); snap.Fallback != "" || snap.ActiveCore == model.CoreWARP {
		t.Fatalf("reconnect should prefer the feed server again: %+v", snap)
	}
	if warp.stopped == 0 {
		t.Fatal("previous fallback was not stopped on reconnect")
	}
}

func TestDefaultChainPerPlatform(t *testing.T) {
	kinds := func(ts []fallback.Transport) []model.CoreKind {
		out := make([]model.CoreKind, 0, len(ts))
		for _, tr := range ts {
			out = append(out, tr.Kind())
		}
		return out
	}
	desktop := kinds(fallback.DefaultChain(fallback.ChainConfig{StateDir: t.TempDir()}))
	if len(desktop) != 4 || desktop[0] != model.CoreWARP || desktop[1] != model.CoreUsque || desktop[2] != model.CorePsiphon || desktop[3] != model.CoreTor {
		t.Fatalf("desktop chain = %v", desktop)
	}
	android := kinds(fallback.DefaultChain(fallback.ChainConfig{StateDir: t.TempDir(), Android: true}))
	if len(android) != 1 || android[0] != model.CoreWARP {
		t.Fatalf("android chain = %v", android)
	}
	if o := New(Config{DisableFallback: true}, nil); len(o.fallbacks) != 0 {
		t.Fatal("DisableFallback must leave the chain empty")
	}
	// Wave 3.0.0: with native-library sidecars bundled, Android gets the
	// full WARP -> usque -> Psiphon -> Tor chain (fail-closed at Resolve).
	if o := New(Config{AndroidLibDir: "/data/lib"}, nil); len(o.fallbacks) != 4 {
		t.Fatalf("android orchestrator chain = %v", kinds(o.fallbacks))
	}
}
