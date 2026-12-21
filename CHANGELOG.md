# Changelog

## 1.0.12+112
- بازطراحی کامل رابط کاربری: هویت بصری تازه، صفحه خانه و دکمه اتصال، تنظیمات، عیب‌یابی و ناوبری موبایل و دسکتاپ، در تم تاریک و روشن.
- جداسازی کلید امضای فید از کلید امضای به‌روزرسانی؛ کلید فید دیگر در jobهایی که کانفیگ ناشناس اجرا می‌کنند حضور ندارد.
- کیفیت فید: حذف سرورهای بدون TLS، دامنه‌های ورودی `.ir` و سقف ۲ سرور برای هر UUID یا کلید Reality؛ سرور ردشده دیگر دوباره با برچسب «تأییدشده» منتشر نمی‌شود.
- انتشار فقط وقتی انجام می‌شود که همه فایل‌های مورد انتظار (نصاب ویندوز، APKها و `version.json`) موجود و غیرخالی باشند؛ انتشار خالی 1.0.11 تکرار نمی‌شود.
- رفع دو آسیب‌پذیری قابل‌دسترس در وابستگی‌های موتور (brotli و klauspost/compress) و به‌روزرسانی utls و پکیج‌های Flutter.
- مجوز محصول با واقعیت وابستگی‌ها هماهنگ شد: GPL-3.0 برای محصول لینک‌شده با sing-box و MIT برای سورس‌های خود پروژه، همراه فهرست مجوزهای شخص ثالث.
- حریم خصوصی اندروید: حذف ریشه پهن FileProvider، خاموش‌کردن پشتیبان ابری و حذف امضای debug از build انتشار.

## Unreleased (پیش از 1.0.12)
- Added security policy and release acceptance requirements.
- Added draft privacy notice, QA plan and pending test report.
- Added contribution guidance, known verification gaps, threat model and quality roadmap.

Historical release changes before 1.0.12 are not reconstructed here.
