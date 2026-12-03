# ساخت، امضا و انتشار MLZ VPN

این سند دستورهای تکرارپذیر برای ساخت ویندوز و اندروید، ساخت کلیدهای امضا و انتشار امن را توضیح می‌دهد.

## پیش‌نیازها
- Go **1.25.5+** (وابستگی `sing-box v1.14.4` حداقل این نسخه را می‌خواهد).
- Flutter **3.50+** و Dart 3.14+.
- برای اندروید: Android SDK 35/36، NDK **28.2.13676358** و `gomobile` فork سازگار با sing-box.
- برای نصب‌کنندهٔ ویندوز: **NSIS 3.x** (`makensis`).

## تست و بررسی
```powershell
cd engine
go test ./...
go vet ./...
cd ..\feeds
go test ./...
cd ..\app
flutter pub get
flutter analyze
flutter test
```

تست کانفیگ هسته‌ها به باینری واقعی نیاز دارد:
```powershell
$env:SINGBOX_BIN='C:\tools\sing-box.exe'
$env:XRAY_BIN='C:\tools\xray.exe'
cd engine; go test ./pkg/cores ./pkg/orchestrator
```

## ساخت ویندوز
```powershell
cd engine
New-Item -ItemType Directory -Force bin | Out-Null
go build -trimpath -ldflags="-s -w -H=windowsgui -X main.version=1.0.0 -X main.buildNumber=100" -o bin\mlz-engine.exe .\cmd\mlz-engine
cd ..\app
flutter build windows --release
```
خروجی در `app\build\windows\x64\runner\Release` است. فایل‌های `sing-box.exe` و `xray.exe` باید در پوشهٔ `cores` و پوشهٔ `rules` کنار `mlz-engine.exe` قرار گیرند (workflow انتشار این کار را انجام می‌دهد).

> موتور در حالت TUN (ادمین) هسته‌ها را فقط از `<پوشهٔ نصب>\cores` یا خود پوشهٔ نصب می‌خواند و از `PATH` یا کش کاربر استفاده نمی‌کند. workflow انتشار پس از قراردادن هسته‌ها، SHA-256 فایل‌های `sing-box.exe` و `xray.exe` را با `-X main.singBoxSHA256=<hex> -X main.xraySHA256=<hex>` در `mlz-engine.exe` جاسازی می‌کند و موتور هسته‌ای با هش متفاوت را اجرا نمی‌کند. در build محلی بدون این دو مقدار فقط محدودیت مکان اعمال می‌شود. پیکربندی‌های تولیدشده در `<پوشهٔ نصب>\runtime` و نصب‌کنندهٔ به‌روزرسانیِ بررسی‌شده در `<پوشهٔ نصب>\updates` ذخیره می‌شوند.

## ساخت نصب‌کنندهٔ ویندوز (Setup)
پس از کامل‌شدن Release ویندوز و قرارگرفتن `cores` و `rules` در آن، از **ریشهٔ مخزن** اجرا کنید:
```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\build_windows_installer.ps1
```
خروجی پیش‌فرض `dist\windows-x64\mlz-vpn-windows-x64-setup.exe` است. نصب‌کننده per-machine است و با دسترسی Administrator (UAC) در `C:\Program Files\MLZ VPN` نصب می‌کند تا کاربر عادی نتواند فایل‌هایی را که موتور ادمین اجرا می‌کند جایگزین کند. کلیدهای Uninstall در `HKLM` ثبت می‌شوند، میان‌برها برای همهٔ کاربران ساخته می‌شوند و نصب قدیمی per-user همان حساب (`%LOCALAPPDATA%\Programs\MLZ VPN`) هنگام ارتقا حذف می‌شود. صفحهٔ پایانی برنامه را بدون دسترسی ادمین اجرا می‌کند. به‌روزرسانی داخل برنامه نصب‌کننده را با UAC اجرا می‌کند. برای اتصال TUN، خود برنامه هنگام Connect درخواست UAC می‌دهد؛ حالت Proxy بدون UAC کار می‌کند.

> نصب‌کننده با گواهی Code Signing امضا نشده است؛ ویندوز ممکن است پیام SmartScreen نشان دهد. برای انتشار عمومی، `setup.exe` را با گواهی EV/Code Signing امضا کنید. تا آن زمان، SHA-256 فایل را در یادداشت release منتشر کنید تا کاربر بتواند با `Get-FileHash` تطبیق دهد.

> ویندوز برای ساخت پلاگین‌های Flutter به symlink نیاز دارد. اگر Developer Mode فعال نیست، یا آن را از `start ms-settings:developers` روشن کنید یا برای هر پلاگین در `app\windows\flutter\ephemeral\.plugin_symlinks` یک Junction بسازید. فایل `windows/CMakeLists.txt` نیز تعریف `_SILENCE_EXPERIMENTAL_COROUTINE_DEPRECATION_WARNINGS` را برای سازگاری `local_auth_windows` با MSVC جدید تنظیم می‌کند.

