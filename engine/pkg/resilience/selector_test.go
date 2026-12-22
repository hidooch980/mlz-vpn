package resilience

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func TestLearningStoreBurnsAndRecovers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "learning.json")
	s := NewLearningStore(path)
	now := time.Now()
	s.now = func() time.Time { return now }

	for i := 0; i < 3; i++ {
		s.Record("irancell", "net1", "hysteria2", false)
	}
	if !s.Burned("irancell", "net1")["hysteria2"] {
		t.Fatal("3 consecutive failures must burn the family")
	}
	if s.Burned("mci", "net1")["hysteria2"] {
		t.Fatal("burned state must be per-operator")
	}
	if bonus := s.Bonus("irancell", "net1")["hysteria2"]; bonus >= 0 {
		t.Fatalf("failing family must get a negative bonus, got %v", bonus)
	}
	// Cooldown expiry un-burns.
	now = now.Add(BurnedCooldown + time.Minute)
	if s.Burned("irancell", "net1")["hysteria2"] {
		t.Fatal("burned cooldown must expire")
	}
	// A success clears the burn immediately and persists.
	s.Record("irancell", "net1", "hysteria2", true)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	reloaded := NewLearningStore(path)
	st, ok := reloaded.Stats("irancell", "net1", "hysteria2")
	if !ok || st.Samples != 4 || st.ConsecutiveFailures != 0 {
		t.Fatalf("learning must persist: %+v ok=%v", st, ok)
	}
	// Proven family earns a positive bonus.
	for i := 0; i < 4; i++ {
		s.Record("irancell", "net1", "reality", true)
	}
	if bonus := s.Bonus("irancell", "net1")["reality"]; bonus <= 0 {
		t.Fatalf("proven family must get a positive bonus, got %v", bonus)
	}
}

func TestProfilesAndHints(t *testing.T) {
	for mode, want := range map[model.EngineMode]string{
		model.EngineModeProfileSpeed:      "سرعت",
		model.EngineModeProfileGaming:     "بازی",
		model.EngineModeProfileAntiFilter: "ضدفیلتر شدید",
		model.EngineModeProfileEmergency:  "اضطراری",
	} {
		p, ok := ProfileForMode(mode)
		if !ok || p.TitleFA != want {
			t.Fatalf("profile %s: %+v ok=%v", mode, p, ok)
		}
	}
	speed, _ := ProfileForMode(model.EngineModeProfileSpeed)
	if !speed.Multipath {
		t.Fatal("speed profile must be multipath")
	}
	anti, _ := ProfileForMode(model.EngineModeProfileAntiFilter)
	if !anti.FragmentTLS || !anti.RotateUTLS || !anti.PreferDoQ || !anti.ByeDPIChain {
		t.Fatalf("antifilter profile incomplete: %+v", anti)
	}

	nodes := []model.Node{
		{ID: "tls", Engine: model.CoreSingBox, Protocol: "trojan", Address: "a.example.com", Port: 443,
			Params: map[string]string{"password": "pw", "sni": "a.example.com", "ech_capable": "1"}},
		{ID: "reality", Engine: model.CoreSingBox, Protocol: "vless", Address: "b.example.com", Port: 443,
			Params: map[string]string{"uuid": "u", "security": "reality", "pbk": "k"}},
	}
	out := ApplyProfileHints(nodes, anti, 3, "chrome")
	if out[0].Params["tls_fragment"] != "1" || out[0].Params["tls_record_fragment"] != "1" {
		t.Fatalf("antifilter must fragment plain TLS: %v", out[0].Params)
	}
	if out[0].Params["fp"] == "" || out[0].Params["fp"] == "chrome" {
		t.Fatalf("uTLS fingerprint must rotate away from previous: %v", out[0].Params)
	}
	if out[0].Params["ech"] != "1" {
		t.Fatalf("ech_capable node must get ECH: %v", out[0].Params)
	}
	if out[1].Params["tls_fragment"] != "" {
		t.Fatal("reality must not be fragmented")
	}
	if nodes[0].Params["tls_fragment"] != "" {
		t.Fatal("cached nodes must not be mutated")
	}
}

func TestOrderingWaveClasses(t *testing.T) {
	nodes := []model.Node{
		{ID: "dns", Engine: model.CoreSlipstream, Protocol: "slipstream"},
		{ID: "shadow", Engine: model.CoreSingBox, Protocol: "shadowtls", Address: "s.example.com", Port: 443},
		{ID: "awg", Engine: model.CoreAmneziaWG, Protocol: "amneziawg", Address: "a.example.com", Port: 51820},
		{ID: "wt", Engine: model.CoreWebTunnel, Protocol: "webtunnel"},
	}
	got := ids(OrderNodes(nodes, Result{Mode: ModeHeavyDPI, UDPBlocked: true}))
	want := []string{"shadow", "wt", "awg", "dns"}
	if !eq(got, want) {
		t.Fatalf("heavy DPI order: got %v want %v", got, want)
	}
	got = ids(OrderNodes(nodes, Result{Mode: ModeIntranet}))
	if !eq(got, []string{"dns"}) {
		t.Fatalf("intranet must keep only DNS tunnel: %v", got)
	}
}

