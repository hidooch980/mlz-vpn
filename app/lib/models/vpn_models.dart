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
  profiles('پروفایل‌های آماده',
      'سرعت • بازی • استریم • بانکی • ضدفیلتر شدید • اضطراری'),
  singBox('هسته sing-box',
      'Reality • ShadowTLS • AnyTLS • Naive • Hysteria2 • TUIC • Trojan'),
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
  profileSpeed(
      'profile_speed',
      'پروفایل سرعت',
      'دو سرور هم‌زمان (چندمسیره) و انتخاب با سرعت واقعی اندازه‌گیری‌شده',
      EngineModeGroup.profiles),
  profileGaming(
      'profile_gaming',
      'پروفایل بازی',
      'کمترین پینگ و نوسان؛ دو مسیر هم‌زمان برای جابه‌جایی بی‌قطع',
      EngineModeGroup.profiles),
  profileAntiFilter(
      'profile_antifilter',
      'پروفایل ضدفیلتر شدید',
      'ShadowTLS/AnyTLS/Reality، تکه‌تکه‌کردن TLS، چرخش اثر انگشت و DoQ',
      EngineModeGroup.profiles),
  profileEmergency(
      'profile_emergency',
      'پروفایل اضطراری',
      'بقا مهم‌تر از سرعت: مسیرهای اضطراری، تونل DNS و پل‌های Tor',
      EngineModeGroup.profiles),
  // Wave 1.3.0 user profiles, layered on the 1.2.0 protocol profiles.
  profileStreaming(
      'profile_streaming',
      'پروفایل استریم',
      'کشور و پایداری در اولویت؛ سرعت واقعی و دو مسیر هم‌زمان برای ویدیو بدون مکث',
      EngineModeGroup.profiles),
  profileBanking(
      'profile_banking',
      'پروفایل بانکی',
      'دامنه‌های بانکی و داخلی مستقیم، بقیه از تونل؛ خروجی پایدار برای نشست بانکی',
      EngineModeGroup.profiles),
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
  sidecarModern(
      'sidecar_modern',
      'تونل‌های مقاوم مدرن',
      'AmneziaWG • MASQUE • Naive • ShadowTLS (نیازمند سرور/باینری: امن مسدود می‌شود)',
      EngineModeGroup.sidecars),
  dpiDesync(
      'dpi_desync',
      'شکن DPI و پورت بسته',
      'ByeDPI • SpoofDPI • dnstt/Slipstream (تونل DNS)',
      EngineModeGroup.sidecars),
  sidecarEmergency(
      'sidecar_emergency',
      'شبکه‌های اضطراری',
      'Snowflake/WebTunnel • Tor • Psiphon • Conjure (نیازمند پل/سرور سالم)',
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
      group == EngineModeGroup.recommended ||
      group == EngineModeGroup.profiles ||
      group == EngineModeGroup.singBox;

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

  /// Wave 2.0.0 SHAH dedicated servers in this country (0 until a real
  /// dedicated server joins the signed feed) and how many are healthy.
  final int dedicatedCount;
  final int dedicatedHealthyCount;

  /// Best Real Delay measured by the engine in its last probe round; 0 = not measured.
  final int bestPingMs;

  /// Unix seconds when a server of this country was last tested; 0 = never.
  final int lastTestedUnix;

  /// Best measured throughput (Mbps) and steadiest jitter (ms) among this
  /// country's sampled servers; 0 = not measured yet.
  final double bestThroughputMbps;
  final double bestJitterMs;

  const CountryChoice({
    required this.code,
    required this.nameFA,
    required this.flag,
    this.serverCount = 0,
    this.healthyCount = 0,
    this.dedicatedCount = 0,
    this.dedicatedHealthyCount = 0,
    this.bestPingMs = 0,
    this.lastTestedUnix = 0,
    this.bestThroughputMbps = 0,
    this.bestJitterMs = 0,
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
    final dedicated =
        dedicatedCount > 0 ? ' • $dedicatedCount اختصاصی SHAH' : '';
    return '$serverCount سرور$healthy$dedicated';
  }

  /// "آخرین تست: ..." for the server-health report; never invents a time.
  String lastTestedLabelFA({DateTime? now}) {
    if (lastTestedUnix <= 0) return 'هنوز تست نشده';
    final tested = DateTime.fromMillisecondsSinceEpoch(lastTestedUnix * 1000);
    final diff = (now ?? DateTime.now()).difference(tested);
    if (diff.inSeconds < 60) return 'آخرین تست: همین حالا';
    if (diff.inMinutes < 60) return 'آخرین تست: ${diff.inMinutes} دقیقه پیش';
    if (diff.inHours < 24) return 'آخرین تست: ${diff.inHours} ساعت پیش';
    return 'آخرین تست: ${diff.inDays} روز پیش';
  }

  /// One-line health detail: healthy/total, best ping, measured speed and
  /// stability when sampled, and when it was last tested.
  String healthDetailFA({DateTime? now}) {
    if (isAuto) return detailFA;
    if (serverCount == 0) return 'هنوز سروری از فید دریافت نشده';
    final parts = <String>['$healthyCount از $serverCount سالم'];
    if (dedicatedCount > 0) {
      parts.add('اختصاصی SHAH: $dedicatedHealthyCount از $dedicatedCount سالم');
    }
    if (bestPingMs > 0) parts.add('بهترین پینگ $bestPingMs ms');
    if (bestThroughputMbps > 0) {
      parts.add('سرعت ${bestThroughputMbps.toStringAsFixed(1)} Mbps');
    }
    if (bestJitterMs > 0) {
      parts.add('نوسان ${bestJitterMs.toStringAsFixed(0)} ms');
    }
    parts.add(lastTestedLabelFA(now: now));
    return parts.join(' • ');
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
      dedicatedCount: (j['dedicated_count'] as num?)?.toInt() ?? 0,
      dedicatedHealthyCount:
          (j['dedicated_healthy_count'] as num?)?.toInt() ?? 0,
      bestPingMs: (j['best_ping_ms'] as num?)?.toInt() ?? 0,
      lastTestedUnix: (j['last_tested_unix'] as num?)?.toInt() ?? 0,
      bestThroughputMbps: (j['best_throughput_mbps'] as num?)?.toDouble() ?? 0,
      bestJitterMs: (j['best_jitter_ms'] as num?)?.toDouble() ?? 0,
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

/// Wave 2.2.0 real speed test measured through the tunnel by the engine
/// (`POST /v1/speedtest` on desktop, `runSpeedTest` channel on Android).
///
/// Every metric carries its own `*_measured` flag: a part the engine could
/// not measure is shown honestly as «اندازه‌گیری نشد», never as a fake zero.
/// Jitter has no flag of its own in the wire format; it is derived from the
/// ping samples, so it shares [pingMeasured].
class SpeedTestResultModel {
  final bool ok;
  final double downloadMbps;
  final double uploadMbps;
  final int pingMs;
  final int jitterMs;
  final bool downloadMeasured;
  final bool uploadMeasured;
  final bool pingMeasured;
  final String serverName;
  final int measuredAtUnix;
  final String errorFA;

  const SpeedTestResultModel({
    this.ok = false,
    this.downloadMbps = 0,
    this.uploadMbps = 0,
    this.pingMs = 0,
    this.jitterMs = 0,
    this.downloadMeasured = false,
    this.uploadMeasured = false,
    this.pingMeasured = false,
    this.serverName = '',
    this.measuredAtUnix = 0,
    this.errorFA = '',
  });

  /// Tolerant parse: missing keys, nulls and wrong-typed values from an
  /// older or partial engine reply fall back to safe defaults instead of
  /// crashing the UI. Negative or non-finite numbers are clamped to 0; the
  /// measured flags alone decide whether a number may be shown.
  factory SpeedTestResultModel.fromJson(Map<String, dynamic> j) {
    return SpeedTestResultModel(
      ok: _asBool(j['ok']),
      downloadMbps: _asNonNegativeDouble(j['download_mbps']),
      uploadMbps: _asNonNegativeDouble(j['upload_mbps']),
      pingMs: _asNonNegativeInt(j['ping_ms']),
      jitterMs: _asNonNegativeInt(j['jitter_ms']),
      downloadMeasured: _asBool(j['download_measured']),
      uploadMeasured: _asBool(j['upload_measured']),
      pingMeasured: _asBool(j['ping_measured']),
      serverName: _asString(j['server_name']).trim(),
      measuredAtUnix: _asNonNegativeInt(j['measured_at_unix']),
      errorFA: _asString(j['error_fa']).trim(),
    );
  }

  static bool _asBool(Object? v) => v == true || v == 'true' || v == 1;

  static String _asString(Object? v) => v is String ? v : '';

  static double _asNonNegativeDouble(Object? v) {
    final n = switch (v) {
      num() => v.toDouble(),
      String() => double.tryParse(v.trim()) ?? 0,
      _ => 0.0,
    };
    return n.isFinite && n > 0 ? n : 0;
  }

  static int _asNonNegativeInt(Object? v) {
    final n = switch (v) {
      num() => v.toInt(),
      String() => int.tryParse(v.trim()) ?? 0,
      _ => 0,
    };
    return n > 0 ? n : 0;
  }

  static String _formatMbps(double mbps) {
    if (mbps >= 100) return mbps.toStringAsFixed(0);
    if (mbps >= 10) return mbps.toStringAsFixed(1);
    return mbps.toStringAsFixed(2);
  }

  String get downloadLabelFA => downloadMeasured
      ? '${_formatMbps(downloadMbps)} مگابیت بر ثانیه'
      : 'اندازه‌گیری نشد';

  String get uploadLabelFA => uploadMeasured
      ? '${_formatMbps(uploadMbps)} مگابیت بر ثانیه'
      : 'اندازه‌گیری نشد';

  String get pingLabelFA =>
      pingMeasured ? '$pingMs میلی‌ثانیه' : 'اندازه‌گیری نشد';

  String get jitterLabelFA =>
      pingMeasured ? '$jitterMs میلی‌ثانیه' : 'اندازه‌گیری نشد';

  String get serverLabelFA => serverName.isEmpty ? 'سرور نامشخص' : serverName;

  /// Local date/time of the measurement; never invents a time.
  String get measuredAtLabelFA {
    if (measuredAtUnix <= 0) return 'نامشخص';
    final d = DateTime.fromMillisecondsSinceEpoch(measuredAtUnix * 1000);
    String two(int v) => v.toString().padLeft(2, '0');
    return '${d.year}/${two(d.month)}/${two(d.day)} • '
        '${two(d.hour)}:${two(d.minute)}';
  }
}

/// Wave 2.2.0 operator profile + auto-reconnect counters from the engine
/// status snapshot. All fields may be empty/zero (operator not detected
/// yet, nothing learned yet, no auto-reconnect yet); an older engine that
/// does not send the keys at all yields null from [fromSnapshot] so the
/// controller keeps its previous values instead of wiping them.
class OperatorStatusModel {
  final String operatorId;
  final String operatorTitleFA;
  final String operatorProfileFA;
  final String learnedBestFamilyFA;
  final int autoReconnectCount;
  final int lastAutoReconnectUnix;

  const OperatorStatusModel({
    this.operatorId = '',
    this.operatorTitleFA = '',
    this.operatorProfileFA = '',
    this.learnedBestFamilyFA = '',
    this.autoReconnectCount = 0,
    this.lastAutoReconnectUnix = 0,
  });

  static const unknown = OperatorStatusModel();

  static const _keys = [
    'operator_id',
    'operator_title_fa',
    'operator_profile_fa',
    'learned_best_family_fa',
    'auto_reconnect_count',
    'last_auto_reconnect_unix',
  ];

  /// Null when the snapshot carries none of the wave 2.2.0 keys (older
  /// engine or a disconnected stub reply); a present-but-empty set parses
  /// to [unknown]-equivalent values.
  static OperatorStatusModel? fromSnapshot(Map<String, dynamic> snap) {
    if (!_keys.any(snap.containsKey)) return null;
    String str(String key) {
      final v = snap[key];
      return v is String ? v.trim() : '';
    }

    int nonNegativeInt(String key) {
      final v = snap[key];
      final n = switch (v) {
        num() => v.toInt(),
        String() => int.tryParse(v.trim()) ?? 0,
        _ => 0,
      };
      return n > 0 ? n : 0;
    }

    return OperatorStatusModel(
      operatorId: str('operator_id'),
      operatorTitleFA: str('operator_title_fa'),
      operatorProfileFA: str('operator_profile_fa'),
      learnedBestFamilyFA: str('learned_best_family_fa'),
      autoReconnectCount: nonNegativeInt('auto_reconnect_count'),
      lastAutoReconnectUnix: nonNegativeInt('last_auto_reconnect_unix'),
    );
  }

  bool get isKnown => operatorId.isNotEmpty || operatorTitleFA.isNotEmpty;

  String get titleLabelFA =>
      operatorTitleFA.isNotEmpty ? operatorTitleFA : 'اپراتور نامشخص';

  String get profileLabelFA {
    if (operatorProfileFA.isNotEmpty) return operatorProfileFA;
    return isKnown
        ? 'برای این اپراتور توضیح پروفایل ویژه‌ای ثبت نشده است.'
        : 'اپراتور شبکه هنوز تشخیص داده نشده است؛ پس از اتصال، پروفایل شبکه اینجا نشان داده می‌شود.';
  }

  bool get hasLearned => learnedBestFamilyFA.isNotEmpty;

  String get learnedLabelFA => hasLearned
      ? learnedBestFamilyFA
      : 'هنوز بهترین پروتکل روی این شبکه یاد گرفته نشده است.';

  /// "آخرین وصل مجدد خودکار: ..." — only meaningful when the count is
  /// positive; never invents a time.
  String lastAutoReconnectLabelFA({DateTime? now}) {
    if (lastAutoReconnectUnix <= 0) return 'زمان آخرین وصل مجدد نامشخص';
    final at =
        DateTime.fromMillisecondsSinceEpoch(lastAutoReconnectUnix * 1000);
    final diff = (now ?? DateTime.now()).difference(at);
    if (diff.inSeconds < 60) return 'آخرین وصل مجدد خودکار: همین حالا';
    if (diff.inMinutes < 60) {
      return 'آخرین وصل مجدد خودکار: ${diff.inMinutes} دقیقه پیش';
    }
    if (diff.inHours < 24) {
      return 'آخرین وصل مجدد خودکار: ${diff.inHours} ساعت پیش';
    }
    return 'آخرین وصل مجدد خودکار: ${diff.inDays} روز پیش';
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

/// Wave 2.1.0 one-tap shareable diagnostics report. Contains no personal
/// data, no server configs and no credentials — only stages, feed age and
/// error labels, so the user can paste it anywhere safely.
String buildShareableDiagnosticsReport({
  required String appVersion,
  required String connectionState,
  required bool feedStale,
  required int feedAgeSeconds,
  String? feedSource,
  String? errorFA,
  String? fallbackStatusFA,
  String? stageFA,
  DiagnosticsReportModel? report,
}) {
  final b = StringBuffer()
    ..writeln('گزارش عیب‌یابی SHAH')
    ..writeln('نسخه برنامه: $appVersion')
    ..writeln('وضعیت اتصال: $connectionState')
    ..writeln(
        'فید سرورها: ${feedStale ? 'کهنه' : 'تازه'}، سن ${(feedAgeSeconds / 60).round()} دقیقه، منبع ${feedSource ?? 'نامشخص'}');
  if (errorFA != null && errorFA.isNotEmpty) {
    b.writeln('آخرین خطا: $errorFA');
  }
  if (stageFA != null && stageFA.isNotEmpty) {
    b.writeln('مرحله پایانی تلاش: $stageFA');
  }
  if (fallbackStatusFA != null && fallbackStatusFA.isNotEmpty) {
    b.writeln('مسیر اضطراری: $fallbackStatusFA');
  }
  if (report != null) {
    b
      ..writeln('امتیاز سلامت: ${report.healthScore} (${report.healthLabelFA})')
      ..writeln(report.headlineFA);
    for (final step in report.steps) {
      b.writeln('- ${step.titleFA}: ${step.status} — ${step.detailFA}');
    }
  }
  return b.toString().trim();
}


/// One bundled core shipped inside the app. Cores update only with a
/// signed app release; nothing is installed separately on the phone.
class CoreVersionInfo {
  final String id;
  final String name;
  final String version;
  final bool bundled;
  const CoreVersionInfo({
    required this.id,
    required this.name,
    required this.version,
    this.bundled = true,
  });

  static List<CoreVersionInfo> listFromSnapshot(Object? raw) {
    if (raw is! List) return const [];
    final out = <CoreVersionInfo>[];
    for (final item in raw) {
      if (item is! Map) continue;
      final name = (item['name'] as String?)?.trim() ?? '';
      final version = (item['version'] as String?)?.trim() ?? '';
      if (name.isEmpty || version.isEmpty) continue;
      out.add(CoreVersionInfo(
        id: (item['id'] as String?) ?? name,
        name: name,
        version: version.length > 12 ? version.substring(0, 12) : version,
        bundled: item['bundled'] != false,
      ));
    }
    return out;
  }
}
