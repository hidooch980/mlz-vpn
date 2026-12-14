import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:mlz_vpn/models/vpn_models.dart';
import 'package:mlz_vpn/services/engine_bridge.dart';
import 'package:mlz_vpn/services/engine_errors.dart';
import 'package:mlz_vpn/state/vpn_controller.dart';
import 'package:shared_preferences/shared_preferences.dart';

class FakeBridge implements EngineBridge {
  Completer<Map<String, dynamic>>? connectCompleter;
  Object? disconnectError;
  String stopState = 'disconnected';
  Completer<Map<String, dynamic>>? pendingStatus;
  final List<Object> statusQueue = [];
  int statusCalls = 0;

  @override
  Future<Map<String, dynamic>> connect({
    required TunnelModeOption tunnelMode,
    required EngineModeOption engineMode,
    required CountryChoice country,
    required bool batterySaver,
    required bool killSwitch,
  }) {
    connectCompleter = Completer<Map<String, dynamic>>();
    return connectCompleter!.future;
  }

  @override
  Future<Map<String, dynamic>> disconnect() async {
    if (disconnectError != null) throw disconnectError!;
    return {'state': stopState};
  }

  @override
  Future<Map<String, dynamic>> getStatus() async {
    statusCalls++;
    if (pendingStatus != null) return pendingStatus!.future;
    final next =
        statusQueue.isEmpty ? {'state': 'connected'} : statusQueue.removeAt(0);
    if (next is Map<String, dynamic>) return next;
    throw next;
  }

  @override
  Future<IpTestResultModel> testIpHealth() async => const IpTestResultModel(
        publicIp: '203.0.113.5',
        countryCode: 'DE',
        countryNameFA: 'آلمان',
        realDelayMs: 90,
        dnsProtected: true,
        iranDirectOk: true,
      );

  @override
  Future<DiagnosticsReportModel> runDiagnostics() async =>
      throw EngineApiException.of(EngineApiException.codeUnreachable);

