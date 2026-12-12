package asi

import (
	"errors"
	"sync"
	"time"
)

const maxEvidenceSourcesPerKind = 64

var (
	ErrNilEvidenceRegistry        = errors.New("evidence registry is nil")
	ErrEvidenceSourceLimit        = errors.New("evidence registry source limit reached")
	ErrObservationOlderThanLatest = errors.New("observation is older than the latest value from this source")
)

// EvidenceRegistry retains the latest observation per kind and source.
// It is deliberately separate from EvidenceBus: periodic refreshes replace
// a source's prior value instead of turning normal timestamp changes into
// false conflicts. It is in-memory and performs no probing or VPN control.
type EvidenceRegistry struct {
	mu           sync.RWMutex
	observations map[ObservationKind]map[string]Observation
}

// NewEvidenceRegistry creates an empty latest-value registry.
func NewEvidenceRegistry() *EvidenceRegistry {
	return &EvidenceRegistry{observations: make(map[ObservationKind]map[string]Observation)}
}

// Upsert validates and stores the newest value for a (kind, source) pair.
// Older timestamps are rejected; equal timestamps may replace only an
// identical normalized observation.
func (r *EvidenceRegistry) Upsert(observation Observation) error {
	if r == nil {
		return ErrNilEvidenceRegistry
	}
	if err := observation.Validate(); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.observations == nil {
		r.observations = make(map[ObservationKind]map[string]Observation)
	}
	bySource := r.observations[observation.Kind]
	if bySource == nil {
		bySource = make(map[string]Observation)
		r.observations[observation.Kind] = bySource
	}
	if previous, ok := bySource[observation.Source]; ok {
		if observation.ObservedAt.Before(previous.ObservedAt) {
			return ErrObservationOlderThanLatest
		}
		if observation.ObservedAt.Equal(previous.ObservedAt) && !sameObservation(previous, observation) {
			return ErrObservationOlderThanLatest
		}
	} else if len(bySource) >= maxEvidenceSourcesPerKind {
		return ErrEvidenceSourceLimit
	}
	bySource[observation.Source] = observation
	return nil
}

// Snapshot returns one latest-value view per kind. Fresh independent sources
// that disagree remain CONFLICTED. Agreeing sources collapse to the freshest
// observation so ordinary polling timestamps do not create false conflicts.
// If every source is expired, the newest expired value is retained as STALE.
func (r *EvidenceRegistry) Snapshot(now time.Time) Snapshot {
	if r == nil {
		return BuildSnapshot(now, nil)
	}

	r.mu.RLock()
	copied := make(map[ObservationKind][]Observation, len(r.observations))
	for kind, bySource := range r.observations {
		values := make([]Observation, 0, len(bySource))
		for _, observation := range bySource {
			values = append(values, observation)
		}
		copied[kind] = values
	}
	r.mu.RUnlock()

	selected := make([]Observation, 0, len(copied)*2)
	for _, values := range copied {
		var fresh []Observation
		var newest Observation
		haveNewest := false
		for _, observation := range values {
			if !haveNewest || observation.ObservedAt.After(newest.ObservedAt) {
				newest, haveNewest = observation, true
			}
			if !now.Before(observation.ObservedAt) && now.Before(observation.ExpiresAt) {
				fresh = append(fresh, observation)
			}
		}
		candidates := fresh
		if len(candidates) == 0 && haveNewest {
			candidates = []Observation{newest}
		}
		if len(candidates) == 0 {
			continue
		}
		base := candidates[0]
		disagrees := false
		for _, candidate := range candidates[1:] {
			if !sameMeasurement(base, candidate) {
				disagrees = true
				selected = append(selected, base, candidate)
				break
			}
			if candidate.ObservedAt.After(base.ObservedAt) {
				base = candidate
			}
		}
		if !disagrees {
			selected = append(selected, base)
		}
	}
	return BuildSnapshot(now, selected)
}

func sameMeasurement(a, b Observation) bool {
	return a.Kind == b.Kind && a.State == b.State && a.Value == b.Value && a.HasValue == b.HasValue
}
