/// Competitor-gap wave (app side): ad-block + multihop switches wired
/// to the engine bridge, Arabic/Turkish/Russian/Urdu main strings with
/// honest partial labelling and Persian fallback, help/support card,
/// and the personal-server QR rules (hidden by default, explicit
/// reveal only, guide QR instead of a fake credential QR).
library;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:mlz_vpn/l10n/app_strings.dart';
import 'package:mlz_vpn/models/user_features.dart';
import 'package:mlz_vpn/models/vpn_models.dart';
import 'package:mlz_vpn/screens/settings_screen.dart';
import 'package:mlz_vpn/services/engine_bridge.dart';
import 'package:mlz_vpn/state/vpn_controller.dart';
import 'package:mlz_vpn/theme/mlz_theme.dart';
import 'package:mlz_vpn/widgets/help_support_card.dart';
import 'package:mlz_vpn/widgets/user_features_cards.dart';
import 'package:qr_flutter/qr_flutter.dart';
import 'package:shared_preferences/shared_preferences.dart';

class _Bridge implements EngineBridge, GapsBridge, UserFeaturesBridge {
  bool blockAds = true;
  bool multihop = false;
  bool failGaps = false;
  Map<String, dynamic> status = {'state': 'disconnected'};
  final List<String> gapsCalls = [];

  @override
  Future<bool> getBlockAds() async => blockAds;

  @override
  Future<bool> setBlockAds(bool enabled) async {
    gapsCalls.add('blockAds=$enabled');
    if (failGaps) throw StateError('engine gone');
    blockAds = enabled;
    return enabled;
  }

  @override
  Future<bool> getMultihop() async => multihop;

  @override
  Future<bool> setMultihop(bool enabled) async {
    gapsCalls.add('multihop=$enabled');
    if (failGaps) throw StateError('engine gone');
    multihop = enabled;
    return enabled;
  }

  @override
  Future<Map<String, dynamic>> connect({
    required TunnelModeOption tunnelMode,
    required EngineModeOption engineMode,
    required CountryChoice country,
    required bool batterySaver,
    required bool killSwitch,
  }) async => {'state': 'connected', 'active_node_name': 'DE-1'};

  @override
  Future<Map<String, dynamic>> getStatus() async => status;

  @override
  Future<Map<String, dynamic>> disconnect() async => {'state': 'disconnected'};

  @override
  Future<List<PersonalServer>> listPersonalServers() async => const [
    PersonalServer(
      id: 'p1',
      name: 'سرور من',
      kind: 'subscription',
      detail: 'sub.example.com',
      nodeCount: 3,
    ),
  ];

