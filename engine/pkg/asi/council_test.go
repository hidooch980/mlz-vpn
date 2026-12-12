package asi

import (
	"testing"
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

func completeCouncilSnapshot(now time.Time, state model.ConnectionState) Snapshot {
	s := CaptureRuntimeSnapshot(now, state, model.CoreSingBox, 25, time.Minute)
	// Test-only synthetic observations: real DNS and route adapters are not yet
	// implemented, so production runtime snapshots intentionally remain untrusted.
	expires := now.Add(time.Minute)
	s.Evidence[ObservationTransportState] = Evidence{Quality: QualityValid, Observation: Observation{
		Kind: ObservationTransportState, State: StateUp, Source: "test.transport",
		ObservedAt: now, ExpiresAt: expires,
	}}
	s.Evidence[ObservationDNSState] = Evidence{Quality: QualityValid, Observation: Observation{
		Kind: ObservationDNSState, State: StateUp, Source: "test.dns",
		ObservedAt: now, ExpiresAt: expires,
	}}
	s.Evidence[ObservationRouteState] = Evidence{Quality: QualityValid, Observation: Observation{
		Kind: ObservationRouteState, State: StateUp, Source: "test.route",
		ObservedAt: now, ExpiresAt: expires,
	}}
	return s
}

func TestCouncilWaitsWhenEvidenceMissing(t *testing.T) {
	d := EvaluateEvidence(CaptureRuntimeSnapshot(time.Now(), model.StateConnected, model.CoreSingBox, 20, time.Minute))
	if d.Code != DecisionDataUntrusted || !d.RequiresHumanApproval {
		t.Fatalf("unexpected decision: %#v", d)
	}
}

func TestCouncilDoesNotAuthorizeActionOnStaleEvidence(t *testing.T) {
	now := time.Now()
	s := completeCouncilSnapshot(now, model.StateConnected)
	ev := s.Evidence[ObservationDNSState]
	ev.Quality = QualityStale
	s.Evidence[ObservationDNSState] = ev
	if got := EvaluateEvidence(s); got.Code != DecisionDataUntrusted {
		t.Fatalf("decision = %q, want DATA_UNTRUSTED", got.Code)
	}
}

func TestCouncilDoesNotAuthorizeActionOnConflictedEvidence(t *testing.T) {
	now := time.Now()
	s := completeCouncilSnapshot(now, model.StateConnected)
	ev := s.Evidence[ObservationRouteState]
	ev.Quality = QualityConflicted
	s.Evidence[ObservationRouteState] = ev
	if got := EvaluateEvidence(s); got.Code != DecisionDataUntrusted {
		t.Fatalf("decision = %q, want DATA_UNTRUSTED", got.Code)
	}
}

func TestCouncilRecommendsInvestigationNotReconnect(t *testing.T) {
	d := EvaluateEvidence(completeCouncilSnapshot(time.Now(), model.StateDisconnected))
	if d.Code != DecisionInvestigate {
		t.Fatalf("decision = %q, want INVESTIGATE", d.Code)
	}
	if !d.RequiresHumanApproval {
		t.Fatal("council must not authorize autonomous recovery")
	}
}

func TestCouncilNoActionRequiresCompletePositiveEvidence(t *testing.T) {
	d := EvaluateEvidence(completeCouncilSnapshot(time.Now(), model.StateConnected))
	if d.Code != DecisionNoAction || d.RequiresHumanApproval {
		t.Fatalf("unexpected decision: %#v", d)
	}
}