func TestNodeLearningSeparateFromFamily(t *testing.T) {
	path := filepath.Join(t.TempDir(), "learning.json")
	s := NewLearningStore(path)

	// Unseen node is neutral.
	if got := s.NodeBonus("mci", "net1", "node-a"); got != 0 {
		t.Fatalf("unseen node bonus = %v, want 0", got)
	}
	// Repeated success earns a positive bonus, failure a negative one,
	// both bounded by [-0.2, 0.2].
	for i := 0; i < 5; i++ {
		s.RecordNode("mci", "net1", "node-a", true)
		s.RecordNode("mci", "net1", "node-b", false)
	}
	if got := s.NodeBonus("mci", "net1", "node-a"); got <= 0 || got > 0.2 {
		t.Fatalf("proven node bonus = %v, want (0, 0.2]", got)
	}
	if got := s.NodeBonus("mci", "net1", "node-b"); got >= 0 || got < -0.2 {
		t.Fatalf("failing node bonus = %v, want [-0.2, 0)", got)
	}
	// Node learning is per operator/network like family learning.
	if got := s.NodeBonus("irancell", "net1", "node-a"); got != 0 {
		t.Fatalf("node bonus leaked across operators: %v", got)
	}
	if got := s.NodeBonus("mci", "net2", "node-a"); got != 0 {
		t.Fatalf("node bonus leaked across networks: %v", got)
	}

	// Node records must not pollute the family scans: no "node:..."
	// family in Bonus, and a repeatedly failing node must not burn a
	// family.
	for family := range s.Bonus("mci", "net1") {
		t.Fatalf("node record leaked into family Bonus as %q", family)
	}
	for family := range s.Burned("mci", "net1") {
		t.Fatalf("node record leaked into family Burned as %q", family)
	}
	// Family learning still works alongside node records.
	s.Record("mci", "net1", "reality", true)
	if got := s.Bonus("mci", "net1")["reality"]; got <= 0 {
		t.Fatalf("family bonus after node records = %v, want > 0", got)
	}
	if _, leaked := s.Bonus("mci", "net1")["node:node-a"]; leaked {
		t.Fatal("node key must never appear as a family")
	}

	// Empty node id records nothing.
	s.RecordNode("mci", "net1", "  ", true)
	if got := s.NodeBonus("mci", "net1", ""); got != 0 {
		t.Fatalf("empty node id bonus = %v, want 0", got)
	}

	// Node learning persists through Save/reload like family learning.
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	reloaded := NewLearningStore(path)
	if got, want := reloaded.NodeBonus("mci", "net1", "node-a"), s.NodeBonus("mci", "net1", "node-a"); got != want {
		t.Fatalf("node bonus must persist: reloaded %v, want %v", got, want)
	}
	if got := reloaded.NodeBonus("mci", "net1", "node-b"); got >= 0 {
		t.Fatalf("failing node bonus must persist, got %v", got)
	}
}

func TestBestFamily(t *testing.T) {
	s := NewLearningStore("")
	if _, ok := s.BestFamily("mci", "net1"); ok {
		t.Fatal("no samples must mean no best family")
	}
	// One sample is not enough, however lucky.
	s.Record("mci", "net1", "reality", true)
	if _, ok := s.BestFamily("mci", "net1"); ok {
		t.Fatal("a single sample must not crown a best family")
	}
	// Node records never count as a family, even with many samples.
	for i := 0; i < 5; i++ {
		s.RecordNode("mci", "net1", "node-a", true)
	}
	if _, ok := s.BestFamily("mci", "net1"); ok {
		t.Fatal("node records must not produce a best family")
	}
	// Reality proves itself; hysteria2 keeps failing.
	s.Record("mci", "net1", "reality", true)
	s.Record("mci", "net1", "reality", true)
	for i := 0; i < 3; i++ {
		s.Record("mci", "net1", "hysteria2", false)
	}
	best, ok := s.BestFamily("mci", "net1")
	if !ok || best != "reality" {
		t.Fatalf("BestFamily = %q, %v; want reality, true", best, ok)
	}
	// Per operator/network isolation.
	if _, ok := s.BestFamily("tci", "net1"); ok {
		t.Fatal("best family leaked across operators")
	}
	if _, ok := s.BestFamily("mci", "net2"); ok {
		t.Fatal("best family leaked across networks")
	}
	// A nil store answers safely.
	var nilStore *LearningStore
	if _, ok := nilStore.BestFamily("mci", "net1"); ok {
		t.Fatal("nil store must have no best family")
	}
	if got := nilStore.NodeBonus("mci", "net1", "node-a"); got != 0 {
		t.Fatalf("nil store node bonus = %v, want 0", got)
	}
	nilStore.RecordNode("mci", "net1", "node-a", true) // must not panic
}