  @override
  dynamic noSuchMethod(Invocation invocation) => Future<void>.value();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() => SharedPreferences.setMockInitialValues({}));

  Future<(VpnController, FakeBridge)> make() async {
    final bridge = FakeBridge();
    final ctrl = VpnController(bridge);
    await Future<void>.delayed(const Duration(milliseconds: 20));
    addTearDown(ctrl.dispose);
    return (ctrl, bridge);
  }

  // Regression: cancelling while connecting was undone when the slow connect
  // reply arrived, flipping the UI back to "connected" with polling running.
  test('a connect reply that arrives after cancel is ignored', () async {
    final (ctrl, bridge) = await make();
    final connecting = ctrl.toggleConnection();
    await Future<void>.delayed(Duration.zero);
    expect(ctrl.current.connState, VpnConnectionState.connecting);

    await ctrl.toggleConnection(); // user taps again = cancel
    expect(ctrl.current.connState, VpnConnectionState.disconnected);

    bridge.connectCompleter!.complete({'state': 'connected'});
    await connecting;
    expect(ctrl.current.connState, VpnConnectionState.disconnected);
  });

  test('an aborted connect is not shown as an error', () async {
    final (ctrl, bridge) = await make();
    final connecting = ctrl.toggleConnection();
    await Future<void>.delayed(Duration.zero);
    bridge.connectCompleter!.completeError(const EngineApiException(
        code: EngineApiException.codeAborted, messageFA: 'اتصال لغو شد.'));
    await connecting;
    expect(ctrl.current.connState, VpnConnectionState.disconnected);
  });

  test('a failed connect shows the engine Persian reason', () async {
    final (ctrl, bridge) = await make();
    final connecting = ctrl.toggleConnection();
    await Future<void>.delayed(Duration.zero);
    bridge.connectCompleter!.completeError(const EngineApiException(
        code: 'upstream_failed', messageFA: 'هیچ سروری پاسخ نداد'));
    await connecting;
    expect(ctrl.current.connState, VpnConnectionState.error);
    expect(ctrl.current.errorMessageFA, 'هیچ سروری پاسخ نداد');
  });

  // Regression: a dead engine left "connected" on screen forever because
  // poll errors were swallowed.
  test('repeated poll failures end in a clear error', () async {
    final (ctrl, bridge) = await make();
    final connecting = ctrl.toggleConnection();
    await Future<void>.delayed(Duration.zero);
    bridge.connectCompleter!.complete({'state': 'connected'});
    await connecting;
    expect(ctrl.current.connState, VpnConnectionState.connected);

    for (var i = 0; i < VpnController.maxPollFailures; i++) {
      bridge.statusQueue
          .add(EngineApiException.of(EngineApiException.codeUnreachable));
    }
    for (var i = 0; i < VpnController.maxPollFailures; i++) {
      await ctrl.pollOnce();
    }
    expect(ctrl.current.connState, VpnConnectionState.error);
    expect(ctrl.current.errorMessageFA, contains('هسته'));
  });

  // Regression: Android reports a failed start as "disconnected" + reason,
  // which the UI showed as idle instead of failed.
  test('android-style failed start becomes an error state', () async {
    final (ctrl, bridge) = await make();
    final connecting = ctrl.toggleConnection();
    await Future<void>.delayed(Duration.zero);
    bridge.connectCompleter!.complete({'state': 'connecting'});
    await connecting;
    bridge.statusQueue.add(<String, dynamic>{
      'state': 'disconnected',
      'error_message_fa': 'ساخت رابط TUN رد شد.'
    });
    await ctrl.pollOnce();
    expect(ctrl.current.connState, VpnConnectionState.error);
    expect(ctrl.current.errorMessageFA, 'ساخت رابط TUN رد شد.');
  });

  // Regression: a failing disconnect threw out of the tap handler.
  test('disconnect failures are reported, not thrown', () async {
    final (ctrl, bridge) = await make();
    final connecting = ctrl.toggleConnection();
    await Future<void>.delayed(Duration.zero);
    bridge.connectCompleter!.complete({'state': 'connected'});
    await connecting;
    bridge.disconnectError =
        EngineApiException.of(EngineApiException.codeTimeout);
    await ctrl.toggleConnection();
    expect(ctrl.current.connState, VpnConnectionState.error);
    expect(ctrl.current.errorMessageFA, contains('قطع اتصال'));
    bridge.disconnectError = null;
    await ctrl.toggleConnection();
    expect(ctrl.current.connState, VpnConnectionState.disconnected);
  });

  test('country change requires a confirmed stop before reconnect', () async {
    final (ctrl, bridge) = await make();
    final start = ctrl.toggleConnection();
    final original = bridge.connectCompleter!;
    original.complete({'state': 'connected'});
    await start;
    bridge.stopState = 'connected';
    await ctrl.selectCountry(ctrl.current.country);
    expect(ctrl.current.connState, VpnConnectionState.error);
    expect(bridge.connectCompleter, same(original));
  });

  test('elapsed time follows clock and stop clears session data', () async {
    var now = DateTime.utc(2026);
    final bridge = FakeBridge();
    final ctrl = VpnController(bridge, now: () => now);
    addTearDown(ctrl.dispose);
    final start = ctrl.toggleConnection();
    bridge.connectCompleter!.complete({'state': 'connected'});
    await start;
    now = now.add(const Duration(seconds: 75));
    await ctrl.pollOnce();
    await ctrl.pollOnce();
    expect(ctrl.current.connectedSeconds, 75);
    expect(ctrl.current.realDelayMs, 90);
    await ctrl.toggleConnection();
    expect(ctrl.current.connectedSeconds, 0);
    expect(ctrl.current.realDelayMs, 0);
    expect(ctrl.current.lastIpTest, isNull);
  });

  testWidgets('slow progress requests do not overlap or survive cancel',
      (tester) async {
    SharedPreferences.setMockInitialValues({
      'last_update_check_ms': DateTime.now().millisecondsSinceEpoch,
    });
    final bridge = FakeBridge()
      ..pendingStatus = Completer<Map<String, dynamic>>();
    final ctrl = VpnController(bridge);
    addTearDown(ctrl.dispose);
    final start = ctrl.toggleConnection();
    await tester.pump(const Duration(seconds: 6));
    expect(bridge.statusCalls, 1);
    await ctrl.toggleConnection();
    bridge.pendingStatus!.complete({'fallback_status_fa': 'old'});
    bridge.connectCompleter!.complete({'state': 'connected'});
    await start;
    await tester.pump(const Duration(seconds: 3));
    expect(bridge.statusCalls, 1);
    expect(ctrl.current.fallbackStatusFA, isNull);
  });

  test('overlapping polls are skipped', () async {
    final (ctrl, bridge) = await make();
    final a = ctrl.pollOnce();
    final b = ctrl.pollOnce();
    await Future.wait([a, b]);
    expect(bridge.statusCalls, 1);
  });
}
