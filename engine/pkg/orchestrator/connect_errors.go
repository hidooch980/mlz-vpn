package orchestrator

import (
	"fmt"
	"sort"
	"strings"
)

// Wave 2.5.0: categorized Persian failure reporting. A connect that fails
// used to surface one raw (often English libbox) error or a generic line;
// the user could not tell a timeout from a TLS rejection from a core that
// never started. Every candidate failure is now classified, counted, and
// summarized in Persian, and known libbox/sing-box error shapes map to a
// precise Persian reason instead of leaking the raw string.

type connectFailureCategory string

const (
	failTimeout   connectFailureCategory = "timeout"
	failTLS       connectFailureCategory = "tls"
	failCoreStart connectFailureCategory = "core_start"
	failDNS       connectFailureCategory = "dns"
	failRefused   connectFailureCategory = "refused"
	failHealth    connectFailureCategory = "health"
	failOther     connectFailureCategory = "other"
)

var connectFailureLabelsFA = map[connectFailureCategory]string{
	failTimeout:   "تایم‌اوت (سرور پاسخ نداد)",
	failTLS:       "خطای TLS/گواهی",
	failCoreStart: "شروع‌نشدن هسته",
	failDNS:       "خطای DNS",
	failRefused:   "رد اتصال توسط سرور",
	failHealth:    "عبورنکردن ترافیک از تونل",
	failOther:     "خطای دیگر",
}

// classifyConnectError maps an error from core start or tunnel verify to a
// category. stage is "start" (core launch) or "verify" (health check).
func classifyConnectError(stage string, err error) connectFailureCategory {
	if err == nil {
		return failOther
	}
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "deadline exceeded") ||
		strings.Contains(lower, "timeout") ||
		strings.Contains(lower, "timed out") ||
		strings.Contains(lower, "i/o timeout"):
		return failTimeout
	case strings.Contains(lower, "tls") ||
		strings.Contains(lower, "certificate") ||
		strings.Contains(lower, "x509") ||
		strings.Contains(lower, "handshake") ||
		strings.Contains(lower, "reality") && strings.Contains(lower, "failed"):
		return failTLS
	case strings.Contains(lower, "no such host") ||
		strings.Contains(lower, "dns") ||
		strings.Contains(lower, "name resolution"):
		return failDNS
	case strings.Contains(lower, "connection refused") ||
		strings.Contains(lower, "connection reset") ||
		strings.Contains(lower, "eof") && stage == "verify":
		return failRefused
	case stage == "start":
		return failCoreStart
	case strings.Contains(lower, "health check"):
		return failHealth
	default:
		return failOther
	}
}

// connectFailureSummaryFA renders counts as one Persian sentence, most
// frequent category first, e.g. «علت‌ها: تایم‌اوت (سرور پاسخ نداد) ۹ مورد،
// خطای TLS/گواهی ۳ مورد». Empty when nothing failed.
func connectFailureSummaryFA(counts map[connectFailureCategory]int) string {
	type kv struct {
		cat connectFailureCategory
		n   int
	}
	var items []kv
	for cat, n := range counts {
		if n > 0 {
			items = append(items, kv{cat, n})
		}
	}
	if len(items) == 0 {
		return ""
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].n != items[j].n {
			return items[i].n > items[j].n
		}
		return items[i].cat < items[j].cat
	})
	parts := make([]string, 0, len(items))
	for _, it := range items {
		parts = append(parts, fmt.Sprintf("%s %d مورد", connectFailureLabelsFA[it.cat], it.n))
	}
	return "علت‌های شکست: " + strings.Join(parts, "، ") + "."
}

// persianCoreErrorFA maps known libbox/sing-box failure shapes to precise
// Persian text. Returns "" for unknown shapes (caller falls back to the
// categorized summary, never to a raw English dump).
func persianCoreErrorFA(err error) string {
	if err == nil {
		return ""
	}
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "address already in use"):
		return "پورت محلی هسته در اختیار برنامهٔ دیگری است؛ برنامه‌های VPN دیگر را ببندید و دوباره تلاش کنید."
	case strings.Contains(lower, "permission denied") || strings.Contains(lower, "operation not permitted"):
		return "دسترسی لازم برای اجرای هسته داده نشد؛ مجوز VPN را بررسی کنید."
	case strings.Contains(lower, "no such host") || strings.Contains(lower, "dns"):
		return "نام سرور حل نشد (خطای DNS)؛ اتصال اینترنت یا DNS شبکه را بررسی کنید."
	case strings.Contains(lower, "certificate") || strings.Contains(lower, "x509"):
		return "گواهی TLS سرور معتبر نبود و اتصال برای امنیت رد شد."
	case strings.Contains(lower, "deadline exceeded") || strings.Contains(lower, "i/o timeout"):
		return "سرور در زمان مقرر پاسخ نداد (تایم‌اوت)."
	case strings.Contains(lower, "connection refused"):
		return "سرور اتصال را رد کرد؛ احتمالاً خاموش یا مسدود است."
	case strings.Contains(lower, "invalid argument") && strings.Contains(lower, "tun"):
		return "ساخت رابط TUN توسط سیستم‌عامل رد شد؛ مجوز VPN را دوباره بدهید."
	case strings.Contains(lower, "network is unreachable") || strings.Contains(lower, "no route to host"):
		return "شبکه در دسترس نیست؛ اتصال اینترنت گوشی را بررسی کنید."
	}
	return ""
}
