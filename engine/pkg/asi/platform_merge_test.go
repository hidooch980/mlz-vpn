package asi

import (
	"testing"
	"time"
)

func TestMergeSnapshotsPreservesPlatformEvidenceAndConflicts(t *testing.T) {
	now := time.Now()
	base := BuildSnapshot(now, []Observation{{Kind:ObservationVPNState,State:StateUp,Source:"runtime",ObservedAt:now,ExpiresAt:now.Add(time.Minute)}})
	platform := BuildSnapshot(now, []Observation{
		{Kind:ObservationRouteState,State:StateUp,Source:"windows.route",ObservedAt:now,ExpiresAt:now.Add(time.Minute)},
		{Kind:ObservationDNSState,State:StateUnknown,Source:"windows.dns-config",ObservedAt:now,ExpiresAt:now.Add(time.Minute)},
	})
	merged := MergeSnapshots(now,base,platform)
	if merged.Evidence[ObservationRouteState].Quality != QualityValid || merged.Evidence[ObservationRouteState].Observation.State != StateUp {
		t.Fatalf("platform route evidence lost: %+v",merged.Evidence[ObservationRouteState])
	}
	if merged.Evidence[ObservationDNSState].Observation.State != StateUnknown {
		t.Fatalf("DNS configuration incorrectly upgraded to healthy: %+v",merged.Evidence[ObservationDNSState])
	}
	conflict := BuildSnapshot(now,[]Observation{{Kind:ObservationRouteState,State:StateDown,Source:"independent.route",ObservedAt:now,ExpiresAt:now.Add(time.Minute)}})
	merged = MergeSnapshots(now,platform,conflict)
	if merged.Evidence[ObservationRouteState].Quality != QualityConflicted {
		t.Fatalf("disagreeing route evidence not conflicted: %+v",merged.Evidence[ObservationRouteState])
	}
}
