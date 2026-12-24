package orchestrator

// Competitor-gap wave locks: ad/malware blocking defaults ON (competitor
// parity + metered-data saving, conservative list) and the opt-out
// persists across restarts.

import (
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/probe"
)

func TestBlockAdsDefaultOnAndOptOutPersists(t *testing.T) {
	dir := t.TempDir()
	o := New(Config{
		CacheDir: dir, DisableFallback: true,
		DisableHealthCheck: true, CurrentVersion: "3.0.1", CurrentBuild: 301,
	}, userNoopRunner{})
	if !o.BlockAds() {
		t.Fatal("BlockAds must default on")
	}
	o.SetBlockAds(false)
	if o.BlockAds() {
		t.Fatal("opt-out must apply immediately")
	}
	restarted := New(Config{
		CacheDir: dir, DisableFallback: true,
		DisableHealthCheck: true, CurrentVersion: "3.0.1", CurrentBuild: 301,
	}, userNoopRunner{})
	if restarted.BlockAds() {
		t.Fatal("opt-out must persist across restarts")
	}
	restarted.SetBlockAds(true)
	again := New(Config{
		CacheDir: dir, DisableFallback: true,
		DisableHealthCheck: true, CurrentVersion: "3.0.1", CurrentBuild: 301,
	}, userNoopRunner{})
	if !again.BlockAds() {
		t.Fatal("re-enable must persist across restarts")
	}
}

// Multihop defaults OFF (latency cost is opt-in) and the opt-in persists.
func TestMultihopDefaultOffAndOptInPersists(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{CacheDir: dir, DisableFallback: true, DisableHealthCheck: true}
	o := New(cfg, userNoopRunner{})
	if o.Multihop() {
		t.Fatal("Multihop must default off")
	}
	o.SetMultihop(true)
	if !o.Multihop() {
		t.Fatal("opt-in must apply immediately")
	}
	if restarted := New(cfg, userNoopRunner{}); !restarted.Multihop() {
		t.Fatal("opt-in must persist across restarts")
	}
	restarted := New(cfg, userNoopRunner{})
	restarted.SetMultihop(false)
	if again := New(cfg, userNoopRunner{}); again.Multihop() {
		t.Fatal("opt-out must persist across restarts")
	}
	// Snapshot always carries both settings so the UI never guesses.
	snap := o.Snapshot()
	if !snap.BlockAds || !snap.Multihop {
		t.Fatalf("snapshot settings = block_ads %v multihop %v", snap.BlockAds, snap.Multihop)
	}
	if snap.MultihopActive {
		t.Fatal("no chain may be claimed while disconnected")
	}
}

var (
	mhEntry = model.Node{ID: "e", Name: "entry-de", Protocol: "vless", Address: "de.example.com", Port: 443}
	mhSame  = model.Node{ID: "s", Name: "same", Protocol: "trojan", Address: "de.example.com", Port: 443}
	mhExit  = model.Node{ID: "x", Name: "exit-nl", Protocol: "trojan", Address: "nl.example.com", Port: 443}
	mhWG    = model.Node{ID: "w", Name: "wg", Protocol: "wireguard", Address: "wg.example.com", Port: 51820}
	mhSide  = model.Node{ID: "sc", Name: "side", Engine: model.CorePsiphon, Protocol: "psiphon", Address: "sc.example.com", Port: 443}
)

func mhRanked(nodes ...model.Node) []probe.ProbeResult {
	out := make([]probe.ProbeResult, len(nodes))
	for i, n := range nodes {
		out[i] = probe.ProbeResult{Node: n}
	}
	return out
}

// The exit pick is a distinct eligible endpoint, preferring another
// protocol family; same-endpoint / WireGuard / sidecar nodes never qualify.
func TestPickMultihopExitDistinct(t *testing.T) {
	exit := pickMultihopExit(mhRanked(mhEntry, mhSame, mhWG, mhSide, mhExit), mhEntry)
	if exit == nil || exit.ID != "x" {
		t.Fatalf("exit = %+v, want exit-nl", exit)
	}
	if got := pickMultihopExit(mhRanked(mhEntry, mhSame, mhWG, mhSide), mhEntry); got != nil {
		t.Fatalf("no distinct exit must yield nil, got %+v", got)
	}
}

