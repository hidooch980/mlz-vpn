import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart' show Scrollable;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mlz_vpn/main.dart';
import 'package:mlz_vpn/widgets/glowing_connect_orb.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  testWidgets(
    'MLZ VPN aurora-minimal: 3 tabs, minimal home, selectors on Servers',
    (WidgetTester tester) async {
      SharedPreferences.setMockInitialValues({});
      // No Kotlin side in widget tests: answer engine calls at once so the
      // startup update check does not leave its 60 s bridge timeout pending.
      const engine = MethodChannel('com.mlzvpn.app/engine');
      final messenger =
          TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
      messenger.setMockMethodCallHandler(engine, (call) async => null);
      addTearDown(() => messenger.setMockMethodCallHandler(engine, null));

      // Test Windows desktop layout (920x640)
      tester.view.physicalSize = const Size(920, 640);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);

      await tester.pumpWidget(const ProviderScope(child: MlzVpnApp()));
      await tester.pumpAndSettle();

      // Wave 3.0.1: three tabs; home has the connect orb, live
      // download/upload/speed cards, the wide IP card and server card.
      expect(find.text('خانه'), findsOneWidget);
      expect(find.text('سرورها'), findsOneWidget);
      expect(find.text('تنظیمات'), findsOneWidget);
      expect(find.byType(GlowingConnectOrb), findsOneWidget);
      expect(find.text('اتصال'), findsOneWidget);
      expect(find.text('دانلود'), findsOneWidget);
      expect(find.text('آپلود'), findsOneWidget);
      expect(find.text('سرعت'), findsOneWidget);
      expect(find.text('YOUR IP'), findsOneWidget);
      expect(find.text('سرور'), findsOneWidget);
      expect(find.text('پینگ واقعی'), findsWidgets);

      // Selectors, profiles, telemetry and the IP test live on Servers.
      await tester.tap(find.text('سرورها'));
      await tester.pumpAndSettle();
      expect(find.text('سرور فعلی'), findsOneWidget);
      expect(find.text('تست آی‌پی'), findsOneWidget);
      expect(find.text('کشور اتصال'), findsOneWidget);
      expect(find.text('حالت / هسته'), findsOneWidget);

      // Country sliding drawer
      await tester.tap(find.text('کشور اتصال'));
      await tester.pumpAndSettle();
      expect(find.text('انتخاب کشور (اتوماتیک یا دستی)'), findsOneWidget);
      await tester.tap(find.textContaining('آلمان').first);
      await tester.pumpAndSettle();
      expect(find.textContaining('آلمان'), findsWidgets);

      // Core/Auto Mode sliding drawer
      await tester.tap(find.text('حالت / هسته'));
      await tester.pumpAndSettle();
      expect(
        find.text('حالت اتصال (اتوماتیک یا بر اساس هسته‌ها)'),
        findsOneWidget,
      );
      // Wave 1.2.0 profiles lengthened the picker; scroll to the Xray group.
      await tester.scrollUntilVisible(
        find.text('ضدفیلتر Xray'),
        200,
        scrollable: find.byType(Scrollable).last,
      );
      await tester.pumpAndSettle();
      await tester.tap(find.text('ضدفیلتر Xray'));
      await tester.pumpAndSettle();
      expect(find.text('ضدفیلتر Xray'), findsWidgets);

      // Settings screen (no overflow!)
      await tester.tap(find.text('تنظیمات'));
      await tester.pumpAndSettle();
      expect(find.text('عیب‌یابی هوشمند و خودترمیمی'), findsOneWidget);
      expect(find.text('اشتراک نقطه اتصال (LAN / Hotspot)'), findsOneWidget);
      expect(find.text('آپدیت از گیت‌هاب و Changelog'), findsOneWidget);

      // Also test mobile portrait width (390x844)
      tester.view.physicalSize = const Size(390, 844);
      await tester.pumpAndSettle();
      await tester.tap(find.text('خانه'));
      await tester.pumpAndSettle();
      expect(find.byType(GlowingConnectOrb), findsOneWidget);
      expect(find.text('اتصال'), findsOneWidget);
      expect(find.text('دانلود'), findsOneWidget);
      expect(find.text('آپلود'), findsOneWidget);
      expect(find.text('سرعت'), findsOneWidget);
      expect(find.text('YOUR IP'), findsOneWidget);
      // Servers and Settings also lay out at mobile width.
      await tester.tap(find.text('سرورها'));
      await tester.pumpAndSettle();
      expect(find.text('سرور فعلی'), findsOneWidget);
      await tester.tap(find.text('تنظیمات'));
      await tester.pumpAndSettle();
      expect(find.text('عیب‌یابی هوشمند و خودترمیمی'), findsOneWidget);
    },
  );
}
