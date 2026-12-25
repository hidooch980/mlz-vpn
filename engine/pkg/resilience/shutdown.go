package resilience

// Wave 2.4.0 explicit shutdown plan.
//
// ShutdownPlan is the deterministic, testable order in which SHAH tries
// transports for each filtering regime, from the fast everyday paths down
// to the DNS tunnel that can still work when only the national intranet
// answers. It is a pure function of the detected mode: the supervisor and
// detector decide the mode, this file only names the sequence, so the UI
// can show the user exactly what will be attempted and what each step
// needs.
//
// Honesty rule (adapter-ready): a step that needs a sidecar binary or a
// server/registrar that may not be in the package or the feed says so in
// RequirementFA and in the RequiresBinary/RequiresServer flags. Listing a
// step never claims it is available or that it will succeed; a missing
// binary/server fails that candidate closed at connect time.

import (
	"fmt"
	"strings"
)

// ShutdownStep is one transport attempt in the shutdown plan.
type ShutdownStep struct {
	// ID is the stable machine name of the step.
	ID string `json:"id"`
	// TitleFA is the Persian label shown to the user.
	TitleFA string `json:"title_fa"`
	// DetailFA explains what the step does and when it can work.
	DetailFA string `json:"detail_fa"`
	// RequiresBinary is true when the step needs a sidecar binary in the
	// package (ciadpi, lyrebird/Tor, conjure, dnstt/slipstream, Psiphon).
	// Without it the step is adapter-ready only and fails closed.
	RequiresBinary bool `json:"requires_binary"`
	// RequiresServer is true when the step needs a server, bridge line,
	// registrar or tunnel endpoint from the feed or the user's settings.
	RequiresServer bool `json:"requires_server"`
	// RequirementFA is the honest Persian note about those requirements.
	RequirementFA string `json:"requirement_fa"`
}

// Step IDs of the shutdown plan, in the generic escalation order.
const (
	StepRealityStealth = "reality_stealth"
	StepCDNCleanIP     = "cdn_clean_ip"
	StepByeDPIChain    = "byedpi_chain"
	StepTorBridges     = "snowflake_webtunnel_tor"
	StepConjure        = "conjure"
	StepDNSTunnel      = "slipstream_dnstt_dns_tunnel"
	StepPsiphonWARP    = "psiphon_warp"
)

func shutdownStep(id string) ShutdownStep {
	switch id {
	case StepRealityStealth:
		return ShutdownStep{
			ID: id, TitleFA: "Reality و پروتکل‌های پنهان‌کار (ShadowTLS/AnyTLS/Naive)",
			DetailFA:       "اتصال مستقیم با پوشش TLS واقعی؛ در فیلترینگ سنگین DPI اولین انتخاب است.",
			RequiresServer: true,
			RequirementFA:  "نیازمند سرور در فید یا سرور شخصی است؛ باینری جداگانه نمی‌خواهد (داخل sing-box/Xray اجرا می‌شود).",
		}
	case StepCDNCleanIP:
		return ShutdownStep{
			ID: id, TitleFA: "سرور پشت CDN با IP تمیز Cloudflare",
			DetailFA:       "IP تمیز اسکن‌شده جایگزین آدرس لبهٔ CDN می‌شود؛ در حالت لیست سفید مسیر اصلی است.",
			RequiresServer: true,
			RequirementFA:  "نیازمند سرور CDN-fronted در فید و IP تمیز قابل دسترس روی همین شبکه است؛ باینری جداگانه نمی‌خواهد.",
		}
	case StepByeDPIChain:
		return ShutdownStep{
			ID: id, TitleFA: "زنجیرهٔ محلی ByeDPI (شکستن DPI)",
			DetailFA:       "ترافیک پروکسی اول از شکستن DPI محلی عبور می‌کند تا SNI و الگوی TLS از فیلتر رد شود.",
			RequiresBinary: true, RequiresServer: true,
			RequirementFA: "نیازمند باینری ciadpi در بسته و یک سرور پروکسی برای زنجیره است؛ بدون باینری این گام اجرا نمی‌شود (adapter-ready).",
		}
	case StepTorBridges:
		return ShutdownStep{
			ID: id, TitleFA: "پل‌های Snowflake/WebTunnel و Tor",
			DetailFA:       "پل‌های Tor از فید به زنجیرهٔ اضطراری Tor داده می‌شوند؛ کند ولی مقاوم است.",
			RequiresBinary: true, RequiresServer: true,
			RequirementFA: "نیازمند باینری Tor/lyrebird در بسته و خط پل (bridge) در فید است؛ بدون هر کدام این گام رد می‌شود (adapter-ready).",
		}
	case StepConjure:
		return ShutdownStep{
			ID: id, TitleFA: "Conjure (ایستگاه شکست نور / refraction)",
			DetailFA:       "اتصال از مسیر ایستگاه refraction اپراتور همکار؛ وقتی مقصدهای عادی بسته‌اند شانس دارد.",
			RequiresBinary: true, RequiresServer: true,
			RequirementFA: "نیازمند باینری conjure در بسته و ثبت‌نام/ایستگاه refraction فعال است؛ بدون آن‌ها این گام اجرا نمی‌شود (adapter-ready).",
		}
	case StepDNSTunnel:
		return ShutdownStep{
			ID: id, TitleFA: "تونل DNS (slipstream/dnstt)",
			DetailFA:       "آخرین راه در قطعی بین‌الملل: داده داخل پرس‌وجوهای DNS از resolver داخلی عبور می‌کند؛ بسیار کند است.",
			RequiresBinary: true, RequiresServer: true,
			RequirementFA: "نیازمند باینری dnstt/slipstream در بسته و سرور تونل DNS (دامنه و کلید در تنظیمات کاربر یا فید) است؛ SHAH سرور پیش‌فرض ندارد و بدون سرور این گام اجرا نمی‌شود (adapter-ready).",
		}
	case StepPsiphonWARP:
		return ShutdownStep{
			ID: id, TitleFA: "مسیرهای اضطراری Psiphon و WARP",
			DetailFA:       "زنجیرهٔ اضطراری عمومی وقتی هیچ سرور فیدی جواب نمی‌دهد.",
			RequiresBinary: true, RequiresServer: true,
			RequirementFA: "Psiphon نیازمند باینری در بسته است و WARP نیازمند endpoint قابل دسترس؛ بدون آن‌ها این گام رد می‌شود (adapter-ready).",
		}
	}
	return ShutdownStep{ID: id, TitleFA: id}
}

