package cores

// Anti-DPI and CDN-fronting helpers for both config builders
// (feat/shutdown-resilience).

import (
	"encoding/json"
	"strconv"
	"strings"
)

// applySingBoxTLSFragment enables sing-box 1.12+ TLS ClientHello fragmentation.
// Params (sing-box nodes; Xray's own "fragment" param routes to Xray):
//
//	tls_fragment=1          -> tls.fragment=true (split ClientHello across TCP segments)
//	tls_fragment_delay=500ms-> tls.fragment_fallback_delay
//	tls_record_fragment=1   -> tls.record_fragment=true (split into multiple TLS records)
//
// Verified with `sing-box check` (v1.14.4). sing-box has no TLS padding knob;
// XHTTP padding (xPaddingBytes) is applied on the Xray side instead.
func applySingBoxTLSFragment(tls map[string]any, p map[string]string) {
	if tls == nil {
		return
	}
	if _, isReality := tls["reality"]; isReality {
		return // Reality already mimics the borrowed site's handshake
	}
	if truthy(p["tls_fragment"]) {
		tls["fragment"] = true
		if d := strings.TrimSpace(p["tls_fragment_delay"]); d != "" {
			tls["fragment_fallback_delay"] = d
		}
	}
	if truthy(p["tls_record_fragment"]) {
		tls["record_fragment"] = true
	}
}

// cdnHostHeader returns the HTTP Host for CDN transports. When only an SNI is
// set (common after clean-IP substitution, where the dial address is an edge
// IP), the SNI doubles as Host so the CDN can route to the origin.
func cdnHostHeader(p map[string]string) string {
	return firstNonEmpty(p["host"], p["sni"], p["server_name"])
}

// applyWSEarlyData maps v2ray-style "ed" (early data) to sing-box ws options.
func applyWSEarlyData(tr map[string]any, p map[string]string) {
	if ed, err := strconv.Atoi(strings.TrimSpace(p["ed"])); err == nil && ed > 0 {
		tr["max_early_data"] = ed
		tr["early_data_header_name"] = "Sec-WebSocket-Protocol"
	}
}

// applyXHTTPExtra passes XHTTP "extra" JSON from share links through and maps
// x_padding to xPaddingBytes (random padding defeats length fingerprinting).
func applyXHTTPExtra(xhttp map[string]any, p map[string]string) {
	extra := map[string]any{}
	if raw := strings.TrimSpace(p["extra"]); raw != "" {
		_ = json.Unmarshal([]byte(raw), &extra)
	}
	if pad := strings.TrimSpace(firstNonEmpty(p["x_padding"], p["xpaddingbytes"])); pad != "" {
		extra["xPaddingBytes"] = pad
	}
	if len(extra) > 0 {
		xhttp["extra"] = extra
	}
}

// applyECH enables Encrypted Client Hello (wave 1.2.0) when the node asks
// for it (ech=1). With an explicit ech_config (base64 ECHConfigList from the
// feed) it is pinned; without one sing-box resolves the HTTPS record of
// ech_query_server_name (default: the SNI) over the configured DNS. ECH with
// Reality or insecure TLS is a contradiction and is rejected, not ignored:
// silently dropping ECH would expose the SNI the user asked to hide.
func applyECH(tls map[string]any, p map[string]string, security string) error {
	if !truthy(p["ech"]) && strings.TrimSpace(p["ech_config"]) == "" {
		return nil
	}
	if security == "reality" {
		return errECHConflict("reality")
	}
	if truthy(p["insecure"]) || truthy(p["allowinsecure"]) || truthy(p["skip-cert-verify"]) {
		return errECHConflict("insecure TLS")
	}
	ech := map[string]any{"enabled": true}
	if cfg := strings.TrimSpace(p["ech_config"]); cfg != "" {
		ech["config"] = []string{cfg}
	} else {
		q := firstNonEmpty(p["ech_query_server_name"], p["sni"], p["server_name"], p["host"])
		if q == "" {
			return errECHConflict("missing query server name")
		}
		ech["query_server_name"] = q
	}
	tls["ech"] = ech
	return nil
}

type echError string

func (e echError) Error() string       { return "ech cannot be combined with " + string(e) }
func errECHConflict(what string) error { return echError(what) }

// UTLSFingerprints are the uTLS ClientHello fingerprints sing-box accepts
// (option.OutboundUTLSOptions enum), in rotation order.
var UTLSFingerprints = []string{
	"chrome", "firefox", "edge", "safari", "ios", "android", "randomized",
}

// RotateUTLSFingerprint picks the fingerprint for connection number seed,
// never repeating the previous one, so consecutive connections do not share
// one TLS fingerprint a DPI can pin. Deterministic in seed for tests; the
// orchestrator feeds it a per-connect counter mixed with randomness.
func RotateUTLSFingerprint(seed uint64, previous string) string {
	fp := UTLSFingerprints[seed%uint64(len(UTLSFingerprints))]
	if fp == previous {
		fp = UTLSFingerprints[(seed+1)%uint64(len(UTLSFingerprints))]
	}
	return fp
}
