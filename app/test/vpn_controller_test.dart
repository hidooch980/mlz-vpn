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
  int disconnectCalls = 0;
  final List<Object> statusQueue = [];
  int statusCalls = 0;
  int ipCalls = 0;
  int disposeCalls = 0;

  @override
  Future<void> dispose() async {
    disposeCalls++;
  }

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
    disconnectCalls++;
    if (disconnectError != null) throw disconnectError!;
    return {'state': 'disconnected'};
  }

  @override
  Future<Map<String, dynamic>> getStatus() async {
    statusCalls++;
    final next = statusQueue.isEmpty
        ? {'state': 'connected'}
        : statusQueue.removeAt(0);
    if (next is Map<String, dynamic>) return next;
    throw next;
  }

  @override
  Future<IpTestResultModel> testIpHealth() async {
    ipCalls++;
    return const IpTestResultModel(
      publicIp: '203.0.113.5',
      countryCode: 'DE',
      countryNameFA: 'آلمان',
      realDelayMs: 90,
      dnsProtected: true,
      iranDirectOk: true,
    );
  }

  @override
  Future<DiagnosticsReportModel> runDiagnostics() async =>
      throw EngineApiException.of(EngineApiException.codeUnreachable);

  @override
  dynamic noSuchMethod(Invocation invocation) => Future<void>.value();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() => SharedPreferences.setMockInitialValues({}));

  Future<(VpnController, FakeBridge)> make({
    Duration connectWatchdogDuration = VpnController.defaultConnectWatchdog,
  }) async {
    final bridge = FakeBridge();
    final ctrl = VpnController(
      bridge,
      connectWatchdogDuration: connectWatchdogDuration,
    );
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
    // Wave 2.7.0: the cancel is named in the banner, not silent.
    expect(ctrl.current.errorMessageFA, 'تلاش اتصال لغو شد.');

    bridge.connectCompleter!.complete({'state': 'connected'});
    await connecting;
    expect(ctrl.current.connState, VpnConnectionState.disconnected);
  });

  test('an aborted connect is not shown as an error', () async {
    final (ctrl, bridge) = await make();
    final connecting = ctrl.toggleConnection();
    await Future<void>.delayed(Duration.zero);
    bridge.connectCompleter!.completeError(
      const EngineApiException(
        code: EngineApiException.codeAborted,
        messageFA: 'اتصال لغو شد.',
      ),
    );
    await connecting;
    expect(ctrl.current.connState, VpnConnectionState.disconnected);
    expect(ctrl.current.errorMessageFA, 'تلاش اتصال لغو شد.');
  });

  // Wave 2.7.0: connecting -> disconnected with no engine reason was
  // a silent idle screen; it is a failed attempt and must say so.
  test('silent connecting-to-disconnected end becomes a named error', () async {
    final (ctrl, bridge) = await make();
    final connecting = ctrl.toggleConnection();
    await Future<void>.delayed(Duration.zero);
    bridge.connectCompleter!.complete({'state': 'connecting'});
    await connecting;
    bridge.statusQueue.add({'state': 'disconnected'});
    await ctrl.pollOnce();
    expect(ctrl.current.connState, VpnConnectionState.error);
    expect(ctrl.current.errorMessageFA, contains('مرحله'));
    expect(ctrl.current.errorMessageFA, isNot(contains('بدون نتیجه')));
    expect(ctrl.current.errorMessageFA, contains('عیب‌یابی'));
  });

  // Wave 2.7.0: an idle startup sync stays quiet (no false failure).
  test('startup sync of an idle engine shows no error', () async {
    final (ctrl, bridge) = await make();
    bridge.statusQueue.add({'state': 'disconnected'});
    await ctrl.syncStatusFromEngine();
    expect(ctrl.current.connState, VpnConnectionState.disconnected);
    expect(ctrl.current.errorMessageFA, isNull);
  });

  // Wave 2.7.0: live stage progress (stage_fa wins, fallback fills in).
  test('connect stage is read from stage_fa then fallback_status_fa', () async {
    final (ctrl, bridge) = await make();
    final connecting = ctrl.toggleConnection();
    await Future<void>.delayed(Duration.zero);
    bridge.connectCompleter!.complete(<String, dynamic>{
      'state': 'connecting',
      'stage_fa': 'در حال آزمودن سرورهای فید…',
      'fallback_status_fa': 'مسیر اضطراری در صف است.',
    });
    await connecting;
    expect(ctrl.current.connectStageFA, 'در حال آزمودن سرورهای فید…');
    bridge.statusQueue.add(<String, dynamic>{
      'state': 'connecting',
      'fallback_status_fa': 'در حال آزمودن WARP…',
    });
    await ctrl.pollOnce();
    expect(ctrl.current.connectStageFA, 'در حال آزمودن WARP…');
    bridge.statusQueue.add({'state': 'connected'});
    await ctrl.pollOnce();
    expect(ctrl.current.connectStageFA, isNull);
    expect(ctrl.current.connectingSeconds, 0);
  });

  test('connectStageFromSnapshot and elapsed format', () {
    expect(connectStageFromSnapshot({}), isNull);
    expect(
      connectStageFromSnapshot({'stage_fa': '  ', 'fallback_status_fa': 'الف'}),
      'الف',
    );
    expect(formatConnectingElapsedFA(0), '0 ثانیه');
    expect(formatConnectingElapsedFA(59), '59 ثانیه');
    expect(formatConnectingElapsedFA(75), '1:15 دقیقه');
  });

  // Wave 2.7.0: the connecting watchdog force-stops a hung attempt,
  // names the failure, and a late connect reply cannot resurrect it.
  test('connecting watchdog force-disconnects and shows an error', () async {
    final (ctrl, bridge) = await make(
      connectWatchdogDuration: const Duration(milliseconds: 60),
    );
    final connecting = ctrl.toggleConnection();
    await Future<void>.delayed(Duration.zero);
    expect(ctrl.current.connState, VpnConnectionState.connecting);
    await Future<void>.delayed(const Duration(milliseconds: 200));
    expect(ctrl.current.connState, VpnConnectionState.error);
    expect(ctrl.current.errorMessageFA, contains('اجباری'));
    expect(bridge.disconnectCalls, greaterThanOrEqualTo(1));
    bridge.connectCompleter!.complete({'state': 'connected'});
    await connecting;
    expect(ctrl.current.connState, VpnConnectionState.error);
  });

  test('a failed connect shows the engine Persian reason', () async {
    final (ctrl, bridge) = await make();
    final connecting = ctrl.toggleConnection();
    await Future<void>.delayed(Duration.zero);
    bridge.connectCompleter!.completeError(
      const EngineApiException(
        code: 'upstream_failed',
        messageFA: 'هیچ سروری پاسخ نداد',
      ),
    );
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
      bridge.statusQueue.add(
        EngineApiException.of(EngineApiException.codeUnreachable),
      );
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
      'error_message_fa': 'ساخت رابط TUN رد شد.',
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
    bridge.disconnectError = EngineApiException.of(
      EngineApiException.codeTimeout,
    );
    await ctrl.toggleConnection();
    expect(ctrl.current.connState, VpnConnectionState.disconnected);
    expect(ctrl.current.errorMessageFA, contains('قطع اتصال'));
  });

  // Wave 2.5.0: startup/resume reconciliation adopts the engine's real
  // state instead of showing a false idle "disconnected".
  test('sync adopts a connecting engine and polls to connected', () async {
    final (ctrl, bridge) = await make();
    bridge.statusQueue.add({'state': 'connecting'});
    await ctrl.syncStatusFromEngine();
    expect(ctrl.current.connState, VpnConnectionState.connecting);
    bridge.statusQueue.add({'state': 'connected'});
    await ctrl.pollOnce();
    expect(ctrl.current.connState, VpnConnectionState.connected);
  });

  test('sync surfaces a persisted failure instead of silent idle', () async {
    final (ctrl, bridge) = await make();
    bridge.statusQueue.add(<String, dynamic>{
      'state': 'disconnected',
      'error_message_fa': 'زمان اتصال به پایان رسید؛ دوباره تلاش کنید.',
    });
    await ctrl.syncStatusFromEngine();
    expect(ctrl.current.connState, VpnConnectionState.error);
    expect(ctrl.current.errorMessageFA, contains('زمان اتصال'));
  });

  // Wave 2.5.0: a bridge timeout on the permission-dialog phase must
  // reconcile by polling, not flash a false failure over a live attempt.
  test('connect timeout reconciles by polling the real status', () async {
    final (ctrl, bridge) = await make();
    final connecting = ctrl.toggleConnection();
    await Future<void>.delayed(Duration.zero);
    bridge.statusQueue.add({'state': 'connecting'});
    bridge.connectCompleter!.completeError(
      EngineApiException.of(EngineApiException.codeTimeout),
    );
    await connecting;
    expect(ctrl.current.connState, VpnConnectionState.connecting);
    expect(ctrl.current.errorMessageFA, isNull);
    bridge.statusQueue.add({'state': 'connected'});
    await ctrl.pollOnce();
    expect(ctrl.current.connState, VpnConnectionState.connected);
  });

  test('overlapping polls are skipped', () async {
    final (ctrl, bridge) = await make();
    final a = ctrl.pollOnce();
    final b = ctrl.pollOnce();
    await Future.wait([a, b]);
    expect(bridge.statusCalls, 1);
  });

  // Wave 3.0.1: exit IP refreshes every few seconds while connected.
  test('exit IP auto-refreshes while connected', () async {
    final (ctrl, bridge) = await make();
    bridge.statusQueue.add({'state': 'connected'});
    await ctrl.syncStatusFromEngine();
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect(bridge.ipCalls, 1);
    expect(ctrl.current.lastIpTest?.publicIp, '203.0.113.5');
    expect(VpnController.ipRefreshInterval, const Duration(seconds: 5));
  });

  // PR #48 CI: teardown disposed the controller twice and a late
  // async completion touched state afterwards, throwing StateError
  // ("Tried to use VpnController after dispose was called").
  test('dispose is idempotent and state stays readable', () async {
    final (ctrl, bridge) = await make();
    ctrl.dispose();
    ctrl.dispose(); // second dispose must be a no-op, not StateError
    expect(bridge.disposeCalls, 1);
    expect(ctrl.current.connState, VpnConnectionState.disconnected);
    // Late writes from in-flight futures are harmless no-ops.
    ctrl.clearError();
    ctrl.markUnlocked();
    await ctrl.pollOnce();
    expect(ctrl.current.isUnlocked, isTrue);
  });

  test('dispose during prefs load does not throw on completion', () async {
    final bridge = FakeBridge();
    final ctrl = VpnController(bridge);
    ctrl.dispose();
    await ctrl.ready; // _loadPrefs writes state after dispose
    ctrl.dispose();
    expect(bridge.disposeCalls, 1);
    expect(ctrl.current, isA<MlzAppState>());
  });
}