// ShutdownPlan returns the ordered transport attempts for a filtering
// mode. Pure and deterministic; every call returns a fresh slice.
//
//   - open / udp_blocked / heavy_dpi / unknown: Reality/stealth first,
//     then CDN clean IP, ByeDPI chain, Tor bridges, Conjure, DNS tunnel,
//     and the Psiphon/WARP emergency chain last.
//   - whitelist: only some CDN edges answer, so CDN clean IP leads and
//     the shutdown sidecars (Conjure, then the DNS tunnel) come before
//     the generic emergency chain.
//   - intranet: only the national network answers, so the DNS tunnel —
//     the one path that can ride a domestic recursive resolver — is
//     tried first, before every generic fallback. The remaining steps
//     need international reachability and only get their chance when
//     re-detection sees it return; they are listed so the plan stays
//     complete and honest, not because they can work during a shutdown.
func ShutdownPlan(mode Mode) []ShutdownStep {
	var order []string
	switch mode {
	case ModeWhitelist:
		order = []string{StepCDNCleanIP, StepRealityStealth, StepByeDPIChain,
			StepTorBridges, StepConjure, StepDNSTunnel, StepPsiphonWARP}
	case ModeIntranet:
		order = []string{StepDNSTunnel, StepConjure, StepTorBridges,
			StepCDNCleanIP, StepRealityStealth, StepByeDPIChain, StepPsiphonWARP}
	default: // open, udp_blocked, heavy_dpi, unknown
		order = []string{StepRealityStealth, StepCDNCleanIP, StepByeDPIChain,
			StepTorBridges, StepConjure, StepDNSTunnel, StepPsiphonWARP}
	}
	steps := make([]ShutdownStep, len(order))
	for i, id := range order {
		steps[i] = shutdownStep(id)
	}
	return steps
}

// ShutdownPlanFA renders the plan for a mode as a numbered Persian
// summary for the protocol-status line. It names the requirements
// instead of promising that every step is available.
func ShutdownPlanFA(mode Mode) string {
	title, _ := describe(Result{Mode: mode})
	var b strings.Builder
	fmt.Fprintf(&b, "برنامهٔ اتصال در وضعیت «%s» به‌ترتیب:", title)
	for i, step := range ShutdownPlan(mode) {
		fmt.Fprintf(&b, "\n%d. %s — %s", i+1, step.TitleFA, step.RequirementFA)
	}
	if mode == ModeIntranet {
		b.WriteString("\nدر قطعی بین‌الملل فقط تونل DNS شانس واقعی دارد؛ بقیهٔ گام‌ها با برگشت اینترنت بین‌الملل و سنجش خودکار دوباره امتحان می‌شوند.")
	}
	return b.String()
}
