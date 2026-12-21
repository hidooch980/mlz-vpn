import 'dart:io';
import 'dart:ui' as ui;

import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:mlz_vpn/models/vpn_models.dart';
import 'package:mlz_vpn/services/engine_bridge.dart';
import 'package:mlz_vpn/state/vpn_controller.dart';
import 'package:mlz_vpn/theme/mlz_theme.dart';
import 'package:mlz_vpn/widgets/dual_selector_row.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// Engine status rows as the Go engine sends them (already ordered there; the
/// app re-sorts defensively, so they are shuffled here on purpose).
const _engineCountries = [
  {
    'code': 'unknown',
    'name_fa': 'نامشخص (بدون پرچم)',
    'flag': '🏳️',
    'server_count': 92,
    'healthy_count': 30,
    'best_ping_ms': 35
  },
  {
    'code': 'US',
    'name_fa': 'آمریکا',
    'flag': '🇺🇸',
    'server_count': 7,
    'healthy_count': 0,
    'best_ping_ms': 0
  },
  {
    'code': 'DE',
    'name_fa': 'آلمان',
    'flag': '🇩🇪',
    'server_count': 9,
    'healthy_count': 6,
    'best_ping_ms': 88
  },
  {
    'code': 'TR',
    'name_fa': 'ترکیه',
    'flag': '🇹🇷',
    'server_count': 3,
    'healthy_count': 2,
    'best_ping_ms': 41
  },
  {
    'code': 'NL',
    'name_fa': 'هلند',
    'flag': '🇳🇱',
    'server_count': 5,
    'healthy_count': 4,
    'best_ping_ms': 63
  },
  {
    'code': 'CH',
    'name_fa': 'سوئیس',
    'flag': '🇨🇭',
    'server_count': 4,
    'healthy_count': 0,
    'best_ping_ms': 0
  },
];

class _Bridge implements EngineBridge {
  @override
  Future<Map<String, dynamic>> getStatus() async =>
      {'state': 'disconnected', 'countries': _engineCountries};
  @override
  Future<Map<String, dynamic>> connect({
    required TunnelModeOption tunnelMode,
    required EngineModeOption engineMode,
    required CountryChoice country,
    required bool batterySaver,
    required bool killSwitch,
  }) async =>
      {'state': 'disconnected'};
  @override
  Future<Map<String, dynamic>> disconnect() async => {'state': 'disconnected'};
  @override
  Future<IpTestResultModel> testIpHealth() async =>
      IpTestResultModel.fromJson({'public_ip': '1.1.1.1'});
  @override
  Future<DiagnosticsReportModel> runDiagnostics() async =>
      DiagnosticsReportModel.fromJson({});
  @override
  Future<DiagnosticsReportModel> autoHealDiagnostics(
          {required TunnelModeOption tunnelMode}) async =>
      DiagnosticsReportModel.fromJson({});
  @override
  Future<LanShareModel> toggleLanShare(
          {required bool enabled, required bool usePin}) async =>
      LanShareModel.fromJson({});
  @override
  Future<AppUpdateInfo?> checkUpdate() async => null;
  @override
  Future<void> downloadAndInstallUpdate(AppUpdateInfo info) async {}
  @override
  Future<void> dispose() async {}
}

class _Harness extends ConsumerWidget {
  const _Harness({this.android = false});
  final bool android;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final state = ref.watch(vpnControllerProvider);
    final ctrl = ref.read(vpnControllerProvider.notifier);
    return Scaffold(
      body: Directionality(
        textDirection: TextDirection.rtl,
        child: Padding(
          padding: const EdgeInsets.all(16),
          child: DualSelectorRow(
            selectedCountry: state.country,
            selectedMode: state.engineMode,
            onCountryChanged: ctrl.selectCountry,
            onModeChanged: ctrl.selectEngineMode,
            onCountryPickerOpened: ctrl.refreshCountries,
            isAndroid: android,
          ),
        ),
      ),
    );
  }
}

final _captureKey = GlobalKey();

Future<void> _pump(WidgetTester tester, Size size,
    {bool android = false, ThemeData? theme}) async {
  SharedPreferences.setMockInitialValues({});
  tester.view.physicalSize = size;
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(RepaintBoundary(
    key: _captureKey,
    child: ProviderScope(
      overrides: [
        vpnControllerProvider.overrideWith((ref) => VpnController(_Bridge())),
      ],
      child: MaterialApp(
        theme: theme ?? MlzTheme.dark(),
        home: _Harness(android: android),
      ),
    ),
  ));
  await tester.pumpAndSettle();
}

List<String> _countryOrder(WidgetTester tester) {
  final keys = tester
      .widgetList<SpatialGlassCard>(find.byType(SpatialGlassCard))
      .map((w) => w.key)
      .whereType<ValueKey<String>>()
      .map((k) => k.value)
      .where((v) => v.startsWith('country-'))
      .map((v) => v.substring('country-'.length))
      .toList();
  return keys;
}

