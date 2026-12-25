/// Wave 1.3.0 i18n: Persian (default, existing texts preserved exactly),
/// complete English for the main strings, and a Balochi draft
/// (Makrani/Saravani) for the main strings, honestly labelled as a draft
/// pending native-speaker review wherever it is offered.
/// Competitor-gap wave adds Arabic, Turkish, Russian and Urdu for the
/// main strings; they are labelled partial in settings because deeper
/// screens may still show Persian, and any missing key falls back to
/// Persian instead of showing a blank.
///
/// Framework locale: Balochi has no flutter_localizations delegate, so
/// the MaterialApp locale stays fa-IR for system widgets while our own
/// strings and RTL direction come from [AppLanguage]. Arabic and Urdu
/// are RTL; English, Turkish and Russian are LTR.
library;

import 'package:material_ui/material_ui.dart';

enum AppLanguage {
  fa('fa', 'فارسی', TextDirection.rtl),
  en('en', 'English', TextDirection.ltr),

  /// Draft translation (Makrani/Saravani), pending native review.
  bal('bal', 'بلوچی (پیش‌نویس مکرانی/سراوانی)', TextDirection.rtl),
  ar('ar', 'العربية', TextDirection.rtl),
  tr('tr', 'Türkçe', TextDirection.ltr),
  ru('ru', 'Русский', TextDirection.ltr),
  ur('ur', 'اردو', TextDirection.rtl);

  final String code;
  final String nativeName;
  final TextDirection direction;
  const AppLanguage(this.code, this.nativeName, this.direction);

  bool get isRtl => direction == TextDirection.rtl;
  bool get isDraft => this == AppLanguage.bal;

  /// Main strings translated, deeper screens may still show Persian.
  /// Labelled honestly in settings (never presented as complete).
  bool get isPartial => switch (this) {
    AppLanguage.ar ||
    AppLanguage.tr ||
    AppLanguage.ru ||
    AppLanguage.ur => true,
    _ => false,
  };

  /// Locale handed to MaterialApp (framework widgets only).
  Locale get frameworkLocale => switch (this) {
    AppLanguage.en => const Locale('en', 'US'),
    AppLanguage.ar => const Locale('ar'),
    AppLanguage.tr => const Locale('tr'),
    AppLanguage.ru => const Locale('ru'),
    AppLanguage.ur => const Locale('ur'),
    _ => const Locale('fa', 'IR'),
  };

  static AppLanguage fromCode(String? code) => switch (code) {
    'en' => AppLanguage.en,
    'bal' => AppLanguage.bal,
    'ar' => AppLanguage.ar,
    'tr' => AppLanguage.tr,
    'ru' => AppLanguage.ru,
    'ur' => AppLanguage.ur,
    _ => AppLanguage.fa,
  };
}

/// Main UI strings. Persian values are the exact texts the app already
/// shipped (tests pin several of them); English is complete for these
/// keys; Balochi is a labelled draft and falls back to Persian for any
/// key not yet translated rather than showing a blank.
class AppStrings {
  final AppLanguage language;
  const AppStrings(this.language);

