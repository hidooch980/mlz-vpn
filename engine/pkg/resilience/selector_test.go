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
