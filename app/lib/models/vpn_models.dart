enum VpnConnectionState {
  disconnected,
  connecting,
  connected,
  healing,
  error;

  static VpnConnectionState fromWire(String? raw) {
    switch (raw) {
      case 'connecting':
        return VpnConnectionState.connecting;
      case 'connected':
        return VpnConnectionState.connected;
      case 'healing':
        return VpnConnectionState.healing;
      case 'error':
        return VpnConnectionState.error;
      default:
        return VpnConnectionState.disconnected;
    }
  }
}

enum TunnelModeOption {
  tun('tun', 'TUN کل سیستم (درخواست ادمین در ویندوز)'),
  proxy('proxy', 'پراکسی سبک (بدون نیاز به ادمین)');

  final String wireValue;
  final String labelFA;
  const TunnelModeOption(this.wireValue, this.labelFA);
}

/// Groups shown as sections in the mode/core picker, in display order.
enum EngineModeGroup {
  recommended('پیشنهادی', ''),
  singBox('هسته sing-box',
      'VLESS-Reality • Hysteria2 • TUIC • Trojan • Shadowsocks'),
  xray('هسته Xray (فقط ویندوز)', 'XHTTP • TLS Fragment'),
  sidecars('تونل‌های جانبی (فقط ویندوز)', 'برای شبکه‌های خیلی محدود');

  final String titleFA;
  final String protocolsHint;
  const EngineModeGroup(this.titleFA, this.protocolsHint);
}

/// Connection modes in picker order: Auto first, then sing-box protocols,
/// then Windows-only Xray and sidecar strategies.
enum EngineModeOption {
  auto(
      'auto',
      'اتوماتیک هوشمند',
      'بهترین سرور با پینگ واقعی، سابقهٔ پایداری و پروتکل مقاوم (پیشنهادی)',
      EngineModeGroup.recommended),
  singboxFast(
      'singbox_fast',
      'سرعت و گیمینگ',
      'کمترین پینگ؛ Hysteria2 و TUIC فقط وقتی UDP باز است',
      EngineModeGroup.singBox),
  batterySaver('battery_saver', 'صرفه‌جویی باتری',
      'تک‌هسته کم‌مصرف و تست پس‌زمینهٔ کمتر', EngineModeGroup.singBox),
  xrayAntiDpi(
      'xray_antidpi',
      'ضدفیلتر Xray',
      'XHTTP و Reality با TLS Fragment در برابر فیلتر SNI',
      EngineModeGroup.xray),
  sidecarModern('sidecar_modern', 'تونل‌های مقاوم مدرن',
      'AmneziaWG • usque MASQUE • Naive • Cloak', EngineModeGroup.sidecars),
  dpiDesync(
      'dpi_desync',
      'شکن DPI و پورت بسته',
      'ByeDPI • SpoofDPI • dnstt (تونل DNS) • Brook/Gost',
      EngineModeGroup.sidecars),
  sidecarEmergency(
      'sidecar_emergency',
      'شبکه‌های اضطراری',
      'Lyrebird (Snowflake) • Tor/Arti • Psiphon • Lantern',
      EngineModeGroup.sidecars);

  final String wireValue;
  final String titleFA;
  final String subtitleFA;
  final EngineModeGroup group;
  const EngineModeOption(
      this.wireValue, this.titleFA, this.subtitleFA, this.group);

  /// Android ships only the sing-box/libbox dataplane; Xray and process
  /// sidecars are desktop-only and must not be offered as working modes.
  bool get supportedOnAndroid =>
      group == EngineModeGroup.recommended || group == EngineModeGroup.singBox;

  /// Modes grouped in display order. Windows-only groups are kept on Android
  /// (shown disabled) so both platforms present the same list.
  static List<MapEntry<EngineModeGroup, List<EngineModeOption>>> grouped() {
    return [
      for (final g in EngineModeGroup.values)
        MapEntry(g, values.where((m) => m.group == g).toList(growable: false)),
    ].where((e) => e.value.isNotEmpty).toList(growable: false);
  }
}

class CountryChoice {
  static const autoCode = 'auto';
  static const unknownCode = 'unknown';

  final String code; // "auto", "unknown" or ISO 2-letter code
  final String nameFA;
  final String flag;
  final int serverCount;
  final int healthyCount;

  /// Best Real Delay measured by the engine in its last probe round; 0 = not measured.
  final int bestPingMs;

