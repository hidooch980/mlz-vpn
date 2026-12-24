/// Wave 1.3.0 user-feature models: per-app split tunneling, personal
/// servers and usage history. Pure Dart mirrors of the Go engine types;
/// validation here mirrors the engine's fail-closed rules so the UI can
/// explain a rejection before the round trip, but the engine re-validates
/// everything.
library;

/// Official Persian guide for building/adding a personal server.
/// Shown as a QR in the personal-servers card: the engine never
/// returns the stored credential to the UI, so a QR of the user's own
/// config can only be made from text the user just typed (in the add
/// dialog, behind an explicit reveal), never from the stored entry.
const String kPersonalServerGuideUrl =
    'https://github.com/hidooch980/mlz-vpn/blob/main/docs/USER-FEATURES-1.3.0-FA.md';

/// Per-app routing choice. Safe default is [off].
enum SplitTunnelMode {
  off('off', 'خاموش — همهٔ برنامه‌ها از VPN'),
  bypass('bypass', 'برنامه‌های انتخابی مستقیم'),
  only('only', 'فقط برنامه‌های انتخابی از VPN');

  final String wireValue;
  final String labelFA;
  const SplitTunnelMode(this.wireValue, this.labelFA);

  static SplitTunnelMode fromWire(String? raw) => switch (raw) {
        'bypass' => SplitTunnelMode.bypass,
        'only' => SplitTunnelMode.only,
        _ => SplitTunnelMode.off,
      };
}

class SplitTunnelSettings {
  final SplitTunnelMode mode;

  /// Process names on Windows ("chrome.exe"), package names on Android
  /// ("org.telegram.messenger").
  final List<String> apps;

  const SplitTunnelSettings(
      {this.mode = SplitTunnelMode.off, this.apps = const []});

  static const off = SplitTunnelSettings();

  /// A mode with no selected apps is inert — "only" with an empty
  /// selection must never silently disable the tunnel.
  bool get active => mode != SplitTunnelMode.off && apps.isNotEmpty;

  SplitTunnelSettings copyWith({SplitTunnelMode? mode, List<String>? apps}) =>
      SplitTunnelSettings(mode: mode ?? this.mode, apps: apps ?? this.apps);

  Map<String, dynamic> toJson() => {
        'mode': mode.wireValue,
        'apps': apps,
      };

  factory SplitTunnelSettings.fromJson(Map<String, dynamic> j) {
    return SplitTunnelSettings(
      mode: SplitTunnelMode.fromWire(j['mode'] as String?),
      apps: ((j['apps'] as List<dynamic>?) ?? const [])
          .map((e) => e.toString())
          .toList(growable: false),
    );
  }

  static SplitTunnelSettings? fromSnapshot(Object? raw) {
    if (raw is! Map) return null;
    return SplitTunnelSettings.fromJson(raw.cast<String, dynamic>());
  }

  static final _packageRe =
      RegExp(r'^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$');
  static const _selfApps = {
    'mlz-engine.exe',
    'mlz-engine',
    'mlz vpn.exe',
    'mlzvpn.exe',
    'com.mlzvpn.app',
    'sing-box.exe',
    'sing-box',
  };

  /// Persian validation error, or null when valid. Mirrors
  /// routing.ValidateAppID in the engine.
  static String? validateApp(String raw, {required bool android}) {
    final app = raw.trim();
    if (app.isEmpty) return 'نام برنامه خالی است';
    if (app.length > 128) return 'نام برنامه بیش از حد طولانی است';
    if (_selfApps.contains(app.toLowerCase())) {
      return 'برنامهٔ MLZ VPN خودش نمی‌تواند در فهرست تقسیم تونل باشد';
    }
    if (android) {
      if (!_packageRe.hasMatch(app)) {
        return 'نام پکیج اندروید نامعتبر است: $app';
      }
      return null;
    }
    if (RegExp(r'[/\\:*?"<>|`$;]').hasMatch(app) || app.contains('..')) {
      return 'نام پردازه نامعتبر است: $app';
    }
    return null;
  }

  /// Returns (settings, errorFA). Duplicate apps collapse
  /// case-insensitively; invalid apps are rejected, never dropped.
  (SplitTunnelSettings, String?) addApp(String raw, {required bool android}) {
    final error = validateApp(raw, android: android);
    if (error != null) return (this, error);
    final app = raw.trim();
    if (apps.any((a) => a.toLowerCase() == app.toLowerCase())) {
      return (this, null);
    }
    if (apps.length >= 100) {
      return (this, 'حداکثر ۱۰۰ برنامه می‌تواند انتخاب شود');
    }
    return (copyWith(apps: [...apps, app]), null);
  }