> سایدکارهای اضطراری (`psiphon-tunnel-core.exe`، `tor.exe`، `lyrebird.exe`) را workflow انتشار با هش pin‌شده در `cores` قرار می‌دهد و هششان را با `-ldflags -X` داخل `mlz-engine.exe` می‌گذارد. در بیلد محلی بدون این ldflags، WARP کار می‌کند ولی سایفون و Tor اجرا نمی‌شوند. جزئیات در [مسیرهای اضطراری](./FALLBACK_TRANSPORTS.md).

## ساخت AAR و APK اندروید
داده‌مسیر واقعی اندروید داخل AAR قرار دارد؛ بدون آن برنامه به‌صورت امن اتصال را رد می‌کند.
```powershell
go install github.com/sagernet/gomobile/cmd/gomobile@v0.1.13
go install github.com/sagernet/gomobile/cmd/gobind@v0.1.13
$env:ANDROID_HOME='C:\Android\Sdk'
$env:ANDROID_NDK_HOME='C:\Android\Sdk\ndk\28.2.13676358'
gomobile init
cd engine
gomobile bind `
  '-target=android/arm64,android/arm,android/amd64' -androidapi 24 `
  -tags 'with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_clash_api,badlinkname,tfogo_checklinkname0' `
  '-ldflags=-checklinkname=0' `
  -o ..\app\android\app\libs\mlz-core.aar .\mobile
cd ..\app
flutter build apk --release --split-per-abi --target-platform android-arm,android-arm64,android-x64
```
`badlinkname` و `-checklinkname=0` برای نسخه Go 1.25 الزامی‌اند؛ بدون آن‌ها لینک `libgojni.so` با خطای `os.checkPidfdOnce` شکست می‌خورد. `--split-per-abi` همان مسیر workflow است و سه APK جدا برای arm64، armv7 و x86_64 می‌سازد؛ versionCode آن‌ها برای build پایهٔ ۱۰۰ به‌ترتیب 2100، 1100 و 4100 می‌شود و بررسی به‌روزرسانی در Kotlin بخش هزارگان را حذف می‌کند. نسخهٔ x86_64 برای شبیه‌ساز و Chromebook است.

> داده‌مسیر اندروید از libbox استفاده می‌کند. Go نباید با `netlink` اینترفیس‌ها را شمارش کند؛ روی Android 10+ SELinux مسیر `route ip+net: netlinkrib` را رد می‌کند. Kotlin پیش از `init` یک snapshot از `ConnectivityManager` و `NetworkInterface` می‌سازد و به Go می‌دهد. این رفتار با شبیه‌ساز x86_64 و اتصال واقعی TUN تست شده است. **روی گوشی فیزیکی ARM و اپراتورهای واقعی ایران هنوز تست نشده است.**

### تست روی شبیه‌ساز x86_64
```powershell
$adb = "$env:ANDROID_HOME\platform-tools\adb.exe"
& $adb install -r app\build\app\outputs\flutter-apk\app-x86_64-release.apk
& $adb shell am start -n com.mlzvpn.app/.MainActivity
```
پس از تأیید پنجرهٔ VpnService، دکمهٔ اتصال را بزنید. مسیر درست با نمایش «متصل»، عبور یک صفحهٔ وب از مرورگر و تست IP مشخص می‌شود.

### شبیه‌سازی آی‌پی ایران برای QA
```powershell
flutter build apk --release --dart-define=MLZ_TEST_IRAN_MOCK=true
```
این build در نتایج تست، IP `5.57.38.194` و برچسب «ایران (شبیه‌سازی تست)» را نشان می‌دهد و فقط برای QA است. **هرگز این پرچم را در workflow انتشار یا APK عمومی تنظیم نکنید.**

## به‌روزرسانی داخل برنامه
1. نسخهٔ `app/pubspec.yaml` را مثلاً به `1.0.12+112` افزایش دهید و همان عدد را در `engine/cmd/mlz-engine/main.go` و `engine/mobile/api.go` هم بگذارید.
2. تگ `v1.0.12` را push کنید تا workflow، `version.json` امضاشده و همهٔ assetها را بسازد.
3. در ویندوز، برنامه فایل `windows_x64_setup` را دانلود و پس از بررسی SHA-256 اجرا می‌کند.
4. در اندروید، برنامه asset متناظر ABI (`android_arm64`، `android_armv7` یا `android_x86_64`) را دانلود می‌کند، SHA-256 را تطبیق می‌دهد و با `FileProvider` نصب را شروع می‌کند.

## کلیدهای امضا

پروژه **دو هویت Ed25519 جدا** دارد. دلیلش این است که کلید فید مرتباً در CI استفاده می‌شود، در حالی که کلید release اجازهٔ اجرای یک نصب‌کننده با دسترسی ادمین روی دستگاه همهٔ کاربران را می‌دهد. نشت کلید فید نباید برای انتشار به‌روزرسانی جعلی کافی باشد.