  static const _fa = <String, String>{
    'home': 'خانه',
    'servers': 'سرورها',
    'connectedPill': 'متصل',
    'settings': 'تنظیمات',
    'connect': 'اتصال',
    'disconnect': 'قطع اتصال',
    'connecting': 'در حال اتصال',
    'connectedHeadline': 'اتصال شما امن است',
    'connectingHeadline': 'در حال یافتن بهترین مسیر',
    'healingHeadline': 'در حال ترمیم خودکار',
    'errorHeadline': 'اتصال برقرار نشد',
    'disconnectedHeadline': 'آمادهٔ اتصال امن',
    'disconnectedSubline':
        'بدون هیچ تنظیم دستی؛ بهترین سرور خودکار انتخاب می‌شود',
    'connectingSubline':
        'سرورها آزموده می‌شوند تا سریع‌ترین مسیر امن انتخاب شود',
    'secureAuto': 'اتصال امن و خودکار',
    'protected': 'محافظت فعال',
    'ready': 'آماده اتصال',
    'settingsTitle': 'تنظیمات و ابزارها',
    'settingsSubtitle': 'ظاهر، رفتار شبکه و ابزارهای هوشمند در یک جا',
    'language': 'زبان برنامه',
    'languageSubtitle':
        'فارسی، انگلیسی، بلوچی (پیش‌نویس)، عربی، ترکی، روسی یا اردو',
    'balochiDraftNote': 'ترجمهٔ بلوچی پیش‌نویس مکرانی/سراوانی است و هنوز بازبینی گویشور بومی نشده؛ برخی متن‌ها فارسی می‌مانند.',
    'profiles': 'پروفایل‌های آماده',
    'profileGaming': 'بازی',
    'profileStreaming': 'استریم',
    'profileBanking': 'بانکی',
    'profileAntiFilter': 'ضدفیلتر',
    'splitTitle': 'تقسیم تونل به‌ازای هر برنامه',
    'splitSubtitle': 'انتخاب کنید کدام برنامه‌ها از VPN بروند و کدام مستقیم',
    'personalTitle': 'سرورهای شخصی من',
    'personalSubtitle':
        'کانفیگ یا اشتراک خودتان کنار فید عمومی، با همان تست و رتبه‌بندی',
    'personalLabel': 'شخصی',
    'dedicatedLabel': 'سرور اختصاصی SHAH',
    'usageTitle': 'آمار مصرف و تاریخچهٔ اتصال',
    'usageSubtitle':
        'حجم روزانه و جلسه‌های اخیر، فقط بر اساس اندازه‌گیری واقعی',
    'noData': 'بدون داده',
    'today': 'امروز',
    'download': 'دریافت',
    'upload': 'ارسال',
    'add': 'افزودن',
    'edit': 'ویرایش',
    'delete': 'حذف',
    'save': 'ذخیره',
    'cancel': 'انصراف',
    'test': 'تست سرورها',
    'theme': 'تم برنامه',
    'partialTranslationNote': 'این ترجمه رشته‌های اصلی را پوشش می‌دهد؛ بعضی متن‌های عمیق‌تر برنامه ممکن است فارسی بمانند.',
    'blockAdsTitle': 'مسدودکننده تبلیغ و بدافزار',
    'blockAdsSubtitle': 'دامنه‌های شناخته‌شدهٔ تبلیغ، ردیاب و مخرب در DNS مسدود می‌شوند (پیش‌فرض روشن)؛ از اتصال بعدی اعمال می‌شود',
    'multihopTitle': 'چندپرشی (دو سرور پشت سر هم)',
    'multihopSubtitle': 'ترافیک از دو سرور جدا می‌گذرد؛ حریم خصوصی بیشتر ولی معمولاً کندتر و پینگ بالاتر است (پیش‌فرض خاموش)؛ از اتصال بعدی اعمال می‌شود و اگر سرور دوم نبود تک‌پرشی ادامه می‌یابد',
    'helpTitle': 'راهنما و پشتیبانی',
    'helpSubtitle': 'آموزش، عیب‌یابی، گزارش مشکل و لینک‌های رسمی',
  };