  @override
  dynamic noSuchMethod(Invocation invocation) => Future<void>.value();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() => SharedPreferences.setMockInitialValues({}));

  group('competitor-gap languages', () {
    test('directions, codes and honest labels', () {
      expect(AppLanguage.ar.direction, TextDirection.rtl);
      expect(AppLanguage.ur.direction, TextDirection.rtl);
      expect(AppLanguage.tr.direction, TextDirection.ltr);
      expect(AppLanguage.ru.direction, TextDirection.ltr);
      for (final lang in [
        AppLanguage.ar,
        AppLanguage.tr,
        AppLanguage.ru,
        AppLanguage.ur,
      ]) {
        expect(lang.isPartial, isTrue, reason: '${lang.code} labelled partial');
        expect(lang.isDraft, isFalse);
        expect(AppLanguage.fromCode(lang.code), lang);
        expect(lang.frameworkLocale.languageCode, lang.code);
      }
      expect(AppLanguage.fromCode('xx'), AppLanguage.fa);
      expect(AppLanguage.fa.isPartial, isFalse);
      expect(AppLanguage.en.isPartial, isFalse);
    });

    test('main strings covered, missing keys fall back to Persian', () {
      const fa = AppStrings(AppLanguage.fa);
      for (final lang in [
        AppLanguage.ar,
        AppLanguage.tr,
        AppLanguage.ru,
        AppLanguage.ur,
      ]) {
        final missing = AppStrings.persianKeys.difference(
          AppStrings.keysFor(lang),
        );
        // Only the Balochi-draft note is intentionally untranslated;
        // it falls back to Persian instead of showing a blank.
        expect(missing, {'balochiDraftNote'}, reason: lang.code);
        final strings = AppStrings(lang);
        expect(strings.balochiDraftNote, fa.balochiDraftNote);
        expect(strings.blockAdsTitle, isNotEmpty);
        expect(strings.blockAdsTitle, isNot(fa.blockAdsTitle));
        expect(strings.multihopSubtitle, isNotEmpty);
        expect(strings.helpTitle, isNotEmpty);
        expect(strings.partialTranslationNote, isNotEmpty);
        expect(strings.connect, isNot(fa.connect));
      }
      // Balochi draft has no new keys yet: Persian fallback, no blank.
      const bal = AppStrings(AppLanguage.bal);
      expect(bal.blockAdsTitle, fa.blockAdsTitle);
      expect(bal.multihopTitle, fa.multihopTitle);
    });
  });

  group('competitor-gap switches (controller)', () {
    test('defaults: block ads on, multihop off; confirm-then-move', () async {
      final bridge = _Bridge();
      final ctrl = VpnController(bridge, announcementFetcher: () async => null);
      await ctrl.ready;
      expect(ctrl.current.blockAds, isTrue);
      expect(ctrl.current.multihop, isFalse);

      await ctrl.setBlockAds(false);
      expect(ctrl.current.blockAds, isFalse);
      expect(bridge.gapsCalls, contains('blockAds=false'));

      await ctrl.setMultihop(true);
      expect(ctrl.current.multihop, isTrue);
      expect(bridge.gapsCalls, contains('multihop=true'));
      ctrl.dispose();
    });

    test(
      'engine failure keeps previous state and explains in Persian',
      () async {
        final bridge = _Bridge()..failGaps = true;
        final ctrl = VpnController(
          bridge,
          announcementFetcher: () async => null,
        );
        await ctrl.ready;
        await ctrl.setBlockAds(false);
        expect(ctrl.current.blockAds, isTrue);
        expect(ctrl.current.blockAdsErrorFA, contains('وضعیت قبلی ماند'));
        await ctrl.setMultihop(true);
        expect(ctrl.current.multihop, isFalse);
        expect(ctrl.current.multihopErrorFA, contains('وضعیت قبلی ماند'));
        ctrl.dispose();
      },
    );

    test('snapshot carries settings and honest multihop status', () async {
      final bridge = _Bridge();
      final ctrl = VpnController(bridge, announcementFetcher: () async => null);
      await ctrl.ready;
      bridge.status = {
        'state': 'connected',
        'block_ads': false,
        'multihop': true,
        'multihop_active': true,
        'multihop_exit_node_name': 'NL-1',
        'multihop_status_fa': 'چندپرشی فعال است؛ ورود: DE-1، خروج: NL-1.',
      };
      await ctrl.pollOnce();
      expect(ctrl.current.blockAds, isFalse);
      expect(ctrl.current.multihop, isTrue);
      expect(ctrl.current.multihopActive, isTrue);
      expect(ctrl.current.multihopExitNodeName, 'NL-1');
      expect(ctrl.current.multihopStatusFA, contains('NL-1'));
      // Older engine without the keys: settings survive, active clears.
      bridge.status = {'state': 'connected'};
      await ctrl.pollOnce();
      expect(ctrl.current.blockAds, isFalse);
      expect(ctrl.current.multihop, isTrue);
      expect(ctrl.current.multihopActive, isFalse);
      ctrl.dispose();
    });
  });

  testWidgets('settings shows switches, all languages and help card', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(900, 2600);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final bridge = _Bridge();
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          vpnControllerProvider.overrideWith(
            (ref) =>
                VpnController(bridge, announcementFetcher: () async => null),
          ),
        ],
        child: MaterialApp(
          theme: MlzTheme.dark(),
          home: const Scaffold(body: SettingsScreen()),
        ),
      ),
    );
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));

    expect(find.byKey(const ValueKey('blockAdsSwitch')), findsOneWidget);
    expect(find.byKey(const ValueKey('multihopSwitch')), findsOneWidget);
    expect(find.text('مسدودکننده تبلیغ و بدافزار'), findsOneWidget);
    expect(find.text('چندپرشی (دو سرور پشت سر هم)'), findsOneWidget);
    expect(find.textContaining('کندتر'), findsWidgets);
    for (final lang in AppLanguage.values) {
      expect(
        find.byKey(ValueKey('languageChip-${lang.code}')),
        findsOneWidget,
        reason: 'language chip ${lang.code}',
      );
    }
    expect(find.byType(HelpSupportCard), findsOneWidget);
    expect(find.text('راهنما و پشتیبانی'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('personal guide QR hidden until explicit tap', (tester) async {
    tester.view.physicalSize = const Size(900, 2000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final bridge = _Bridge();
    // testWidgets runs in fake-async. The controller must be CONSTRUCTED
    // inside runAsync too: its constructor starts _loadPrefs, and if that
    // future chain is created in the fake zone its continuations stay
    // queued there, so awaiting ctrl.ready inside runAsync deadlocks
    // (the 10-minute CI timeout). Creating and awaiting it entirely in
    // the real zone lets startup finish before pumping.
    late final VpnController ctrl;
    await tester.runAsync(() async {
      ctrl = VpnController(bridge, announcementFetcher: () async => null);
      await ctrl.ready;
      await ctrl.refreshUserFeatures();
    });
    await tester.pumpWidget(
      ProviderScope(
        overrides: [vpnControllerProvider.overrideWith((ref) => ctrl)],
        child: MaterialApp(
          theme: MlzTheme.dark(),
          home: const Scaffold(
            body: SingleChildScrollView(child: PersonalServersCard()),
          ),
        ),
      ),
    );
    await tester.pump();
    // Honest limitation text, no QR before the explicit tap.
    expect(find.textContaining('محدودیت صادقانه'), findsOneWidget);
    expect(find.byType(QrImageView), findsNothing);

    await tester.ensureVisible(
      find.byKey(const ValueKey('personalGuideQrToggle')),
    );
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('personalGuideQrToggle')));
    await tester.pump();
    expect(find.byType(QrImageView), findsOneWidget);
    expect(find.textContaining('هیچ اعتبار سروری در آن نیست'), findsOneWidget);
    expect(find.text(kPersonalServerGuideUrl), findsOneWidget);
    expect(tester.takeException(), isNull);
    ctrl.dispose();
  });
}