  const CountryChoice({
    required this.code,
    required this.nameFA,
    required this.flag,
    this.serverCount = 0,
    this.healthyCount = 0,
    this.bestPingMs = 0,
  });

  bool get isAuto => code == autoCode;
  bool get isUnknown => code == unknownCode;

  /// Ping label for the picker (LTR). Never shows invented numbers.
  String get pingLabel {
    if (isAuto) return 'خودکار';
    return bestPingMs > 0 ? '$bestPingMs ms' : '—';
  }

  /// Short Persian detail line: server count and how many answered.
  String get detailFA {
    if (isAuto) return 'بر اساس پینگ واقعی، پایداری و پروتکل مقاوم';
    if (serverCount == 0) return 'هنوز سروری از فید دریافت نشده';
    final healthy = healthyCount > 0 ? ' • $healthyCount سالم' : '';
    return '$serverCount سرور$healthy';
  }

  static const auto = CountryChoice(
      code: autoCode, nameFA: 'اتوماتیک (بهترین کشور)', flag: '🌐');

  factory CountryChoice.fromSummary(Map<String, dynamic> j) {
    final code = ((j['code'] as String?) ?? '').trim();
    return CountryChoice(
      code: code.isEmpty ? unknownCode : code,
      nameFA: (j['name_fa'] as String?) ?? code,
      flag: (j['flag'] as String?) ?? '',
      serverCount: (j['server_count'] as num?)?.toInt() ?? 0,
      healthyCount: (j['healthy_count'] as num?)?.toInt() ?? 0,
      bestPingMs: (j['best_ping_ms'] as num?)?.toInt() ?? 0,
    );
  }

  /// Parses the engine's `countries` status field (null when absent).
  static List<CountryChoice>? listFromStatus(Object? raw) {
    if (raw is! List) return null;
    return raw
        .whereType<Map>()
        .map((e) => CountryChoice.fromSummary(e.cast<String, dynamic>()))
        .toList(growable: false);
  }

  /// Picker order: Auto first; countries with a measured ping by best ping;
  /// then unmeasured countries by server count; flag-less servers last.
  /// Mirrors the engine's ordering so the list is stable even if an older
  /// engine sends rows unsorted.
  static List<CountryChoice> pickerOrder(List<CountryChoice> fromEngine) {
    final rows = fromEngine.where((c) => !c.isAuto).toList();
    rows.sort((a, b) {
      if (a.isUnknown != b.isUnknown) return a.isUnknown ? 1 : -1;
      final am = a.bestPingMs > 0, bm = b.bestPingMs > 0;
      if (am != bm) return am ? -1 : 1;
      if (a.bestPingMs != b.bestPingMs) return a.bestPingMs - b.bestPingMs;
      if (a.serverCount != b.serverCount) {
        return b.serverCount - a.serverCount;
      }
      return a.code.compareTo(b.code);
    });
    return [auto, ...(rows.isEmpty ? presets.skip(1) : rows)];
  }

  /// Shown only until the engine reports real countries from the feed.
  static const presets = <CountryChoice>[
    auto,
    CountryChoice(code: 'DE', nameFA: 'آلمان', flag: '🇩🇪'),
    CountryChoice(code: 'NL', nameFA: 'هلند', flag: '🇳🇱'),
    CountryChoice(code: 'FI', nameFA: 'فنلاند', flag: '🇫🇮'),
    CountryChoice(code: 'TR', nameFA: 'ترکیه', flag: '🇹🇷'),
    CountryChoice(code: 'AE', nameFA: 'امارات', flag: '🇦🇪'),
    CountryChoice(code: 'FR', nameFA: 'فرانسه', flag: '🇫🇷'),
    CountryChoice(code: 'GB', nameFA: 'انگلیس', flag: '🇬🇧'),
    CountryChoice(code: 'US', nameFA: 'آمریکا', flag: '🇺🇸'),
  ];
}

class IpTestResultModel {
  final String publicIp;
  final String countryCode;
  final String countryNameFA;
  final int realDelayMs;
  final bool dnsProtected;
  final bool iranDirectOk;

  const IpTestResultModel({
    required this.publicIp,
    required this.countryCode,
    required this.countryNameFA,
    required this.realDelayMs,
    required this.dnsProtected,
    required this.iranDirectOk,
  });