  static const _en = <String, String>{
    'home': 'Home',
    'servers': 'Servers',
    'connectedPill': 'Connected',
    'settings': 'Settings',
    'connect': 'Connect',
    'disconnect': 'Disconnect',
    'connecting': 'Connecting',
    'connectedHeadline': 'Your connection is secure',
    'connectingHeadline': 'Finding the best route',
    'healingHeadline': 'Auto-repairing',
    'errorHeadline': 'Connection failed',
    'disconnectedHeadline': 'Ready for a secure connection',
    'disconnectedSubline':
        'No manual setup; the best server is chosen automatically',
    'connectingSubline': 'Servers are tested to pick the fastest safe route',
    'secureAuto': 'Secure, automatic connection',
    'protected': 'Protection active',
    'ready': 'Ready to connect',
    'settingsTitle': 'Settings & tools',
    'settingsSubtitle':
        'Appearance, network behaviour and smart tools in one place',
    'language': 'App language',
    'languageSubtitle':
        'Persian, English, Balochi (draft), Arabic, Turkish, Russian or Urdu',
    'balochiDraftNote': 'The Balochi translation is a Makrani/Saravani draft pending native-speaker review; some texts stay in Persian.',
    'profiles': 'Ready profiles',
    'profileGaming': 'Gaming',
    'profileStreaming': 'Streaming',
    'profileBanking': 'Banking',
    'profileAntiFilter': 'Anti-filter',
    'splitTitle': 'Per-app split tunneling',
    'splitSubtitle': 'Choose which apps use the VPN and which go direct',
    'personalTitle': 'My personal servers',
    'personalSubtitle': 'Your own config or subscription beside the public feed, with the same testing and ranking',
    'personalLabel': 'Personal',
    'dedicatedLabel': 'SHAH dedicated server',
    'usageTitle': 'Usage & connection history',
    'usageSubtitle': 'Daily volume and recent sessions, measured only',
    'noData': 'No data',
    'today': 'Today',
    'download': 'Download',
    'upload': 'Upload',
    'add': 'Add',
    'edit': 'Edit',
    'delete': 'Delete',
    'save': 'Save',
    'cancel': 'Cancel',
    'test': 'Test servers',
    'theme': 'App theme',
    'partialTranslationNote': 'This translation covers the main strings; some deeper texts may stay in Persian.',
    'blockAdsTitle': 'Ad & malware blocker',
    'blockAdsSubtitle': 'Known ad, tracker and malware domains are blocked at DNS (on by default); applies on the next connect',
    'multihopTitle': 'Multihop (two servers in a row)',
    'multihopSubtitle': 'Traffic passes through two separate servers; more privacy but usually slower with higher ping (off by default); applies on the next connect and falls back to single-hop if no second server exists',
    'helpTitle': 'Help & support',
    'helpSubtitle': 'Tutorial, diagnostics, problem report and official links',
  };

  // Balochi draft (Makrani/Saravani, Arabic script). Draft only: wording
  // needs native-speaker review; missing keys fall back to Persian.
  static const _bal = <String, String>{
    'home': 'لوگ',
    'servers': 'سرور',
    'connectedPill': 'وصل',
    'settings': 'ترتیب',
    'connect': 'وصل کن',
    'disconnect': 'قطع کن',
    'connecting': 'وصل بوّگ ءَ انت',
    'connectedHeadline': 'تئی رابطہ امن انت',
    'connectingHeadline': 'بہترین راہ ءَ شوہازگ ءَ انت',
    'healingHeadline': 'وت مرمّت بوّگ ءَ انت',
    'errorHeadline': 'رابطہ نہ بوت',
    'disconnectedHeadline': 'امن رابطہ ءَ تیار انت',
    'secureAuto': 'امن ءُ وتکار رابطہ',
    'protected': 'پانک فعال انت',
    'ready': 'وصل بوّگ ءَ تیار',
    'settingsTitle': 'ترتیب ءُ ابزار',
    'language': 'برنامه ءِ زبان',
    'profiles': 'تیار پروفایل',
    'profileGaming': 'لیب',
    'profileStreaming': 'استریم',
    'profileBanking': 'بانکی',
    'profileAntiFilter': 'ضدفیلتر',
    'splitTitle': 'ہر برنامه ءَ جتا راہ',
    'personalTitle': 'منی وتئی سرور',
    'personalLabel': 'وتئی',
    'dedicatedLabel': 'SHAH ءِ خاص سرور',
    'usageTitle': 'مصرف ءُ رابطہ ءِ تاریخ',
    'noData': 'داده نیست',
    'today': 'مروچی',
    'download': 'گیپتگ',
    'upload': 'دیم داتگ',
    'add': 'زیاد کن',
    'edit': 'بدل کن',
    'delete': 'گم کن',
    'save': 'ذخیره کن',
    'cancel': 'یل کن',
    'test': 'سروراں چکاس',
    'theme': 'برنامه ءِ تم',
  };

