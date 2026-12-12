package asi

import (
	"errors"
	"sync"
	"time"
)

const maxEvidenceBusCapacity = 4096

var (
	ErrInvalidEvidenceBusCapacity = errors.New("evidence bus capacity must be between 1 and 4096")
	ErrNilEvidenceBus             = errors.New("evidence bus is nil")
	ErrEvidenceSequenceExhausted  = errors.New("evidence sequence exhausted")
)

// RecordedEvidence is an immutable-by-copy observation with a process-local
// monotonically increasing sequence number.
type RecordedEvidence struct {
	Sequence    uint64      `json:"sequence"`
	Observation Observation `json:"observation"`
}

// EvidenceBus is a bounded, concurrency-safe in-memory evidence journal.
// It stores normalized observations only; it is not persistent and performs
// no probing, network I/O, or VPN control.
type EvidenceBus struct {
	mu       sync.RWMutex
	entries  []RecordedEvidence
	capacity int
	next     uint64
}

// NewEvidenceBus creates a bounded bus. Invalid capacities are rejected rather
// than silently selecting a potentially surprising memory bound.
func NewEvidenceBus(capacity int) (*EvidenceBus, error) {
	if capacity < 1 || capacity > maxEvidenceBusCapacity {
		return nil, ErrInvalidEvidenceBusCapacity
	}
	return &EvidenceBus{entries: make([]RecordedEvidence, 0, capacity), capacity: capacity}, nil
}

// Append validates before acquiring the lock, then assigns an atomic sequence
// and evicts the oldest record when the fixed capacity is reached.
func (b *EvidenceBus) Append(observation Observation) (uint64, error) {
	if b == nil {
		return 0, ErrNilEvidenceBus
	}
	if err := observation.Validate(); err != nil {
		return 0, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.next == ^uint64(0) {
		return 0, ErrEvidenceSequenceExhausted
	}
	b.next++
	record := RecordedEvidence{Sequence: b.next, Observation: observation}
	if len(b.entries) == b.capacity {
		copy(b.entries, b.entries[1:])
		b.entries[len(b.entries)-1] = record
	} else {
		b.entries = append(b.entries, record)
	}
	return record.Sequence, nil
}

// Recent returns at most limit records, oldest first within the selected
// newest window. The returned slice is a copy and cannot mutate the bus.
func (b *EvidenceBus) Recent(limit int) []RecordedEvidence {
	if b == nil || limit <= 0 {
		return []RecordedEvidence{}
	}
	b.mu.RLock()
	defer b.mu.RUnlock()

	start := 0
	if len(b.entries) > limit {
		start = len(b.entries) - limit
	}
	out := make([]RecordedEvidence, len(b.entries)-start)
	copy(out, b.entries[start:])
	return out
}

// Snapshot builds a deterministic quality snapshot from the current bounded
// journal. It copies under the read lock and performs classification outside it.
func (b *EvidenceBus) Snapshot(now time.Time) Snapshot {
	if b == nil {
		return BuildSnapshot(now, nil)
	}
	b.mu.RLock()
	observations := make([]Observation, len(b.entries))
	for i, entry := range b.entries {
		observations[i] = entry.Observation
	}
	b.mu.RUnlock()
	return BuildSnapshot(now, observations)
}
