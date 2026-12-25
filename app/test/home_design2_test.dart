import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:mlz_vpn/models/vpn_models.dart';
import 'package:mlz_vpn/screens/home_screen.dart';
import 'package:mlz_vpn/screens/main_shell.dart';
import 'package:mlz_vpn/services/engine_bridge.dart';
import 'package:mlz_vpn/state/vpn_controller.dart';
import 'package:mlz_vpn/theme/mlz_theme.dart';
import 'package:mlz_vpn/widgets/glowing_connect_orb.dart';
import 'package:shared_preferences/shared_preferences.dart';

class _IdleBridge implements EngineBridge {
  @override
  dynamic noSuchMethod(Invocation invocation) =>
      Future<Map<String, dynamic>>.value(const {'state': 'disconnected'});
}

class _FixedController extends VpnController {
  _FixedController(this._initial) : super(_IdleBridge());
  final MlzAppState _initial;
  void apply() => state = _initial;
}

void main() {
  testWidgets('SHAH design 2 home: black-gold, one screen, no scrolling', (
    WidgetTester tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    addTearDown(tester.view.reset);
    tester.view.devicePixelRatio = 1.0;

    // Short desktop, short mobile, and mobile with an error banner:
    // the whole home must fit with no Scrollable and no overflow.
    final cases = <(Size, MlzAppState)>[
      (const Size(920, 560), const MlzAppState()),
      (const Size(390, 700), const MlzAppState()),
      (
        const Size(390, 760),
        const MlzAppState(
          connState: VpnConnectionState.error,
          errorMessageFA: 'هیچ‌کدام از ۸ مسیر برتر اتصال سالم برقرار نکردند؛ ممکن است سرورها در شبکهٔ شما مسدود یا خاموش باشند.',
        ),
      ),
    ];
    for (final (size, initial) in cases) {
      tester.view.physicalSize = size;
      final ctrl = _FixedController(initial);
      await tester.pumpWidget(
        ProviderScope(
          overrides: [vpnControllerProvider.overrideWith((ref) => ctrl)],
          child: MaterialApp(
            debugShowCheckedModeBanner: false,
            locale: const Locale('fa', 'IR'),
            theme: MlzTheme.dark(),
            home: const Directionality(
              textDirection: TextDirection.rtl,
              child: MainShell(),
            ),
          ),
        ),
      );
      await tester.pump(const Duration(milliseconds: 50));
      ctrl.apply();
      for (var i = 0; i < 8; i++) {
        await tester.pump(const Duration(milliseconds: 100));
      }
      expect(tester.takeException(), isNull, reason: 'overflow at $size');
      expect(
        find.descendant(
          of: find.byType(HomeScreen),
          matching: find.byType(Scrollable),
        ),
        findsNothing,
        reason: 'home must not scroll at $size',
      );
      expect(find.byType(GlowingConnectOrb), findsOneWidget);
      expect(find.text('دانلود'), findsOneWidget);
      expect(find.text('آپلود'), findsOneWidget);
      expect(find.text('سرعت'), findsOneWidget);
      expect(find.text('YOUR IP'), findsOneWidget);
      expect(find.text('سرور'), findsOneWidget);
      expect(find.text('پینگ واقعی'), findsWidgets);
    }
    await tester.pumpWidget(const SizedBox.shrink());
  });
}
