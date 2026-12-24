/// Wave 1.3.0 i18n: Persian (default, existing texts preserved exactly),
/// complete English for the main strings, and a Balochi draft
/// (Makrani/Saravani) for the main strings, honestly labelled as a draft
/// pending native-speaker review wherever it is offered.
///
/// Framework locale: Balochi has no flutter_localizations delegate, so
/// the MaterialApp locale stays fa-IR for system widgets while our own
/// strings and RTL direction come from [AppLanguage]. English is LTR.
library;

import 'package:material_ui/material_ui.dart';

enum AppLanguage {
  fa('fa', 'فارسی', TextDirection.rtl),
  en('en', 'English', TextDirection.ltr),

  /// Draft translation (Makrani/Saravani), pending native review.
  bal('bal', 'بلوچی (پیش‌نویس مکرانی/سراوانی)', TextDirection.rtl);

  final String code;
  final String nativeName;
  final TextDirection direction;
  const AppLanguage(this.code, this.nativeName, this.direction);

  bool get isRtl => direction == TextDirection.rtl;
  bool get isDraft => this == AppLanguage.bal;

  /// Locale handed to MaterialApp (framework widgets only).
  Locale get frameworkLocale => this == AppLanguage.en
      ? const Locale('en', 'US')
      : const Locale('fa', 'IR');

  static AppLanguage fromCode(String? code) => switch (code) {
    'en' => AppLanguage.en,
    'bal' => AppLanguage.bal,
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
    'languageSubtitle': 'فارسی، انگلیسی یا بلوچی (پیش‌نویس)',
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
    'dedicatedLabel': 'سرور اختصاصی MLZ',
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
    'languageSubtitle': 'Persian, English or Balochi (draft)',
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
    'dedicatedLabel': 'MLZ dedicated server',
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
    'dedicatedLabel': 'MLZ ءِ خاص سرور',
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

  String _get(String key) {
    final table = switch (language) {
      AppLanguage.fa => _fa,
      AppLanguage.en => _en,
      AppLanguage.bal => _bal,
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

  /// Keys present in the English table (completeness test) and in the
  /// Balochi draft (coverage reporting).
  static Set<String> get persianKeys => _fa.keys.toSet();
  static Set<String> get englishKeys => _en.keys.toSet();
  static Set<String> get balochiKeys => _bal.keys.toSet();
}
