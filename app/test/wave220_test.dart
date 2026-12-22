import 'package:flutter_test/flutter_test.dart';
import 'package:mlz_vpn/models/vpn_models.dart';
import 'package:mlz_vpn/services/engine_bridge.dart';
import 'package:mlz_vpn/state/vpn_controller.dart';
import 'package:shared_preferences/shared_preferences.dart';

class _SpeedBridge implements EngineBridge, SpeedTestBridge {
  int speedCalls = 0;
  Map<String, dynamic> speedJson = {
    'ok': true,
    'download_mbps': 42.5,
    'upload_mbps': 8.25,
    'ping_ms': 87,
    'jitter_ms': 6,
    'download_measured': true,
    'upload_measured': true,
    'ping_measured': true,
    'server_name': 'speed.example',
    'measured_at_unix': 1795673000,
    'error_fa': '',
  };

  @override
  Future<SpeedTestResultModel> runSpeedTest() async {
    speedCalls++;
    return SpeedTestResultModel.fromJson(speedJson);
  }

  @override
  Future<Map<String, dynamic>> connect({
    required TunnelModeOption tunnelMode,
    required EngineModeOption engineMode,
    required CountryChoice country,
    required bool batterySaver,
    required bool killSwitch,
  }) async =>
      {
        'state': 'connected',
        'operator_id': 'mci',
        'operator_title_fa': 'همراه اول',
        'operator_profile_fa': 'UDP محدود است؛ پروتکل‌های TCP در اولویت‌اند.',
        'learned_best_family_fa': 'Reality',
        'auto_reconnect_count': 2,
        'last_auto_reconnect_unix': 1795672900,
      };

  @override
  Future<Map<String, dynamic>> getStatus() async => {'state': 'connected'};

  @override
  Future<IpTestResultModel> testIpHealth() async =>
      IpTestResultModel.fromJson({'public_ip': '203.0.113.5'});

