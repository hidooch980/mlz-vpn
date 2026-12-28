# ممیزی SHAH با کتابخانه مهارت‌ها — 3.4.0

مهارت‌های خوانده‌شده: `vpn-architect`، `flutter-pro`، `owasp-security` (فقط متن مهارت؛ هیچ اسکریپتی اجرا نشد).

## VPN Architect
- پروتکل‌ها: Reality/XHTTP/ShadowTLS/Hysteria2/TUIC و زنجیره اضطراری WARP→MASQUE→Psiphon→Tor؛ پروتکل ضعیف (PPTP/L2TP) وجود ندارد و `security=none` برای trojan/hysteria2/tuic رد می‌شود.
- احراز هویت: برنامه حساب کاربری ندارد (رایگان و بدون حساب)؛ فید و آپدیت امضاشده و fail-closed، هسته‌ها hash-pinned و پیش از اجرا بررسی می‌شوند.
- کمترین دسترسی: مسیریابی ایران مستقیم، kill switch، split tunnel fail-closed، ویجت با توکن هر نصب.
- کسری صادقانه: سرور اختصاصی نزدیک ایران و گیرنده گزارش سلامت هنوز نیست (adapter-ready)؛ وصل‌شدن روی اپراتور واقعی هنوز اثبات نشده است.

## OWASP / MASVS
- اصلاح شد: تأیید گواهی TLS با پرچم insecure کانفیگ شخصی خاموش نمی‌شود (هر دو هسته) + تست قفل‌کننده.
- اصلاح شد: cleartext اندروید صریحاً ممنوع و network security config اضافه شد (فقط loopback).
- موجود و سالم: allowBackup=false، سرویس VPN غیرقابل صدور، FileProvider غیرقابل صدور، قفل بیومتریک fail-closed، بدون راز در کد، آینه‌ها فقط HTTPS.
- پروب‌های دسترس‌پذیری با InsecureSkipVerify فقط سنجش لبه‌اند و داده کاربر حمل نمی‌کنند؛ مستند و محدود ماندند.

## Flutter Pro
- Riverpod یکدست، ویجت‌های کوچک و const گسترده، build خالص، صفحه اصلی بدون اسکرول با تست قفل‌کننده.
- اصلاح شد: analysis_options با flutter_lints فعال شد؛ avoid_print و unawaited_futures خطا شدند.
- کسری شناخته‌شده: کنترلر بزرگ (بیش از ۲۰۰۰ خط)؛ شکستن آن موج جدا می‌خواهد و در این نسخه دست نخورد تا رفتار اتصال نشکند.
