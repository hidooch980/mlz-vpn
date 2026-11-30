// Package resilience keeps MLZ VPN usable under Iran's shifting filtering
// regimes. It classifies the current network (open, heavy DPI, UDP blocked,
// whitelist-only, national-intranet-only), scans Cloudflare for clean edge IPs,
// orders candidate servers by what can survive the detected mode, and runs a
// supervisor that re-detects, fails over, and climbs back without user input.
package resilience

import "time"

// Mode is the coarse filtering regime the device is currently behind.
type Mode string

const (
	// ModeUnknown means detection has not run yet or the device is offline.
	ModeUnknown Mode = "unknown"
	// ModeOpen: foreign TLS works with any SNI and UDP/QUIC passes.
	ModeOpen Mode = "open"
	// ModeUDPBlocked: TCP/TLS abroad works, but UDP/QUIC is dropped or throttled.
	ModeUDPBlocked Mode = "udp_blocked"
	// ModeHeavyDPI: international is reachable, but SNI filtering and/or DNS
	// poisoning are active (classic Iranian filtering, possibly with UDP blocked).
	ModeHeavyDPI Mode = "heavy_dpi"
	// ModeWhitelist: generic foreign hosts fail, only some CDN edges answer.
	ModeWhitelist Mode = "whitelist"
	// ModeIntranet: only the national information network (domestic hosts) works.
	ModeIntranet Mode = "intranet"
)

// Severity orders modes from least to most restrictive. Used for escalation
// (failover) and climb-back decisions.
func (m Mode) Severity() int {
	switch m {
	case ModeOpen:
		return 0
	case ModeUDPBlocked:
		return 1
	case ModeHeavyDPI:
		return 2
	case ModeWhitelist:
		return 3
	case ModeIntranet:
		return 4
	default:
		return 2 // unknown behaves like heavy DPI: safe for Iran by default
	}
}

// Escalate returns the next more restrictive mode used when the tunnel keeps
// stalling although detection said the network is less restricted.
func (m Mode) Escalate() Mode {
	switch m {
	case ModeOpen, ModeUnknown:
		return ModeHeavyDPI
	case ModeUDPBlocked:
		return ModeHeavyDPI
	case ModeHeavyDPI:
		return ModeWhitelist
	default:
		return m
	}
}

// NeedsCleanIPs reports whether Cloudflare clean-IP scanning helps in this mode.
func (m Mode) NeedsCleanIPs() bool {
	return m == ModeWhitelist || m == ModeHeavyDPI
}

// Signals are the raw probe outcomes the classifier works from.
type Signals struct {
	DomesticOK      bool // a domestic (.ir) host answered over HTTPS
	ForeignTCPOK    int  // count of foreign anycast endpoints that accepted TCP
	ForeignTCPTotal int
	ForeignTLSOK    int // count of foreign TLS handshakes with an innocuous SNI
	ForeignTLSTotal int
	BlockedSNIOK    bool // TLS with a known-filtered SNI completed on a foreign IP
	BlockedSNITried bool
	CloudflareOK    bool // TLS to a Cloudflare edge IP completed
	FastlyOK        bool // TLS to a Fastly edge IP completed
	UDPDNSOK        bool // UDP/53 to a foreign resolver answered
	QUICOK          bool // UDP/443 QUIC version negotiation answered
	DNSPoisoned     bool // system resolver returned a sinkhole/private IP for a filtered name
	DNSChecked      bool
}

// Result is the classified filtering state shown in diagnostics and fed into
// auto-connect ordering.
type Result struct {
	Mode         Mode      `json:"mode"`
	UDPBlocked   bool      `json:"udp_blocked"`
	SNIFiltering bool      `json:"sni_filtering"`
	DNSPoisoned  bool      `json:"dns_poisoned"`
	CDNReachable bool      `json:"cdn_reachable"`
	Cloudflare   bool      `json:"cloudflare_ok"`
	Fastly       bool      `json:"fastly_ok"`
	DomesticOK   bool      `json:"domestic_ok"`
	DetectedAt   time.Time `json:"detected_at"`
	TitleFA      string    `json:"title_fa"`
	AdviceFA     string    `json:"advice_fa"`
	Signals      Signals   `json:"signals"`
}

// Classify turns raw probe signals into a filtering mode. Pure and
// deterministic so it can be unit-tested with faked probes.
func Classify(s Signals) Result {
	r := Result{
		DNSPoisoned:  s.DNSChecked && s.DNSPoisoned,
		Cloudflare:   s.CloudflareOK,
		Fastly:       s.FastlyOK,
		CDNReachable: s.CloudflareOK || s.FastlyOK,
		DomesticOK:   s.DomesticOK,
		UDPBlocked:   !s.UDPDNSOK && !s.QUICOK,
		Signals:      s,
	}
	foreignGeneric := s.ForeignTLSOK > 0 || s.ForeignTCPOK > 0
	// Majority of generic foreign probes failing while a CDN edge still works is
	// the whitelist signature; a single flaky foreign host is not.
	foreignMostlyDown := (s.ForeignTLSTotal > 0 && s.ForeignTLSOK*2 < s.ForeignTLSTotal) &&
		(s.ForeignTCPTotal == 0 || s.ForeignTCPOK*2 < s.ForeignTCPTotal)
	r.SNIFiltering = s.BlockedSNITried && !s.BlockedSNIOK && s.ForeignTLSOK > 0

	switch {
	case !foreignGeneric && !r.CDNReachable && s.DomesticOK:
		r.Mode = ModeIntranet
	case !foreignGeneric && !r.CDNReachable:
		r.Mode = ModeUnknown // offline or captive: nothing answered at all
	case r.CDNReachable && (foreignMostlyDown || !foreignGeneric):
		r.Mode = ModeWhitelist
	case r.SNIFiltering || r.DNSPoisoned:
		r.Mode = ModeHeavyDPI
	case r.UDPBlocked:
		r.Mode = ModeUDPBlocked
	default:
		r.Mode = ModeOpen
	}
	r.TitleFA, r.AdviceFA = describe(r)
	return r
}
