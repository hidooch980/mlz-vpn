import 'package:flutter_test/flutter_test.dart';
import 'package:mlz_vpn/models/vpn_models.dart';

void main() {
  test('shareable diagnostics report has feed age and no configs', () {
    final text = buildShareableDiagnosticsReport(
      appVersion: '2.1.0',
      connectionState: 'disconnected',
      feedStale: true,
      feedAgeSeconds: 8 * 3600,
      feedSource: 'cache',
      errorFA: 'سروری جواب نداد',
    );
    expect(text, contains('کهنه'));
    expect(text, contains('480 دقیقه'));
    expect(text, contains('سروری جواب نداد'));
    expect(text, isNot(contains('vless://')));
    expect(text, isNot(contains('ss://')));
  });
}
