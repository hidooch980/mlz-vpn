package resilience

// Wave 2.2.0 operator awareness.
//
// The operator name comes from Android's TelephonyManager (or a manual
// pick / desktop guess) and is normalised locally into a canonical id.
// Nothing about the operator or the phone leaves the device: this file
// only maps a raw string to a starting profile, and the per-network
// learning in selector.go (also local) overrides these starting points
// with what actually connects on the user's real network.

import "strings"

// Operator is a canonical Iranian operator identity.
type Operator struct {
	ID      string // canonical id, e.g. "mci"; "unknown" when unrecognised
	TitleFA string // Persian display title
	Known   bool   // true when the raw name matched a known operator
}

// operatorDef is one known operator with every raw spelling we accept.
type operatorDef struct {
	id      string
	titleFA string
	aliases []string
}

var knownOperators = []operatorDef{
	{id: "mci", titleFA: "همراه اول", aliases: []string{
		"mci", "همراه اول", "IR-MCI", "43211", "Hamrah Aval",
		"Mobile Communication Company of Iran",
	}},
	{id: "irancell", titleFA: "ایرانسل", aliases: []string{
		"irancell", "ایرانسل", "MTN", "MTN Irancell", "43235",
	}},
	{id: "tci", titleFA: "مخابرات", aliases: []string{
		"tci", "مخابرات", "شرکت مخابرات ایران",
		"Telecommunication Company of Iran",
	}},
	{id: "samantel", titleFA: "سامان‌تل", aliases: []string{
		"samantel", "SamanTel", "سامان‌تل", "سامان تل",
	}},
	{id: "rightel", titleFA: "رایتل", aliases: []string{
		"rightel", "رایتل", "43220",
	}},
	{id: "shatel", titleFA: "شاتل", aliases: []string{
		"shatel", "شاتل",
	}},
	{id: "asiatech", titleFA: "آسیاتک", aliases: []string{
		"asiatech", "آسیاتک", "آسیا تک",
	}},
	{id: "mobinnet", titleFA: "مبین‌نت", aliases: []string{
		"mobinnet", "MobinNet", "مبین‌نت", "مبین نت",
	}},
}

// operatorKey folds a raw operator string into a comparison key:
// case-insensitive, and spaces, hyphens, underscores and the Persian
// zero-width non-joiner (نیم‌فاصله) are all dropped, so «سامان‌تل»,
// «سامان تل» and "Saman-Tel" land on the same key. Arabic ي/ك fold to
// Persian ی/ک and Persian/Arabic digits fold to ASCII so an MCC-MNC
// typed as ۴۳۲۱۱ still matches 43211.
func operatorKey(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		switch {
		case r >= '۰' && r <= '۹': // Persian digits
			r = '0' + (r - '۰')
		case r >= '٠' && r <= '٩': // Arabic-Indic digits
			r = '0' + (r - '٠')
		case r == 'ي':
			r = 'ی'
		case r == 'ك':
			r = 'ک'
		case r == 'ة':
			r = 'ه'
		}
		switch r {
		case ' ', '\t', '\n', '\r', '-', '_', '.', '/', '\u200c', '\u00a0', 'ـ':
			continue
		}
		b.WriteRune(r)
	}
	return strings.ToLower(b.String())
}

var operatorByKey = func() map[string]operatorDef {
	m := make(map[string]operatorDef, len(knownOperators)*4)
	for _, def := range knownOperators {
		for _, alias := range def.aliases {
			m[operatorKey(alias)] = def
		}
	}
	return m
}()

// NormalizeOperator maps a raw operator name (TelephonyManager network
// operator name, MCC-MNC code, or any other source) to its canonical
// Operator. Empty or unrecognised input yields ID "unknown", the raw
// name trimmed as the title («نامشخص» when empty), and Known=false.
func NormalizeOperator(raw string) Operator {
	trimmed := strings.TrimSpace(raw)
	if trimmed != "" {
		if def, ok := operatorByKey[operatorKey(trimmed)]; ok {
			return Operator{ID: def.id, TitleFA: def.titleFA, Known: true}
		}
	}
	title := trimmed
	if title == "" {
		title = "نامشخص"
	}
	return Operator{ID: "unknown", TitleFA: title, Known: false}
}