  // Arabic (RTL). Main strings only; labelled partial in settings,
  // missing keys fall back to Persian.
  static const _ar = <String, String>{
    'home': 'الرئيسية',
    'servers': 'الخوادم',
    'connectedPill': 'متصل',
    'settings': 'الإعدادات',
    'connect': 'اتصل الآن',
    'disconnect': 'قطع الاتصال',
    'connecting': 'جارٍ الاتصال',
    'connectedHeadline': 'اتصالك آمن',
    'connectingHeadline': 'جارٍ البحث عن أفضل مسار',
    'healingHeadline': 'جارٍ الإصلاح التلقائي',
    'errorHeadline': 'فشل الاتصال',
    'disconnectedHeadline': 'جاهز لاتصال آمن',
    'disconnectedSubline': 'بدون أي إعداد يدوي؛ يُختار أفضل خادم تلقائيًا',
    'connectingSubline': 'تُختبر الخوادم لاختيار أسرع مسار آمن',
    'secureAuto': 'اتصال آمن وتلقائي',
    'protected': 'الحماية مفعّلة',
    'ready': 'جاهز للاتصال',
    'settingsTitle': 'الإعدادات والأدوات',
    'settingsSubtitle': 'المظهر وسلوك الشبكة والأدوات الذكية في مكان واحد',
    'language': 'لغة التطبيق',
    'languageSubtitle': 'الفارسية أو الإنجليزية أو البلوشية (مسودة) أو العربية أو التركية أو الروسية أو الأردية',
    'partialTranslationNote': 'تغطي هذه الترجمة النصوص الرئيسية؛ قد تبقى بعض النصوص الأعمق بالفارسية.',
    'profiles': 'ملفات جاهزة',
    'profileGaming': 'الألعاب',
    'profileStreaming': 'البث',
    'profileBanking': 'المصرفي',
    'profileAntiFilter': 'مكافحة الحجب',
    'splitTitle': 'تقسيم النفق لكل تطبيق',
    'splitSubtitle': 'اختر التطبيقات التي تمر عبر VPN والتي تتصل مباشرة',
    'personalTitle': 'خوادمي الشخصية',
    'personalSubtitle':
        'إعدادك أو اشتراكك بجانب الخلاصة العامة، بنفس الاختبار والترتيب',
    'personalLabel': 'شخصي',
    'dedicatedLabel': 'خادم SHAH مخصص',
    'usageTitle': 'الاستهلاك وسجل الاتصال',
    'usageSubtitle': 'الحجم اليومي والجلسات الأخيرة، بالقياس الفعلي فقط',
    'noData': 'لا توجد بيانات',
    'today': 'اليوم',
    'download': 'تنزيل',
    'upload': 'رفع',
    'add': 'إضافة',
    'edit': 'تعديل',
    'delete': 'حذف',
    'save': 'حفظ',
    'cancel': 'إلغاء',
    'test': 'اختبار الخوادم',
    'theme': 'مظهر التطبيق',
    'blockAdsTitle': 'حاجب الإعلانات والبرمجيات الخبيثة',
    'blockAdsSubtitle': 'تُحجب نطاقات الإعلانات والتتبع والخبيثة المعروفة في DNS (مفعّل افتراضيًا)؛ يُطبق عند الاتصال التالي',
    'multihopTitle': 'متعدد القفزات (خادمان متتاليان)',
    'multihopSubtitle': 'يمر المرور عبر خادمين منفصلين؛ خصوصية أكثر لكنه عادة أبطأ وبزمن استجابة أعلى (معطّل افتراضيًا)؛ يُطبق عند الاتصال التالي ويرجع لقفزة واحدة إن لم يوجد خادم ثانٍ',
    'helpTitle': 'المساعدة والدعم',
    'helpSubtitle': 'الدليل والتشخيص والإبلاغ عن مشكلة والروابط الرسمية',
  };