  @override
  dynamic noSuchMethod(Invocation invocation) => Future<void>.value();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() => SharedPreferences.setMockInitialValues({}));

  group('SpeedTestResultModel', () {
    test('parses a full result and labels it in Persian', () {
      final r = SpeedTestResultModel.fromJson({
        'ok': true,
        'download_mbps': 42.5,
        'upload_mbps': 8.25,
        'ping_ms': 87,
        'jitter_ms': 6,
        'download_measured': true,
        'upload_measured': true,
        'ping_measured': true,
        'server_name': 'speed.example',
        'measured_at_unix': 1795673000,
        'error_fa': '',
      });
      expect(r.ok, isTrue);
      expect(r.downloadLabelFA, '42.5 مگابیت بر ثانیه');
      expect(r.uploadLabelFA, '8.25 مگابیت بر ثانیه');
      expect(r.pingLabelFA, '87 میلی‌ثانیه');
      expect(r.jitterLabelFA, '6 میلی‌ثانیه');
      expect(r.serverLabelFA, 'speed.example');
      expect(r.measuredAtLabelFA, isNot('نامشخص'));
    });

    test('unmeasured parts say so instead of showing a fake zero', () {
      final r = SpeedTestResultModel.fromJson({
        'ok': true,
        // Even a stray non-zero value must not be shown unmeasured.
        'download_mbps': 55,
        'upload_mbps': 0,
        'ping_ms': 0,
        'jitter_ms': 0,
        'download_measured': false,
        'upload_measured': false,
        'ping_measured': false,
        'server_name': '',
        'measured_at_unix': 0,
        'error_fa': '',
      });
      expect(r.downloadLabelFA, 'اندازه‌گیری نشد');
      expect(r.uploadLabelFA, 'اندازه‌گیری نشد');
      expect(r.pingLabelFA, 'اندازه‌گیری نشد');
      expect(r.jitterLabelFA, 'اندازه‌گیری نشد');
      expect(r.serverLabelFA, 'سرور نامشخص');
      expect(r.measuredAtLabelFA, 'نامشخص');
    });

    test('partial result keeps measured parts and hides the rest', () {
      final r = SpeedTestResultModel.fromJson({
        'ok': false,
        'download_mbps': 120.4,
        'download_measured': true,
        'upload_measured': false,
        'ping_ms': 64,
        'jitter_ms': 3,
        'ping_measured': true,
        'error_fa': 'آپلود اندازه‌گیری نشد.',
      });
      expect(r.ok, isFalse);
      expect(r.downloadLabelFA, '120 مگابیت بر ثانیه');
      expect(r.uploadLabelFA, 'اندازه‌گیری نشد');
      expect(r.pingLabelFA, '64 میلی‌ثانیه');
      expect(r.errorFA, 'آپلود اندازه‌گیری نشد.');
    });

    test('empty and wrong-typed replies fall back to safe defaults', () {
      final empty = SpeedTestResultModel.fromJson({});
      expect(empty.ok, isFalse);
      expect(empty.downloadLabelFA, 'اندازه‌گیری نشد');

      final weird = SpeedTestResultModel.fromJson({
        'ok': 'true',
        'download_mbps': '12.5',
        'download_measured': 1,
        'ping_ms': -5,
        'ping_measured': true,
        'server_name': 42,
        'measured_at_unix': null,
      });
      expect(weird.ok, isTrue);
      expect(weird.downloadLabelFA, '12.5 مگابیت بر ثانیه');
      expect(weird.pingMs, 0);
      expect(weird.serverLabelFA, 'سرور نامشخص');
      expect(weird.measuredAtLabelFA, 'نامشخص');
    });
  });

  group('OperatorStatusModel', () {
    test('parses operator and auto-reconnect fields from a snapshot', () {
      final op = OperatorStatusModel.fromSnapshot({
        'state': 'connected',
        'operator_id': 'irancell',
        'operator_title_fa': 'ایرانسل',
        'operator_profile_fa': 'پروفایل ایرانسل',
        'learned_best_family_fa': 'Hysteria2',
        'auto_reconnect_count': 3,
        'last_auto_reconnect_unix': 1795672900,
      })!;
      expect(op.isKnown, isTrue);
      expect(op.titleLabelFA, 'ایرانسل');
      expect(op.profileLabelFA, 'پروفایل ایرانسل');
      expect(op.hasLearned, isTrue);
      expect(op.learnedLabelFA, 'Hysteria2');
      expect(op.autoReconnectCount, 3);
      expect(op.lastAutoReconnectUnix, 1795672900);
    });

    test('present-but-empty fields are honestly unknown', () {
      final op = OperatorStatusModel.fromSnapshot({
        'operator_id': '',
        'operator_title_fa': '',
        'operator_profile_fa': '',
        'learned_best_family_fa': '',
        'auto_reconnect_count': 0,
        'last_auto_reconnect_unix': 0,
      })!;
      expect(op.isKnown, isFalse);
      expect(op.titleLabelFA, 'اپراتور نامشخص');
      expect(op.profileLabelFA, contains('تشخیص داده نشده'));
      expect(op.hasLearned, isFalse);
      expect(op.learnedLabelFA, contains('یاد گرفته نشده'));
    });

    test('absent keys (older engine) parse to null, keeping old values', () {
      expect(OperatorStatusModel.fromSnapshot({'state': 'connected'}), isNull);
      expect(OperatorStatusModel.fromSnapshot({}), isNull);
    });
  });

  group('VpnController speed test + operator state', () {
    test('refuses while disconnected and never calls the bridge', () async {
      final bridge = _SpeedBridge();
      final ctrl = VpnController(bridge);
      addTearDown(ctrl.dispose);
      await ctrl.ready;

      await ctrl.runSpeedTest();
      expect(bridge.speedCalls, 0);
      expect(ctrl.current.speedTestRunning, isFalse);
      expect(ctrl.current.speedTestResult, isNull);
      expect(ctrl.current.speedTestErrorFA, contains('اول وصل شوید'));
    });

    test('connected: snapshot operator fields land in state, test runs',
        () async {
      final bridge = _SpeedBridge();
      final ctrl = VpnController(bridge);
      addTearDown(ctrl.dispose);
      await ctrl.ready;

      await ctrl.toggleConnection();
      expect(ctrl.current.connState, VpnConnectionState.connected);
      expect(ctrl.current.operatorStatus.operatorId, 'mci');
      expect(ctrl.current.operatorStatus.titleLabelFA, 'همراه اول');
      expect(ctrl.current.operatorStatus.learnedLabelFA, 'Reality');
      expect(ctrl.current.operatorStatus.autoReconnectCount, 2);

      await ctrl.runSpeedTest();
      expect(bridge.speedCalls, 1);
      expect(ctrl.current.speedTestRunning, isFalse);
      expect(ctrl.current.speedTestErrorFA, isNull);
      expect(ctrl.current.speedTestResult?.downloadLabelFA,
          '42.5 مگابیت بر ثانیه');
    });

    test('a not-ok result keeps its Persian error and partial data', () async {
      final bridge = _SpeedBridge()
        ..speedJson = {
          'ok': false,
          'download_mbps': 30,
          'download_measured': true,
          'upload_measured': false,
          'ping_measured': false,
          'error_fa': 'سرور تست سرعت پاسخ کامل نداد.',
        };
      final ctrl = VpnController(bridge);
      addTearDown(ctrl.dispose);
      await ctrl.ready;
      await ctrl.toggleConnection();

      await ctrl.runSpeedTest();
      expect(ctrl.current.speedTestErrorFA, 'سرور تست سرعت پاسخ کامل نداد.');
      expect(ctrl.current.speedTestResult?.downloadLabelFA,
          '30.0 مگابیت بر ثانیه');
      expect(ctrl.current.speedTestResult?.uploadLabelFA, 'اندازه‌گیری نشد');
    });
  });
}
