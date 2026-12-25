import 'dart:convert';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:mlz_vpn/models/user_features.dart';
import 'package:mlz_vpn/models/vpn_models.dart';
import 'package:mlz_vpn/models/wave240.dart';
import 'package:mlz_vpn/services/engine_bridge.dart';
import 'package:mlz_vpn/state/vpn_controller.dart';
import 'package:mlz_vpn/theme/mlz_theme.dart';
import 'package:mlz_vpn/widgets/wave240_cards.dart';
import 'package:shared_preferences/shared_preferences.dart';

class _Bridge implements EngineBridge, Wave240Bridge, UserFeaturesBridge {
  bool anonymous = false;
  bool failAnonymous = false;
  Map<String, dynamic> status = {'state': 'disconnected'};
  final List<bool> anonymousCalls = [];

  @override
  Future<bool> setAnonymousMode(bool enabled) async {
    anonymousCalls.add(enabled);
    if (failAnonymous) throw StateError('engine gone');
    anonymous = enabled;
    return enabled;
  }

  @override
  Future<LeakCheckResultModel> leakCheck() async => const LeakCheckResultModel(
        ok: true,
        connected: true,
        exitIp: '203.0.113.7',
        dnsOk: true,
        dnsDetailFA: 'DNS امن است',
        ipDetailFA: 'خروج از آلمان',
        checkedAtUnix: 1766400000,
      );

  @override
  Future<KillSwitchSelfTestModel> killSwitchSelfTest() async =>
      const KillSwitchSelfTestModel(
          ok: true, supported: true, detailFA: 'مسدودسازی سالم است');

  @override
  Future<Map<String, dynamic>> connect({
    required TunnelModeOption tunnelMode,
    required EngineModeOption engineMode,
    required CountryChoice country,
    required bool batterySaver,
    required bool killSwitch,
  }) async =>
      {'state': 'connected', 'active_node_name': 'DE-1'};

  @override
  Future<Map<String, dynamic>> getStatus() async => status;

  @override
  Future<Map<String, dynamic>> disconnect() async => {'state': 'disconnected'};

  @override
  dynamic noSuchMethod(Invocation invocation) => Future<void>.value();
}

SettingsBackup _backup() => const SettingsBackup(
      theme: 'dark',
      language: 'fa',
      tunnelMode: 'proxy',
      engineMode: 'profile_gaming',
      countryCode: 'DE',
      batterySaver: true,
      killSwitch: false,
      autoConnectOnBoot: true,
      autoReconnect: false,
      anonymousMode: true,
      liteMode: true,
      splitTunnel: SplitTunnelSettings(
          mode: SplitTunnelMode.bypass, apps: ['chrome.exe']),
    );

