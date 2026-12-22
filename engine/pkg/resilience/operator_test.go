package resilience

import "testing"

func TestNormalizeOperatorKnownNames(t *testing.T) {
	cases := []struct {
		raw   string
		id    string
		title string
	}{
		// همراه اول / MCI
		{"همراه اول", "mci", "همراه اول"},
		{"همراه‌اول", "mci", "همراه اول"},
		{"MCI", "mci", "همراه اول"},
		{"mci", "mci", "همراه اول"},
		{"IR-MCI", "mci", "همراه اول"},
		{"ir mci", "mci", "همراه اول"},
		{"43211", "mci", "همراه اول"},
		{"۴۳۲۱۱", "mci", "همراه اول"},
		// ایرانسل / Irancell
		{"ایرانسل", "irancell", "ایرانسل"},
		{"Irancell", "irancell", "ایرانسل"},
		{"IRANCELL", "irancell", "ایرانسل"},
		{"MTN", "irancell", "ایرانسل"},
		{"MTN Irancell", "irancell", "ایرانسل"},
		{"43235", "irancell", "ایرانسل"},
		// مخابرات / TCI
		{"مخابرات", "tci", "مخابرات"},
		{"TCI", "tci", "مخابرات"},
		{"tci", "tci", "مخابرات"},
		{"Telecommunication Company of Iran", "tci", "مخابرات"},
		{"شرکت مخابرات ایران", "tci", "مخابرات"},
		// سامان‌تل / SamanTel
		{"سامان‌تل", "samantel", "سامان‌تل"},
		{"سامان تل", "samantel", "سامان‌تل"},
		{"سامانتل", "samantel", "سامان‌تل"},
		{"SamanTel", "samantel", "سامان‌تل"},
		{"SAMANTEL", "samantel", "سامان‌تل"},
		{"Saman-Tel", "samantel", "سامان‌تل"},
		// رایتل / Rightel
		{"رایتل", "rightel", "رایتل"},
		{"Rightel", "rightel", "رایتل"},
		{"43220", "rightel", "رایتل"},
		// شاتل / Shatel
		{"شاتل", "shatel", "شاتل"},
		{"Shatel", "shatel", "شاتل"},
		// آسیاتک / Asiatech
		{"آسیاتک", "asiatech", "آسیاتک"},
		{"آسیا تک", "asiatech", "آسیاتک"},
		{"Asiatech", "asiatech", "آسیاتک"},
		// مبین‌نت / MobinNet
		{"مبین‌نت", "mobinnet", "مبین‌نت"},
		{"مبین نت", "mobinnet", "مبین‌نت"},
		{"MobinNet", "mobinnet", "مبین‌نت"},
		{"  Mobin Net  ", "mobinnet", "مبین‌نت"},
	}
	for _, c := range cases {
		op := NormalizeOperator(c.raw)
		if !op.Known || op.ID != c.id || op.TitleFA != c.title {
			t.Errorf("NormalizeOperator(%q) = %+v, want id=%q title=%q known=true",
				c.raw, op, c.id, c.title)
		}
	}
}

func TestNormalizeOperatorUnknownAndEmpty(t *testing.T) {
	op := NormalizeOperator("Some Random ISP")
	if op.Known || op.ID != "unknown" || op.TitleFA != "Some Random ISP" {
		t.Fatalf("unknown operator: %+v", op)
	}
	op = NormalizeOperator("  اپراتور ناشناخته  ")
	if op.Known || op.ID != "unknown" || op.TitleFA != "اپراتور ناشناخته" {
		t.Fatalf("unknown Persian operator must keep trimmed raw title: %+v", op)
	}
	for _, raw := range []string{"", "   "} {
		op = NormalizeOperator(raw)
		if op.Known || op.ID != "unknown" || op.TitleFA != "نامشخص" {
			t.Fatalf("empty operator %q: %+v", raw, op)
		}
	}
}

// knownFamilyKeys mirrors probe.ProtocolFamily's return values; the
// operator profiles must only bias families the ranker can produce.
var knownFamilyKeys = map[string]bool{
	"reality": true, "xhttp": true, "hysteria2": true, "tuic": true,
	"wireguard": true, "juicity": true, "trojan": true, "vless": true,
	"vmess": true, "shadowsocks": true, "amneziawg": true, "masque": true,
	"naive": true, "shadowtls": true, "anytls": true, "byedpi": true,
	"dnstt": true, "slipstream": true, "webtunnel": true,
	"snowflake": true, "conjure": true,
}

