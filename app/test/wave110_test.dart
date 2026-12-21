import 'package:flutter_test/flutter_test.dart';
import 'package:mlz_vpn/models/vpn_models.dart';
import 'package:mlz_vpn/services/auto_connect.dart';
import 'package:mlz_vpn/services/engine_bridge.dart';
import 'package:mlz_vpn/state/vpn_controller.dart';
import 'package:shared_preferences/shared_preferences.dart';

class _Bridge implements EngineBridge, AutoConnectBridge {
  int connectCalls = 0;
  bool? bootSetting;
  bool? reconnectSetting;
  Map<String, dynamic> status = {'state': 'disconnected'};

  @override
  Future<Map<String, dynamic>> connect({
    required TunnelModeOption tunnelMode,
    required EngineModeOption engineMode,
    required CountryChoice country,
    required bool batterySaver,
    required bool killSwitch,
  }) async {
    connectCalls++;
    return {'state': 'connected'};
  }

  @override
  Future<Map<String, dynamic>> disconnect() async => {'state': 'disconnected'};

  @override
  Future<Map<String, dynamic>> getStatus() async => status;

  @override
  Future<void> setAutoConnectOnBoot(bool enabled) async =>
      bootSetting = enabled;

  @override
  Future<void> setAutoReconnect(bool enabled) async =>
      reconnectSetting = enabled;

  @override
  dynamic noSuchMethod(Invocation invocation) => Future<void>.value();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('auto-connect pure logic', () {
    test('autostart flag and quoted Windows Run command', () {
      expect(launchedFromAutostart(['--autostart']), isTrue);
      expect(launchedFromAutostart([]), isFalse);
      expect(
        windowsRunCommand(r'C:\Program Files\MLZ VPN\mlz_vpn.exe'),
        r'"C:\Program Files\MLZ VPN\mlz_vpn.exe" --autostart',
      );
    });

    test('safe defaults: only opt-in + autostart launch connects', () {
      expect(
        shouldAutoConnectOnLaunch(
            settingEnabled: false,
            fromAutostart: true,
            alreadyConnectedOrConnecting: false),
        isFalse,
      );
      expect(
        shouldAutoConnectOnLaunch(
            settingEnabled: true,
            fromAutostart: false,
            alreadyConnectedOrConnecting: false),
        isFalse,
      );
      expect(
        shouldAutoConnectOnLaunch(
            settingEnabled: true,
            fromAutostart: true,
            alreadyConnectedOrConnecting: true),
        isFalse,
      );
      expect(
        shouldAutoConnectOnLaunch(
            settingEnabled: true,
            fromAutostart: true,
            alreadyConnectedOrConnecting: false),
        isTrue,
      );
    });
  });

  group('controller settings', () {
    test('defaults are boot off, reconnect on; both persist and sync',
        () async {
      SharedPreferences.setMockInitialValues({});
      final bridge = _Bridge();
      final ctrl = VpnController(bridge);
      addTearDown(ctrl.dispose);
      await ctrl.ready;
      expect(ctrl.current.autoConnectOnBoot, isFalse);
      expect(ctrl.current.autoReconnect, isTrue);
      expect(bridge.bootSetting, isFalse);
      expect(bridge.reconnectSetting, isTrue);

      await ctrl.setAutoConnectOnBoot(true);
      await ctrl.setAutoReconnect(false);
      expect(ctrl.current.autoConnectOnBoot, isTrue);
      expect(ctrl.current.autoReconnect, isFalse);
      expect(bridge.bootSetting, isTrue);
      expect(bridge.reconnectSetting, isFalse);
      final prefs = await SharedPreferences.getInstance();
      expect(prefs.getBool('auto_connect_boot'), isTrue);
      expect(prefs.getBool('auto_reconnect_network'), isFalse);
    });

    test('autostart launch connects only when opted in', () async {
      SharedPreferences.setMockInitialValues({'auto_connect_boot': false});
      final bridge = _Bridge();
      final ctrl = VpnController(bridge);
      addTearDown(ctrl.dispose);
      await ctrl.handleAutostartLaunch();
      expect(bridge.connectCalls, 0);

      SharedPreferences.setMockInitialValues({'auto_connect_boot': true});
      final bridge2 = _Bridge();
      final ctrl2 = VpnController(bridge2);
      addTearDown(ctrl2.dispose);
      await ctrl2.handleAutostartLaunch();
      expect(bridge2.connectCalls, 1);
      expect(ctrl2.current.connState, VpnConnectionState.connected);
    });
  });

  group('server health model', () {
    test('parses engine health fields and labels last test in Persian', () {
      final now = DateTime.fromMillisecondsSinceEpoch(1800000000 * 1000);
      final row = CountryChoice.fromSummary({
        'code': 'DE',
        'name_fa': 'آلمان',
        'flag': '🇩🇪',
        'server_count': 5,
        'healthy_count': 3,
        'best_ping_ms': 80,
        'last_tested_unix': 1800000000 - 5 * 60,
        'best_throughput_mbps': 25.04,
        'best_jitter_ms': 4.2,
      });
      expect(row.healthyCount, 3);
      expect(row.lastTestedLabelFA(now: now), 'آخرین تست: 5 دقیقه پیش');
      final detail = row.healthDetailFA(now: now);
      expect(detail, contains('3 از 5 سالم'));
      expect(detail, contains('بهترین پینگ 80 ms'));
      expect(detail, contains('سرعت 25.0 Mbps'));
      expect(detail, contains('نوسان 4 ms'));
    });

    test('never-tested country says so instead of inventing numbers', () {
      const row = CountryChoice(
          code: 'NL', nameFA: 'هلند', flag: '🇳🇱', serverCount: 2);
      expect(row.lastTestedLabelFA(), 'هنوز تست نشده');
      expect(row.healthDetailFA(), contains('0 از 2 سالم'));
      expect(row.healthDetailFA(), isNot(contains('Mbps')));
    });
  });
}
