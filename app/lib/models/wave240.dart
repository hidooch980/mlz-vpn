/// Wave 2.4.0 pure logic: anonymous-mode / leak-check / kill-switch
/// self-test result models, in-app announcements, settings backup
/// (no secrets, ever), the better-server suggestion, the invite text
/// and lite-mode pacing. Everything here is pure Dart so it is unit
/// tested without an engine; the controller and widgets only consume
/// these results and never invent numbers or texts of their own.
library;

import 'dart:convert';

import 'user_features.dart';
import 'vpn_models.dart';

// ── Invite a friend ───────────────────────────────────────────────────

/// Official download page (latest release). The same link the website
/// and installer already publish; no version is hard-coded here.
const String kOfficialDownloadUrl =
    'https://github.com/hidooch980/mlz-vpn/releases/latest';

/// Official source repository and issue tracker (help/support card).
const String kOfficialRepoUrl = 'https://github.com/hidooch980/mlz-vpn';
const String kOfficialIssuesUrl =
    'https://github.com/hidooch980/mlz-vpn/issues';

/// Persian invite text shared/copied by the user. MLZ VPN is free;
/// the text says so plainly and promises nothing the app cannot do.
String buildInviteText() => 'MLZ VPN رو امتحان کن؛ یه VPN رایگان و متن‌باز '
    'برای اندروید و ویندوز که خودش بهترین سرور رو پیدا می‌کنه و وصل می‌شه، '
    'بدون هیچ تنظیم دستی. دانلود رسمی:\n$kOfficialDownloadUrl';

// ── Leak check + kill-switch self-test (engine contract) ─────────────

bool _asBool(Object? v) => v == true || v == 'true' || v == 1;
String _asString(Object? v) => v is String ? v.trim() : '';
int _asNonNegativeInt(Object? v) {
  final n = switch (v) {
    num() => v.toInt(),
    String() => int.tryParse(v.trim()) ?? 0,
    _ => 0,
  };
  return n > 0 ? n : 0;
}

/// Result of `POST /v1/leak-check` (desktop) / `leakCheck` (Android).
/// Every field is shown exactly as the engine measured it; an empty
/// exit IP or detail stays empty and the UI says it was not measured.
class LeakCheckResultModel {
  final bool ok;
  final bool connected;
  final String exitIp;
  final bool dnsOk;
  final String dnsDetailFA;
  final String ipDetailFA;
  final int checkedAtUnix;
  final String errorFA;

  const LeakCheckResultModel({
    this.ok = false,
    this.connected = false,
    this.exitIp = '',
    this.dnsOk = false,
    this.dnsDetailFA = '',
    this.ipDetailFA = '',
    this.checkedAtUnix = 0,
    this.errorFA = '',
  });

  factory LeakCheckResultModel.fromJson(Map<String, dynamic> j) =>
      LeakCheckResultModel(
        ok: _asBool(j['ok']),
        connected: _asBool(j['connected']),
        exitIp: _asString(j['exit_ip']),
        dnsOk: _asBool(j['dns_ok']),
        dnsDetailFA: _asString(j['dns_detail_fa']),
        ipDetailFA: _asString(j['ip_detail_fa']),
        checkedAtUnix: _asNonNegativeInt(j['checked_at_unix']),
        errorFA: _asString(j['error_fa']),
      );

  /// True only when the engine actually measured a clean result.
  bool get clean => ok && connected && dnsOk && errorFA.isEmpty;

  String get exitIpLabelFA => exitIp.isEmpty ? 'اندازه‌گیری نشد' : exitIp;

  String get checkedAtLabelFA {
    if (checkedAtUnix <= 0) return 'نامشخص';
    final d = DateTime.fromMillisecondsSinceEpoch(checkedAtUnix * 1000);
    String two(int v) => v.toString().padLeft(2, '0');
    return '${d.year}/${two(d.month)}/${two(d.day)} • '
        '${two(d.hour)}:${two(d.minute)}';
  }
}

