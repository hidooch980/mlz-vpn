package asi

import (
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func TestCaptureRuntimeSnapshotIsReadOnlyAndBounded(t *testing.T) {
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	got := CaptureRuntimeSnapshot(now, model.StateConnected, model.CoreSingBox, 42, time.Hour)
	if got.Evidence[ObservationVPNState].Quality != QualityValid || got.Evidence[ObservationVPNState].Observation.State != StateUp {
		t.Fatalf("unexpected VPN evidence: %#v", got.Evidence[ObservationVPNState])
	}
	if got.Evidence[ObservationTransportState].Observation.State != StateUnknown {
		t.Fatalf("selected core must not be treated as independent transport health: %#v", got.Evidence[ObservationTransportState])
	}
	latency := got.Evidence[ObservationLatencyMS].Observation
	if !latency.HasValue || latency.Value != 42 {
		t.Fatalf("unexpected latency evidence: %#v", latency)
	}
	if got.Evidence[ObservationDNSState].Quality != QualityMissing || got.Evidence[ObservationRouteState].Quality != QualityMissing {
		t.Fatal("runtime mapper must not invent DNS or route health")
	}
	if !got.Evidence[ObservationVPNState].Observation.ExpiresAt.Equal(now.Add(time.Minute)) {
		t.Fatal("TTL above the five-minute policy must be clamped to the safe default")
	}
}

func TestCaptureRuntimeSnapshotDoesNotTreatConnectingAsHealthy(t *testing.T) {
	now := time.Now()
	got := CaptureRuntimeSnapshot(now, model.StateConnecting, "", -1, time.Minute)
	if got.Evidence[ObservationVPNState].Observation.State != StateUnknown {
		t.Fatalf("connecting state = %q, want unknown", got.Evidence[ObservationVPNState].Observation.State)
	}
	if got.Evidence[ObservationLatencyMS].Quality != QualityMissing {
		t.Fatal("negative latency must not be recorded")
	}
}

func TestCaptureRuntimeSnapshotDisconnected(t *testing.T) {
	now := time.Now()
	got := CaptureRuntimeSnapshot(now, model.StateDisconnected, "", 0, time.Minute)
	if got.Evidence[ObservationVPNState].Observation.State != StateDown {
		t.Fatalf("disconnected state = %q, want down", got.Evidence[ObservationVPNState].Observation.State)
	}
}

func TestCaptureRuntimeSnapshotNeverInfersTransportHealthFromCoreSelection(t *testing.T) {
	now := time.Now()
	for _, state := range []model.ConnectionState{model.StateConnected, model.StateDisconnected, model.StateError} {
		got := CaptureRuntimeSnapshot(now, state, model.CoreSingBox, 10, time.Minute)
		if got.Evidence[ObservationTransportState].Observation.State != StateUnknown {
			t.Fatalf("state %q inferred transport health: %#v", state, got.Evidence[ObservationTransportState])
		}
	}
}