func TestProfileForOperatorValidRanges(t *testing.T) {
	ids := []string{"mci", "irancell", "tci", "samantel", "rightel",
		"shatel", "asiatech", "mobinnet", "unknown"}
	for _, id := range ids {
		p := ProfileForOperator(id)
		if p.OperatorID != id {
			t.Errorf("%s: OperatorID=%q", id, p.OperatorID)
		}
		if p.TitleFA == "" || p.SummaryFA == "" {
			t.Errorf("%s: title/summary must be set: %+v", id, p)
		}
		if id != "unknown" && len(p.FamilyBonus) == 0 {
			t.Errorf("%s: FamilyBonus must not be empty", id)
		}
		for family, bonus := range p.FamilyBonus {
			if !knownFamilyKeys[family] {
				t.Errorf("%s: %q is not a probe.ProtocolFamily key", id, family)
			}
			if bonus < -0.15 || bonus > 0.15 {
				t.Errorf("%s: bonus[%s]=%v outside [-0.15, 0.15]", id, family, bonus)
			}
		}
		if p.AttemptTimeoutScale < 0.8 || p.AttemptTimeoutScale > 1.5 {
			t.Errorf("%s: AttemptTimeoutScale=%v outside [0.8, 1.5]", id, p.AttemptTimeoutScale)
		}
		if p.RetryBackoffBaseMS < 300 || p.RetryBackoffBaseMS > 1500 {
			t.Errorf("%s: RetryBackoffBaseMS=%d outside [300, 1500]", id, p.RetryBackoffBaseMS)
		}
		// Reality/ShadowTLS lead on every known Iranian network profile;
		// the unknown profile stays fully neutral.
		if id != "unknown" && (p.FamilyBonus["reality"] <= 0 || p.FamilyBonus["shadowtls"] <= 0) {
			t.Errorf("%s: reality/shadowtls must start positive: %v", id, p.FamilyBonus)
		}
	}

	// Fragmentation + uTLS rotation on for MCI and TCI, per wave spec.
	for _, id := range []string{"mci", "tci"} {
		p := ProfileForOperator(id)
		if !p.FragmentTLS || !p.RotateUTLS {
			t.Errorf("%s: FragmentTLS and RotateUTLS must be on: %+v", id, p)
		}
		if p.PreferDoQ {
			t.Errorf("%s: DoQ must stay off where UDP is filtered", id)
		}
	}
	// UDP is treated most cautiously on TCI.
	tci := ProfileForOperator("tci")
	for _, id := range ids {
		p := ProfileForOperator(id)
		if p.FamilyBonus["hysteria2"] < tci.FamilyBonus["hysteria2"] {
			t.Errorf("%s: hysteria2 bonus %v below TCI's %v; TCI must be the most UDP-cautious",
				id, p.FamilyBonus["hysteria2"], tci.FamilyBonus["hysteria2"])
		}
	}
	// DoQ only where UDP is comparatively trustworthy (fixed-line).
	for _, id := range []string{"mci", "irancell", "tci", "samantel", "rightel", "mobinnet"} {
		if ProfileForOperator(id).PreferDoQ {
			t.Errorf("%s: PreferDoQ must be off on mobile/wireless networks", id)
		}
	}
}

func TestProfileForOperatorUnknownIsSafeDefault(t *testing.T) {
	for _, id := range []string{"unknown", "", "no-such-operator"} {
		p := ProfileForOperator(id)
		if p.OperatorID != "unknown" {
			t.Fatalf("ProfileForOperator(%q).OperatorID=%q, want unknown", id, p.OperatorID)
		}
		if p.FragmentTLS || p.RotateUTLS || p.PreferDoQ {
			t.Fatalf("unknown profile must not force fragmentation/rotation/DoQ: %+v", p)
		}
		if p.AttemptTimeoutScale != 1.0 {
			t.Fatalf("unknown profile timeout scale must be neutral, got %v", p.AttemptTimeoutScale)
		}
	}
	// A raw name is normalised before lookup.
	if p := ProfileForOperator("IR-MCI"); p.OperatorID != "mci" {
		t.Fatalf("raw operator name must resolve: %+v", p)
	}
	// The returned bonus map is a copy: mutating it must not poison
	// the next caller.
	p := ProfileForOperator("mci")
	p.FamilyBonus["reality"] = -99
	if got := ProfileForOperator("mci").FamilyBonus["reality"]; got != 0.12 {
		t.Fatalf("FamilyBonus must be a fresh copy, got %v", got)
	}
}
