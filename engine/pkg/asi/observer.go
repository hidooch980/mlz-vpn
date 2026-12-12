package asi

import (
	"context"
	"errors"
	"fmt"
		"time"
)

const maxObservationsPerObserver = 5

var (
	ErrInvalidObserverID       = errors.New("observer id is invalid")
	ErrObserverSourceMismatch  = errors.New("observation source does not match observer id")
	ErrObserverFutureEvidence  = errors.New("observer returned future-dated evidence")
	ErrObserverDuplicateKind   = errors.New("observer returned duplicate observation kind")
	ErrObserverBatchTooLarge   = errors.New("observer returned too many observations")
)

// Observer is a read-only adapter contract for a single local evidence source.
// Implementations must not probe arbitrary hosts, mutate routes/DNS/firewall,
// start or stop VPN cores, or include secrets/raw payloads in observations.
type Observer interface {
	ID() string
	Observe(ctx context.Context, now time.Time) ([]Observation, error)
}

// ValidateObserverBatch validates the complete result before a caller stores
// any of its observations. Every item must identify the producing observer.
func ValidateObserverBatch(observerID string, now time.Time, observations []Observation) error {
	if !validObserverID(observerID) {
		return ErrInvalidObserverID
	}
	if len(observations) > maxObservationsPerObserver {
		return ErrObserverBatchTooLarge
	}
	seen := make(map[ObservationKind]struct{}, len(observations))
	for i, observation := range observations {
		if err := observation.Validate(); err != nil {
			return fmt.Errorf("observation %d: %w", i, err)
		}
		if observation.Source != observerID {
			return ErrObserverSourceMismatch
		}
		if observation.ObservedAt.After(now) {
			return ErrObserverFutureEvidence
		}
		if _, exists := seen[observation.Kind]; exists {
			return ErrObserverDuplicateKind
		}
		seen[observation.Kind] = struct{}{}
	}
	return nil
}

func validObserverID(id string) bool {
	if id == "" || len(id) > 80 {
		return false
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_' ||
			r == '.' || r == ':' || r == '/' {
			continue
		}
		return false
	}
	return true
}
