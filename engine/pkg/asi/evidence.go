// Package asi provides deterministic, read-only foundations for the MLZ VPN
// adaptive multi-agent control plane. It does not own or mutate the VPN tunnel.
package asi

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ObservationKind identifies a bounded, non-secret network fact.
type ObservationKind string

const (
	ObservationVPNState       ObservationKind = "vpn_state"
	ObservationDNSState       ObservationKind = "dns_state"
	ObservationTransportState ObservationKind = "transport_state"
	ObservationRouteState     ObservationKind = "route_state"
	ObservationLatencyMS      ObservationKind = "latency_ms"
)

// ObservationState is a normalized result, never free-form diagnostic text.
type ObservationState string

const (
	StateUp       ObservationState = "up"
	StateDown     ObservationState = "down"
	StateUnknown  ObservationState = "unknown"
	StateMeasured ObservationState = "measured"
)

// Quality describes whether an observation is safe to use in a decision.
type Quality string

const (
	QualityValid      Quality = "VALID"
	QualityStale      Quality = "STALE"
	QualityMissing    Quality = "MISSING"
	QualityConflicted Quality = "CONFLICTED"
)

// Observation contains only normalized state and an optional numeric metric.
// It deliberately has no field for credentials, raw payloads, or free-form text.
type Observation struct {
	Kind       ObservationKind  `json:"kind"`
	State      ObservationState `json:"state"`
	Value      int64            `json:"value,omitempty"`
	HasValue   bool              `json:"has_value,omitempty"`
	Source     string            `json:"source"`
	ObservedAt time.Time         `json:"observed_at"`
	ExpiresAt  time.Time         `json:"expires_at"`
}

// Evidence is an observation annotated with its freshness and quality.
type Evidence struct {
	Observation Observation `json:"observation"`
	Quality     Quality     `json:"quality"`
}

// Snapshot is a deterministic view of the latest evidence for each known kind.
type Snapshot struct {
	GeneratedAt time.Time                     `json:"generated_at"`
	Evidence    map[ObservationKind]Evidence `json:"evidence"`
}

// Validate rejects malformed observations before they enter the evidence set.
func (o Observation) Validate() error {
	switch o.Kind {
	case ObservationVPNState, ObservationDNSState, ObservationTransportState, ObservationRouteState:
		if o.State != StateUp && o.State != StateDown && o.State != StateUnknown {
			return fmt.Errorf("invalid state %q for %s", o.State, o.Kind)
		}
		if o.HasValue {
			return fmt.Errorf("numeric value is not allowed for %s", o.Kind)
		}
	case ObservationLatencyMS:
		if o.State != StateMeasured && o.State != StateUnknown {
			return fmt.Errorf("invalid state %q for %s", o.State, o.Kind)
		}
		if o.State == StateMeasured && (!o.HasValue || o.Value < 0) {
			return errors.New("measured latency must have a non-negative value")
		}
		if o.State == StateUnknown && o.HasValue {
			return errors.New("unknown latency cannot carry a value")
		}
	default:
		return fmt.Errorf("unsupported observation kind %q", o.Kind)
	}
	if o.Source == "" || len(o.Source) > 80 || strings.Trim(o.Source, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.:/") != "" {
		return errors.New("source must be a 1..80 character identifier")
	}
	if o.ObservedAt.IsZero() || o.ExpiresAt.IsZero() || !o.ExpiresAt.After(o.ObservedAt) {
		return errors.New("observation timestamps are invalid")
	}
	return nil
}

// BuildSnapshot evaluates evidence at the supplied time. Duplicate observations
// for a kind are marked CONFLICTED unless all normalized fields and timestamps
// match; this prevents silent last-write-wins behavior.
func BuildSnapshot(now time.Time, observations []Observation) Snapshot {
	out := Snapshot{GeneratedAt: now, Evidence: make(map[ObservationKind]Evidence)}
	seen := make(map[ObservationKind]Observation)
	conflicts := make(map[ObservationKind]bool)

	for _, observation := range observations {
		if observation.Validate() != nil {
			continue
		}
		if previous, ok := seen[observation.Kind]; ok {
			if !sameFact(previous, observation) {
				conflicts[observation.Kind] = true
			} else if observation.ObservedAt.After(previous.ObservedAt) ||
				(observation.ObservedAt.Equal(previous.ObservedAt) && observation.Source < previous.Source) {
				seen[observation.Kind] = observation
			}
			continue
		}
		seen[observation.Kind] = observation
	}

	for _, kind := range []ObservationKind{
		ObservationVPNState, ObservationDNSState, ObservationTransportState,
		ObservationRouteState, ObservationLatencyMS,
	} {
		observation, ok := seen[kind]
		if !ok {
			out.Evidence[kind] = Evidence{Quality: QualityMissing}
			continue
		}
		quality := QualityValid
		if conflicts[kind] {
			quality = QualityConflicted
		} else if now.Before(observation.ObservedAt) || !now.Before(observation.ExpiresAt) {
			quality = QualityStale
		}
		out.Evidence[kind] = Evidence{Observation: observation, Quality: quality}
	}
	return out
}

func sameFact(a,b Observation) bool {
	return a.Kind==b.Kind&&a.State==b.State&&a.Value==b.Value&&a.HasValue==b.HasValue
}


// MergeSnapshots combines independently sourced normalized observations and
// reclassifies quality at now. Conflicting platform/runtime facts stay CONFLICTED.
func MergeSnapshots(now time.Time, snapshots ...Snapshot) Snapshot {
	observations := make([]Observation, 0, len(snapshots)*5)
	forcedConflicts:=make(map[ObservationKind]bool)
	for _, snapshot := range snapshots {
		for _, evidence := range snapshot.Evidence {
			if evidence.Quality == QualityMissing { continue }
			if evidence.Quality == QualityConflicted { forcedConflicts[evidence.Observation.Kind]=true }
			if err := evidence.Observation.Validate(); err == nil {
				observations = append(observations, evidence.Observation)
			}
		}
	}
	sort.Slice(observations,func(i,j int)bool{
		if observations[i].Kind!=observations[j].Kind{return observations[i].Kind<observations[j].Kind}
		if observations[i].Source!=observations[j].Source{return observations[i].Source<observations[j].Source}
		if !observations[i].ObservedAt.Equal(observations[j].ObservedAt){return observations[i].ObservedAt.Before(observations[j].ObservedAt)}
		if observations[i].State!=observations[j].State{return observations[i].State<observations[j].State}
		if observations[i].Value!=observations[j].Value{return observations[i].Value<observations[j].Value}
		return !observations[i].HasValue&&observations[j].HasValue
	})
	merged:=BuildSnapshot(now,observations)
	for kind:=range forcedConflicts {
		entry,ok:=merged.Evidence[kind]
		if ok { entry.Quality=QualityConflicted; merged.Evidence[kind]=entry }
	}
	return merged
}
