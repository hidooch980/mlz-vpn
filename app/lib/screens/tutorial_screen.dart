import 'package:material_ui/material_ui.dart';

import '../theme/mlz_theme.dart';

/// Wave 2.4.0 Persian step-by-step tutorial: connecting, choosing a
/// country/mode, internet shutdowns, and diagnostics/reporting.
/// Icons + short texts only, no claim the app cannot keep.
class TutorialScreen extends StatelessWidget {
  const TutorialScreen({super.key});

  static const _steps = <(IconData, String, String)>[
    (
      Icons.power_settings_new_rounded,
      'گام ۱: وصل شدن',
      'در صفحهٔ خانه روی دکمهٔ بزرگ «اتصال» بزنید. برنامه خودش سرورهای '
          'سالم را می‌آزماید و بهترین مسیر را انتخاب می‌کند؛ هیچ تنظیم '
          'دستی لازم نیست. وقتی سبز شد و «متصل» را دیدید، اتصال امن '
          'برقرار است.',
    ),
    (
      Icons.public_rounded,
      'گام ۲: انتخاب کشور و حالت',
      'اگر کشور خاصی می‌خواهید، از «کشور اتصال» در خانه انتخابش کنید؛ '
          'عدد کنار هر کشور پینگ واقعی اندازه‌گیری‌شده است. از «حالت / '
          'هسته» هم می‌توانید پروفایل آماده بردارید: بازی برای کمترین '
          'پینگ، استریم برای ویدیو، بانکی برای نشست پایدار و ضدفیلتر '
          'برای شبکه‌های سخت. «اتوماتیک هوشمند» برای بیشتر وقت‌ها '
          'بهترین انتخاب است.',
    ),
    (
      Icons.verified_user_outlined,
      'گام ۳: مطمئن شدن از اتصال',
      'روی کارت آی‌پی در خانه بزنید تا آی‌پی خروج و کشورش را ببینید. '
          'سایت‌های ایرانی (.ir) مستقیم باز می‌شوند تا بانک و خدمات '
          'داخلی کند نشوند؛ بقیه از تونل امن می‌روند.',
    ),
    (
      Icons.signal_wifi_off_rounded,
      'گام ۴: هنگام قطعی یا فیلترینگ شدید',
      'اگر اینترنت قطع یا خیلی محدود شد، برنامه خودش به‌سراغ مسیرهای '
          'زمان قطعی می‌رود و برنامهٔ قطعی جاری را در صفحهٔ عیب‌یابی '
          'نشان می‌دهد. کافی است یک بار وصل شوید و صبر کنید؛ جستجوی '
          'مسیر در قطعی ممکن است چند دقیقه طول بکشد. اگر وصل نشد، '
          'حالت «پروفایل اضطراری» را امتحان کنید.',
    ),
    (
      Icons.health_and_safety_outlined,
      'گام ۵: عیب‌یابی و گزارش',
      'از تنظیمات، «عیب‌یابی هوشمند و خودترمیمی» را باز کنید: ۹ بررسی '
          'خودکار اجرا می‌شود، تست سرعت واقعی، بررسی نشت DNS/IP و '
          'خودآزمایی کلید قطع هم همان‌جاست. دکمهٔ «کپی گزارش عیب‌یابی» '
          'گزارشی بدون اطلاعات شخصی و بدون کانفیگ سرور می‌سازد که '
          'می‌توانید برای پشتیبانی بفرستید.',
    ),
    (
      Icons.visibility_off_rounded,
      'گام ۶: حریم خصوصی بیشتر',
      'در تنظیمات، «حالت ناشناس کامل» را روشن کنید تا یادگیری، '
          'تاریخچه و آمار ثبت نشوند و قبلی‌ها پاک شوند. برای گوشی‌های '
          'ضعیف هم «نسخه سبک» انیمیشن و بررسی‌های پس‌زمینه را کم '
          'می‌کند تا باتری و پردازنده کمتر مصرف شود.',
    ),
  ];

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    return Scaffold(
      backgroundColor: c.canvas,
      body: AuroraBackground(
        child: SafeArea(
          child: Directionality(
            textDirection: TextDirection.rtl,
            child: Center(
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 660),
                child: ListView(
                  padding: const EdgeInsets.fromLTRB(18, 12, 18, 34),
                  children: [
                    Row(
                      children: [
                        GlassIconButton(
                          tooltip: 'بازگشت',
                          onPressed: () => Navigator.of(context).maybePop(),
                          icon: Icons.arrow_forward_rounded,
                        ),
                        const SizedBox(width: 12),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                'آموزش گام‌به‌گام MLZ VPN',
                                style: TextStyle(
                                  color: c.textPrimary,
                                  fontSize: 19,
                                  fontWeight: FontWeight.w900,
                                  height: 1.35,
                                ),
                              ),
                              Text(
                                'از اولین اتصال تا عیب‌یابی هنگام قطعی اینترنت',
                                style: TextStyle(
                                    color: c.textMuted, fontSize: 11.5),
                              ),
                            ],
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 18),
                    for (var i = 0; i < _steps.length; i++) ...[
                      SpatialGlassCard(
                        padding: const EdgeInsets.all(18),
                        child: Row(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            IconBadge(
                                icon: _steps[i].$1,
                                color: c.brandPrimary,
                                size: 48),
                            const SizedBox(width: 13),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Text(
                                    _steps[i].$2,
                                    style: TextStyle(
                                      color: c.textPrimary,
                                      fontSize: 15,
                                      fontWeight: FontWeight.w900,
                                      height: 1.45,
                                    ),
                                  ),
                                  const SizedBox(height: 5),
                                  Text(
                                    _steps[i].$3,
                                    style: TextStyle(
                                        color: c.textMuted,
                                        fontSize: 12.5,
                                        height: 1.85),
                                  ),
                                ],
                              ),
                            ),
                          ],
                        ),
                      ),
                      const SizedBox(height: 12),
                    ],
                    SpatialGlassCard(
                      padding: const EdgeInsets.all(15),
                      accent: c.connectedGlow,
                      child: Row(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          IconBadge(
                              icon: Icons.favorite_rounded,
                              color: c.connectedGlow,
                              size: 38),
                          const SizedBox(width: 11),
                          Expanded(
                            child: Text(
                              'MLZ VPN رایگان است و رایگان می‌ماند؛ هیچ نسخهٔ '
                              'پولی یا اشتراکی در کار نیست. اگر به دردتان '
                              'خورد، از تنظیمات با «معرفی به دوست» لینک '
                              'دانلود رسمی را برای دیگران بفرستید.',
                              style: TextStyle(
                                  color: c.textMuted,
                                  fontSize: 12,
                                  height: 1.8),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}
