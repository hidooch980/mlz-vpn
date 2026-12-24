package resilience

// Competitor-gap wave locks: streaming and P2P profiles map to the exact
// routing behaviour the orchestrator applies.

import (
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func TestStreamingAndP2PProfiles(t *testing.T) {
	streaming, ok := ProfileForMode(model.EngineModeProfileStreaming)
	if !ok || !streaming.Streaming || streaming.P2P {
		t.Fatalf("streaming profile wrong: %+v ok=%v", streaming, ok)
	}
	p2p, ok := ProfileForMode(model.EngineModeProfileP2P)
	if !ok || !p2p.P2P || p2p.Streaming {
		t.Fatalf("p2p profile wrong: %+v ok=%v", p2p, ok)
	}
	if p2p.Multipath {
		t.Fatal("p2p must keep one stable exit for peer connections")
	}
	if !model.EngineModeProfileP2P.IsProtocolProfile() {
		t.Fatal("p2p mode must be a protocol profile")
	}
}