| کلید | امضا می‌کند | Secret در GitHub | کلید عمومی کجا جاسازی می‌شود |
|---|---|---|---|
| Feed | `feeds/feed.v1.json` | `MLZ_FEED_PRIVKEY` (Repository secret) | `feedPublicKey` در `engine/cmd/mlz-engine/main.go` و `engine/mobile/api.go` |
| Release | `version.json` | `MLZ_RELEASE_PRIVKEY` (فقط در Environment به نام `release`) | `updatePublicKey` در `main.go` و `releasePublicKey` در `api.go` |

### ساخت کلیدها
```powershell
cd feeds
go run ./cmd/keygen -purpose feed
go run ./cmd/keygen -purpose release
```
هر دستور دو خط چاپ می‌کند: `*_PRIVKEY` (فقط در GitHub Secrets، هرگز در مخزن، چت یا فایل محلی) و `*_PUBKEY` (در کد قرار می‌گیرد).

### Environment انتشار
در GitHub: Settings → Environments → New environment → `release`. گزینهٔ Required reviewers را روشن کنید و `MLZ_RELEASE_PRIVKEY` را **فقط در همین environment** بسازید، نه در Repository secrets.

### مهاجرت از کلید مشترک (یک بار، برای اولین release بعد از جداسازی)
کلاینت‌های 1.0.10 و قبل‌تر فقط کلید عمومی فید را می‌شناسند و `version.json` امضاشده با کلید release جدید را رد می‌کنند. یعنی بدون مرحلهٔ پل، این کاربران هیچ‌وقت به‌روزرسانی خودکار نمی‌گیرند.

برای release پل (اولین نسخه‌ای که کلید release را داخل خود دارد):
1. یک بار `version.json` آن نسخه را با **کلید فید قدیمی** امضا کنید تا کلاینت‌های قدیمی آن را بپذیرند.
2. از نسخهٔ بعد، فقط کلید release استفاده شود.
3. پس از انتشار پل، کلید فید را بچرخانید، چون ماه‌ها در jobهایی بوده که کانفیگ ناشناس اجرا می‌کردند.

### کلید APK
```powershell
keytool -genkeypair -v -keystore app\android\keystore.jks -alias mlz -keyalg RSA -keysize 4096 -validity 10000
```
فایل `app/android/key.properties` (هرگز commit نشود):
```properties
storePassword=...
keyPassword=...
keyAlias=mlz
storeFile=../keystore.jks
```

## انتشار خودکار
workflow `.github/workflows/release.yml` با push تگ `v*` اجرا می‌شود. Secretهای لازم:
- `MLZ_RELEASE_PRIVKEY`: کلید خصوصی release (Base64)، در environment `release`.
- `ANDROID_KEYSTORE_BASE64`: محتوای Base64 فایل `keystore.jks`.
- `ANDROID_KEYSTORE_PASSWORD`، `ANDROID_KEY_ALIAS`، `ANDROID_KEY_PASSWORD`.

اگر Secretهای اندروید موجود نباشند، job اندروید متوقف می‌شود؛ انتشار APK با امضای debug مجاز نیست. build اندروید تا ۳ بار تکرار می‌شود، چون شکست 1.0.11 از خطای 429 در Maven Central بود.

## فید و مانیفست
- `feeds/feed.v1.json` با workflow `sync-feed-and-rules.yml` ساخته می‌شود که دو job دارد:
  - **test-feed:** بدون هیچ secret؛ کانفیگ‌ها را دانلود و با sing-box و Xray تست می‌کند و فهرست سرورهای قبول‌شده را artifact می‌کند.
  - **sign-and-publish:** هیچ شبکه‌ای را تست نمی‌کند و هیچ هسته‌ای اجرا نمی‌کند؛ فقط artifact را امضا و commit می‌کند. `MLZ_FEED_PRIVKEY` فقط اینجاست.
- زمان‌بندی: تست سریع هر ۳۰ دقیقه و تست کامل هر ۳ ساعت. GitHub اجرای زمان‌بندی‌شده را best-effort انجام می‌دهد و فاصلهٔ واقعی ممکن است چند ساعت شود. برای فید واقعاً تازه، یک cron روی VPS لازم است.
- اگر کمتر از ۱۰ سرور قبول شوند، فید با برچسب `degraded` و همان تعداد واقعی منتشر می‌شود (حداقل ۳). سرورهایی که در تست رد شده‌اند هرگز دوباره امضا نمی‌شوند.
- feedgen سرورهای `insecure`، بدون TLS، با دامنهٔ ورودی `.ir` و بیش از ۲ سرور با یک UUID یا کلید Reality را حذف می‌کند و تبلیغ کانال‌ها را از لینک منتشرشده پاک می‌کند.
- Release فقط پس از موفقیت کامل CI (`ci-engine.yml` به‌صورت reusable workflow) ساخته و منتشر می‌شود.
- کلاینت فید را با کلید عمومی فید و `version.json` را با کلید عمومی release بررسی می‌کند؛ امضای نامعتبر، فید قدیمی‌تر از TTL یا rollback رد می‌شود.
- نصب‌کنندهٔ ویندوز و APKها باید با کلید یکسان نسخه‌های قبلی امضا شوند؛ در غیر این صورت به‌روزرسانی درجا توسط سیستم‌عامل رد می‌شود.
