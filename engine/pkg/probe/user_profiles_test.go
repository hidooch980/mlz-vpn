package probe

// Wave 1.3.0: gaming weights jitter, streaming weights throughput.

import (
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func TestQualityForMode(t *testing.T) {
	steadySlow := QualitySample{ThroughputMbps: 2, JitterMS: 2, Attempts: 3, Successes: 3}
	fastJittery := QualitySample{ThroughputMbps: 60, JitterMS: 120, Attempts: 3, Successes: 3}

	gamingSteady := qualityForMode(model.EngineModeProfileGaming, steadySlow)
	gamingFast := qualityForMode(model.EngineModeProfileGaming, fastJittery)
	if gamingSteady <= gamingFast {
		t.Fatalf("gaming must prefer low jitter: steady=%v fast=%v", gamingSteady, gamingFast)
	}
	streamSteady := qualityForMode(model.EngineModeProfileStreaming, steadySlow)
	streamFast := qualityForMode(model.EngineModeProfileStreaming, fastJittery)
	if streamFast <= streamSteady {
		t.Fatalf("streaming must prefer throughput: steady=%v fast=%v", streamSteady, streamFast)
	}
	// Unmeasured stays neutral in every mode.
	for _, mode := range []model.EngineMode{
		model.EngineModeProfileGaming, model.EngineModeProfileStreaming,
		model.EngineModeProfileBanking, model.EngineModeAuto,
	} {
		if got := qualityForMode(mode, QualitySample{}); got != 0.5 {
			t.Fatalf("unmeasured quality for %s = %v, want 0.5", mode, got)
		}
	}
}

func TestPrioritizeStreamingAndBankingModes(t *testing.T) {
	mk := func(id, region string, delay int, q QualitySample) ProbeResult {
		return ProbeResult{
			Node: model.Node{ID: id, Protocol: "trojan", Address: id + ".example.com",
				Port: 443, Region: region, Weight: 0.75,
				Params: map[string]string{"security": "tls"}},
			RealDelayMS: delay, Quality: q,
		}
	}
	results := []ProbeResult{
		mk("slow-steady", "DE", 90, QualitySample{ThroughputMbps: 3, JitterMS: 2, Attempts: 3, Successes: 3}),
		mk("fast-stream", "DE", 110, QualitySample{ThroughputMbps: 80, JitterMS: 25, Attempts: 3, Successes: 3}),
	}
	ranked := Prioritize(results, PriorityInput{Mode: model.EngineModeProfileStreaming, AutoCountry: true})
	if len(ranked) != 2 || ranked[0].Node.ID != "fast-stream" {
		t.Fatalf("streaming ranking wrong: %+v", ranked)
	}
	// Banking mode must still rank (stable/resilient first) and never drop.
	ranked = Prioritize(results, PriorityInput{Mode: model.EngineModeProfileBanking, AutoCountry: true})
	if len(ranked) != 2 {
		t.Fatalf("banking ranking dropped nodes: %+v", ranked)
	}
}
