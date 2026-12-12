package asi

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func busObservation(now time.Time, source string) Observation {
	return Observation{
		Kind: ObservationDNSState, State: StateUp, Source: source,
		ObservedAt: now.Add(-time.Second), ExpiresAt: now.Add(time.Minute),
	}
}

func TestNewEvidenceBusRejectsInvalidCapacity(t *testing.T) {
	for _, capacity := range []int{0, -1, maxEvidenceBusCapacity + 1} {
		if _, err := NewEvidenceBus(capacity); !errors.Is(err, ErrInvalidEvidenceBusCapacity) {
			t.Fatalf("capacity %d: error = %v", capacity, err)
		}
	}
}

func TestEvidenceBusEvictsOldestAndPreservesOrder(t *testing.T) {
	now := time.Now()
	bus, err := NewEvidenceBus(2)
	if err != nil { t.Fatal(err) }
	for i, source := range []string{"probe.one", "probe.two", "probe.three"} {
		seq, appendErr := bus.Append(busObservation(now, source))
		if appendErr != nil { t.Fatal(appendErr) }
		if seq != uint64(i+1) { t.Fatalf("sequence = %d, want %d", seq, i+1) }
	}
	got := bus.Recent(10)
	if len(got) != 2 || got[0].Sequence != 2 || got[1].Sequence != 3 {
		t.Fatalf("unexpected retained records: %#v", got)
	}
	if got[0].Observation.Source != "probe.two" || got[1].Observation.Source != "probe.three" {
		t.Fatalf("unexpected order: %#v", got)
	}
}

func TestEvidenceBusRejectsInvalidObservation(t *testing.T) {
	bus, err := NewEvidenceBus(2)
	if err != nil { t.Fatal(err) }
	observation := busObservation(time.Now(), "bad source with spaces")
	if _, err := bus.Append(observation); err == nil {
		t.Fatal("invalid observation unexpectedly appended")
	}
	if got := bus.Recent(2); len(got) != 0 {
		t.Fatalf("invalid record was retained: %#v", got)
	}
}

func TestEvidenceBusRecentReturnsCopyAndHonorsLimit(t *testing.T) {
	now := time.Now()
	bus, _ := NewEvidenceBus(3)
	for _, source := range []string{"probe.one", "probe.two"} {
		if _, err := bus.Append(busObservation(now, source)); err != nil { t.Fatal(err) }
	}
	got := bus.Recent(1)
	if len(got) != 1 || got[0].Observation.Source != "probe.two" {
		t.Fatalf("unexpected recent window: %#v", got)
	}
	got[0].Observation.Source = "tampered"
	if bus.Recent(2)[1].Observation.Source != "probe.two" {
		t.Fatal("caller mutated internal bus state")
	}
}

func TestEvidenceBusSnapshotUsesRetainedEvidence(t *testing.T) {
	now := time.Now()
	bus, _ := NewEvidenceBus(2)
	if _, err := bus.Append(busObservation(now, "probe.dns")); err != nil { t.Fatal(err) }
	snapshot := bus.Snapshot(now)
	if snapshot.Evidence[ObservationDNSState].Quality != QualityValid {
		t.Fatalf("DNS evidence = %#v", snapshot.Evidence[ObservationDNSState])
	}
	if snapshot.Evidence[ObservationVPNState].Quality != QualityMissing {
		t.Fatal("VPN evidence should remain missing")
	}
}

func TestEvidenceBusConcurrentAppendAndRead(t *testing.T) {
	now := time.Now()
	bus, err := NewEvidenceBus(64)
	if err != nil { t.Fatal(err) }

	const writers, each = 8, 100
	var wg sync.WaitGroup
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < each; i++ {
				source := "worker." + string(rune('A'+worker))
				if _, appendErr := bus.Append(busObservation(now, source)); appendErr != nil {
					t.Errorf("append: %v", appendErr)
					return
				}
				_ = bus.Recent(16)
				_ = bus.Snapshot(now)
			}
		}(w)
	}
	wg.Wait()
	got := bus.Recent(1000)
	if len(got) != 64 { t.Fatalf("retained %d records, want 64", len(got)) }
	for i := 1; i < len(got); i++ {
		if got[i].Sequence <= got[i-1].Sequence {
			t.Fatalf("sequence order is not strictly increasing: %#v", got)
		}
	}
}

func TestEvidenceBusNilReceiverIsSafe(t *testing.T) {
	var bus *EvidenceBus
	if _, err := bus.Append(busObservation(time.Now(), "probe.dns")); !errors.Is(err, ErrNilEvidenceBus) {
		t.Fatalf("Append error = %v, want ErrNilEvidenceBus", err)
	}
	if got := bus.Recent(10); len(got) != 0 {
		t.Fatalf("Recent on nil bus = %#v, want empty", got)
	}
	snapshot := bus.Snapshot(time.Now())
	if snapshot.Evidence[ObservationDNSState].Quality != QualityMissing {
		t.Fatalf("nil-bus snapshot should contain missing evidence: %#v", snapshot)
	}
}

func TestEvidenceBusSequenceDoesNotWrap(t *testing.T) {
	bus, err := NewEvidenceBus(2)
	if err != nil {
		t.Fatal(err)
	}
	bus.next = ^uint64(0)
	if seq, appendErr := bus.Append(busObservation(time.Now(), "probe.dns")); !errors.Is(appendErr, ErrEvidenceSequenceExhausted) {
		t.Fatalf("Append sequence = %d, error = %v, want ErrEvidenceSequenceExhausted", seq, appendErr)
	}
	if got := bus.Recent(2); len(got) != 0 {
		t.Fatalf("record appended after sequence exhaustion: %#v", got)
	}
}