  SplitTunnelSettings removeApp(String app) => copyWith(
        apps: apps.where((a) => a != app).toList(growable: false),
      );
}

/// One personal server entry as shown in the UI. The engine never sends
/// credentials back; [detail] is protocol@host or the subscription host.
class PersonalServer {
  final String id;
  final String name;
  final String kind; // config | subscription
  final String labelFA; // شخصی
  final String detail;
  final int nodeCount;
  final int lastFetchUnix;

  const PersonalServer({
    required this.id,
    required this.name,
    required this.kind,
    this.labelFA = 'شخصی',
    this.detail = '',
    this.nodeCount = 0,
    this.lastFetchUnix = 0,
  });

  bool get isSubscription => kind == 'subscription';

  factory PersonalServer.fromJson(Map<String, dynamic> j) => PersonalServer(
        id: (j['id'] as String?) ?? '',
        name: (j['name'] as String?) ?? 'سرور شخصی',
        kind: (j['kind'] as String?) ?? 'config',
        labelFA: (j['label_fa'] as String?) ?? 'شخصی',
        detail: (j['detail'] as String?) ?? '',
        nodeCount: (j['node_count'] as num?)?.toInt() ?? 0,
        lastFetchUnix: (j['last_fetch_unix'] as num?)?.toInt() ?? 0,
      );

  static List<PersonalServer> listFromJson(Object? raw) {
    if (raw is! List) return const [];
    return raw
        .whereType<Map>()
        .map((e) => PersonalServer.fromJson(e.cast<String, dynamic>()))
        .toList(growable: false);
  }
}

/// One measured personal node from the engine's probe/ranking pipeline.
/// delayMs is 0 and ok false when unmeasured — never invented.
class PersonalTestResult {
  final String name;
  final String detail;
  final int delayMs;
  final bool ok;

  const PersonalTestResult({
    required this.name,
    required this.detail,
    required this.delayMs,
    required this.ok,
  });

  factory PersonalTestResult.fromJson(Map<String, dynamic> j) =>
      PersonalTestResult(
        name: (j['name'] as String?) ?? '',
        detail: (j['detail'] as String?) ?? '',
        delayMs: (j['delay_ms'] as num?)?.toInt() ?? 0,
        ok: (j['ok'] as bool?) ?? false,
      );

  String get delayLabelFA => ok && delayMs > 0 ? '$delayMs ms' : 'پاسخ نداد';
}

class UsageDay {
  final String date; // YYYY-MM-DD local
  final int uploadBytes;
  final int downloadBytes;
  final int sessions;

  /// False for days with no recorded session: the chart shows an empty
  /// slot labelled «بدون داده», never an invented bar.
  final bool hasData;

  const UsageDay({
    required this.date,
    this.uploadBytes = 0,
    this.downloadBytes = 0,
    this.sessions = 0,
    this.hasData = false,
  });

  int get totalBytes => uploadBytes + downloadBytes;

  factory UsageDay.fromJson(Map<String, dynamic> j) => UsageDay(
        date: (j['date'] as String?) ?? '',
        uploadBytes: (j['upload_bytes'] as num?)?.toInt() ?? 0,
        downloadBytes: (j['download_bytes'] as num?)?.toInt() ?? 0,
        sessions: (j['sessions'] as num?)?.toInt() ?? 0,
        hasData: (j['has_data'] as bool?) ?? false,
      );
}

class UsageSession {
  final int startedUnix;
  final int endedUnix;
  final int uploadBytes;
  final int downloadBytes;
  final String nodeName;
  final bool personal;

  const UsageSession({
    required this.startedUnix,
    required this.endedUnix,
    this.uploadBytes = 0,
    this.downloadBytes = 0,
    this.nodeName = '',
    this.personal = false,
  });

  int get durationSeconds =>
      endedUnix > startedUnix ? endedUnix - startedUnix : 0;

  factory UsageSession.fromJson(Map<String, dynamic> j) => UsageSession(
        startedUnix: (j['started_unix'] as num?)?.toInt() ?? 0,
        endedUnix: (j['ended_unix'] as num?)?.toInt() ?? 0,
        uploadBytes: (j['upload_bytes'] as num?)?.toInt() ?? 0,
        downloadBytes: (j['download_bytes'] as num?)?.toInt() ?? 0,
        nodeName: (j['node_name'] as String?) ?? '',
        personal: (j['personal'] as bool?) ?? false,
      );
}

/// Wave 2.3.0 selectable usage ranges. The engine accepts any day
/// count (capped at 90); the UI offers exactly these two.
const List<int> usageRangeOptions = [7, 30];

