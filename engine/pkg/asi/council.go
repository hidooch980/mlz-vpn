package asi

// DecisionCode is a stable, machine-readable recommendation. It is not an
// executable command and must never be passed directly to the VPN controller.
type DecisionCode string

const (
	DecisionObserve       DecisionCode = "OBSERVE"
	DecisionNoAction      DecisionCode = "NO_ACTION"
	DecisionInvestigate   DecisionCode = "INVESTIGATE"
	DecisionDataUntrusted DecisionCode = "DATA_UNTRUSTED"
)

// Decision is a deterministic, recommendation-only council result.
type Decision struct {
	Code       DecisionCode   `json:"code"`
	Reasons    []string       `json:"reasons"`
	Confidence string         `json:"confidence"`
	RequiresHumanApproval bool `json:"requires_human_approval"`
}

// EvaluateEvidence never executes actions. Missing, stale, or conflicted
// evidence cannot authorize recovery; only high-level observations are emitted.
func EvaluateEvidence(snapshot Snapshot) Decision {
	d := Decision{Code: DecisionObserve, Confidence: "low", RequiresHumanApproval: true}
	untrusted := false
	for _, kind := range []ObservationKind{
		ObservationVPNState, ObservationTransportState, ObservationDNSState,
		ObservationRouteState, ObservationLatencyMS,
	} {
		ev, ok := snapshot.Evidence[kind]
		if !ok || ev.Quality == QualityMissing || ev.Quality == QualityStale || ev.Quality == QualityConflicted {
			untrusted = true
			d.Reasons = append(d.Reasons, string(kind)+": "+qualityReason(ev.Quality, ok))
		}
	}
	if untrusted {
		d.Code = DecisionDataUntrusted
		return d
	}

	vpn := snapshot.Evidence[ObservationVPNState].Observation.State
	transport := snapshot.Evidence[ObservationTransportState].Observation.State
	if vpn == StateDown || transport == StateDown {
		d.Code = DecisionInvestigate
		d.Confidence = "medium"
		d.Reasons = append(d.Reasons, "vpn_or_transport_down")
		return d
	}
	if vpn == StateUp && transport == StateUp {
		d.Code = DecisionNoAction
		d.Confidence = "medium"
		d.RequiresHumanApproval = false
		d.Reasons = append(d.Reasons, "vpn_and_transport_report_up")
		return d
	}
	d.Reasons = append(d.Reasons, "insufficient_positive_state")
	return d
}

func qualityReason(q Quality, present bool) string {
	if !present {
		return "missing"
	}
	switch q {
	case QualityMissing:
		return "missing"
	case QualityStale:
		return "stale"
	case QualityConflicted:
		return "conflicted"
	default:
		return "untrusted"
	}
}
