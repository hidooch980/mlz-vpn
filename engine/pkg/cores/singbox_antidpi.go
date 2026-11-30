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