// Enabled + distinct exit: the chain really enters the launch options
// and the status names entry and exit.
func TestMultihopAttemptAppliesChain(t *testing.T) {
	o := New(Config{CacheDir: t.TempDir(), DisableFallback: true, DisableHealthCheck: true}, userNoopRunner{})
	o.SetMultihop(true)
	o.multihopAttemptSetup(mhRanked(mhEntry, mhExit), mhEntry)
	opts := cores.SingBoxBuildOptions{PrimaryNode: mhEntry}
	if !o.applyMultihop(&opts) {
		t.Fatal("chain must apply for a plain sing-box route")
	}
	if opts.MultihopNode == nil || opts.MultihopNode.ID != "x" {
		t.Fatalf("MultihopNode = %+v", opts.MultihopNode)
	}
	_, active, exitName, statusFA := o.multihopSnapshotFields()
	if !active || exitName != "exit-nl" || !strings.Contains(statusFA, "entry-de") {
		t.Fatalf("active=%v exit=%q status=%q", active, exitName, statusFA)
	}
}

// No second node: honest single-hop, status says so, nothing claimed.
func TestMultihopNoSecondNodeStaysSingleHop(t *testing.T) {
	o := New(Config{CacheDir: t.TempDir(), DisableFallback: true, DisableHealthCheck: true}, userNoopRunner{})
	o.SetMultihop(true)
	o.multihopAttemptSetup(mhRanked(mhEntry, mhSame), mhEntry)
	opts := cores.SingBoxBuildOptions{PrimaryNode: mhEntry}
	if o.applyMultihop(&opts) || opts.MultihopNode != nil {
		t.Fatal("chain must not apply without a distinct exit")
	}
	_, active, _, statusFA := o.multihopSnapshotFields()
	if active || !strings.Contains(statusFA, "تک‌پرشی") {
		t.Fatalf("active=%v status=%q", active, statusFA)
	}
}

// WARP and upstream-SOCKS sidecar routes refuse the chain honestly,
// and a stale exit (entry changed) is dropped instead of chained.
func TestMultihopConflictsStaySingleHop(t *testing.T) {
	o := New(Config{CacheDir: t.TempDir(), DisableFallback: true, DisableHealthCheck: true}, userNoopRunner{})
	o.SetMultihop(true)

	o.multihopAttemptSetup(mhRanked(mhEntry, mhExit), mhEntry)
	warpOpts := cores.SingBoxBuildOptions{PrimaryNode: mhEntry, WARP: &cores.WARPProfile{}}
	if o.applyMultihop(&warpOpts) || warpOpts.MultihopNode != nil {
		t.Fatal("WARP route must not chain")
	}
	if _, active, _, statusFA := o.multihopSnapshotFields(); active || !strings.Contains(statusFA, "تک‌پرشی") {
		t.Fatalf("warp: active=%v status=%q", active, statusFA)
	}

	o.multihopAttemptSetup(mhRanked(mhEntry, mhExit), mhEntry)
	sideOpts := cores.SingBoxBuildOptions{PrimaryNode: mhEntry, UpstreamSocks: "127.0.0.1:1080"}
	if o.applyMultihop(&sideOpts) || sideOpts.MultihopNode != nil {
		t.Fatal("upstream SOCKS route must not chain")
	}

	// Exit picked for mhEntry, then the entry becomes the exit itself.
	o.multihopAttemptSetup(mhRanked(mhEntry, mhExit), mhEntry)
	staleOpts := cores.SingBoxBuildOptions{PrimaryNode: mhExit}
	if o.applyMultihop(&staleOpts) || staleOpts.MultihopNode != nil {
		t.Fatal("stale/same-endpoint exit must not chain")
	}
}

// A sidecar/Xray/WireGuard entry cannot start a chain; disabled means
// no status noise at all.
func TestMultihopIneligibleEntryAndDisabled(t *testing.T) {
	o := New(Config{CacheDir: t.TempDir(), DisableFallback: true, DisableHealthCheck: true}, userNoopRunner{})
	o.multihopAttemptSetup(mhRanked(mhSide, mhExit), mhSide)
	if _, _, _, statusFA := o.multihopSnapshotFields(); statusFA != "" {
		t.Fatalf("disabled multihop must stay silent, got %q", statusFA)
	}
	o.SetMultihop(true)
	o.multihopAttemptSetup(mhRanked(mhSide, mhExit), mhSide)
	opts := cores.SingBoxBuildOptions{PrimaryNode: mhSide, UpstreamSocks: "127.0.0.1:1080"}
	if o.applyMultihop(&opts) {
		t.Fatal("sidecar entry must not chain")
	}
	if _, active, _, statusFA := o.multihopSnapshotFields(); active || !strings.Contains(statusFA, "تک‌پرشی") {
		t.Fatalf("active=%v status=%q", active, statusFA)
	}
}
