package asi

import (
	"time"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// CaptureRuntimeSnapshot converts already-known orchestrator state into bounded
// evidence. It performs no probes, reads no OS state, and never changes the VPN.
func CaptureRuntimeSnapshot(now time.Time, state model.ConnectionState, _ model.CoreKind, latencyMS int, ttl time.Duration) Snapshot {
	if ttl <= 0 || ttl > 5*time.Minute {
		ttl = time.Minute
	}
	observedAt := now
	expiresAt := now.Add(ttl)
	observations := make([]Observation, 0, 3)

	vpnState := StateUnknown
	switch state {
	case model.StateConnected:
		vpnState = StateUp
	case model.StateDisconnected, model.StateError:
		vpnState = StateDown
	case model.StateConnecting, model.StateHealing:
		vpnState = StateUnknown
	}
	observations = append(observations, Observation{
		Kind: ObservationVPNState, State: vpnState, Source: "orchestrator.runtime",
		ObservedAt: observedAt, ExpiresAt: expiresAt,
	})

	// A selected core and a connected orchestrator state do not prove that
	// the underlying transport is independently healthy. Keep this evidence
	// unknown until a dedicated, read-only transport observer is wired in.
	observations = append(observations, Observation{
		Kind: ObservationTransportState, State: StateUnknown, Source: "orchestrator.runtime",
		ObservedAt: observedAt, ExpiresAt: expiresAt,
	})

	if latencyMS >= 0 && latencyMS <= 600000 {
		observations = append(observations, Observation{
			Kind: ObservationLatencyMS, State: StateMeasured, Value: int64(latencyMS),
			HasValue: true, Source: "orchestrator.stats",
			ObservedAt: observedAt, ExpiresAt: expiresAt,
		})
	}
	return BuildSnapshot(now, observations)
}