/// Result of `POST /v1/killswitch/selftest` / `killSwitchSelfTest`.
/// [supported] false is an honest answer (e.g. proxy mode / platform
/// without a kill switch), never dressed up as a pass.
class KillSwitchSelfTestModel {
  final bool ok;
  final bool supported;
  final String detailFA;

  const KillSwitchSelfTestModel({
    this.ok = false,
    this.supported = false,
    this.detailFA = '',
  });

  factory KillSwitchSelfTestModel.fromJson(Map<String, dynamic> j) =>
      KillSwitchSelfTestModel(
        ok: _asBool(j['ok']),
        supported: _asBool(j['supported']),
        detailFA: _asString(j['detail_fa']),
      );

  bool get passed => ok && supported;
}

// ── Announcements ─────────────────────────────────────────────────────

/// One in-app announcement. Remote copies come from the public repo
/// (`announcements.json` on main); the bundled list below is the
/// offline fallback shipped with the app, word for word the same
/// file, so a failed fetch shows real bundled text — never invented
/// news.
class Announcement {
  final String id;
  final String titleFA;
  final String bodyFA;
  final String date; // YYYY-MM-DD, may be empty

  const Announcement({
    required this.id,
    required this.titleFA,
    required this.bodyFA,
    this.date = '',
  });
}

/// Bundled fallback, mirroring the repo-root `announcements.json`.
const List<Announcement> bundledAnnouncements = [
  Announcement(
    id: 'free-forever',
    titleFA: 'MLZ VPN رایگان است و رایگان می‌ماند',
    bodyFA: 'هیچ نسخه پولی، اشتراک یا پرداختی در کار نیست. اولویت ما کیفیت '
        'اتصال و وصل‌شدن روی شبکه‌های ایران است، به‌خصوص هنگام قطعی و '
        'فیلترینگ شدید.',
    date: '2026-12-22',
  ),
  Announcement(
    id: 'wave-2-4',
    titleFA: 'موج ۲.۴: قطعی اینترنت و امنیت',
    bodyFA: 'پروتکل‌های زمان قطعی با ورود خودکار، حالت ناشناس کامل بدون '
        'لاگ، بررسی نشت DNS/IP و خودآزمایی کلید قطع به برنامه اضافه شد.',
    date: '2026-12-22',
  ),
];

/// Where the announcements on screen came from, so the UI can label
/// them honestly.
enum AnnouncementSource { bundled, remote }

final _announcementIdRe = RegExp(r'^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$');
final _announcementDateRe = RegExp(r'^\d{4}-\d{2}-\d{2}$');

/// Parses the remote `announcements.json` body. Returns null for
/// anything malformed, empty or oversized — the caller then keeps
/// the bundled list and says the fresh copy could not be read.
/// Individual bad rows are dropped; at most 10 rows are kept, newest
/// first.
List<Announcement>? parseAnnouncements(String raw) {
  if (raw.trim().isEmpty || raw.length > 65536) return null;
  final Object? decoded;
  try {
    decoded = jsonDecode(raw);
  } catch (_) {
    return null;
  }
  if (decoded is! Map) return null;
  final rows = decoded['announcements'];
  if (rows is! List || rows.isEmpty) return null;
  final seen = <String>{};
  final out = <Announcement>[];
  for (final row in rows) {
    if (row is! Map) continue;
    final id = _asString(row['id']);
    final title = _asString(row['title_fa']);
    final body = _asString(row['body_fa']);
    final date = _asString(row['date']);
    if (!_announcementIdRe.hasMatch(id) || seen.contains(id)) continue;
    if (title.isEmpty || title.length > 160) continue;
    if (body.isEmpty || body.length > 1200) continue;
    seen.add(id);
    out.add(Announcement(
      id: id,
      titleFA: title,
      bodyFA: body,
      date: _announcementDateRe.hasMatch(date) ? date : '',
    ));
    if (out.length >= 10) break;
  }
  if (out.isEmpty) return null;
  out.sort((a, b) => b.date.compareTo(a.date));
  return List.unmodifiable(out);
}

