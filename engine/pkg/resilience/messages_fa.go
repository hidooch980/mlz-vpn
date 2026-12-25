package resilience

// IntranetMessageFA is the clear Persian notice shown when only the national
// intranet works. Nothing inside the app can bypass a true international
// shutdown; the DNS tunnel is still attempted because some ISP resolvers keep
// recursing to foreign authoritative servers during partial shutdowns.
const IntranetMessageFA = "فقط «اینترنت ملی» در دسترس است و ارتباط بین‌الملل قطع شده است. " +
	"در این وضعیت هیچ هسته یا پروتکلی داخل برنامه نمی‌تواند قطعی را دور بزند. " +
	"SHAH به‌صورت خودکار تونل DNS (اگر در تنظیمات یا فید تعریف شده باشد) را امتحان می‌کند و هر چند دقیقه دوباره وضعیت را می‌سنجد تا با برگشت اینترنت خودکار وصل شود. " +
	"راه‌هایی که ممکن است هنوز کار کنند (خارج از برنامه): اینترنت ماهواره‌ای (مانند Starlink)، " +
	"خط اینترنت یا سیم‌کارت رومینگ کشور دیگر در مناطق مرزی، و سرور واسطه‌ای در دیتاسنتر داخلی که هنوز به خارج وصل است (با ریسک قانونی بالا)."

func describe(r Result) (title, advice string) {
	switch r.Mode {
	case ModeOpen:
		return "شبکه آزاد است",
			"TLS و UDP به خارج سالم است؛ سریع‌ترین سرورها (از جمله Hysteria2/TUIC) اول امتحان می‌شوند."
	case ModeUDPBlocked:
		return "UDP/QUIC مسدود یا محدود است",
			"پروتکل‌های UDP مثل Hysteria2 و TUIC به انتهای صف منتقل شدند؛ اتصال روی TCP/TLS (Reality، WS، gRPC، XHTTP) انجام می‌شود."
	case ModeHeavyDPI:
		advice := "فیلترینگ SNI/DNS فعال است ولی اینترنت بین‌الملل باز است؛ اولویت با VLESS+Reality و سپس سرورهای پشت CDN با IP تمیز است."
		if r.UDPBlocked {
			advice += " UDP هم محدود است، پس Hysteria2/TUIC در انتهای صف هستند."
		}
		return "فیلترینگ سنگین DPI", advice
	case ModeWhitelist:
		return "حالت لیست سفید (فقط بعضی CDNها باز است)",
			"فقط سرورهای پشت Cloudflare با IP تمیز اسکن‌شده، سپس Tor/Snowflake و در آخر تونل DNS امتحان می‌شوند. اسکن IP تمیز به‌صورت خودکار انجام می‌شود."
	case ModeIntranet:
		return "قطعی بین‌الملل (فقط اینترنت ملی)", IntranetMessageFA
	default:
		return "وضعیت شبکه نامشخص است",
			"هیچ مقصد داخلی یا خارجی پاسخ نداد؛ اتصال Wi-Fi یا داده همراه را بررسی کنید. SHAH با تغییر شبکه دوباره خودکار می‌سنجد."
	}
}

// WithUDPBlocked returns the result reconciled with a measured UDP failure
// (wave 3.1.1): an "open network" verdict must never contradict the UDP
// check in the same diagnostics report.
func (r Result) WithUDPBlocked() Result {
	r.UDPBlocked = true
	if r.Mode == ModeOpen || r.Mode == "" {
		r.Mode = ModeUDPBlocked
	}
	r.TitleFA, r.AdviceFA = describe(r)
	return r
}
