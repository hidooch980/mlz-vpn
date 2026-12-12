package asi

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func registryObservation(now time.Time, source string, state ObservationState, ttl time.Duration) Observation {
	return Observation{
		Kind: ObservationDNSState, State: state, Source: source,
		ObservedAt: now, ExpiresAt: now.Add(ttl),
	}
}

func TestEvidenceRegistryRefreshReplacesSameSource(t *testing.T) {
	now := time.Now()
	registry := NewEvidenceRegistry()
	first := registryObservation(now, "dns.system", StateUp, time.Minute)
	if err := registry.Upsert(first); err != nil { t.Fatal(err) }
	second := registryObservation(now.Add(time.Second), "dns.system", StateUp, time.Minute)
	if err := registry.Upsert(second); err != nil { t.Fatal(err) }

	snapshot := registry.Snapshot(now.Add(2 * time.Second))
	got := snapshot.Evidence[ObservationDNSState]
	if got.Quality != QualityValid || !got.Observation.ObservedAt.Equal(second.ObservedAt) {
		t.Fatalf("refresh did not replace prior source value: %#v", got)
	}
}

func TestEvidenceRegistryIndependentAgreementIsNotConflict(t *testing.T) {
	now := time.Now()
	registry := NewEvidenceRegistry()
	for _, observation := range []Observation{
		registryObservation(now, "dns.system", StateUp, time.Minute),
		registryObservation(now.Add(time.Second), "dns.app", StateUp, time.Minute),
	} {
		if err := registry.Upsert(observation); err != nil { t.Fatal(err) }
	}
	if got := registry.Snapshot(now.Add(2*time.Second)).Evidence[ObservationDNSState].Quality; got != QualityValid {
		t.Fatalf("agreeing sources quality = %q, want VALID", got)
	}
}

func TestEvidenceRegistryIndependentDisagreementIsConflict(t *testing.T) {
	now := time.Now()
	registry := NewEvidenceRegistry()
	for _, observation := range []Observation{
		registryObservation(now, "dns.system", StateUp, time.Minute),
		registryObservation(now.Add(time.Second), "dns.app", StateDown, time.Minute),
	} {
		if err := registry.Upsert(observation); err != nil { t.Fatal(err) }
	}
	if got := registry.Snapshot(now.Add(2*time.Second)).Evidence[ObservationDNSState].Quality; got != QualityConflicted {
		t.Fatalf("disagreeing sources quality = %q, want CONFLICTED", got)
	}
}

func TestEvidenceRegistryIgnoresExpiredDisagreementWhenFreshValueExists(t *testing.T) {
	now := time.Now()
	registry := NewEvidenceRegistry()
	if err := registry.Upsert(registryObservation(now.Add(-time.Minute), "dns.old", StateDown, time.Second)); err != nil { t.Fatal(err) }
	if err := registry.Upsert(registryObservation(now, "dns.current", StateUp, time.Minute)); err != nil { t.Fatal(err) }

	got := registry.Snapshot(now.Add(time.Second)).Evidence[ObservationDNSState]
	if got.Quality != QualityValid || got.Observation.State != StateUp {
		t.Fatalf("expired source affected fresh evidence: %#v", got)
	}
}

func TestEvidenceRegistryAllExpiredIsStale(t *testing.T) {
	now := time.Now()
	registry := NewEvidenceRegistry()
	if err := registry.Upsert(registryObservation(now.Add(-time.Minute), "dns.system", StateUp, time.Second)); err != nil { t.Fatal(err) }
	if got := registry.Snapshot(now).Evidence[ObservationDNSState].Quality; got != QualityStale {
		t.Fatalf("expired evidence quality = %q, want STALE", got)
	}
}

func TestEvidenceRegistryRejectsOlderSourceValue(t *testing.T) {
	now := time.Now()
	registry := NewEvidenceRegistry()
	if err := registry.Upsert(registryObservation(now, "dns.system", StateUp, time.Minute)); err != nil { t.Fatal(err) }
	err := registry.Upsert(registryObservation(now.Add(-time.Second), "dns.system", StateDown, time.Minute))
	if !errors.Is(err, ErrObservationOlderThanLatest) {
		t.Fatalf("older observation error = %v", err)
	}
}

func TestEvidenceRegistryBoundsSourcesPerKind(t *testing.T) {
	now := time.Now()
	registry := NewEvidenceRegistry()
	for i := 0; i < maxEvidenceSourcesPerKind; i++ {
		source := "dns.source-" + string(rune('A'+i%26)) + "-" + string(rune('a'+i/26))
		if err := registry.Upsert(registryObservation(now, source, StateUp, time.Minute)); err != nil { t.Fatal(err) }
	}
	if err := registry.Upsert(registryObservation(now, "dns.extra", StateUp, time.Minute)); !errors.Is(err, ErrEvidenceSourceLimit) {
		t.Fatalf("source limit error = %v", err)
	}
}

func TestEvidenceRegistryNilReceiverIsSafe(t *testing.T) {
	var registry *EvidenceRegistry
	if err := registry.Upsert(registryObservation(time.Now(), "dns.system", StateUp, time.Minute)); !errors.Is(err, ErrNilEvidenceRegistry) {
		t.Fatalf("nil Upsert error = %v", err)
	}
	if got := registry.Snapshot(time.Now()).Evidence[ObservationDNSState].Quality; got != QualityMissing {
		t.Fatalf("nil registry quality = %q, want MISSING", got)
	}
}

func TestEvidenceRegistryConcurrentUpsertAndSnapshotStress(t *testing.T) {
	now := time.Now()
	registry := NewEvidenceRegistry()
	// Seed every source before concurrent readers start so an initial empty
	// registry is not mistaken for a concurrency failure.
	for worker := 0; worker < 12; worker++ {
		source := "dns.stress-" + string(rune('A'+worker))
		if err := registry.Upsert(registryObservation(now, source, StateUp, time.Hour)); err != nil {
			t.Fatal(err)
		}
	}

	const writers, updates = 12, 250
	var wg sync.WaitGroup
	for worker := 0; worker < writers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			source := "dns.stress-" + string(rune('A'+worker))
			for i := 0; i < updates; i++ {
				observed := now.Add(time.Duration(i) * time.Nanosecond)
				observation := registryObservation(observed, source, StateUp, time.Hour)
				if err := registry.Upsert(observation); err != nil {
					t.Errorf("worker %d update %d: %v", worker, i, err)
					return
				}
			}
		}(worker)
	}

	for reader := 0; reader < 4; reader++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < updates; i++ {
				snapshot := registry.Snapshot(now.Add(time.Hour / 2))
				if got := snapshot.Evidence[ObservationDNSState].Quality; got != QualityValid {
					t.Errorf("snapshot quality = %q, want VALID", got)
					return
				}
			}
		}()
	}
	wg.Wait()

	got := registry.Snapshot(now.Add(time.Hour / 2)).Evidence[ObservationDNSState]
	if got.Quality != QualityValid {
		t.Fatalf("final registry quality = %q, want VALID", got.Quality)
	}
}

func TestEvidenceRegistryFutureDatedValueIsNotFresh(t *testing.T) {
	now := time.Now()
	registry := NewEvidenceRegistry()
	observation := registryObservation(now.Add(time.Minute), "dns.system", StateUp, time.Minute)
	if err := registry.Upsert(observation); err != nil { t.Fatal(err) }
	if got := registry.Snapshot(now).Evidence[ObservationDNSState].Quality; got != QualityStale {
		t.Fatalf("future-dated evidence quality = %q, want STALE", got)
	}
}