// OperatorProfile is the wave 2.2.0 starting profile for one operator.
//
// Honesty note: these are starting defaults, not measurements. Nobody
// has benchmarked every protocol family on every Iranian operator for
// this app; the biases below encode the widely observed shape of these
// networks (TLS-shaped transports survive mobile DPI better than raw
// UDP, TCI throttles/blocks UDP hardest, fixed-line ISPs pass UDP more
// reliably). The local learning store records what actually connects
// on the user's network and its bonuses are applied on top of — and
// eventually outweigh — these starting values.
type OperatorProfile struct {
	OperatorID string
	TitleFA    string
	SummaryFA  string
	// FamilyBonus is the starting ranking adjustment per protocol
	// family, keyed by the probe.ProtocolFamily names ("reality",
	// "shadowtls", "xhttp", "hysteria2", "tuic", "wireguard", ...).
	// Every value is within [-0.15, 0.15]; unlisted families get 0.
	FamilyBonus map[string]float64
	// FragmentTLS fragments the TLS ClientHello on plain-TLS nodes.
	FragmentTLS bool
	// RotateUTLS rotates the uTLS fingerprint per connection.
	RotateUTLS bool
	// PreferDoQ prefers DNS-over-QUIC; only set where UDP is
	// comparatively trustworthy (fixed-line ISPs), never on the
	// mobile networks where UDP is the first thing filtered.
	PreferDoQ bool
	// AttemptTimeoutScale multiplies the per-attempt connect timeout,
	// within [0.8, 1.5]: slower, more filtered networks get longer.
	AttemptTimeoutScale float64
	// RetryBackoffBaseMS is the base retry backoff in milliseconds,
	// within [300, 1500].
	RetryBackoffBaseMS int
}