// ── Settings backup (export / import, no secrets) ────────────────────

/// Portable copy of the app settings. Deliberately contains NO
/// personal-server credential, NO token and NO app-lock flag (an
/// imported file must never lock the user out or carry a secret).
/// Import rejects any file that smuggles secret-looking keys in.
class SettingsBackup {
  static const String formatMarker = 'mlz-vpn-settings';
  static const int formatVersion = 1;
  static const int maxBytes = 32768;

  final String theme; // system | dark | light
  final String language; // fa | en | bal
  final String tunnelMode; // tun | proxy
  final String engineMode; // EngineModeOption.wireValue
  final String countryCode; // auto | ISO 2-letter
  final bool batterySaver;
  final bool killSwitch;
  final bool autoConnectOnBoot;
  final bool autoReconnect;
  final bool anonymousMode;
  final bool liteMode;
  final SplitTunnelSettings splitTunnel;

  const SettingsBackup({
    required this.theme,
    required this.language,
    required this.tunnelMode,
    required this.engineMode,
    required this.countryCode,
    required this.batterySaver,
    required this.killSwitch,
    required this.autoConnectOnBoot,
    required this.autoReconnect,
    required this.anonymousMode,
    required this.liteMode,
    required this.splitTunnel,
  });

  Map<String, dynamic> toJson() => {
        'format': formatMarker,
        'version': formatVersion,
        'theme': theme,
        'language': language,
        'tunnel_mode': tunnelMode,
        'engine_mode': engineMode,
        'country_code': countryCode,
        'battery_saver': batterySaver,
        'kill_switch': killSwitch,
        'auto_connect_on_boot': autoConnectOnBoot,
        'auto_reconnect': autoReconnect,
        'anonymous_mode': anonymousMode,
        'lite_mode': liteMode,
        'split_tunnel': splitTunnel.toJson(),
      };

  String encode() => const JsonEncoder.withIndent('  ').convert(toJson());

  static const _secretKeys = {
    'secret',
    'password',
    'token',
    'pin',
    'credential',
    'credentials',
    'personal_servers',
    'personal_server',
    'subscription',
    'config',
    'uuid',
    'private_key',
    'api_key',
  };

  static bool _containsSecretKey(Object? node) {
    if (node is Map) {
      for (final entry in node.entries) {
        final key = entry.key.toString().toLowerCase();
        if (_secretKeys.contains(key) ||
            key.contains('secret') ||
            key.contains('password') ||
            key.contains('token')) {
          return true;
        }
        if (_containsSecretKey(entry.value)) return true;
      }
    } else if (node is List) {
      return node.any(_containsSecretKey);
    }
    return false;
  }

