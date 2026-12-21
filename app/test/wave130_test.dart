import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:mlz_vpn/l10n/app_strings.dart';
import 'package:mlz_vpn/models/user_features.dart';
import 'package:mlz_vpn/models/vpn_models.dart';
import 'package:mlz_vpn/services/widget_state.dart';
import 'package:mlz_vpn/state/vpn_controller.dart';
import 'package:mlz_vpn/theme/mlz_theme.dart';
import 'package:mlz_vpn/widgets/user_features_cards.dart';

void main() {
  group('wave 1.3.0 split tunneling', () {
    test('safe default off and empty only-mode is inert', () {
      expect(SplitTunnelSettings.off.active, isFalse);
      const onlyEmpty = SplitTunnelSettings(mode: SplitTunnelMode.only);
      expect(onlyEmpty.active, isFalse);
    });

    test('selection logic dedupes and validates fail-closed', () {
      var settings = const SplitTunnelSettings(mode: SplitTunnelMode.bypass);
      final (next, error) = settings.addApp('chrome.exe', android: false);
      expect(error, isNull);
      settings = next;
      final (dup, dupError) = settings.addApp('Chrome.exe', android: false);
      expect(dupError, isNull);
      expect(dup.apps.length, 1);
      expect(settings.active, isTrue);

      for (final bad in ['../evil.exe', '*.exe', 'mlz-engine.exe', '']) {
        final (_, err) = settings.addApp(bad, android: false);
        expect(err, isNotNull, reason: bad);
      }
      final (_, pkgErr) = settings.addApp('not a package', android: true);
      expect(pkgErr, isNotNull);
      final (okPkg, okErr) =
          settings.addApp('org.telegram.messenger', android: true);
      expect(okErr, isNull);
      expect(okPkg.apps, contains('org.telegram.messenger'));
    });

    test('json round trip matches engine wire format', () {
      const settings = SplitTunnelSettings(
          mode: SplitTunnelMode.only, apps: ['org.telegram.messenger']);
      final back = SplitTunnelSettings.fromJson(settings.toJson());
      expect(back.mode, SplitTunnelMode.only);
      expect(back.apps, ['org.telegram.messenger']);
      expect(settings.toJson()['mode'], 'only');
    });
  });

  group('wave 1.3.0 personal servers', () {
    test('public model carries شخصی label and no secret field', () {
      final server = PersonalServer.fromJson({
        'id': 'abc',
        'name': 'من',
        'kind': 'subscription',
        'label_fa': 'شخصی',
        'detail': 'sub.example.com',
        'node_count': 12,
      });
      expect(server.labelFA, 'شخصی');
      expect(server.isSubscription, isTrue);
      expect(server.nodeCount, 12);
    });

    test('unmeasured test result never invents a delay', () {
      final r = PersonalTestResult.fromJson(
          {'name': 'x', 'detail': 'trojan@a', 'delay_ms': 0, 'ok': false});
      expect(r.delayLabelFA, 'پاسخ نداد');
    });
  });

  group('wave 1.3.0 user profiles', () {
    test('streaming and banking join gaming/anti-filter profiles', () {
      final byWire = {for (final m in EngineModeOption.values) m.wireValue: m};
      expect(byWire['profile_streaming']?.titleFA, 'پروفایل استریم');
      expect(byWire['profile_banking']?.titleFA, 'پروفایل بانکی');
      expect(byWire['profile_banking']?.subtitleFA, contains('مستقیم'));
      for (final wire in ['profile_streaming', 'profile_banking']) {
        expect(byWire[wire]?.group, EngineModeGroup.profiles);
        expect(byWire[wire]?.supportedOnAndroid, isTrue);
      }
    });
  });

  group('wave 1.3.0 usage', () {
    test('summary parsing keeps no-data days honest', () {
      final usage = UsageSummary.fromJson({
        'days': [
          {
            'date': '2026-12-20',
            'upload_bytes': 0,
            'download_bytes': 0,
            'sessions': 0,
            'has_data': false,
          },
          {
            'date': '2026-12-21',
            'upload_bytes': 1024,
            'download_bytes': 2048,
            'sessions': 1,
            'has_data': true,
          },
        ],
        'recent_sessions': [
          {
            'started_unix': 100,
            'ended_unix': 3700,
            'upload_bytes': 1,
            'download_bytes': 2,
            'node_name': 'de',
            'personal': true,
          }
        ],
        'today_upload_bytes': 1024,
        'today_download_bytes': 2048,
        'total_sessions': 1,
      });
      expect(usage.days.first.hasData, isFalse);
      expect(usage.days.first.totalBytes, 0);
      expect(usage.maxDayBytes, 3072);
      expect(usage.recentSessions.single.personal, isTrue);
      expect(formatBytesFA(2048), '2.0 KB');
      expect(formatDurationFA(3600), '1 ساعت');
    });

    testWidgets('daily chart shows بدون داده for empty days', (tester) async {
      await tester.pumpWidget(
        MaterialApp(
          theme: MlzTheme.dark(),
          home: const Scaffold(
            body: UsageDailyChart(days: [
              UsageDay(date: '2026-12-20'),
              UsageDay(
                  date: '2026-12-21',
                  uploadBytes: 10,
                  downloadBytes: 90,
                  sessions: 1,
                  hasData: true),
            ]),
          ),
        ),
      );
      expect(find.text('بدون داده'), findsOneWidget);
      expect(find.text('12-20'), findsOneWidget);
      expect(find.text('12-21'), findsOneWidget);
    });
  });

  group('wave 1.3.0 i18n', () {
    test('persian main strings preserved exactly', () {
      const fa = AppStrings(AppLanguage.fa);
      expect(fa.home, 'خانه');
      expect(fa.settings, 'تنظیمات');
      expect(fa.connect, 'اتصال');
      expect(fa.connectedHeadline, 'اتصال شما امن است');
      expect(fa.settingsTitle, 'تنظیمات و ابزارها');
      expect(AppLanguage.fa.direction, TextDirection.rtl);
    });

    test('english is complete for main strings and LTR', () {
      expect(AppStrings.englishKeys, AppStrings.persianKeys);
      const en = AppStrings(AppLanguage.en);
      expect(en.home, 'Home');
      expect(en.settings, 'Settings');
      expect(en.profileBanking, 'Banking');
      expect(AppLanguage.en.direction, TextDirection.ltr);
    });

    test('balochi is a labelled draft with persian fallback', () {
      expect(AppLanguage.bal.isDraft, isTrue);
      expect(AppLanguage.bal.nativeName, contains('پیش‌نویس'));
      expect(AppLanguage.bal.direction, TextDirection.rtl);
      const bal = AppStrings(AppLanguage.bal);
      expect(bal.home, isNot('خانه')); // translated
      // Untranslated keys fall back to Persian, never blank/key.
      expect(bal.settingsSubtitle, isNotEmpty);
      expect(bal.settingsSubtitle, isNot('settingsSubtitle'));
      expect(bal.balochiDraftNote, contains('پیش‌نویس'));
      expect(AppStrings.balochiKeys.length,
          lessThan(AppStrings.persianKeys.length));
    });
  });

  group('wave 1.3.0 widget/tile/notification logic', () {
    test('only confirmed connected is active', () {
      expect(
          widgetStateFor(VpnConnectionState.connected), WidgetTileState.active);
      expect(widgetStateFor(VpnConnectionState.connecting),
          WidgetTileState.connecting);
      expect(widgetStateFor(VpnConnectionState.disconnected),
          WidgetTileState.inactive);
      expect(
          widgetStatusLabelFA(VpnConnectionState.connected), 'متصل و امن است');
      expect(widgetActionLabelFA(VpnConnectionState.disconnected), 'اتصال');
      expect(widgetActionLabelFA(VpnConnectionState.connected), 'قطع اتصال');
    });

    test('tap action mirrors tile behaviour', () {
      expect(
          widgetTapAction(VpnConnectionState.connected,
              vpnPermissionGranted: true),
          WidgetTapAction.disconnect);
      expect(
          widgetTapAction(VpnConnectionState.connecting,
              vpnPermissionGranted: true),
          WidgetTapAction.disconnect);
      expect(
          widgetTapAction(VpnConnectionState.disconnected,
              vpnPermissionGranted: true),
          WidgetTapAction.connect);
      expect(
          widgetTapAction(VpnConnectionState.disconnected,
              vpnPermissionGranted: false),
          WidgetTapAction.openApp);
    });

    test('notification text includes node only when connected', () {
      expect(notificationTextFA(VpnConnectionState.connected, nodeName: 'DE-1'),
          contains('DE-1'));
      expect(
          notificationTextFA(VpnConnectionState.connecting, nodeName: 'DE-1'),
          isNot(contains('DE-1')));
    });
  });

  group('wave 1.3.0 controller state defaults', () {
    test('defaults are safe: fa, split off, no personal, no usage', () {
      const state = MlzAppState();
      expect(state.language, AppLanguage.fa);
      expect(state.splitTunnel.active, isFalse);
      expect(state.personalServers, isEmpty);
      expect(state.usage, isNull);
      expect(state.strings.home, 'خانه');
    });
  });
}