  // Turkish (LTR). Main strings only; labelled partial in settings.
  static const _tr = <String, String>{
    'home': 'Ana sayfa',
    'servers': 'Sunucular',
    'connectedPill': 'Bağlı',
    'settings': 'Ayarlar',
    'connect': 'Bağlan',
    'disconnect': 'Bağlantıyı kes',
    'connecting': 'Bağlanıyor',
    'connectedHeadline': 'Bağlantınız güvenli',
    'connectingHeadline': 'En iyi yol aranıyor',
    'healingHeadline': 'Otomatik onarılıyor',
    'errorHeadline': 'Bağlantı kurulamadı',
    'disconnectedHeadline': 'Güvenli bağlantıya hazır',
    'disconnectedSubline': 'Manuel ayar yok; en iyi sunucu otomatik seçilir',
    'connectingSubline': 'En hızlı güvenli yol için sunucular test ediliyor',
    'secureAuto': 'Güvenli ve otomatik bağlantı',
    'protected': 'Koruma etkin',
    'ready': 'Bağlanmaya hazır',
    'settingsTitle': 'Ayarlar ve araçlar',
    'settingsSubtitle': 'Görünüm, ağ davranışı ve akıllı araçlar tek yerde',
    'language': 'Uygulama dili',
    'languageSubtitle': 'Farsça, İngilizce, Beluçça (taslak), Arapça, Türkçe, Rusça veya Urduca',
    'partialTranslationNote': 'Bu çeviri ana metinleri kapsar; bazı ayrıntılı metinler Farsça kalabilir.',
    'profiles': 'Hazır profiller',
    'profileGaming': 'Oyun',
    'profileStreaming': 'Yayın',
    'profileBanking': 'Bankacılık',
    'profileAntiFilter': 'Filtre karşıtı',
    'splitTitle': 'Uygulama başına bölünmüş tünel',
    'splitSubtitle':
        'Hangi uygulamaların VPN, hangilerinin doğrudan gideceğini seçin',
    'personalTitle': 'Kişisel sunucularım',
    'personalSubtitle': 'Kendi yapılandırmanız veya aboneliğiniz, genel akışın yanında aynı test ve sıralamayla',
    'personalLabel': 'Kişisel',
    'dedicatedLabel': 'SHAH özel sunucu',
    'usageTitle': 'Kullanım ve bağlantı geçmişi',
    'usageSubtitle': 'Günlük hacim ve son oturumlar, yalnızca ölçülen değerler',
    'noData': 'Veri yok',
    'today': 'Bugün',
    'download': 'İndirme',
    'upload': 'Yükleme',
    'add': 'Ekle',
    'edit': 'Düzenle',
    'delete': 'Sil',
    'save': 'Kaydet',
    'cancel': 'Vazgeç',
    'test': 'Sunucuları test et',
    'theme': 'Uygulama teması',
    'blockAdsTitle': 'Reklam ve kötü amaçlı yazılım engelleyici',
    'blockAdsSubtitle': 'Bilinen reklam, izleyici ve kötü amaçlı alan adları DNS düzeyinde engellenir (varsayılan açık); sonraki bağlantıda uygulanır',
    'multihopTitle': 'Çok atlamalı (arka arkaya iki sunucu)',
    'multihopSubtitle': 'Trafik iki ayrı sunucudan geçer; daha fazla gizlilik ama genellikle daha yavaş ve ping daha yüksek (varsayılan kapalı); sonraki bağlantıda uygulanır, ikinci sunucu yoksa tek atlamaya döner',
    'helpTitle': 'Yardım ve destek',
    'helpSubtitle': 'Eğitim, tanılama, sorun bildirimi ve resmi bağlantılar',
  };

