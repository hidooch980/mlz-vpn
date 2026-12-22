# ساخت، امضا و انتشار MLZ VPN

این سند دستورهای تکرارپذیر برای ساخت ویندوز و اندروید، امضای بدون کلید ماندگار (keyless) و انتشار امن را توضیح می‌دهد.

## پیش‌نیازها
- Go **1.27.5+** (موج 2.5.0؛ `sigstore-go v1.4.2` حداقل Go 1.27.3 می‌خواهد و CI روی `1.27.x` است).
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
2. snapshot ریشهٔ اعتماد Sigstore را تازه کنید: `bash scripts/refresh-sigstore-trusted-root.sh` و diff را بررسی و commit کنید.
3. تگ `v1.0.12` را push کنید تا workflow، `version.json` و bundle امضای keyless آن (`version.json.sigstore.json`) و همهٔ assetها را بسازد و منتشر کند. انتشار فقط با push تگ انجام می‌شود؛ `workflow_dispatch` عمداً وجود ندارد، چون هویت keyless به ref گره خورده و کلاینت فقط `refs/tags/vX.Y.Z` را می‌پذیرد.
3. در ویندوز، برنامه فایل `windows_x64_setup` را دانلود و پس از بررسی SHA-256 اجرا می‌کند.
4. در اندروید، برنامه asset متناظر ABI (`android_arm64`، `android_armv7` یا `android_x86_64`) را دانلود می‌کند، SHA-256 را تطبیق می‌دهد و با `FileProvider` نصب را شروع می‌کند.

## امضا: فید با کلید، انتشار بدون کلید (keyless)

پروژه فقط **یک کلید ماندگار** دارد: کلید Ed25519 فید. برای انتشار **هیچ کلید خصوصی، secret یا environment لازم نیست و هیچ قدم دستی برای مالک وجود ندارد**: job انتشار در GitHub Actions با هویت OIDC کوتاه‌عمر خودش (Fulcio) و با cosign، بایت‌های دقیق `version.json` را امضا می‌کند و bundle آن را کنارش منتشر می‌کند (`version.json.sigstore.json`)؛ اثبات در لاگ شفافیت Rekor ثبت می‌شود. نشت کلید فید، که مرتباً در CI استفاده می‌شود، برای انتشار به‌روزرسانی جعلی کافی نیست، چون کلاینت برای آپدیت فقط هویت workflow انتشار را می‌پذیرد.

| مورد | امضا می‌کند | Secret در GitHub | کلاینت چطور بررسی می‌کند |
|---|---|---|---|
| Feed | `feeds/feed.v1.json` | `MLZ_FEED_PRIVKEY` (Repository secret) | `feedPublicKey` در `engine/cmd/mlz-engine/main.go` و `engine/mobile/api.go` |
| Release (keyless) | `version.json` + bundle کنارش | **هیچ‌کدام**؛ فقط `permissions: id-token: write` در job انتشار | bundle با `sigstore-go` و ریشهٔ اعتماد جاسازی‌شده بررسی می‌شود؛ هویت دقیق: SAN برابر `https://github.com/hidooch980/mlz-vpn/.github/workflows/release.yml@refs/tags/vX.Y.Z` و issuer برابر `https://token.actions.githubusercontent.com`، همراه اثبات Rekor و timestamp معتبر. هر مغایرت = رد آپدیت (fail-closed) |

`version.json` دیگر فیلد `signature` ندارد. کلاینت bundle را از همان آینه‌ای می‌گیرد که مانیفست را گرفته (`version.json.sigstore.json`) و پیش از خواندن مانیفست، روی همهٔ آینه‌ها با failover بررسی می‌کند.

### ریشهٔ اعتماد Sigstore (snapshot جاسازی‌شده)
کلاینت برای بررسی آفلاین، snapshot فایل `trusted_root.json` سیگ‌استور (Fulcio/Rekor/CT/TSA) را در `engine/pkg/updater/trusted_root.json` جاسازی کرده است. پیش از هر انتشار آن را تازه کنید:

```bash
bash scripts/refresh-sigstore-trusted-root.sh
```

اسکریپت با کلاینت TUF خود `sigstore-go` فایل را می‌گیرد و بررسی می‌کند؛ diff را مثل هر تغییر لنگر اعتماد بازبینی و commit کنید. محدودیت صادقانه: اگر snapshot کهنه شود و Sigstore مادهٔ اعتماد تازه‌ای بچرخاند، کلاینت‌های قدیمی bundleهای تازه را رد می‌کنند (fail-closed، نه پذیرش ناامن) و کاربر باید نسخهٔ تازه را دستی دانلود کند. به همین دلیل تازه‌سازی snapshot بخشی از چک‌لیست هر انتشار است. همچنین اگر Sigstore لاگ پیش‌فرض را از Rekor v1 به v2 تغییر دهد، کلاینت‌های با `sigstore-go v1.0.0` bundle تازه را رد می‌کنند تا کتابخانه در نسخهٔ بعدی به‌روز شود.

### کلید فید
```powershell
cd feeds
go run ./cmd/keygen -purpose feed
```
دو خط چاپ می‌شود: `MLZ_FEED_PRIVKEY` (فقط در GitHub Secrets، هرگز در مخزن، چت یا فایل محلی) و `MLZ_FEED_PUBKEY` (در کد قرار می‌گیرد). گزینهٔ `-purpose release` حذف شده است؛ برای انتشار کلیدی ساخته نمی‌شود.

### کلاینت‌های قدیمی (≤1.0.10)
کلاینت‌های 1.0.10 و قبل‌تر این مانیفست keyless را نمی‌پذیرند (آن‌ها امضای Ed25519 داخل `version.json` را انتظار دارند). برای آن‌ها به‌روزرسانی خودکار ممکن نیست و **دانلود دستی نسخهٔ تازه لازم است**؛ امضای پل با کلید فید عمداً انجام نمی‌شود.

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
workflow `.github/workflows/release.yml` با push تگ `v*` اجرا می‌شود. برای امضای مانیفست هیچ secret یا environment لازم نیست (keyless). Secretهای لازم فقط برای امضای APK اندروید است:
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
- کلاینت فید را با کلید عمومی فید و `version.json` را با bundle keyless آن (هویت دقیق workflow انتشار + Rekor + timestamp) بررسی می‌کند؛ امضای نامعتبر، فید قدیمی‌تر از TTL یا rollback رد می‌شود.
- نصب‌کنندهٔ ویندوز و APKها باید با کلید یکسان نسخه‌های قبلی امضا شوند؛ در غیر این صورت به‌روزرسانی درجا توسط سیستم‌عامل رد می‌شود.
