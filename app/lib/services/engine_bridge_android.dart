import 'package:flutter/services.dart';

import '../models/user_features.dart';
import '../models/vpn_models.dart';
import '../models/wave240.dart';
import 'engine_bridge.dart';
import 'engine_errors.dart';

/// Android bridge communicating with Kotlin MlzVpnService (which hosts mlz-core.aar).
class AndroidEngineBridge
    implements
        EngineBridge,
        AutoConnectBridge,
        UserFeaturesBridge,
        SpeedTestBridge,
        WidgetStateBridge,
        Wave240Bridge,
        GapsBridge {
  static const _channel = MethodChannel('com.mlzvpn.app/engine');

  /// Calls the Kotlin bridge and decodes its JSON reply. Kotlin errors
  /// (PlatformException) and Go error bodies both become [EngineApiException]
  /// with Persian text; a missing or malformed reply never crashes the UI.
  Future<Map<String, dynamic>> _invokeJson(
    String method, [
    Map<String, dynamic>? args,
    Duration? timeout,
  ]) async {
    final String? raw;
    try {
      raw = await _channel
          .invokeMethod<String>(method, args)
          .timeout(timeout ?? _timeouts[method] ?? const Duration(seconds: 65));
    } on PlatformException catch (e) {
      final msg = (e.message ?? '').trim();
      throw EngineApiException(
        code: _platformCodes[e.code] ?? 'engine_error',
        messageFA: msg.isNotEmpty && RegExp(r'[\u0600-\u06FF]').hasMatch(msg)
            ? msg
            : 'عملیات هستهٔ اندروید ناموفق بود؛ دوباره تلاش کنید.',
        detail: msg.isEmpty ? e.code : msg,
      );
    } on MissingPluginException {
      throw EngineApiException.of(EngineApiException.codeUnreachable);
    } catch (e) {
      throw EngineApiException.wrap(e);
    }
    if (raw == null || raw.isEmpty) return <String, dynamic>{};
    final decoded = decodeEngineJson(raw);
    final error = decoded['error'];
    if (error is String && error.isNotEmpty) {
      throw EngineApiException.fromBody(decoded);
    }
    return decoded;
  }

  static const Map<String, Duration> _timeouts = {
    'getStatus': Duration(seconds: 6),
    'health': Duration(seconds: 6),
    // Wave 2.5.0: the Android connect call returns as soon as the
    // service is launched, so this timeout covers the VPN permission
    // dialog phase, not the search itself. 30 s punished a user who
    // read the system dialog slowly and then showed a false failure
    // while the service kept connecting; the controller also
    // reconciles by polling if this ever does time out.
    // Wave 2.7.0: 190 s, aligned with the engine's ~170 s connect
    // budget plus dialog margin, and still under the controller's
    // 200 s connecting watchdog so a timeout reconciles by polling
    // before the watchdog force-stops the attempt.
    'connect': Duration(seconds: 190),
    'disconnect': Duration(seconds: 15),
    'testIpHealth': Duration(seconds: 35),
    'runDiagnostics': Duration(minutes: 2),
    // Wave 2.2.0: the tunnel speed test may take ~40 s end to end.
    'runSpeedTest': Duration(seconds: 90),
    // Wave 2.4.0 leak check probes DNS/IP through the tunnel.
    'leakCheck': Duration(seconds: 60),
    'killSwitchSelfTest': Duration(seconds: 45),
    'setAnonymousMode': Duration(seconds: 20),
    'autoHealDiagnostics': Duration(minutes: 3),
    'checkUpdate': Duration(seconds: 60),
    'downloadUpdate': Duration(minutes: 6),
  };

  static const Map<String, String> _platformCodes = {
    'VPN_DENIED': 'vpn_denied',
    'CONNECT_IN_PROGRESS': 'connect_in_progress',
    'CORE_UNAVAILABLE': 'core_unavailable',
    'ENGINE_ERROR': 'engine_error',
  };

  /// Liveness and build of the engine (`/v1/health` or mobile Health()).
  /// Kept off the [EngineBridge] interface so existing test fakes still
  /// compile.
  Future<Map<String, dynamic>> health() => _invokeJson('health');

  @override
  Future<Map<String, dynamic>> connect({
    required TunnelModeOption tunnelMode,
    required EngineModeOption engineMode,
    required CountryChoice country,
    required bool batterySaver,
    required bool killSwitch,
  }) {
    return _invokeJson('connect', {
      'engine_mode': engineMode.wireValue,
      'country_code': country.isAuto ? 'auto' : country.code,
      'battery_saver': batterySaver,
    });
  }

  @override
  Future<Map<String, dynamic>> disconnect() => _invokeJson('disconnect');

  @override
  Future<Map<String, dynamic>> getStatus() => _invokeJson('getStatus');

  @override
  Future<IpTestResultModel> testIpHealth() async {
    final res = await _invokeJson('testIpHealth');
    return IpTestResultModel.fromJson(res);
  }

  @override
  Future<DiagnosticsReportModel> runDiagnostics() async {
    final res = await _invokeJson('runDiagnostics');
    return DiagnosticsReportModel.fromJson(res);
  }

  @override
  Future<DiagnosticsReportModel> autoHealDiagnostics({
    required TunnelModeOption tunnelMode,
  }) async {
    final res = await _invokeJson('autoHealDiagnostics');
    return DiagnosticsReportModel.fromJson(res);
  }

  /// Wave 2.2.0: measured through the tunnel by the Go core
  /// (`mobile.SpeedTestJSON` via Kotlin); partial results come back with
  /// per-metric measured flags instead of failing the whole call.
  @override
  Future<SpeedTestResultModel> runSpeedTest() async {
    final res = await _invokeJson('runSpeedTest');
    return SpeedTestResultModel.fromJson(res);
  }

  /// Wave 2.4.0: anonymous mode / leak check / kill-switch self-test
  /// via the Kotlin channel (`mobile.SetAnonymousModeJSON` etc.).
  /// None of them requires a live tunnel: the Go core answers
  /// honestly while disconnected (connected=false, supported=false).
  @override
  Future<bool> setAnonymousMode(bool enabled) async {
    final res = await _invokeJson('setAnonymousMode', {'enabled': enabled});
    return res['enabled'] == true;
  }

  @override
  Future<LeakCheckResultModel> leakCheck() async {
    final res = await _invokeJson('leakCheck');
    return LeakCheckResultModel.fromJson(res);
  }

  @override
  Future<KillSwitchSelfTestModel> killSwitchSelfTest() async {
    final res = await _invokeJson('killSwitchSelfTest');
    return KillSwitchSelfTestModel.fromJson(res);
  }

  @override
  Future<LanShareModel> toggleLanShare({
    required bool enabled,
    required bool usePin,
  }) async {
    final res = await _invokeJson('toggleLan', {
      'enabled': enabled,
      'use_pin': usePin,
    });
    return LanShareModel.fromJson(res);
  }

  @override
  Future<AppUpdateInfo?> checkUpdate() async {
    final res = await _invokeJson('checkUpdate');
    if ((res['update_available'] as bool?) != true) return null;
    final m = (res['manifest'] as Map<String, dynamic>?) ?? const {};
    final key = (res['asset_key'] as String?) ?? '';
    return AppUpdateInfo(
      updateAvailable: true,
      version: (m['version'] as String?) ?? '',
      changelogFA: ((m['changelog_fa'] as List<dynamic>?) ?? const [])
          .map((e) => e.toString())
          .toList(),
      assetKey: key,
    );
  }

  @override
  Future<void> downloadAndInstallUpdate(AppUpdateInfo info) async {
    // The Go engine fetches and Ed25519-verifies the release manifest itself
    // and downloads this device's APK by the URL/SHA-256 listed there.
    await _invokeJson('downloadUpdate');
  }

  /// Wave 1.1.0: stored natively so the BootReceiver (which runs before
  /// any Flutter code) and the VPN service can read them.
  @override
  Future<void> setAutoConnectOnBoot(bool enabled) async {
    try {
      await _channel.invokeMethod<void>('setAutoConnect', {'boot': enabled});
    } catch (_) {}
  }

  @override
  Future<void> setAutoReconnect(bool enabled) async {
    try {
      await _channel.invokeMethod<void>('setAutoConnect', {
        'reconnect': enabled,
      });
    } catch (_) {}
  }

  // ── Wave 1.3.0 user features ──────────────────────────────────────
  // Kotlin stores the split choice for VpnService.Builder and forwards
  // personal/usage calls to the Go core (which works before the tunnel
  // exists, via the on-disk stores).
  @override
  Future<void> setSplitTunnel(SplitTunnelSettings settings) async {
    await _invokeJson('setSplitTunnel', {'split_tunnel': settings.toJson()});
  }

  @override
  Future<List<PersonalServer>> listPersonalServers() async {
    final res = await _invokeJson('listPersonalServers');
    return PersonalServer.listFromJson(res['personal_servers']);
  }

  @override
  Future<List<PersonalServer>> addPersonalServer({
    required String name,
    required String kind,
    required String secret,
  }) async {
    final res = await _invokeJson('addPersonalServer', {
      'name': name,
      'kind': kind,
      'secret': secret,
    }, const Duration(seconds: 40));
    return PersonalServer.listFromJson(res['personal_servers']);
  }

  @override
  Future<List<PersonalServer>> updatePersonalServer({
    required String id,
    required String name,
    required String kind,
    required String secret,
  }) async {
    final res = await _invokeJson('updatePersonalServer', {
      'id': id,
      'name': name,
      'kind': kind,
      'secret': secret,
    }, const Duration(seconds: 40));
    return PersonalServer.listFromJson(res['personal_servers']);
  }

  @override
  Future<List<PersonalServer>> deletePersonalServer(String id) async {
    final res = await _invokeJson('deletePersonalServer', {'id': id});
    return PersonalServer.listFromJson(res['personal_servers']);
  }

  @override
  Future<List<PersonalTestResult>> testPersonalServers() async {
    final res = await _invokeJson(
      'testPersonalServers',
      null,
      const Duration(seconds: 90),
    );
    return ((res['results'] as List<dynamic>?) ?? const [])
        .whereType<Map>()
        .map((e) => PersonalTestResult.fromJson(e.cast<String, dynamic>()))
        .toList(growable: false);
  }

  @override
  Future<UsageSummary?> usageSummary({int days = 7}) async {
    final res = await _invokeJson('usageSummary', {'days': days});
    return UsageSummary.fromSnapshot(res['usage']);
  }

  @override
  Future<void> publishWidgetState(String wireState, {String? nodeName}) async {
    // Fire-and-forget surface sync: a missing handler (older native
    // side) must never break the connection flow.
    try {
      await _channel.invokeMethod<bool>('publishWidgetState', {
        'state': wireState,
        'node_name': nodeName,
      });
    } catch (_) {}
  }

  // ── Competitor-gap wave: ad block + multihop ─────────────────────
  // Kotlin forwards to the Go core, which answers from the persisted
  // files even before the VPN service exists.
  @override
  Future<bool> getBlockAds() async =>
      (await _invokeJson('getBlockAds'))['enabled'] == true;

  @override
  Future<bool> setBlockAds(bool enabled) async =>
      (await _invokeJson('setBlockAds', {'enabled': enabled}))['enabled'] ==
      true;

  @override
  Future<bool> getMultihop() async =>
      (await _invokeJson('getMultihop'))['enabled'] == true;

  @override
  Future<bool> setMultihop(bool enabled) async =>
      (await _invokeJson('setMultihop', {'enabled': enabled}))['enabled'] ==
      true;

  @override
  Future<void> dispose() async {}
}
