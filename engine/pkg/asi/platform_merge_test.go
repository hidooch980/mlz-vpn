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

func TestMergeSnapshotsConflictSelectionIsDeterministic(t *testing.T) {
	now:=time.Now()
	a:=BuildSnapshot(now,[]Observation{{Kind:ObservationRouteState,State:StateUp,Source:"observer.a",ObservedAt:now,ExpiresAt:now.Add(time.Minute)}})
	b:=BuildSnapshot(now,[]Observation{{Kind:ObservationRouteState,State:StateDown,Source:"observer.b",ObservedAt:now,ExpiresAt:now.Add(time.Minute)}})
	ab:=MergeSnapshots(now,a,b)
	ba:=MergeSnapshots(now,b,a)
	gotA:=ab.Evidence[ObservationRouteState]
	gotB:=ba.Evidence[ObservationRouteState]
	if gotA.Quality!=QualityConflicted||gotB.Quality!=QualityConflicted{t.Fatal("expected conflict quality")}
	if gotA.Observation.Source!=gotB.Observation.Source||gotA.Observation.State!=gotB.Observation.State{
		t.Fatalf("merge order changed conflicted representative: %+v vs %+v",gotA,gotB)
	}
}

func TestMergeSnapshotsDoesNotEraseExistingConflictQuality(t *testing.T) {
	now:=time.Now()
	conflicted:=BuildSnapshot(now,[]Observation{
		{Kind:ObservationDNSState,State:StateUp,Source:"dns.a",ObservedAt:now,ExpiresAt:now.Add(time.Minute)},
		{Kind:ObservationDNSState,State:StateDown,Source:"dns.b",ObservedAt:now,ExpiresAt:now.Add(time.Minute)},
	})
	if conflicted.Evidence[ObservationDNSState].Quality!=QualityConflicted{t.Fatal("fixture is not conflicted")}
	merged:=MergeSnapshots(now,conflicted)
	if merged.Evidence[ObservationDNSState].Quality!=QualityConflicted{t.Fatal("merge erased pre-existing conflict quality")}
}