CountryChoice _country(String code, int ping,
        {int healthy = 3, int testedUnix = 0}) =>
    CountryChoice(
      code: code,
      nameFA: code,
      flag: '',
      serverCount: 10,
      healthyCount: healthy,
      bestPingMs: ping,
      lastTestedUnix: testedUnix,
    );

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() => SharedPreferences.setMockInitialValues({}));

  group('wave 2.4.0 leak check / kill-switch models', () {
    test('leak check parses the engine contract tolerantly', () {
      final r = LeakCheckResultModel.fromJson({
        'ok': true,
        'connected': true,
        'exit_ip': '203.0.113.7',
        'dns_ok': true,
        'dns_detail_fa': 'DNS امن',
        'ip_detail_fa': 'آلمان',
        'checked_at_unix': 1766400000,
        'error_fa': '',
      });
      expect(r.clean, isTrue);
      expect(r.exitIpLabelFA, '203.0.113.7');
      final empty = LeakCheckResultModel.fromJson({});
      expect(empty.clean, isFalse);
      expect(empty.exitIpLabelFA, 'اندازه‌گیری نشد');
      expect(empty.checkedAtLabelFA, 'نامشخص');
    });

    test('kill-switch self-test never dresses unsupported as pass', () {
      expect(
          KillSwitchSelfTestModel.fromJson(
              {'ok': true, 'supported': true, 'detail_fa': 'سالم'}).passed,
          isTrue);
      expect(
          KillSwitchSelfTestModel.fromJson(
              {'ok': true, 'supported': false, 'detail_fa': 'پراکسی'}).passed,
          isFalse);
      expect(KillSwitchSelfTestModel.fromJson({}).passed, isFalse);
    });
  });

  group('wave 2.4.0 announcements', () {
    test('bundled fallback is the free-forever announcement', () {
      expect(bundledAnnouncements.first.id, 'free-forever');
      expect(bundledAnnouncements.first.titleFA, contains('رایگان'));
    });

    test('remote parse keeps valid rows newest-first, drops bad ones', () {
      final parsed = parseAnnouncements(jsonEncode({
        'version': 1,
        'announcements': [
          {
            'id': 'old',
            'title_fa': 'قدیمی',
            'body_fa': 'متن',
            'date': '2026-01-01'
          },
          {'id': 'bad id!', 'title_fa': 'x', 'body_fa': 'y'},
          {'id': 'no-body', 'title_fa': 'x', 'body_fa': ''},
          {
            'id': 'new',
            'title_fa': 'تازه',
            'body_fa': 'متن تازه',
            'date': '2026-12-22'
          },
          {
            'id': 'new',
            'title_fa': 'تکراری',
            'body_fa': 'متن',
            'date': '2026-12-23'
          },
        ],
      }));
      expect(parsed, isNotNull);
      expect(parsed!.map((a) => a.id), ['new', 'old']);
    });

    test('malformed remote body falls back (null), never invents', () {
      expect(parseAnnouncements(''), isNull);
      expect(parseAnnouncements('not json'), isNull);
      expect(parseAnnouncements('{"announcements":[]}'), isNull);
      expect(parseAnnouncements('{"announcements":[{"id":"x"}]}'), isNull);
      expect(parseAnnouncements('[1,2]'), isNull);
    });

    test('controller keeps bundled on fetch failure and labels it', () async {
      final ctrl =
          VpnController(_Bridge(), announcementFetcher: () async => null);
      await ctrl.ready;
      await ctrl.refreshAnnouncements(force: true);
      expect(ctrl.current.announcements, bundledAnnouncements);
      expect(ctrl.current.announcementSource, AnnouncementSource.bundled);
      expect(ctrl.current.announcementFetchFailed, isTrue);
      ctrl.dispose();
    });

    test('controller adopts remote announcements when read', () async {
      const remote = [
        Announcement(
            id: 'r1', titleFA: 'تازه', bodyFA: 'متن', date: '2026-12-22')
      ];
      final ctrl =
          VpnController(_Bridge(), announcementFetcher: () async => remote);
      await ctrl.ready;
      await ctrl.refreshAnnouncements(force: true);
      expect(ctrl.current.announcements, remote);
      expect(ctrl.current.announcementSource, AnnouncementSource.remote);
      expect(ctrl.current.announcementFetchFailed, isFalse);
      await ctrl.dismissAnnouncement('r1');
      expect(ctrl.current.visibleAnnouncement, isNull);
      ctrl.dispose();
    });
  });

  group('wave 2.4.0 settings backup', () {
    test('round-trips every setting and carries no secret', () {
      final encoded = _backup().encode();
      expect(encoded, isNot(contains('secret')));
      expect(encoded, isNot(contains('token')));
      final (decoded, error) = SettingsBackup.decode(encoded);
      expect(error, isNull);
      expect(decoded!.theme, 'dark');
      expect(decoded.engineMode, 'profile_gaming');
      expect(decoded.countryCode, 'DE');
      expect(decoded.anonymousMode, isTrue);
      expect(decoded.liteMode, isTrue);
      expect(decoded.splitTunnel.mode, SplitTunnelMode.bypass);
      expect(decoded.splitTunnel.apps, ['chrome.exe']);
    });

    test('rejects garbage, wrong format and smuggled secrets in Persian', () {
      expect(SettingsBackup.decode('').$2, isNotNull);
      expect(SettingsBackup.decode('hello').$2, contains('JSON'));
      expect(SettingsBackup.decode('{"format":"other","version":1}').$2,
          contains('SHAH'));
      final smuggled = jsonDecode(_backup().encode()) as Map<String, dynamic>;
      smuggled['personal_servers'] = [
        {'secret': 'vless://uuid@host'}
      ];
      final (decoded, error) = SettingsBackup.decode(jsonEncode(smuggled));
      expect(decoded, isNull);
      expect(error, contains('حساس'));
    });

    test('rejects unknown enums and wrong types instead of guessing', () {
      final bad = jsonDecode(_backup().encode()) as Map<String, dynamic>;
      bad['engine_mode'] = 'warp_speed';
      expect(SettingsBackup.decode(jsonEncode(bad)).$2, isNotNull);
      final bad2 = jsonDecode(_backup().encode()) as Map<String, dynamic>;
      bad2['lite_mode'] = 'yes';
      expect(SettingsBackup.decode(jsonEncode(bad2)).$2, isNotNull);
      final bad3 = jsonDecode(_backup().encode()) as Map<String, dynamic>;
      bad3['country_code'] = 'Germany';
      expect(SettingsBackup.decode(jsonEncode(bad3)).$2, isNotNull);
    });

    test('controller export/import applies settings, bad file changes nothing',
        () async {
      final bridge = _Bridge();
      final ctrl = VpnController(bridge, announcementFetcher: () async => null);
      await ctrl.ready;
      final error = await ctrl.importSettingsBackup(_backup().encode());
      expect(error, isNull);
      expect(ctrl.current.themeMode, ThemeMode.dark);
      expect(ctrl.current.engineMode, EngineModeOption.profileGaming);
      expect(ctrl.current.country.code, 'DE');
      expect(ctrl.current.liteMode, isTrue);
      expect(ctrl.current.batterySaver, isTrue);
      expect(ctrl.current.anonymousMode, isTrue);
      expect(bridge.anonymousCalls, [true]);
      expect(ctrl.exportSettingsBackup(), contains('mlz-vpn-settings'));

      final badError = await ctrl.importSettingsBackup('{"format":"x"}');
      expect(badError, isNotNull);
      expect(ctrl.current.engineMode, EngineModeOption.profileGaming);
      ctrl.dispose();
    });
  });

  group('wave 2.4.0 better-server suggestion', () {
    final now = DateTime.fromMillisecondsSinceEpoch(1766400000 * 1000);

    test('suggests only a much faster measured country', () {
      final s = betterServerSuggestion(
        connected: true,
        connectedSeconds: 120,
        currentPingMs: 300,
        selectedCountryCode: 'auto',
        countries: [_country('DE', 90), _country('NL', 140)],
        now: now,
      );
      expect(s, isNotNull);
      expect(s!.country.code, 'DE');
      expect(s.messageFA, contains('90'));
      expect(s.messageFA, contains('300'));
    });

    test('no banner on noise: small gain, fast current, too early', () {
      // 200 -> 150 is not "much faster".
      expect(
          betterServerSuggestion(
            connected: true,
            connectedSeconds: 120,
            currentPingMs: 200,
            selectedCountryCode: 'auto',
            countries: [_country('DE', 150)],
            now: now,
          ),
          isNull);
      // Current ping already fine.
      expect(
          betterServerSuggestion(
            connected: true,
            connectedSeconds: 120,
            currentPingMs: 100,
            selectedCountryCode: 'auto',
            countries: [_country('DE', 30)],
            now: now,
          ),
          isNull);
      // Just connected: ping still settling.
      expect(
          betterServerSuggestion(
            connected: true,
            connectedSeconds: 10,
            currentPingMs: 300,
            selectedCountryCode: 'auto',
            countries: [_country('DE', 90)],
            now: now,
          ),
          isNull);
      // Disconnected.
      expect(
          betterServerSuggestion(
            connected: false,
            connectedSeconds: 120,
            currentPingMs: 300,
            selectedCountryCode: 'auto',
            countries: [_country('DE', 90)],
            now: now,
          ),
          isNull);
    });

    test('ignores selected/unknown/unhealthy/stale rows', () {
      expect(
          betterServerSuggestion(
            connected: true,
            connectedSeconds: 120,
            currentPingMs: 300,
            selectedCountryCode: 'DE',
            countries: [_country('DE', 90)],
            now: now,
          ),
          isNull);
      expect(
          betterServerSuggestion(
            connected: true,
            connectedSeconds: 120,
            currentPingMs: 300,
            selectedCountryCode: 'auto',
            countries: [
              _country('unknown', 40),
              _country('NL', 50, healthy: 0),
              _country('FR', 60,
                  testedUnix: now.millisecondsSinceEpoch ~/ 1000 - 3600),
            ],
            now: now,
          ),
          isNull);
    });

    test('dismissal cooldown hides the same suggestion only', () {
      final s = betterServerSuggestion(
        connected: true,
        connectedSeconds: 120,
        currentPingMs: 300,
        selectedCountryCode: 'auto',
        countries: [_country('DE', 90)],
        now: now,
      )!;
      final dismissedAt = now.millisecondsSinceEpoch ~/ 1000;
      expect(
          shouldShowBetterServer(s,
              dismissedKey: s.key,
              dismissedAtUnix: dismissedAt,
              now: now.add(const Duration(hours: 1))),
          isFalse);
      expect(
          shouldShowBetterServer(s,
              dismissedKey: s.key,
              dismissedAtUnix: dismissedAt,
              now: now.add(const Duration(hours: 7))),
          isTrue);
      expect(
          shouldShowBetterServer(s,
              dismissedKey: 'NL:2', dismissedAtUnix: dismissedAt, now: now),
          isTrue);
    });
  });

  group('wave 2.4.0 anonymous / lite / snapshot', () {
    test('anonymous switch moves only on engine confirmation', () async {
      final bridge = _Bridge();
      final ctrl = VpnController(bridge, announcementFetcher: () async => null);
      await ctrl.ready;
      await ctrl.setAnonymousMode(true);
      expect(ctrl.current.anonymousMode, isTrue);
      bridge.failAnonymous = true;
      await ctrl.setAnonymousMode(false);
      expect(ctrl.current.anonymousMode, isTrue); // previous state kept
      expect(ctrl.current.anonymousErrorFA, isNotNull);
      ctrl.dispose();
    });

    test('lite mode implies battery saver and slows pacing', () async {
      final ctrl =
          VpnController(_Bridge(), announcementFetcher: () async => null);
      await ctrl.ready;
      await ctrl.setBatterySaver(false);
      expect(ctrl.current.batterySaver, isFalse);
      await ctrl.setLiteMode(true);
      expect(ctrl.current.liteMode, isTrue);
      expect(ctrl.current.batterySaver, isTrue);
      // Turning battery saver off turns lite off (no contradiction).
      await ctrl.setBatterySaver(false);
      expect(ctrl.current.liteMode, isFalse);
      expect(telemetryPollInterval(liteMode: true), const Duration(seconds: 3));
      expect(
          telemetryPollInterval(liteMode: false), const Duration(seconds: 1));
      expect(
          backgroundCheckInterval(liteMode: true), const Duration(hours: 24));
      ctrl.dispose();
    });

    test('snapshot anonymous/shutdown plan land, older engine keeps old',
        () async {
      final bridge = _Bridge();
      final ctrl = VpnController(bridge, announcementFetcher: () async => null);
      await ctrl.ready;
      await ctrl.toggleConnection();
      bridge.status = {
        'state': 'connected',
        'anonymous_mode': true,
        'shutdown_plan_fa': 'اول DNS، بعد پل Tor',
        'active_node_name': 'DE-9',
      };
      await ctrl.pollOnce();
      expect(ctrl.current.anonymousMode, isTrue);
      expect(ctrl.current.shutdownPlanFA, 'اول DNS، بعد پل Tor');
      expect(ctrl.current.activeNodeName, 'DE-9');
      // Older engine without the keys: values survive.
      bridge.status = {'state': 'connected'};
      await ctrl.pollOnce();
      expect(ctrl.current.anonymousMode, isTrue);
      expect(ctrl.current.shutdownPlanFA, 'اول DNS، بعد پل Tor');
      // Engine explicitly clears the plan.
      bridge.status = {'state': 'connected', 'shutdown_plan_fa': ''};
      await ctrl.pollOnce();
      expect(ctrl.current.shutdownPlanFA, isNull);
      ctrl.dispose();
    });

    test('invite text carries the official link and free claim', () {
      final text = buildInviteText();
      expect(text, contains(kOfficialDownloadUrl));
      expect(text, contains('رایگان'));
    });
  });

  testWidgets('invite + backup + announcement cards render', (tester) async {
    SharedPreferences.setMockInitialValues({});
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          vpnControllerProvider.overrideWith((ref) =>
              VpnController(_Bridge(), announcementFetcher: () async => null)),
        ],
        child: MaterialApp(
          theme: MlzTheme.dark(),
          home: const Scaffold(
            body: SingleChildScrollView(
              child: Column(
                children: [
                  AnnouncementCard(),
                  InviteFriendCard(),
                  SettingsBackupCard(),
                ],
              ),
            ),
          ),
        ),
      ),
    );
    await tester.pump();
    expect(find.text('معرفی به دوست'), findsOneWidget);
    expect(find.text('پشتیبان‌گیری تنظیمات'), findsOneWidget);
    expect(find.textContaining('رایگان است و رایگان می‌ماند'), findsWidgets);
    expect(tester.takeException(), isNull);
  });
}
