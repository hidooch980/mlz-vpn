// Package model defines shared domain types across the MLZ VPN orchestrator,
// IPC server, mobile bindings, and Flutter UI.
package model

import "time"

// ConnectionState represents the live lifecycle state of the VPN tunnel.
type ConnectionState string

const (
	StateDisconnected ConnectionState = "disconnected"
	StateConnecting   ConnectionState = "connecting"
	StateConnected    ConnectionState = "connected"
	StateHealing      ConnectionState = "healing"
	StateError        ConnectionState = "error"
)

// TunnelMode determines how traffic is captured on the host device.
type TunnelMode string

const (
	TunnelModeTUN   TunnelMode = "tun"
	TunnelModeProxy TunnelMode = "proxy"
)

// EngineMode maps the user's drawer selection to core routing strategy.
type EngineMode string

const (
	EngineModeAuto             EngineMode = "auto"
	EngineModeSingBoxFast      EngineMode = "singbox_fast"
	EngineModeXrayAntiDPI      EngineMode = "xray_antidpi"
	EngineModeSidecarModern    EngineMode = "sidecar_modern"
	EngineModeSidecarEmergency EngineMode = "sidecar_emergency"
	EngineModeDPIDesync        EngineMode = "dpi_desync"
	EngineModeBatterySaver     EngineMode = "battery_saver"

	// Wave 1.2.0 ready-made protocol profiles. They are engine modes so the
	// existing IPC/mobile/UI selection path carries them without a second
	// settings channel; pkg/resilience maps each profile to its ordering,
	// fragmentation, multipath and fallback behaviour.
	EngineModeProfileSpeed      EngineMode = "profile_speed"
	EngineModeProfileGaming     EngineMode = "profile_gaming"
	EngineModeProfileAntiFilter EngineMode = "profile_antifilter"
	EngineModeProfileEmergency  EngineMode = "profile_emergency"

	// Wave 1.3.0 user profiles layered on the 1.2.0 protocol profiles:
	// streaming prioritises country/stability/throughput, banking sends
	// domestic banking/payment domains direct and tunnels everything else.
	// Gaming and anti-filter keep their 1.2.0 modes above.
	EngineModeProfileStreaming EngineMode = "profile_streaming"
	EngineModeProfileBanking   EngineMode = "profile_banking"
	// Competitor-gap wave: P2P/torrent profile — BitTorrent + UDP go
	// through the tunnel (DHT/uTP/trackers), UDP-capable protocols are
	// ranked first and the exit stays stable for peer connections.
	EngineModeProfileP2P EngineMode = "profile_p2p"
)

// IsProtocolProfile reports whether the mode is a wave 1.2.0 ready profile.
func (m EngineMode) IsProtocolProfile() bool {
	switch m {
	case EngineModeProfileSpeed, EngineModeProfileGaming,
		EngineModeProfileAntiFilter, EngineModeProfileEmergency,
		EngineModeProfileStreaming, EngineModeProfileBanking,
		EngineModeProfileP2P:
		return true
	}
	return false
}

// CoreKind identifies the underlying proxy or anti-censorship core.
type CoreKind string

const (
	CoreSingBox    CoreKind = "sing-box"
	CoreXray       CoreKind = "xray"
	CoreAmneziaWG  CoreKind = "amneziawg"
	CoreSpoofDPI   CoreKind = "spoofdpi"
	CoreUsque      CoreKind = "usque"
	CoreLyrebird   CoreKind = "lyrebird"
	CoreDNSTT      CoreKind = "dnstt"
	CoreCloak      CoreKind = "cloak"
	CoreByeDPI     CoreKind = "byedpi"
	CoreArti       CoreKind = "arti"
	CoreNaiveProxy CoreKind = "naiveproxy"
	CorePsiphon    CoreKind = "psiphon"
	CoreBrook      CoreKind = "brook"
	CoreTrojanGo   CoreKind = "trojan-go"
	CoreLantern    CoreKind = "lantern"
	CoreMieru      CoreKind = "mieru"
	CoreJuicity    CoreKind = "juicity"
	CoreGost       CoreKind = "gost"
	CoreWSTunnel   CoreKind = "wstunnel"
	CoreChisel     CoreKind = "chisel"
	CoreKcptun     CoreKind = "kcptun"
	CoreUDP2Raw    CoreKind = "udp2raw"
	CoreGoodbyeDPI CoreKind = "goodbyedpi"
	CoreZapret     CoreKind = "zapret"

	// Wave 1.2.0 protocol-wave sidecars. ShadowTLS/AnyTLS/Naive run inside
	// sing-box (protocol field distinguishes them); these kinds name the
	// transports that need their own process or registrar/server.
	CoreMASQUE     CoreKind = "masque"
	CoreSlipstream CoreKind = "slipstream"
	CoreWebTunnel  CoreKind = "webtunnel"
	CoreSnowflake  CoreKind = "snowflake"
	CoreConjure    CoreKind = "conjure"

	// Emergency fallback transports (see package fallback).
	CoreWARP CoreKind = "warp"
	CoreTor  CoreKind = "tor"
)

// CountryPreference specifies automatic selection or a target ISO 3166-1 alpha-2 code.
type CountryPreference struct {
	Auto bool   `json:"auto"`
	Code string `json:"code,omitempty"`
}

