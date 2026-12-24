package fallback

import (
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/cores"
	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// Wave 3.0.0: emergency order is WARP WireGuard -> usque MASQUE ->
// Psiphon -> Tor, on desktop and on Android with bundled sidecars.
func TestWave30ChainOrder(t *testing.T) {
	want := []model.CoreKind{model.CoreWARP, model.CoreUsque, model.CorePsiphon, model.CoreTor}
	if len(Order) != len(want) {
		t.Fatalf("Order = %v", Order)
	}
	for i := range want {
		if Order[i] != want[i] {
			t.Fatalf("Order = %v, want %v", Order, want)
		}
	}
	for _, cfg := range []ChainConfig{
		{StateDir: t.TempDir(), Binaries: cores.FallbackBinaries{Dir: "/cores"}},
		{StateDir: t.TempDir(), Android: true, AndroidSidecars: true, Binaries: cores.AndroidFallbackBinaries("/lib")},
	} {
		chain := DefaultChain(cfg)
		if len(chain) != len(want) {
			t.Fatalf("chain len %d", len(chain))
		}
		for i := range want {
			if chain[i].Kind() != want[i] {
				t.Fatalf("chain[%d] = %s, want %s", i, chain[i].Kind(), want[i])
			}
		}
	}
	// Android without bundled sidecars keeps the WARP-only chain.
	chain := DefaultChain(ChainConfig{StateDir: t.TempDir(), Android: true})
	if len(chain) != 1 || chain[0].Kind() != model.CoreWARP {
		t.Fatalf("android bare chain = %v", chain)
	}
	if DisplayName(model.CoreUsque) == string(model.CoreUsque) {
		t.Fatal("usque needs a Persian display name")
	}
}
