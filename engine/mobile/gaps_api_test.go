package mobile

// Competitor-gap wave gomobile surface: block-ads / multihop switches
// answer and persist before the orchestrator exists (disconnected),
// with honest defaults (block on, multihop off).

import "testing"

func TestBlockAdsMultihopJSONBeforeInit(t *testing.T) {
	mu.Lock()
	saved := orch
	orch = nil
	mu.Unlock()
	defer func() { mu.Lock(); orch = saved; mu.Unlock() }()

	dir := t.TempDir()
	if m := decode(t, BlockAdsJSON(dir)); m["enabled"] != true {
		t.Fatalf("block-ads default = %v", m)
	}
	if m := decode(t, MultihopJSON(dir)); m["enabled"] != false {
		t.Fatalf("multihop default = %v", m)
	}
	if m := decode(t, SetBlockAdsJSON(dir, false)); m["enabled"] != false {
		t.Fatalf("set block-ads = %v", m)
	}
	if m := decode(t, SetMultihopJSON(dir, true)); m["enabled"] != true {
		t.Fatalf("set multihop = %v", m)
	}
	// Persisted in the same files the orchestrator reads at Init.
	if m := decode(t, BlockAdsJSON(dir)); m["enabled"] != false {
		t.Fatalf("block-ads persisted = %v", m)
	}
	if m := decode(t, MultihopJSON(dir)); m["enabled"] != true {
		t.Fatalf("multihop persisted = %v", m)
	}
}
