import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:mlz_vpn/screens/home_screen.dart';
import 'package:mlz_vpn/state/vpn_controller.dart';
import 'package:mlz_vpn/theme/mlz_theme.dart';

void main() {
  test('fallback status is read from the engine snapshot', () {
    expect(fallbackStatusFromSnapshot({}), isNull);
    expect(fallbackStatusFromSnapshot({'fallback_status_fa': '  '}), isNull);
    expect(
      fallbackStatusFromSnapshot({
        'fallback': 'warp',
        'fallback_status_fa':
            'اتصال اضطراری از طریق Cloudflare WARP برقرار است.',
      }),
      'اتصال اضطراری از طریق Cloudflare WARP برقرار است.',
    );
  });

  testWidgets('fallback banner shows the Persian status', (tester) async {
    const msg =
        'سرورهای اصلی در دسترس نبودند؛ اتصال اضطراری از طریق سایفون (Psiphon) برقرار است.';
    await tester.pumpWidget(MaterialApp(
      theme: ThemeData(extensions: const [MlzColors.dark]),
      home: const Scaffold(body: FallbackStatusBanner(message: msg)),
    ));
    expect(find.text(msg), findsOneWidget);
  });
}
