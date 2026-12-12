package asi

import (
	"errors"
	"testing"
	"time"
)

func TestValidateObserverBatchAcceptsNormalizedSourceEvidence(t *testing.T) {
	now := time.Now()
	observations := []Observation{
		{Kind: ObservationDNSState, State: StateUp, Source: "windows.dns", ObservedAt: now.Add(-time.Second), ExpiresAt: now.Add(time.Minute)},
		{Kind: ObservationRouteState, State: StateUp, Source: "windows.dns", ObservedAt: now.Add(-time.Second), ExpiresAt: now.Add(time.Minute)},
	}
	if err := ValidateObserverBatch("windows.dns", now, observations); err != nil {
		t.Fatalf("valid observer batch rejected: %v", err)
	}
}

func TestValidateObserverBatchRejectsSourceSpoofing(t *testing.T) {
	now := time.Now()
	observation := Observation{Kind: ObservationDNSState, State: StateUp, Source: "other.source", ObservedAt: now, ExpiresAt: now.Add(time.Minute)}
	if err := ValidateObserverBatch("windows.dns", now, []Observation{observation}); !errors.Is(err, ErrObserverSourceMismatch) {
		t.Fatalf("source mismatch error = %v", err)
	}
}

func TestValidateObserverBatchRejectsFutureEvidence(t *testing.T) {
	now := time.Now()
	observation := Observation{Kind: ObservationDNSState, State: StateUp, Source: "windows.dns", ObservedAt: now.Add(time.Second), ExpiresAt: now.Add(time.Minute)}
	if err := ValidateObserverBatch("windows.dns", now, []Observation{observation}); !errors.Is(err, ErrObserverFutureEvidence) {
		t.Fatalf("future evidence error = %v", err)
	}
}

func TestValidateObserverBatchRejectsDuplicateKinds(t *testing.T) {
	now := time.Now()
	first := Observation{Kind: ObservationDNSState, State: StateUp, Source: "windows.dns", ObservedAt: now, ExpiresAt: now.Add(time.Minute)}
	second := first
	second.ObservedAt = now.Add(time.Second)
	second.ExpiresAt = now.Add(2 * time.Minute)
	if err := ValidateObserverBatch("windows.dns", now.Add(time.Second), []Observation{first, second}); !errors.Is(err, ErrObserverDuplicateKind) {
		t.Fatalf("duplicate kind error = %v", err)
	}
}

func TestValidateObserverBatchRejectsTooManyObservations(t *testing.T) {
	now := time.Now()
	observations := make([]Observation, 0, maxObservationsPerObserver+1)
	kinds := []ObservationKind{ObservationVPNState, ObservationDNSState, ObservationTransportState, ObservationRouteState, ObservationLatencyMS}
	for i := 0; i < maxObservationsPerObserver+1; i++ {
		kind := kinds[i%len(kinds)]
		state := StateUp
		value, hasValue := int64(0), false
		if kind == ObservationLatencyMS {
			state, hasValue = StateMeasured, true
		}
		observations = append(observations, Observation{Kind: kind, State: state, Value: value, HasValue: hasValue, Source: "windows.all", ObservedAt: now, ExpiresAt: now.Add(time.Minute)})
	}
	if err := ValidateObserverBatch("windows.all", now, observations); !errors.Is(err, ErrObserverBatchTooLarge) {
		t.Fatalf("oversized batch error = %v", err)
	}
}

func TestValidateObserverBatchRejectsInvalidObserverIdentifierCharacters(t *testing.T) {
	now := time.Now()
	observation := Observation{Kind: ObservationDNSState, State: StateUp, Source: "windows.dns", ObservedAt: now, ExpiresAt: now.Add(time.Minute)}
	if err := ValidateObserverBatch("windows dns", now, []Observation{observation}); !errors.Is(err, ErrInvalidObserverID) {
		t.Fatalf("invalid observer identifier error = %v", err)
	}
}
