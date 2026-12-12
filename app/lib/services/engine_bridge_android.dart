import 'package:flutter/services.dart';

import '../models/vpn_models.dart';
import 'engine_bridge.dart';
import 'engine_errors.dart';

/// Android bridge communicating with Kotlin MlzVpnService (which hosts mlz-core.aar).
class AndroidEngineBridge implements EngineBridge {
  static const _channel = MethodChannel('com.mlzvpn.app/engine');

  /// Calls the Kotlin bridge and decodes its JSON reply. Kotlin errors
  /// (PlatformException) and Go error bodies both become [EngineApiException]
  /// with Persian text; a missing or malformed reply never crashes the UI.
  Future<Map<String, dynamic>> _invokeJson(String method,
      [Map<String, dynamic>? args, Duration? timeout]) async {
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
    'getAsiStatus': Duration(seconds: 6),
    'health': Duration(seconds: 6),
    'connect': Duration(seconds: 30),
    'disconnect': Duration(seconds: 15),
    'testIpHealth': Duration(seconds: 35),
    'runDiagnostics': Duration(minutes: 2),
    'autoHealDiagnostics': Duration(minutes: 3),
    'checkUpdate': Duration(seconds: 60),
    'downloadUpdate': Duration(minutes: 6),
  };

  static const Map<String, String> _platformCodes = {
    'VPN_DENIED': 'vpn_denied',
    'CORE_UNAVAILABLE': 'core_unavailable',
    'ENGINE_ERROR': 'engine_error',
  };

  /// Opens a native Android credential editor. Secret material is entered
  /// and stored in Kotlin/Android Keystore; it is never passed through Dart.
  Future<bool> configureSSHCredential(String nodeId) async {
    try {
      return await _channel.invokeMethod<bool>(
            'configureSshCredential', {'node_id': nodeId}) ??
          false;
    } on PlatformException catch (e) {
      throw EngineApiException(
        code: _platformCodes[e.code] ?? 'engine_error',
        messageFA: 'ذخیره امن اعتبارنامه SSH ناموفق بود.',
        detail: e.message ?? e.code,
      );
    }
  }

  Future<bool> hasSSHCredential(String nodeId) async {
    return await _channel.invokeMethod<bool>(
          'sshCredentialExists', {'node_id': nodeId}) ??
        false;
  }

  Future<bool> deleteSSHCredential(String nodeId) async {
    return await _channel.invokeMethod<bool>(
          'deleteSshCredential', {'node_id': nodeId}) ??
        false;
  }

  /// Liveness and build of the engine (`/v1/health` or mobile Health()).
  /// Kept off the [EngineBridge] interface so existing test fakes still
  /// compile.
  Future<Map<String, dynamic>> health() => _invokeJson('health');

  /// Read-only ASI evidence snapshot; shared by the Windows and Android bridges.
  @override
  Future<Map<String, dynamic>> getAsiStatus() => _invokeJson('getAsiStatus');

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

  @override
  Future<LanShareModel> toggleLanShare(
      {required bool enabled, required bool usePin}) async {
    final res =
        await _invokeJson('toggleLan', {'enabled': enabled, 'use_pin': usePin});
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

  @override
  Future<void> dispose() async {}
}