void main() {
  test('pickerOrder: auto first, measured by ping, then by count, unknown last',
      () {
    final rows = CountryChoice.listFromStatus(_engineCountries)!;
    final order = CountryChoice.pickerOrder(rows).map((c) => c.code).toList();
    expect(order, ['auto', 'TR', 'NL', 'DE', 'US', 'CH', 'unknown']);
    expect(CountryChoice.pickerOrder(const []).first.isAuto, isTrue);
    expect(rows.firstWhere((c) => c.code == 'US').pingLabel, '—');
    expect(rows.firstWhere((c) => c.code == 'DE').detailFA, '9 سرور • 6 سالم');
  });

  test('modes are grouped Auto, profiles, sing-box, Xray, sidecars', () {
    final groups = EngineModeOption.grouped();
    expect(groups.map((g) => g.key).toList(), EngineModeGroup.values);
    expect(groups.first.value, [EngineModeOption.auto]);
    // Wave 1.2.0 profiles and sing-box modes run on Android; Xray and
    // process sidecars stay Windows-only.
    expect(
        groups
            .take(3)
            .expand((g) => g.value)
            .every((m) => m.supportedOnAndroid),
        isTrue);
    expect(
        groups.skip(3).expand((g) => g.value).any((m) => m.supportedOnAndroid),
        isFalse);
  });

  testWidgets('country picker shows engine rows in order with counts and ping',
      (tester) async {
    await _pump(tester, const Size(920, 900));
    await tester.tap(find.text('کشور اتصال'));
    await tester.pumpAndSettle();
    expect(_countryOrder(tester),
        ['auto', 'TR', 'NL', 'DE', 'US', 'CH', 'unknown']);
    expect(find.text('41 ms'), findsOneWidget);
    expect(find.text('3 سرور • 2 سالم'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('country-NL')));
    await tester.pumpAndSettle();
    expect(find.textContaining('هلند • 63ms'), findsOneWidget);
  });

  testWidgets('Android shows Windows-only modes disabled', (tester) async {
    await _pump(tester, const Size(390, 844), android: true);
    await tester.tap(find.text('حالت / هسته'));
    await tester.pumpAndSettle();
    // Wave 1.2.0 profiles lengthened the picker; Windows-only groups are
    // below the fold and built lazily, so scroll like a user would.
    await tester.scrollUntilVisible(
        find.byKey(const ValueKey('mode-singbox_fast')), 200,
        scrollable: find.byType(Scrollable).last);
    await tester.pumpAndSettle();
    final fast = tester.widget<SpatialGlassCard>(
        find.byKey(const ValueKey('mode-singbox_fast')));
    expect(fast.onTap, isNotNull);
    await tester.scrollUntilVisible(
        find.byKey(const ValueKey('mode-xray_antidpi')), 200,
        scrollable: find.byType(Scrollable).last);
    await tester.pumpAndSettle();
    expect(find.text('فقط ویندوز'), findsWidgets);
    final xray = tester.widget<SpatialGlassCard>(
        find.byKey(const ValueKey('mode-xray_antidpi')));
    expect(xray.onTap, isNull);
  });

  group('ordering UI capture', () {
    final out = Platform.environment['MLZ_CAPTURE_DIR'] ?? '.';
    late ThemeData theme;

    setUpAll(() async {
      // The test font renders glyphs as boxes; load real system fonts so the
      // captures are readable. Missing fonts are skipped.
      Future<void> load(String family, List<String> paths) async {
        final loader = FontLoader(family);
        var any = false;
        for (final p in paths) {
          final f = File(p);
          if (f.existsSync()) {
            final bytes = f.readAsBytesSync();
            loader.addFont(Future.value(ByteData.view(bytes.buffer)));
            any = true;
          }
        }
        if (any) await loader.load();
      }

      const g = '/usr/share/fonts/truetype/sand-box/google';
      await load('Vazirmatn',
          ['$g/Noto Sans Arabic/NotoSansArabic-VariableFont_wdth,wght.ttf']);
      await load(
          'CapLatin', ['$g/Noto Sans/NotoSans-VariableFont_wdth,wght.ttf']);
      await load(
          'CapEmoji', ['/usr/share/fonts/truetype/noto/NotoColorEmoji.ttf']);
      final base = MlzTheme.dark();
      theme = base.copyWith(
        textTheme: base.textTheme.apply(
            fontFamily: 'Vazirmatn',
            fontFamilyFallback: ['CapLatin', 'CapEmoji']),
      );
    });

    Future<void> capture(WidgetTester tester, String name) async {
      await tester.runAsync(() async {
        final boundary = _captureKey.currentContext!.findRenderObject()!
            as RenderRepaintBoundary;
        final image = await boundary.toImage(pixelRatio: 1);
        final bytes = await image.toByteData(format: ui.ImageByteFormat.png);
        await File('$out/$name.png').writeAsBytes(bytes!.buffer.asUint8List());
      });
    }

    testWidgets('capture pickers', (tester) async {
      await _pump(tester, const Size(920, 900), theme: theme);
      await tester.tap(find.text('کشور اتصال'));
      await tester.pumpAndSettle();
      await capture(tester, 'country-picker-windows');
      await tester.tapAt(const Offset(10, 10));
      await tester.pumpAndSettle();
      await tester.tap(find.text('حالت / هسته'));
      await tester.pumpAndSettle();
      await capture(tester, 'mode-picker-windows');
    });

    testWidgets('capture android pickers', (tester) async {
      await _pump(tester, const Size(390, 844), android: true, theme: theme);
      await tester.tap(find.text('حالت / هسته'));
      await tester.pumpAndSettle();
      await capture(tester, 'mode-picker-android');
      await tester.tapAt(const Offset(10, 10));
      await tester.pumpAndSettle();
      await tester.tap(find.text('کشور اتصال'));
      await tester.pumpAndSettle();
      await capture(tester, 'country-picker-android');
    });
  }, skip: Platform.environment['MLZ_CAPTURE_UI'] != '1');
}