  /// Parses and validates a pasted backup. Returns (backup, null) or
  /// (null, persianError). Unknown harmless keys are ignored; wrong
  /// types and unknown enum values are rejected, never guessed.
  static (SettingsBackup?, String?) decode(String raw) {
    final text = raw.trim();
    if (text.isEmpty) {
      return (null, 'متن پشتیبان خالی است؛ اول خروجی تنظیمات را بچسبانید.');
    }
    if (text.length > maxBytes) {
      return (null, 'متن پشتیبان بیش از حد بزرگ است و خوانده نشد.');
    }
    final Object? decoded;
    try {
      decoded = jsonDecode(text);
    } catch (_) {
      return (
        null,
        'این متن JSON معتبر نیست؛ خروجی پشتیبان‌گیری را کامل بچسبانید.'
      );
    }
    if (decoded is! Map) {
      return (null, 'ساختار پشتیبان درست نیست؛ باید یک شیء JSON باشد.');
    }
    final j = decoded.cast<String, dynamic>();
    if (_containsSecretKey(j)) {
      return (
        null,
        'این فایل حاوی کلید حساس (رمز/توکن/اعتبار سرور) است و برای امنیت '
            'خوانده نشد؛ پشتیبان تنظیمات MLZ هرگز چنین چیزی ندارد.'
      );
    }
    if (j['format'] != formatMarker) {
      return (null, 'این پشتیبانِ تنظیمات MLZ VPN نیست.');
    }
    final version = j['version'];
    if (version is! num || version.toInt() != formatVersion) {
      return (null, 'نسخهٔ این پشتیبان پشتیبانی نمی‌شود.');
    }

    String? enumField(String key, Set<String> allowed) {
      final v = j[key];
      if (v is String && allowed.contains(v)) return v;
      return null;
    }

    final theme = enumField('theme', {'system', 'dark', 'light'});
    if (theme == null) return (null, 'مقدار تم در پشتیبان معتبر نیست.');
    final language = enumField('language', {'fa', 'en', 'bal'});
    if (language == null) return (null, 'مقدار زبان در پشتیبان معتبر نیست.');
    final tunnel = enumField('tunnel_mode', {'tun', 'proxy'});
    if (tunnel == null) return (null, 'حالت تونل در پشتیبان معتبر نیست.');
    final engineModes = EngineModeOption.values.map((m) => m.wireValue).toSet();
    final engine = enumField('engine_mode', engineModes);
    if (engine == null) return (null, 'حالت اتصال در پشتیبان معتبر نیست.');
    final countryRaw = j['country_code'];
    final country = countryRaw is String ? countryRaw.trim() : '';
    if (country != CountryChoice.autoCode &&
        !RegExp(r'^[A-Z]{2}$').hasMatch(country)) {
      return (null, 'کد کشور در پشتیبان معتبر نیست.');
    }

    bool? boolField(String key) {
      final v = j[key];
      return v is bool ? v : null;
    }

    final battery = boolField('battery_saver');
    final kill = boolField('kill_switch');
    final boot = boolField('auto_connect_on_boot');
    final reconnect = boolField('auto_reconnect');
    final anonymous = boolField('anonymous_mode');
    final lite = boolField('lite_mode');
    if ([battery, kill, boot, reconnect, anonymous, lite].contains(null)) {
      return (null, 'یکی از کلیدهای روشن/خاموش در پشتیبان معتبر نیست.');
    }

    var split = SplitTunnelSettings.off;
    final splitRaw = j['split_tunnel'];
    if (splitRaw != null) {
      if (splitRaw is! Map) {
        return (null, 'تنظیم تقسیم تونل در پشتیبان معتبر نیست.');
      }
      final sj = splitRaw.cast<String, dynamic>();
      final modeRaw = sj['mode'];
      if (modeRaw is! String ||
          !SplitTunnelMode.values.any((m) => m.wireValue == modeRaw)) {
        return (null, 'حالت تقسیم تونل در پشتیبان معتبر نیست.');
      }
      final appsRaw = sj['apps'];
      if (appsRaw is! List || appsRaw.length > 100) {
        return (null, 'فهرست برنامه‌های تقسیم تونل در پشتیبان معتبر نیست.');
      }
      final apps = <String>[];
      for (final app in appsRaw) {
        if (app is! String || app.trim().isEmpty || app.length > 128) {
          return (null, 'نام یکی از برنامه‌های تقسیم تونل معتبر نیست.');
        }
        if (!apps.any((a) => a.toLowerCase() == app.trim().toLowerCase())) {
          apps.add(app.trim());
        }
      }
      split = SplitTunnelSettings(
        mode: SplitTunnelMode.fromWire(modeRaw),
        apps: List.unmodifiable(apps),
      );
    }

    return (
      SettingsBackup(
        theme: theme,
        language: language,
        tunnelMode: tunnel,
        engineMode: engine,
        countryCode: country,
        batterySaver: battery!,
        killSwitch: kill!,
        autoConnectOnBoot: boot!,
        autoReconnect: reconnect!,
        anonymousMode: anonymous!,
        liteMode: lite!,
        splitTunnel: split,
      ),
      null,
    );
  }
}

