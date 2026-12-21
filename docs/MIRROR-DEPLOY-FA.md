# آینه مستقل فید و آپدیت (موج 1.1.0) — adapter-ready

> وضعیت صادقانه: سمت کلاینت کامل است، اما هنوز هیچ آینه مستقلی روی سرور
> واقعی بالا نیست. فهرست‌های آینه در کلاینت خالی‌اند و تا وقتی مالک یک
> VPS ندهد، فید و مانیفست فقط از GitHub/CDN فعلی می‌آیند. این سند و
> اسکریپت‌ها طوری آماده‌اند که استقرار، یک دستور باشد.

## سمت کلاینت (انجام‌شده و تست‌شده)

- فید و مانیفست آپدیت هر دو از فهرست آینه‌ها به ترتیب امتحان می‌شوند
  (failover): آینه‌های داخلی GitHub/CDN اول، بعد آینه مستقل.
- امضای فید (Ed25519) و bundle keyless مانیفست آپدیت روی پاسخ **هر** آینه
  بررسی می‌شود؛ آینه خراب یا دست‌کاری‌شده رد و آینه بعدی امتحان می‌شود.
  آینه فقط می‌تواند داده را نگه دارد، نمی‌تواند فید یا آپدیت جعلی بسازد.
  آینه باید `version.json` و `version.json.sigstore.json` را همیشه با هم
  منتشر کند؛ اسکریپت `run-feed.sh` هر دو را با هم می‌گیرد و منتشر می‌کند.
- فقط URLهای HTTPS بدون اطلاعات ورود قبول می‌شوند
  (`engine/pkg/mirrors`)؛ placeholder اشتباه، fail-closed حذف می‌شود.
- جای آینه مستقل: `independentFeedMirrorURLs` و
  `independentManifestMirrorURLs` در `engine/cmd/mlz-engine/main.go` و
  `engine/mobile/api.go` (فعلاً خالی).
- فایل‌های نصاب/APK همچنان فقط از میزبان‌های مجاز GitHub دانلود می‌شوند
  (allowlist دانلود)؛ آینه، فید و `version.json` و bundle آن را می‌رساند.
  راستی‌آزمایی مانیفست keyless است و به هیچ کلید انتشار ماندگاری گره نخورده است.

## استقرار روی VPS (یک دستور)

پیش‌نیاز: Ubuntu 24.04، Go 1.25+، Caddy و یک دامنه.

```bash
git clone <repo> && cd mlz-vpn
MLZ_MIRROR_DOMAIN=mirror.example.com bash scripts/mirror/install-mirror.sh
```

اسکریپت خودش انجام می‌دهد: کاربر جدا برای تست، دانلود هسته‌های تست با
هش پین‌شده (همان پین‌های CI)، ساخت `feedgen`، کرون واقعی (بازتست سریع
هر ۳۰ دقیقه، جمع‌آوری کامل هر ۳ ساعت — برخلاف کرون best-effort گیت‌هاب)
و سایت HTTPS با Caddy. هر چرخه (`scripts/mirror/run-feed.sh`) دو مرحله‌ای
است: تست سرورهای ناشناس بدون کلید، بعد امضا با کلید از فایل ۶۰۰ روی سرور.

قدم‌هایی که ذاتاً خودکار نمی‌شوند و مالک انجام می‌دهد:

1. DNS دامنه آینه به VPS اشاره کند.
2. فایل `/etc/mlz-mirror/feed-key.env` با مجوز ۶۰۰ ساخته شود و کلید خصوصی
   فید موجود از مخزن secretها داخلش قرار گیرد (secret از اسکریپت یا مخزن
   عبور نمی‌کند).
3. اجرای اول: `/opt/mlz-mirror/run-feed.sh full`
4. افزودن دو URL آینه به فهرست‌های کلاینت (اسکریپت خط‌های دقیق را چاپ
   می‌کند) و انتشار نسخه.

## بررسی سلامت آینه

```bash
curl -fsSL https://mirror.example.com/feed.v1.json | head -c 200
curl -fsSL https://mirror.example.com/version.json | head -c 200
curl -fsSI https://mirror.example.com/version.json.sigstore.json | head -n 1
tail -f /opt/mlz-mirror/state/cron.log
```
