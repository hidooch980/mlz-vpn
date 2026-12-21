# موج پروتکل‌ها 1.2.0 — سطح واقعی هر قابلیت

اصل این موج: هیچ اتصال جعلی و هیچ موفقیت ساختگی. هر پروتکل در سطحی پیاده شده که واقعاً شدنی است؛ هرجا سرور یا باینری واقعی در بسته نیست، مسیر با برچسب صادقانه «نیازمند سرور/باینری» به‌صورت امن مسدود می‌شود (fail-closed) و کاندید بعدی یا مسیر اضطراری امتحان می‌شود. هیچ قدم دستی برای مالک نیست.

## ماتریس سطح پیاده‌سازی

| # | قابلیت | سطح | چه چیزی زنده است | چه چیزی adapter-ready است و چرا |
|---|---|---|---|---|
| 1 | AmneziaWG | پارسر + تولید کانفیگ + رتبه‌بندی + fail-closed | `amneziawg://`/`awg://` با اعتبارسنجی کلیدها و پارامترهای مبهم‌سازی (Jc/Jmin/Jmax/S1/S2/H1–H4/I1–I5)، تولید `.conf` کامل، ورود به رتبه‌بندی و ترتیب fallback | اجرای زنده نیازمند باینری `amneziawg-go`/آداپتر TUN است؛ sing-box مبهم‌سازی AWG ندارد و بدون باینری، مبهم‌سازی هرگز بی‌صدا حذف نمی‌شود |
| 2 | MASQUE | پارسر + تولید کانفیگ + رتبه‌بندی + fail-closed | `masque://` (CONNECT-IP روی HTTP/3، مسیر پیش‌فرض RFC 9484)، تولید کانفیگ JSON سایدکار usque و مادی‌سازی خودکار آن هنگام شروع | اجرای زنده نیازمند باینری `usque` و سرور MASQUE است |
| 3 | NaiveProxy | پارسر + خروجی sing-box + سایدکار | `naive://` به خروجی `naive` sing-box (اثر انگشت TLS مرورگر/Cronet، حالت QUIC) و فرمان سایدکار با اعتبار درست سرور | خروجی Naive در sing-box نیازمند build با `-tags with_naive_outbound` است؛ هستهٔ بدون آن کانفیگ را رد می‌کند و کاندید امن مسدود می‌شود |
| 4 | اتصال چندمسیره | زنده در پروفایل سرعت/بازی | دو سرور sing-box هم‌زمان پشت گروه `urltest` با برچسب `proxy-out`؛ هر دو مسیر پیوسته سنجیده می‌شوند و اتصال‌های تازه هنگام کندی/قطعی یکی به دیگری می‌روند، بدون قطع اتصال‌های زنده (`interrupt_exist_connections=false`) | پیوند بسته‌ای (packet bonding) نیست؛ جابه‌جایی در سطح اتصال است |
| 5 | ShadowTLS و AnyTLS | زنده با سرور فید | `shadowtls://` (نسخه ۱–۳، SNI دست‌دهی، Shadowsocks داخلی با `detour`) و `anytls://` به خروجی‌های بومی sing-box 1.14.4 | نیازمند سرور ShadowTLS/AnyTLS در فید است؛ بدون سرور چیزی برای وصل‌شدن نیست |
| 6 | تکه‌تکه‌کردن TLS و چرخش uTLS | زنده | `tls.fragment` + `tls.record_fragment` روی TLS ساده (نه Reality) در پروفایل ضدفیلتر/اضطراری و حالت‌های ضدDPI؛ اثر انگشت uTLS در هر اتصال می‌چرخد و هرگز تکرار قبلی نیست | — |
| 7 | ECH و DoH/DoQ | زنده | ECH وقتی سرور اعلام کند (`ech=1`/`ech_config`/`ech_capable=1`) با رد صریح ترکیب با Reality/insecure؛ DNS خارجی همیشه رمزنگاری‌شده داخل تونل: DoH و DoQ (نوع `quic` پورت ۸۵۳) هر دو پیکربندی شده‌اند و پروفایل ضدفیلتر/اضطراری DoQ را نهایی می‌کند | ECH روی سروری که ECH ندارد اجبار نمی‌شود، وگرنه همه کاندیدها می‌شکنند |
| 8 | ByeDPI | زنجیره زنده با باینری؛ برچسب صادقانه بدون آن | استراتژی `byedpi://` یا پارامترهای `byedpi_*`، فرمان ciadpi محدود و اعتبارسنجی‌شده، زنجیره‌شدن dial خروجی پروکسی از داخل ByeDPI (`detour`) | باینری `ciadpi` در بسته نیست: در حالت اختصاصی شکستن DPI کاندید امن مسدود می‌شود؛ در پروفایل ضدفیلتر/اضطراری اتصال بدون آن برقرار و در رابط کاربری برچسب زده می‌شود |
| 9 | تونل DNS: dnstt و Slipstream | dnstt موجود + Slipstream تازه | `dnstt://` و `slipstream://` پارسر، فرمان سایدکار، کلاس `dns_tunnel` در ترتیب اضطراری (در حالت اینترانت تنها مسیر) | Slipstream نیازمند باینری `slipstream-client` و سرور Slipstream است؛ dnstt نیازمند دامنهٔ واگذارشده و کلید عمومی سرور از فید/کاربر است |
| 10 | WebTunnel و Snowflake پیشرفته | پل از فید + انتخاب پل سالم | `webtunnel://` و `snowflake://` به خط پل Tor تبدیل می‌شوند، به torrc با `ClientTransportPlugin webtunnel` اضافه می‌شوند و با انتخاب پل سالم (سابقه موفقیت، حذف پل سوخته) مرتب می‌شوند | اجرا از مسیر Tor/lyrebird است و به پل سالم و باینری‌های Tor نیاز دارد؛ به‌تنهایی SOCKS نمی‌سازد |
| 11 | Conjure | پارسر + فرمان + رتبه‌بندی + fail-closed | `conjure://` با registrar اجباری HTTPS و فرمان آداپتر کلاینت | نیازمند باینری `conjure-client` و سرور ثبت‌کننده/ایستگاه Conjure است |
| 12 | موتور انتخاب پروتکل | زنده | یادگیری EWMA موفقیت هر خانواده پروتکل به‌ازای اپراتور (نام حامل اندروید) و اثر انگشت شبکه، ذخیره پایدار، پاداش رتبه‌بندی، و چرخش خودکار: خانواده‌ای که ۳ بار پیاپی شکست بخورد ۳۰ دقیقه «سوخته» و تنزل‌یافته می‌شود | روی دسکتاپ نام اپراتور در دسترس نیست و یادگیری با اثر انگشت شبکه کلید می‌خورد |
| 13 | پروفایل‌های آماده | زنده در UI و موتور | سرعت (چندمسیره + سرعت واقعی)، بازی (پینگ/نوسان + چندمسیره)، ضدفیلتر شدید (تکه‌تکه‌کردن + چرخش uTLS + DoQ + زنجیره ByeDPI)، اضطراری (بقا، DoQ، تونل DNS/مسیرهای اضطراری) | — |