/// Anything outside [usageRangeOptions] falls back to the 7-day range
/// the app has always shown — never an invented range.
int normalizeUsageDays(int days) => usageRangeOptions.contains(days) ? days : 7;

/// Whether an engine snapshot's usage block may replace the shown one.
/// Snapshots always carry the 7-day summary, so while the user is
/// looking at 30 days it must not silently shrink the chart back.
bool snapshotUsageMatchesRange({
  required int selectedDays,
  required int snapshotDays,
}) =>
    snapshotDays == normalizeUsageDays(selectedDays);

class UsageSummary {
  final List<UsageDay> days;
  final List<UsageSession> recentSessions;
  final int todayUploadBytes;
  final int todayDownloadBytes;
  final int totalSessions;
  final int currentUploadBytes;
  final int currentDownloadBytes;

  const UsageSummary({
    this.days = const [],
    this.recentSessions = const [],
    this.todayUploadBytes = 0,
    this.todayDownloadBytes = 0,
    this.totalSessions = 0,
    this.currentUploadBytes = 0,
    this.currentDownloadBytes = 0,
  });

  bool get hasAnyData => days.any((d) => d.hasData) || totalSessions > 0;

  int get maxDayBytes =>
      days.fold(0, (m, d) => d.totalBytes > m ? d.totalBytes : m);

  /// Recorded totals over exactly the days in this summary (the range
  /// the user selected). Days without data contribute their real zero;
  /// nothing is estimated. Live session bytes are added by the caller,
  /// like the today counters already do.
  int get rangeDownloadBytes => days.fold(0, (sum, d) => sum + d.downloadBytes);
  int get rangeUploadBytes => days.fold(0, (sum, d) => sum + d.uploadBytes);
  int get rangeDaysWithData => days.where((d) => d.hasData).length;

  /// Keeps this summary's day range/sessions but refreshes the live
  /// counters from a snapshot summary (which is always 7-day). Used so
  /// the 30-day chart stays put while today/current numbers stay live.
  UsageSummary withLiveCounters(UsageSummary live) => UsageSummary(
        days: days,
        recentSessions: recentSessions,
        todayUploadBytes: live.todayUploadBytes,
        todayDownloadBytes: live.todayDownloadBytes,
        totalSessions: live.totalSessions,
        currentUploadBytes: live.currentUploadBytes,
        currentDownloadBytes: live.currentDownloadBytes,
      );

  factory UsageSummary.fromJson(Map<String, dynamic> j) => UsageSummary(
        days: ((j['days'] as List<dynamic>?) ?? const [])
            .whereType<Map>()
            .map((e) => UsageDay.fromJson(e.cast<String, dynamic>()))
            .toList(growable: false),
        recentSessions: ((j['recent_sessions'] as List<dynamic>?) ?? const [])
            .whereType<Map>()
            .map((e) => UsageSession.fromJson(e.cast<String, dynamic>()))
            .toList(growable: false),
        todayUploadBytes: (j['today_upload_bytes'] as num?)?.toInt() ?? 0,
        todayDownloadBytes: (j['today_download_bytes'] as num?)?.toInt() ?? 0,
        totalSessions: (j['total_sessions'] as num?)?.toInt() ?? 0,
        currentUploadBytes: (j['current_upload_bytes'] as num?)?.toInt() ?? 0,
        currentDownloadBytes:
            (j['current_download_bytes'] as num?)?.toInt() ?? 0,
      );

  static UsageSummary? fromSnapshot(Object? raw) {
    if (raw is! Map) return null;
    return UsageSummary.fromJson(raw.cast<String, dynamic>());
  }
}

/// Human byte size with Persian unit labels (LTR number + unit).
String formatBytesFA(int bytes) {
  if (bytes < 1024) return '$bytes B';
  const units = ['KB', 'MB', 'GB', 'TB'];
  var value = bytes / 1024;
  var unit = units[0];
  for (var i = 1; i < units.length && value >= 1024; i++) {
    value /= 1024;
    unit = units[i];
  }
  final text =
      value >= 100 ? value.toStringAsFixed(0) : value.toStringAsFixed(1);
  return '$text $unit';
}

/// Short duration label for a history row.
String formatDurationFA(int seconds) {
  if (seconds < 60) return '$seconds ثانیه';
  if (seconds < 3600) return '${seconds ~/ 60} دقیقه';
  final h = seconds ~/ 3600;
  final m = (seconds % 3600) ~/ 60;
  return m == 0 ? '$h ساعت' : '$h ساعت و $m دقیقه';
}
