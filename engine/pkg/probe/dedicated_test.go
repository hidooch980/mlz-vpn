package probe

import (
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// Wave 2.0.0: dedicated SHAH servers get a bounded priority — preferred at
// equal health, never ahead of a much faster public server, and a dead
// dedicated server is dropped like any other.
func TestDedicatedBonusIsBounded(t *testing.T) {
	pub := res("pub", "DE", "vless", 200, map[string]string{"security": "reality"})
	ded := res("ded", "DE", "vless", 200, map[string]string{"security": "reality"})
	ded.Node.Dedicated = true
	in := PriorityInput{Mode: model.EngineModeAuto, Now: fixedNow}
	got := Prioritize([]ProbeResult{pub, ded}, in)
	if got[0].Node.ID != "ded" {
		t.Fatalf("equal health: dedicated must win, got %v", ids(got))
	}

	fastPub := res("fast", "DE", "vless", 30, map[string]string{"security": "reality"})
	slowDed := res("slowded", "DE", "vless", 1200, map[string]string{"security": "reality"})
	slowDed.Node.Dedicated = true
	got = Prioritize([]ProbeResult{slowDed, fastPub}, in)
	if got[0].Node.ID != "fast" {
		t.Fatalf("much faster public server must still win, got %v", ids(got))
	}

	deadDed := ProbeResult{Node: model.Node{ID: "deadded", Dedicated: true}}
	got = Prioritize([]ProbeResult{deadDed, pub}, in)
	if len(got) != 1 || got[0].Node.ID != "pub" {
		t.Fatalf("dead dedicated must be dropped, got %v", ids(got))
	}
}

func TestCountrySummaryDedicatedCounts(t *testing.T) {
	nodes := []model.Node{
		{ID: "a", Region: "DE", Address: "a.example", Port: 443, Dedicated: true},
		{ID: "b", Region: "DE", Address: "b.example", Port: 443, Dedicated: true},
		{ID: "c", Region: "DE", Address: "c.example", Port: 443},
	}
	health := map[string]NodeHealth{
		NodeKey(nodes[0]): {DelayMS: 100, TestedAt: fixedNow},
		NodeKey(nodes[2]): {DelayMS: 120, TestedAt: fixedNow},
	}
	rows := SummarizeCountriesWithHealth(nodes, health)
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	row := rows[0]
	if row.DedicatedCount != 2 || row.DedicatedHealthyCount != 1 {
		t.Fatalf("dedicated counts = %d/%d, want 1 healthy of 2",
			row.DedicatedHealthyCount, row.DedicatedCount)
	}
	if row.HealthyCount != 2 || row.ServerCount != 3 {
		t.Fatalf("totals = %d/%d", row.HealthyCount, row.ServerCount)
	}
}