// Node represents a parsed proxy endpoint from the signed 5-minute feed.
type Node struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Engine    CoreKind          `json:"engine"`
	Protocol  string            `json:"protocol"`
	Address   string            `json:"address"`
	Port      int               `json:"port"`
	Region    string            `json:"region"`
	Tags      []string          `json:"tags,omitempty"`
	Weight    float64           `json:"weight"`
	RawURI    string            `json:"raw_uri,omitempty"`
	Params    map[string]string `json:"params,omitempty"`
	RealDelay int               `json:"real_delay_ms,omitempty"`
	Score     float64           `json:"score,omitempty"`
	// Personal marks a wave 1.3.0 user-supplied server (own config or
	// subscription). It is never part of the signed public feed and its
	// credentials must never be logged or published.
	Personal bool `json:"personal,omitempty"`
	// Dedicated marks a wave 2.0.0 MLZ-operated server from the signed
	// feed (adapter-ready: no such server exists yet, so no feed entry
	// carries it today). Dedicated nodes get a bounded ranking priority
	// and an honest «سرور اختصاصی MLZ» label; they still must pass the
	// same probe/health checks as public nodes.
	Dedicated bool `json:"dedicated,omitempty"`
	// Source/SourceTier record which upstream collector a feed candidate
	// came from (wave 2.5.0 source-diversity caps in the feed pipeline).
	// Never serialized: the signed feed and the selected-node artifact
	// must not carry collector attribution, and clients never see it.
	Source     string `json:"-"`
	SourceTier string `json:"-"`
	// SourceCountry is the country a per-country source file claims
	// (e.g. a Turkey.txt / configs/ae file). It is only a candidate-pool
	// priority hint: published region always comes from the measured
	// exit geo, never from this label. Never serialized.
	SourceCountry string `json:"-"`
}

// FeedNode is the compact server entry distributed in signed feed.v1.json bundles.
type FeedNode struct {
	ID        string   `json:"id"`
	Engine    CoreKind `json:"engine"`
	Protocol  string   `json:"protocol"`
	Region    string   `json:"region"`
	Tags      []string `json:"tags,omitempty"`
	Weight    float64  `json:"weight"`
	ConfigURI string   `json:"config_uri"`
	// Dedicated (wave 2.0.0) marks an MLZ-operated server. omitempty
	// keeps the canonical signed form of existing feeds byte-identical,
	// so already-published feeds keep verifying.
	Dedicated bool `json:"dedicated,omitempty"`
	// Source/SourceTier record which upstream collector a feed candidate
	// came from (wave 2.5.0 source-diversity caps in the feed pipeline).
	// Never serialized: the signed feed and the selected-node artifact
	// must not carry collector attribution, and clients never see it.
	Source     string `json:"-"`
	SourceTier string `json:"-"`
}

// FeedPayload is the Ed25519-signed 5-minute server configuration bundle.
type FeedPayload struct {
	Schema      string     `json:"schema"`
	Sequence    int64      `json:"sequence"`
	GeneratedAt time.Time  `json:"generated_at"`
	TTLSeconds  int        `json:"ttl_seconds"`
	Mirrors     []string   `json:"mirrors,omitempty"`
	Nodes       []FeedNode `json:"nodes"`
	Signature   string     `json:"signature"`
}

// IPTestResult is returned when the user clicks the IP rectangle to test connectivity.
type IPTestResult struct {
	PublicIP     string `json:"public_ip"`
	CountryCode  string `json:"country_code"`
	CountryName  string `json:"country_name_fa"`
	RealDelayMS  int    `json:"real_delay_ms"`
	DNSProtected bool   `json:"dns_protected"`
	IranDirectOK bool   `json:"iran_direct_ok"`
	TestedAt     int64  `json:"tested_at"`
}

// TrafficStats holds instantaneous throughput and cumulative session usage.
type TrafficStats struct {
	UploadBPS     int64 `json:"upload_bps"`
	DownloadBPS   int64 `json:"download_bps"`
	UploadTotal   int64 `json:"upload_total_bytes"`
	DownloadTotal int64 `json:"download_total_bytes"`
	RealDelayMS   int   `json:"real_delay_ms"`
}

// DiagnosticStep represents one automated check in the smart diagnostic pipeline.
type DiagnosticStep struct {
	ID          string `json:"id"`
	TitleFA     string `json:"title_fa"`
	Status      string `json:"status"`             // pending | ok | info | fixed | failed
	Severity    string `json:"severity,omitempty"` // ok | info | warning | critical
	DetailFA    string `json:"detail_fa"`
	AutoApplied bool   `json:"auto_applied"`
	CanAutoFix  bool   `json:"can_auto_fix,omitempty"`
	FixLabelFA  string `json:"fix_label_fa,omitempty"`
}

// DiagnosticsReport summarizes the full smart diagnostic run and remediation.
type DiagnosticsReport struct {
	Timestamp     int64            `json:"timestamp"`
	SummaryFA     string           `json:"summary_fa"`
	HeadlineFA    string           `json:"headline_fa,omitempty"`
	HealthScore   int              `json:"health_score"`
	HealthLabelFA string           `json:"health_label_fa,omitempty"`
	AutoHealed    bool             `json:"auto_healed"`
	AutoFixCount  int              `json:"auto_fix_count"`
	NeedsAction   bool             `json:"needs_action"`
	Steps         []DiagnosticStep `json:"steps"`
}
