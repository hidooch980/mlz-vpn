// Renders the home screen in each connection state and writes PNGs when
// MLZ_CAPTURE_DIR is set. Without it the test only checks that every state
// lays out without overflow, so it is cheap to keep in CI.
import 'dart:io';
import 'dart:ui' as ui;

import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:mlz_vpn/models/vpn_models.dart';
import 'package:mlz_vpn/screens/main_shell.dart';
import 'package:mlz_vpn/services/engine_bridge.dart';
import 'package:mlz_vpn/state/vpn_controller.dart';
import 'package:mlz_vpn/theme/mlz_theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

class _IdleBridge implements EngineBridge {
  @override
  dynamic noSuchMethod(Invocation invocation) =>
      Future<Map<String, dynamic>>.value(const {'state': 'disconnected'});
}

class _FixedController extends VpnController {
  _FixedController(MlzAppState initial) : super(_IdleBridge()) {
    _initial = initial;
  }
  late final MlzAppState _initial;

  void apply() => state = _initial;
}

final _captureKey = GlobalKey();

const _ip = IpTestResultModel(
  publicIp: '185.220.101.7',
  countryCode: 'DE',
  countryNameFA: 'آلمان',
  realDelayMs: 142,
  dnsProtected: true,
  iranDirectOk: true,
);

final Map<String, MlzAppState> _states = {
  'disconnected': const MlzAppState(),
  'connecting': const MlzAppState(connState: VpnConnectionState.connecting),
  'connected': const MlzAppState(
    connState: VpnConnectionState.connected,
    connectedSeconds: 754,
    realDelayMs: 142,
    uploadBps: 48200,
    downloadBps: 1320000,
    lastIpTest: _ip,
  ),
  'error': const MlzAppState(
    connState: VpnConnectionState.error,
    errorMessageFA:
        'هیچ‌کدام از ۸ مسیر برتر اتصال سالم برقرار نکردند؛ ممکن است سرورها در شبکهٔ شما مسدود یا خاموش باشند.',
  ),
};

void main() {
  final out = Platform.environment['MLZ_CAPTURE_DIR'];
  ThemeData? darkTheme;
  ThemeData? lightTheme;

  setUpAll(() async {
    SharedPreferences.setMockInitialValues({});
    if (out == null) return;
    Future<void> load(String family, List<String> paths) async {
      final loader = FontLoader(family);
      var any = false;
      for (final p in paths) {
        final f = File(p);
        if (f.existsSync()) {
          loader
              .addFont(Future.value(ByteData.view(f.readAsBytesSync().buffer)));
          any = true;
        }
      }
      if (any) await loader.load();
    }

    final fontFiles = (Platform.environment['MLZ_CAPTURE_FONTS'] ?? '')
        .split(':')
        .where((p) => p.isNotEmpty)
        .toList();
    await load('Vazirmatn', fontFiles);
    await load('MaterialIcons', [
      '${Platform.environment['FLUTTER_ROOT'] ?? ''}/bin/cache/artifacts/material_fonts/MaterialIcons-Regular.otf'
    ]);
    await load(
        'CapEmoji', ['/usr/share/fonts/truetype/noto/NotoColorEmoji.ttf']);
    ThemeData withFont(ThemeData base) => base.copyWith(
        textTheme: base.textTheme
            .apply(fontFamily: 'Vazirmatn', fontFamilyFallback: ['CapEmoji']));
    darkTheme = withFont(MlzTheme.dark());
    lightTheme = withFont(MlzTheme.light());
  });

  Future<void> pumpState(WidgetTester tester, MlzAppState s, Size size,
      {bool dark = true}) async {
    tester.view.physicalSize = size;
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    final ctrl = _FixedController(s);
    await tester.pumpWidget(ProviderScope(
      overrides: [vpnControllerProvider.overrideWith((ref) => ctrl)],
      child: RepaintBoundary(
        key: _captureKey,
        child: MaterialApp(
          debugShowCheckedModeBanner: false,
          locale: const Locale('fa', 'IR'),
          theme: (dark ? darkTheme : lightTheme) ??
              (dark ? MlzTheme.dark() : MlzTheme.light()),
          home: const Directionality(
              textDirection: TextDirection.rtl, child: MainShell()),
        ),
      ),
    ));
    await tester.pump(const Duration(milliseconds: 50));
    // Decode the logo for real so it appears in captures.
    final ctx = _captureKey.currentContext!;
    await tester.runAsync(() =>
        precacheImage(const AssetImage('assets/icon/logo_shield.png'), ctx));
    ctrl.apply();
    // Several frames so implicit animations (fades, switchers) settle; the
    // connecting spinner never settles, so pumpAndSettle cannot be used.
    for (var i = 0; i < 8; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
  }

  Future<void> capture(WidgetTester tester, String name) async {
    if (out == null) return;
    await tester.runAsync(() async {
      final boundary = _captureKey.currentContext!.findRenderObject()!
          as RenderRepaintBoundary;
      final image = await boundary.toImage(pixelRatio: 1);
      final bytes = await image.toByteData(format: ui.ImageByteFormat.png);
      await File('$out/$name.png').writeAsBytes(bytes!.buffer.asUint8List());
    });
  }

  for (final entry in _states.entries) {
    testWidgets('home renders ${entry.key} on desktop and mobile',
        (tester) async {
      await pumpState(tester, entry.value, const Size(920, 640));
      expect(tester.takeException(), isNull);
      await capture(tester, 'home-${entry.key}-windows');
      await pumpState(tester, entry.value, const Size(390, 844));
      expect(tester.takeException(), isNull);
      await capture(tester, 'home-${entry.key}-android');
      await pumpState(tester, entry.value, const Size(390, 844), dark: false);
      expect(tester.takeException(), isNull);
      await capture(tester, 'home-${entry.key}-android-light');
      await tester.pumpWidget(const SizedBox.shrink());
    });
  }
}