  // Russian (LTR). Main strings only; labelled partial in settings.
  static const _ru = <String, String>{
    'home': 'Главная',
    'servers': 'Серверы',
    'connectedPill': 'Подключено',
    'settings': 'Настройки',
    'connect': 'Подключить',
    'disconnect': 'Отключить',
    'connecting': 'Подключение',
    'connectedHeadline': 'Ваше соединение защищено',
    'connectingHeadline': 'Ищем лучший маршрут',
    'healingHeadline': 'Автовосстановление',
    'errorHeadline': 'Не удалось подключиться',
    'disconnectedHeadline': 'Готово к безопасному подключению',
    'disconnectedSubline':
        'Без ручной настройки; лучший сервер выбирается автоматически',
    'connectingSubline':
        'Серверы проверяются, чтобы выбрать самый быстрый безопасный маршрут',
    'secureAuto': 'Безопасное автоматическое подключение',
    'protected': 'Защита активна',
    'ready': 'Готово к подключению',
    'settingsTitle': 'Настройки и инструменты',
    'settingsSubtitle':
        'Внешний вид, поведение сети и умные инструменты в одном месте',
    'language': 'Язык приложения',
    'languageSubtitle': 'Персидский, английский, белуджский (черновик), арабский, турецкий, русский или урду',
    'partialTranslationNote': 'Этот перевод охватывает основные строки; некоторые подробные тексты могут остаться на персидском.',
    'profiles': 'Готовые профили',
    'profileGaming': 'Игры',
    'profileStreaming': 'Стриминг',
    'profileBanking': 'Банки',
    'profileAntiFilter': 'Антифильтр',
    'splitTitle': 'Раздельный туннель по приложениям',
    'splitSubtitle':
        'Выберите, какие приложения идут через VPN, а какие напрямую',
    'personalTitle': 'Мои личные серверы',
    'personalSubtitle': 'Ваша конфигурация или подписка рядом с публичной лентой, с теми же тестами и рейтингом',
    'personalLabel': 'Личный',
    'dedicatedLabel': 'Выделенный сервер SHAH',
    'usageTitle': 'Трафик и история подключений',
    'usageSubtitle':
        'Дневной объём и последние сессии, только измеренные значения',
    'noData': 'Нет данных',
    'today': 'Сегодня',
    'download': 'Загрузка',
    'upload': 'Отдача',
    'add': 'Добавить',
    'edit': 'Изменить',
    'delete': 'Удалить',
    'save': 'Сохранить',
    'cancel': 'Отмена',
    'test': 'Проверить серверы',
    'theme': 'Тема приложения',
    'blockAdsTitle': 'Блокировщик рекламы и вредоносных доменов',
    'blockAdsSubtitle': 'Известные рекламные, трекерные и вредоносные домены блокируются на уровне DNS (включено по умолчанию); применяется при следующем подключении',
    'multihopTitle': 'Мультихоп (два сервера подряд)',
    'multihopSubtitle': 'Трафик проходит через два отдельных сервера; больше приватности, но обычно медленнее и выше пинг (выключено по умолчанию); применяется при следующем подключении, без второго сервера — обычный режим',
    'helpTitle': 'Справка и поддержка',
    'helpSubtitle':
        'Обучение, диагностика, сообщение о проблеме и официальные ссылки',
  };

