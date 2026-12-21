package resilience

// Wave 1.3.0 user profiles layered on the 1.2.0 protocol profiles.

import (
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func TestUserProfiles(t *testing.T) {
	gaming, ok := ProfileForMode(model.EngineModeProfileGaming)
	if !ok || !gaming.Multipath || !gaming.LowJitter {
		t.Fatalf("gaming profile wrong: %+v", gaming)
	}
	streaming, ok := ProfileForMode(model.EngineModeProfileStreaming)
	if !ok || !streaming.Multipath || !streaming.Streaming || streaming.BankingDirect {
		t.Fatalf("streaming profile wrong: %+v", streaming)
	}
	banking, ok := ProfileForMode(model.EngineModeProfileBanking)
	if !ok || !banking.BankingDirect || banking.Multipath {
		t.Fatalf("banking profile wrong: %+v", banking)
	}
	anti, ok := ProfileForMode(model.EngineModeProfileAntiFilter)
	if !ok || !anti.FragmentTLS || !anti.ByeDPIChain || !anti.PreferDoQ {
		t.Fatalf("anti-filter chain changed: %+v", anti)
	}
	for _, mode := range []model.EngineMode{
		model.EngineModeProfileGaming, model.EngineModeProfileStreaming,
		model.EngineModeProfileBanking, model.EngineModeProfileAntiFilter,
	} {
		if !mode.IsProtocolProfile() {
			t.Fatalf("%s must be a profile mode", mode)
		}
	}
}