## قالب URIهای تازه در فید

```
amneziawg://<privatekey>@host:51820?publickey=...&address=10.8.0.2/32&jc=4&jmin=40&jmax=70&s1=15&s2=20&h1=..&h2=..&h3=..&h4=..
wireguard://<privatekey>@host:51820?publickey=...&address=10.0.0.2/32
masque://user:pass@host:443?sni=host&path=/.well-known/masque/ip/*/*/
naive://user:pass@host:443?quic=1&sni=host
shadowtls://password@host:443?sni=www.microsoft.com&version=3&inner=shadowsocks&inner_method=aes-256-gcm&inner_password=...
anytls://password@host:443?sni=host
byedpi://local?split=1&disorder=1%2Bs&tlsrec=1%2Bs
dnstt://t.example.com?pubkey=<64hex>&resolver_type=udp&resolver=8.8.8.8:53
slipstream://t.example.com?resolver=8.8.8.8:53&congestion_control=bbr
webtunnel://192.0.2.1:443?url=https://wt.example.com/secret&ver=0.0.3
snowflake://192.0.2.3:80?url=https://broker.example.com/&fronts=cdn.example.com&ice=stun:stun.example.com:3478
conjure://192.0.2.1:443?registrar=https://reg.example.com/register
```

کلیدها و اعتبارها در پارسر اعتبارسنجی می‌شوند؛ کانفیگ ناقص همان‌جا رد می‌شود، نه وسط اتصال. تستر فید (feedgen) پروتکل‌هایی را که نمی‌تواند واقعاً بسنجد (سایدکارها) «تأییدشده» منتشر نمی‌کند.