  // Urdu (RTL). Main strings only; labelled partial in settings.
  static const _ur = <String, String>{
    'home': 'ہوم',
    'servers': 'سرورز',
    'connectedPill': 'منسلک',
    'settings': 'ترتیبات',
    'connect': 'منسلک کریں',
    'disconnect': 'منقطع کریں',
    'connecting': 'منسلک ہو رہا ہے',
    'connectedHeadline': 'آپ کا کنکشن محفوظ ہے',
    'connectingHeadline': 'بہترین راستہ تلاش ہو رہا ہے',
    'healingHeadline': 'خودکار مرمت جاری ہے',
    'errorHeadline': 'کنکشن نہیں ہوا',
    'disconnectedHeadline': 'محفوظ کنکشن کے لیے تیار',
    'disconnectedSubline':
        'بغیر دستی ترتیب کے؛ بہترین سرور خودکار منتخب ہوتا ہے',
    'connectingSubline': 'تیز ترین محفوظ راستے کے لیے سرورز آزمائے جا رہے ہیں',
    'secureAuto': 'محفوظ اور خودکار کنکشن',
    'protected': 'حفاظت فعال ہے',
    'ready': 'منسلک ہونے کے لیے تیار',
    'settingsTitle': 'ترتیبات اور اوزار',
    'settingsSubtitle': 'ظاہری شکل، نیٹ ورک رویہ اور ذہین اوزار ایک ہی جگہ',
    'language': 'ایپ کی زبان',
    'languageSubtitle':
        'فارسی، انگریزی، بلوچی (مسودہ)، عربی، ترکی، روسی یا اردو',
    'partialTranslationNote':
        'یہ ترجمہ مرکزی عبارتوں کا ہے؛ کچھ تفصیلی متن فارسی رہ سکتے ہیں۔',
    'profiles': 'تیار پروفائلز',
    'profileGaming': 'گیمنگ',
    'profileStreaming': 'اسٹریمنگ',
    'profileBanking': 'بینکاری',
    'profileAntiFilter': 'اینٹی فلٹر',
    'splitTitle': 'ہر ایپ کے لیے تقسیم شدہ سرنگ',
    'splitSubtitle':
        'منتخب کریں کون سی ایپس VPN سے اور کون سی براہِ راست جائیں',
    'personalTitle': 'میرے ذاتی سرورز',
    'personalSubtitle': 'آپ کی اپنی ترتیب یا رکنیت عوامی فیڈ کے ساتھ، اسی جانچ اور درجہ بندی کے ساتھ',
    'personalLabel': 'ذاتی',
    'dedicatedLabel': 'SHAH مخصوص سرور',
    'usageTitle': 'استعمال اور کنکشن کی تاریخ',
    'usageSubtitle': 'روزانہ حجم اور حالیہ سیشنز، صرف ناپی گئی قدریں',
    'noData': 'کوئی ڈیٹا نہیں',
    'today': 'آج',
    'download': 'ڈاؤن لوڈ',
    'upload': 'اپ لوڈ',
    'add': 'شامل کریں',
    'edit': 'ترمیم',
    'delete': 'حذف کریں',
    'save': 'محفوظ کریں',
    'cancel': 'منسوخ',
    'test': 'سرورز آزمائیں',
    'theme': 'ایپ کی تھیم',
    'blockAdsTitle': 'اشتہار اور نقصان دہ ڈومین روکنے والا',
    'blockAdsSubtitle': 'معروف اشتہاری، ٹریکر اور نقصان دہ ڈومین DNS پر روکے جاتے ہیں (بطورِ ڈیفالٹ آن)؛ اگلے کنکشن پر لاگو ہوتا ہے',
    'multihopTitle': 'ملٹی ہاپ (دو سرور یکے بعد دیگرے)',
    'multihopSubtitle': 'ٹریفک دو الگ سرورز سے گزرتی ہے؛ زیادہ پرائیویسی مگر عموماً سست اور پنگ زیادہ (بطورِ ڈیفالٹ آف)؛ اگلے کنکشن پر لاگو ہوتا ہے اور دوسرا سرور نہ ہو تو سنگل ہاپ جاری رہتا ہے',
    'helpTitle': 'مدد اور معاونت',
    'helpSubtitle': 'رہنمائی، تشخیص، مسئلے کی رپورٹ اور سرکاری لنکس',
  };