// ── Better-server suggestion ──────────────────────────────────────────

/// A country from the health report that is measured to be much
/// faster than the current connection. Built only from real measured
/// pings; [key] identifies the suggestion for dismissal cooldown.
class BetterServerSuggestion {
  final CountryChoice country;
  final int currentPingMs;
  final int bestPingMs;

  const BetterServerSuggestion({
    required this.country,
    required this.currentPingMs,
    required this.bestPingMs,
  });

  String get key => '${country.code}:${bestPingMs ~/ 25}';

  String get messageFA =>
      'سرور ${country.nameFA} در گزارش سلامت پینگ $bestPingMs میلی‌ثانیه '
      'دارد، در حالی که پینگ فعلی شما $currentPingMs میلی‌ثانیه است.';
}

/// How long a dismissed suggestion stays hidden.
const Duration kBetterServerCooldown = Duration(hours: 6);

/// Decides whether a much faster measured country is worth a banner.
///
/// Rules (all must hold, so the banner never nags on noise):
/// connected for at least 45 s with a real current ping of 120 ms or
/// more; another country (not the selected one, not unknown) has a
/// healthy server whose measured best ping is at most 60% of the
/// current ping and at least 50 ms better; a stale health row (last
/// tested over 30 minutes ago, when the time is known) is ignored.
BetterServerSuggestion? betterServerSuggestion({
  required bool connected,
  required int connectedSeconds,
  required int currentPingMs,
  required String selectedCountryCode,
  required List<CountryChoice> countries,
  DateTime? now,
}) {
  if (!connected || connectedSeconds < 45) return null;
  if (currentPingMs < 120) return null;
  final at = now ?? DateTime.now();
  CountryChoice? best;
  for (final row in countries) {
    if (row.isAuto || row.isUnknown) continue;
    if (row.code == selectedCountryCode) continue;
    if (row.healthyCount <= 0 || row.bestPingMs <= 0) continue;
    if (row.lastTestedUnix > 0) {
      final tested =
          DateTime.fromMillisecondsSinceEpoch(row.lastTestedUnix * 1000);
      if (at.difference(tested) > const Duration(minutes: 30)) continue;
    }
    if (best == null || row.bestPingMs < best.bestPingMs) best = row;
  }
  if (best == null) return null;
  final muchFaster = best.bestPingMs <= currentPingMs * 0.6 &&
      currentPingMs - best.bestPingMs >= 50;
  if (!muchFaster) return null;
  return BetterServerSuggestion(
    country: best,
    currentPingMs: currentPingMs,
    bestPingMs: best.bestPingMs,
  );
}

/// Dismissal gate: the same suggestion (same country and ping bucket)
/// stays hidden for [kBetterServerCooldown]; a different country may
/// still be suggested.
bool shouldShowBetterServer(
  BetterServerSuggestion suggestion, {
  required String? dismissedKey,
  required int dismissedAtUnix,
  DateTime? now,
}) {
  if (dismissedKey == null || dismissedKey != suggestion.key) return true;
  if (dismissedAtUnix <= 0) return true;
  final at = now ?? DateTime.now();
  final dismissed = DateTime.fromMillisecondsSinceEpoch(dismissedAtUnix * 1000);
  return at.difference(dismissed) >= kBetterServerCooldown;
}

// ── Lite mode pacing ──────────────────────────────────────────────────

/// Status poll cadence. Lite mode (weak phones) polls a third as
/// often; the connected-seconds counter advances by the same step.
Duration telemetryPollInterval({required bool liteMode}) =>
    liteMode ? const Duration(seconds: 3) : const Duration(seconds: 1);

/// How often the app may re-check announcements / updates in the
/// background. Lite mode checks far less often to save battery.
Duration backgroundCheckInterval({required bool liteMode}) =>
    liteMode ? const Duration(hours: 24) : const Duration(hours: 6);