// operatorProfiles holds the starting profile per canonical operator id.
var operatorProfiles = map[string]OperatorProfile{
	"mci": {
		OperatorID: "mci", TitleFA: "همراه اول",
		SummaryFA: "شبکه موبایل با فیلترینگ سنگین روی SNI و UDP؛ Reality و ShadowTLS در اولویت‌اند و تکه‌تکه‌سازی TLS روشن است.",
		FamilyBonus: map[string]float64{
			"reality": 0.12, "shadowtls": 0.10, "xhttp": 0.08,
			"trojan": -0.02, "hysteria2": -0.06, "tuic": -0.06, "wireguard": -0.10,
		},
		FragmentTLS: true, RotateUTLS: true, PreferDoQ: false,
		AttemptTimeoutScale: 1.25, RetryBackoffBaseMS: 800,
	},
	"irancell": {
		OperatorID: "irancell", TitleFA: "ایرانسل",
		SummaryFA: "شبکه موبایل؛ Reality و ShadowTLS در اولویت‌اند و UDP با احتیاط امتحان می‌شود.",
		FamilyBonus: map[string]float64{
			"reality": 0.10, "shadowtls": 0.08, "xhttp": 0.06,
			"hysteria2": -0.02, "tuic": -0.02, "wireguard": -0.08,
		},
		FragmentTLS: true, RotateUTLS: true, PreferDoQ: false,
		AttemptTimeoutScale: 1.1, RetryBackoffBaseMS: 600,
	},
	"tci": {
		OperatorID: "tci", TitleFA: "مخابرات",
		SummaryFA: "سخت‌گیرترین شبکه روی UDP؛ Reality و ShadowTLS در اولویت‌اند، تکه‌تکه‌سازی TLS و چرخش uTLS روشن و مهلت هر تلاش طولانی‌تر است.",
		FamilyBonus: map[string]float64{
			"reality": 0.12, "shadowtls": 0.12, "xhttp": 0.08,
			"trojan": -0.04, "shadowsocks": -0.02,
			"hysteria2": -0.12, "tuic": -0.12, "wireguard": -0.15,
		},
		FragmentTLS: true, RotateUTLS: true, PreferDoQ: false,
		AttemptTimeoutScale: 1.4, RetryBackoffBaseMS: 1000,
	},
	"samantel": {
		OperatorID: "samantel", TitleFA: "سامان‌تل",
		SummaryFA: "شبکه موبایل؛ Reality و ShadowTLS در اولویت‌اند و UDP محتاطانه‌تر امتحان می‌شود.",
		FamilyBonus: map[string]float64{
			"reality": 0.10, "shadowtls": 0.08, "xhttp": 0.06,
			"hysteria2": -0.04, "tuic": -0.04, "wireguard": -0.08,
		},
		FragmentTLS: true, RotateUTLS: true, PreferDoQ: false,
		AttemptTimeoutScale: 1.2, RetryBackoffBaseMS: 700,
	},
	"rightel": {
		OperatorID: "rightel", TitleFA: "رایتل",
		SummaryFA: "شبکه موبایل؛ Reality و ShadowTLS در اولویت‌اند و چرخش uTLS روشن است.",
		FamilyBonus: map[string]float64{
			"reality": 0.10, "shadowtls": 0.08, "xhttp": 0.06,
			"hysteria2": -0.03, "tuic": -0.03, "wireguard": -0.08,
		},
		FragmentTLS: false, RotateUTLS: true, PreferDoQ: false,
		AttemptTimeoutScale: 1.15, RetryBackoffBaseMS: 700,
	},
	"shatel": {
		OperatorID: "shatel", TitleFA: "شاتل",
		SummaryFA: "اینترنت ثابت؛ UDP معمولاً قابل اعتمادتر است، پس Hysteria2 و DoQ هم شانس بیشتری می‌گیرند.",
		FamilyBonus: map[string]float64{
			"reality": 0.08, "shadowtls": 0.06, "xhttp": 0.06,
			"hysteria2": 0.04, "tuic": 0.03, "wireguard": -0.04,
		},
		FragmentTLS: false, RotateUTLS: true, PreferDoQ: true,
		AttemptTimeoutScale: 0.95, RetryBackoffBaseMS: 500,
	},
	"asiatech": {
		OperatorID: "asiatech", TitleFA: "آسیاتک",
		SummaryFA: "اینترنت ثابت؛ UDP معمولاً قابل اعتمادتر است، پس Hysteria2 و DoQ هم شانس بیشتری می‌گیرند.",
		FamilyBonus: map[string]float64{
			"reality": 0.08, "shadowtls": 0.06, "xhttp": 0.06,
			"hysteria2": 0.03, "tuic": 0.03, "wireguard": -0.04,
		},
		FragmentTLS: false, RotateUTLS: true, PreferDoQ: true,
		AttemptTimeoutScale: 1.0, RetryBackoffBaseMS: 500,
	},
	"mobinnet": {
		OperatorID: "mobinnet", TitleFA: "مبین‌نت",
		SummaryFA: "اینترنت بی‌سیم ثابت؛ Reality و ShadowTLS در اولویت‌اند و تکه‌تکه‌سازی TLS روشن است.",
		FamilyBonus: map[string]float64{
			"reality": 0.10, "shadowtls": 0.08, "xhttp": 0.06,
			"hysteria2": -0.05, "tuic": -0.05, "wireguard": -0.08,
		},
		FragmentTLS: true, RotateUTLS: true, PreferDoQ: false,
		AttemptTimeoutScale: 1.2, RetryBackoffBaseMS: 700,
	},
}

// unknownOperatorProfile is the safe default: fully neutral ranking (an
// unrecognised operator must not silently change desktop/unknown-network
// behaviour), no fragmentation/rotation/DoQ forced on, neutral timing.
// Local learning takes over from here.
var unknownOperatorProfile = OperatorProfile{
	OperatorID: "unknown", TitleFA: "نامشخص",
	SummaryFA:   "اپراتور شناخته نشد؛ با تنظیمات امن پیش‌فرض شروع می‌شود و یادگیری محلی روی همین شبکه آن را دقیق می‌کند.",
	FamilyBonus: map[string]float64{},
	FragmentTLS: false, RotateUTLS: false, PreferDoQ: false,
	AttemptTimeoutScale: 1.0, RetryBackoffBaseMS: 600,
}

// ProfileForOperator returns the starting profile for a canonical
// operator id (a raw name is normalised first, so "IR-MCI" works too).
// Unknown ids get the safe unknown default. The returned FamilyBonus
// map is a fresh copy the caller may mutate.
func ProfileForOperator(id string) OperatorProfile {
	profile := unknownOperatorProfile
	if op := NormalizeOperator(id); op.Known {
		profile = operatorProfiles[op.ID]
	}
	bonus := make(map[string]float64, len(profile.FamilyBonus))
	for family, v := range profile.FamilyBonus {
		bonus[family] = v
	}
	profile.FamilyBonus = bonus
	return profile
}