  factory IpTestResultModel.fromJson(Map<String, dynamic> j) {
    return IpTestResultModel(
      publicIp: (j['public_ip'] as String?) ?? '--',
      countryCode: (j['country_code'] as String?) ?? '',
      countryNameFA: (j['country_name_fa'] as String?) ?? 'نامشخص',
      realDelayMs: (j['real_delay_ms'] as num?)?.toInt() ?? 0,
      dnsProtected: (j['dns_protected'] as bool?) ?? false,
      iranDirectOk: (j['iran_direct_ok'] as bool?) ?? true,
    );
  }
}

class DiagnosticStepModel {
  final String id;
  final String titleFA;
  final String status;
  final String severity;
  final String detailFA;
  final bool autoApplied;
  final bool canAutoFix;
  final String fixLabelFA;

  const DiagnosticStepModel({
    required this.id,
    required this.titleFA,
    required this.status,
    required this.severity,
    required this.detailFA,
    required this.autoApplied,
    required this.canAutoFix,
    required this.fixLabelFA,
  });

  bool get isFailed => status == 'failed';
  bool get isFixed => status == 'fixed';
  bool get isInfo => status == 'info';

  factory DiagnosticStepModel.fromJson(Map<String, dynamic> j) {
    return DiagnosticStepModel(
      id: (j['id'] as String?) ?? '',
      titleFA: (j['title_fa'] as String?) ?? '',
      status: (j['status'] as String?) ?? 'ok',
      severity: (j['severity'] as String?) ?? 'ok',
      detailFA: (j['detail_fa'] as String?) ?? '',
      autoApplied: (j['auto_applied'] as bool?) ?? false,
      canAutoFix: (j['can_auto_fix'] as bool?) ?? false,
      fixLabelFA: (j['fix_label_fa'] as String?) ?? '',
    );
  }
}

class DiagnosticsReportModel {
  final String summaryFA;
  final int timestamp;
  final String headlineFA;
  final String healthLabelFA;
  final int healthScore;
  final bool autoHealed;
  final int autoFixCount;
  final bool needsAction;
  final List<DiagnosticStepModel> steps;

  const DiagnosticsReportModel({
    required this.summaryFA,
    required this.timestamp,
    required this.headlineFA,
    required this.healthLabelFA,
    required this.healthScore,
    required this.autoHealed,
    required this.autoFixCount,
    required this.needsAction,
    required this.steps,
  });

  bool get hasAutoFixable =>
      steps.any((step) => step.isFailed && step.canAutoFix);

  factory DiagnosticsReportModel.fromJson(Map<String, dynamic> j) {
    final rawSteps = (j['steps'] as List<dynamic>?) ?? const [];
    return DiagnosticsReportModel(
      summaryFA: (j['summary_fa'] as String?) ?? '',
      timestamp: (j['timestamp'] as num?)?.toInt() ?? 0,
      headlineFA: (j['headline_fa'] as String?) ?? '',
      healthLabelFA: (j['health_label_fa'] as String?) ?? '',
      healthScore: (j['health_score'] as num?)?.toInt() ?? 0,
      autoHealed: (j['auto_healed'] as bool?) ?? false,
      autoFixCount: (j['auto_fix_count'] as num?)?.toInt() ?? 0,
      needsAction: (j['needs_action'] as bool?) ?? false,
      steps: rawSteps
          .map((e) => DiagnosticStepModel.fromJson(e as Map<String, dynamic>))
          .toList(),
    );
  }
}

class LanShareModel {
  final bool enabled;
  final String primaryIp;
  final int port;
  final String username;
  final String pin;
  final bool firewallManaged;

  const LanShareModel({
    required this.enabled,
    required this.primaryIp,
    required this.port,
    required this.username,
    required this.pin,
    required this.firewallManaged,
  });

  factory LanShareModel.fromJson(Map<String, dynamic> j) {
    return LanShareModel(
      enabled: (j['enabled'] as bool?) ?? false,
      primaryIp: (j['primary_ip'] as String?) ?? '192.168.137.1',
      port: (j['port'] as num?)?.toInt() ?? 10808,
      username: (j['username'] as String?) ?? '',
      pin: (j['pin'] as String?) ?? '',
      firewallManaged: (j['firewall_managed'] as bool?) ?? false,
    );
  }
}

class AppUpdateInfo {
  final bool updateAvailable;
  final String version;
  final List<String> changelogFA;

  /// Manifest asset key the engine should download (e.g. `windows_x64_setup`).
  /// The download URL and SHA-256 are never passed from the UI: the engine
  /// takes both from its own Ed25519-verified release manifest.
  final String assetKey;

  const AppUpdateInfo({
    required this.updateAvailable,
    required this.version,
    required this.changelogFA,
    this.assetKey = '',
  });
}
