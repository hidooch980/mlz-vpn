package asi

import (
	"testing"
	"time"
)

func validObservation(kind ObservationKind, state ObservationState, now time.Time) Observation {
	return Observation{
		Kind: kind, State: state, Source: "local-probe",
		ObservedAt: now.Add(-time.Second), ExpiresAt: now.Add(time.Minute),
	}
}

func TestBuildSnapshotMarksMissingKinds(t *testing.T) {
	now := time.Now()
	snapshot := BuildSnapshot(now, nil)
	if got := snapshot.Evidence[ObservationDNSState].Quality; got != QualityMissing {
		t.Fatalf("DNS quality = %q, want %q", got, QualityMissing)
	}
}

func TestBuildSnapshotMarksExpiredObservationStale(t *testing.T) {
	now := time.Now()
	observation := validObservation(ObservationDNSState, StateUp, now)
	observation.ExpiresAt = now
	snapshot := BuildSnapshot(now, []Observation{observation})
	if got := snapshot.Evidence[ObservationDNSState].Quality; got != QualityStale {
		t.Fatalf("DNS quality = %q, want %q", got, QualityStale)
	}
}

func TestBuildSnapshotMarksDisagreementConflicted(t *testing.T) {
	now := time.Now()
	up := validObservation(ObservationDNSState, StateUp, now)
	down := validObservation(ObservationDNSState, StateDown, now)
	snapshot := BuildSnapshot(now, []Observation{up, down})
	if got := snapshot.Evidence[ObservationDNSState].Quality; got != QualityConflicted {
		t.Fatalf("DNS quality = %q, want %q", got, QualityConflicted)
	}
}

func TestBuildSnapshotKeepsValidEvidence(t *testing.T) {
	now := time.Now()
	observation := validObservation(ObservationVPNState, StateUp, now)
	snapshot := BuildSnapshot(now, []Observation{observation})
	evidence := snapshot.Evidence[ObservationVPNState]
	if evidence.Quality != QualityValid || evidence.Observation.State != StateUp {
		t.Fatalf("unexpected evidence: %#v", evidence)
	}
}

func TestLatencyRequiresNonNegativeMeasurement(t *testing.T) {
	now := time.Now()
	observation := validObservation(ObservationLatencyMS, StateMeasured, now)
	observation.HasValue = true
	observation.Value = -1
	if err := observation.Validate(); err == nil {
		t.Fatal("negative latency unexpectedly validated")
	}
}

func TestInvalidObservationDoesNotEnterSnapshot(t *testing.T) {
	now := time.Now()
	observation := validObservation(ObservationDNSState, ObservationState("reachable-ish"), now)
	snapshot := BuildSnapshot(now, []Observation{observation})
	if got := snapshot.Evidence[ObservationDNSState].Quality; got != QualityMissing {
		t.Fatalf("invalid observation quality = %q, want %q", got, QualityMissing)
	}
}

func TestSourceMustBeIdentifierNotFreeFormText(t *testing.T) {
	now := time.Now()
	observation := validObservation(ObservationDNSState, StateUp, now)
	observation.Source = "local probe: token=secret"
	if err := observation.Validate(); err == nil {
		t.Fatal("free-form source unexpectedly validated")
	}
}

func TestBuildSnapshotMarksFutureObservationStale(t *testing.T) {
	now := time.Now()
	observation := validObservation(ObservationDNSState, StateUp, now)
	observation.ObservedAt = now.Add(time.Minute)
	observation.ExpiresAt = now.Add(2 * time.Minute)
	snapshot := BuildSnapshot(now, []Observation{observation})
	if got := snapshot.Evidence[ObservationDNSState].Quality; got != QualityStale {
		t.Fatalf("future-dated DNS quality = %q, want %q", got, QualityStale)
	}
}


func TestBuildSnapshotCorroboratesAgreeingIndependentSources(t *testing.T) {
	now:=time.Now()
	first:=validObservation(ObservationDNSState,StateUp,now)
	first.Source="observer.a"
	second:=first
	second.Source="observer.b"
	second.ObservedAt=now
	second.ExpiresAt=now.Add(2*time.Minute)
	snapshot:=BuildSnapshot(now,[]Observation{first,second})
	evidence:=snapshot.Evidence[ObservationDNSState]
	if evidence.Quality!=QualityValid{t.Fatalf("agreeing independent sources became %s",evidence.Quality)}
	if evidence.Observation.Source!="observer.b"{t.Fatalf("freshest observation not selected deterministically: %+v",evidence.Observation)}
}
