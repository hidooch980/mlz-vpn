# MLZ VPN for iOS — skeleton only (not a working app)

وضعیت صادقانه: این پوشه فقط **اسکلت** است. هیچ نسخهٔ iOS زنده، قابل نصب
یا منتشرشده‌ای وجود ندارد و این فایل‌ها به‌تنهایی برنامهٔ iOS نمی‌سازند.

## چرا هنوز iOS نداریم؟

- ساخت و انتشار iOS نیازمند **حساب توسعه‌دهندهٔ اپل (Apple Developer
  Program)** و امضای کد روی **macOS با Xcode** است؛ در محیط فعلی پروژه
  هیچ‌کدام در دسترس نیست.
- VPN در iOS فقط با **NetworkExtension** ممکن است: یک Packet Tunnel
  Provider جدا با entitlement مخصوص
  (`com.apple.developer.networking.networkextension` با مقدار
  `packet-tunnel-provider`) که اپل باید برای App ID تأیید کند.
- هستهٔ Go باید با gomobile برای iOS ساخته شود
  (`gomobile bind -target=ios`) و داخل Packet Tunnel extension اجرا شود؛
  محدودیت حافظهٔ extension (حدود ۵۰ مگابایت) باید جداگانه بررسی شود.
- انتشار در App Store علاوه بر این‌ها بازبینی اپل و سیاست‌های VPN آن را
  می‌خواهد. هیچ ادعای انتشار یا تأییدی وجود ندارد.

## این اسکلت چه دارد؟

- `PacketTunnel/PacketTunnelProvider.swift` — اسکلت Packet Tunnel
  Provider با نقطه‌های اتصال مشخص (TODO) برای وقتی حساب توسعه‌دهنده و
  macOS فراهم شد. این فایل در هیچ پروژهٔ Xcodeای کامپایل نمی‌شود.
- `PacketTunnel/PacketTunnel.entitlements.example` — نمونهٔ
  entitlementهای لازم؛ فایل واقعی باید با App ID و تیم توسعه‌دهنده
  ساخته شود.

## گام‌های واقعی بعدی (به ترتیب)

1. حساب Apple Developer و ثبت App ID + App Group.
2. ساخت پروژهٔ Flutter iOS روی macOS (`flutter create --platforms=ios`
   یا افزودن دستی Runner) و امضا با تیم واقعی.
3. ساخت هسته با gomobile برای iOS و اتصال آن به Packet Tunnel Provider.
4. تست روی آیفون واقعی (شبیه‌ساز برای VPN کافی نیست).
5. بازبینی App Store؛ تا آن روز هیچ لینک دانلود iOS اعلام نمی‌شود.