  String _get(String key) {
    final table = switch (language) {
      AppLanguage.fa => _fa,
      AppLanguage.en => _en,
      AppLanguage.bal => _bal,
      AppLanguage.ar => _ar,
      AppLanguage.tr => _tr,
      AppLanguage.ru => _ru,
      AppLanguage.ur => _ur,
    };
    return table[key] ?? _fa[key] ?? key;
  }

  String get home => _get('home');
  String get servers => _get('servers');
  String get connectedPill => _get('connectedPill');
  String get settings => _get('settings');
  String get connect => _get('connect');
  String get disconnect => _get('disconnect');
  String get connecting => _get('connecting');
  String get connectedHeadline => _get('connectedHeadline');
  String get connectingHeadline => _get('connectingHeadline');
  String get healingHeadline => _get('healingHeadline');
  String get errorHeadline => _get('errorHeadline');
  String get disconnectedHeadline => _get('disconnectedHeadline');
  String get disconnectedSubline => _get('disconnectedSubline');
  String get connectingSubline => _get('connectingSubline');
  String get secureAuto => _get('secureAuto');
  String get protectedLabel => _get('protected');
  String get readyLabel => _get('ready');
  String get settingsTitle => _get('settingsTitle');
  String get settingsSubtitle => _get('settingsSubtitle');
  String get languageLabel => _get('language');
  String get languageSubtitle => _get('languageSubtitle');
  String get balochiDraftNote => _get('balochiDraftNote');
  String get profiles => _get('profiles');
  String get profileGaming => _get('profileGaming');
  String get profileStreaming => _get('profileStreaming');
  String get profileBanking => _get('profileBanking');
  String get profileAntiFilter => _get('profileAntiFilter');
  String get splitTitle => _get('splitTitle');
  String get splitSubtitle => _get('splitSubtitle');
  String get personalTitle => _get('personalTitle');
  String get personalSubtitle => _get('personalSubtitle');
  String get personalLabel => _get('personalLabel');
  String get dedicatedLabel => _get('dedicatedLabel');
  String get usageTitle => _get('usageTitle');
  String get usageSubtitle => _get('usageSubtitle');
  String get noData => _get('noData');
  String get today => _get('today');
  String get download => _get('download');
  String get upload => _get('upload');
  String get add => _get('add');
  String get edit => _get('edit');
  String get delete => _get('delete');
  String get save => _get('save');
  String get cancel => _get('cancel');
  String get testServers => _get('test');
  String get theme => _get('theme');
  String get partialTranslationNote => _get('partialTranslationNote');
  String get blockAdsTitle => _get('blockAdsTitle');
  String get blockAdsSubtitle => _get('blockAdsSubtitle');
  String get multihopTitle => _get('multihopTitle');
  String get multihopSubtitle => _get('multihopSubtitle');
  String get helpTitle => _get('helpTitle');
  String get helpSubtitle => _get('helpSubtitle');

  /// Keys present in each table (completeness / coverage tests).
  static Set<String> get persianKeys => _fa.keys.toSet();
  static Set<String> get englishKeys => _en.keys.toSet();
  static Set<String> get balochiKeys => _bal.keys.toSet();

  static Set<String> keysFor(AppLanguage language) => switch (language) {
    AppLanguage.fa => _fa.keys.toSet(),
    AppLanguage.en => _en.keys.toSet(),
    AppLanguage.bal => _bal.keys.toSet(),
    AppLanguage.ar => _ar.keys.toSet(),
    AppLanguage.tr => _tr.keys.toSet(),
    AppLanguage.ru => _ru.keys.toSet(),
    AppLanguage.ur => _ur.keys.toSet(),
  };
}
