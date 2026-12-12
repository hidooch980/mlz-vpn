import 'dart:ffi';
import 'dart:io';
import 'dart:math';

import 'package:ffi/ffi.dart';
import 'package:path/path.dart' as p;
import 'package:url_launcher/url_launcher.dart';

import '../models/vpn_models.dart';
import 'engine_bridge.dart';
import 'engine_errors.dart';
import 'engine_http_client.dart';

typedef _ShellExecuteWNative = IntPtr Function(
  IntPtr hwnd,
  Pointer<Utf16> lpOperation,
  Pointer<Utf16> lpFile,
  Pointer<Utf16> lpParameters,
  Pointer<Utf16> lpDirectory,
  Int32 nShowCmd,
);
typedef _ShellExecuteWDart = int Function(
  int hwnd,
  Pointer<Utf16> lpOperation,
  Pointer<Utf16> lpFile,
  Pointer<Utf16> lpParameters,
  Pointer<Utf16> lpDirectory,
  int nShowCmd,
);

/// Windows bridge implementing the user's choice:
/// - Proxy mode runs unprivileged without UAC prompt.
/// - TUN mode triggers Windows UAC ("runas") ONLY on Connect and shuts down cleanly on Disconnect.
class WindowsEngineBridge implements EngineBridge {
  Process? _unprivilegedProc;
  EngineHttpClient? _api;
  bool _isElevatedSession = false;
  Future<void>? _starting;

  /// Single-flight wrapper: the status poll, a connect tap and the IP card can
  /// all ask for the engine at once. Without this each call spawned its own
  /// engine (and its own UAC prompt) and the losers were orphaned.
  Future<void> _ensureStarted(TunnelModeOption tunnelMode) async {
    while (_starting != null) {
      try {
        await _starting;
      } catch (_) {}
    }
    final wantsElevated = tunnelMode == TunnelModeOption.tun;
    if (_api != null && _isElevatedSession == wantsElevated) {
      try {
        await _api!.request('GET', '/v1/status');
        return;
      } catch (_) {}
    }
    final start = _start(wantsElevated);
    _starting = start;
    try {
      await start;
    } finally {
      _starting = null;
    }
  }

  Future<void> _start(bool wantsElevated) async {
    await _shutdownCurrent();
    // Give the previous engine a moment to release the single-instance lock.
    await Future<void>.delayed(const Duration(milliseconds: 350));

    final port = await _allocateFreePort();
    final token = _generateToken();
    final exePath = _resolveEngineExecutable();
    if (!File(exePath).existsSync()) {
      throw const EngineApiException(
        code: EngineApiException.codeUnreachable,
        messageFA:
            'فایل هستهٔ برنامه (mlz-engine.exe) پیدا نشد؛ برنامه را دوباره نصب کنید.',
      );
    }
    // The installed layout puts the rules next to the executable. Pass the
    // absolute path so a Start-menu shortcut does not depend on its working
    // directory.
    final rulesDir = p.join(File(exePath).parent.path, 'rules');
    final args =
        '--mode=${wantsElevated ? 'tun' : 'proxy'} --ipc-port=$port --token=$token --ruleset-dir="$rulesDir"';

    if (wantsElevated) {
      _launchElevatedRunAs(exePath, args);
    } else {
      _unprivilegedProc = await Process.start(
        exePath,
        [
          '--mode=proxy',
          '--ipc-port=$port',
          '--token=$token',
          '--ruleset-dir=$rulesDir',
        ],
        mode: ProcessStartMode.detachedWithStdio,
      );
    }

    final api = EngineHttpClient(port: port, token: token);
    _api = api;
    _isElevatedSession = wantsElevated;

    // ShellExecuteW returns as soon as the UAC prompt is shown, so the elevated
    // engine only starts after the user clicks "Yes". The old 8-second budget
    // reported a failure while the prompt was still on screen.
    final budget = wantsElevated
        ? const Duration(seconds: 90)
        : const Duration(seconds: 12);
    final deadline = DateTime.now().add(budget);
    while (DateTime.now().isBefore(deadline)) {
      try {
        await api.request('GET', '/v1/status',
            timeout: const Duration(seconds: 2));
        return;
      } catch (_) {
        await Future<void>.delayed(const Duration(milliseconds: 300));
      }
    }
    await _shutdownCurrent();
    throw EngineApiException(
      code: EngineApiException.codeUnreachable,
      messageFA: wantsElevated
          ? 'هستهٔ حالت TUN اجرا نشد؛ اگر پنجرهٔ مجوز ادمین (UAC) را رد کردید، دوباره تلاش کنید یا حالت پراکسی را انتخاب کنید.'
          : 'هستهٔ برنامه اجرا نشد؛ برنامه را ببندید و دوباره باز کنید.',
    );
  }

  void _launchElevatedRunAs(String exePath, String arguments) {
    final shell32 = DynamicLibrary.open('shell32.dll');
    final shellExec =
        shell32.lookupFunction<_ShellExecuteWNative, _ShellExecuteWDart>(
            'ShellExecuteW');

    final op = 'runas'.toNativeUtf16();
    final file = exePath.toNativeUtf16();
    final params = arguments.toNativeUtf16();
    final dir = File(exePath).parent.path.toNativeUtf16();
    try {
      const swHide = 0;
      final res = shellExec(0, op, file, params, dir, swHide);
      if (res <= 32) {
        throw Exception(
            'درخواست دسترسی ادمین (UAC) رد شد یا اجرا نشد (کد: $res).');
      }
    } finally {
      calloc.free(op);
      calloc.free(file);
      calloc.free(params);
      calloc.free(dir);
    }
  }

  String _resolveEngineExecutable() {
    final appDir = File(Platform.resolvedExecutable).parent.path;
    final adjacent = p.join(appDir, 'mlz-engine.exe');
    if (File(adjacent).existsSync()) return adjacent;
    return p.join(Directory.current.path, 'engine', 'bin', 'mlz-engine.exe');
  }

  Future<int> _allocateFreePort() async {
    final srv = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
    final port = srv.port;
    await srv.close();
    return port;
  }

  String _generateToken() {
    final rng = Random.secure();
    return List<String>.generate(
        32, (_) => rng.nextInt(256).toRadixString(16).padLeft(2, '0')).join();
  }

  Future<Map<String, dynamic>> _request(String method, String path,
      [Map<String, dynamic>? body]) {
    final api = _api;
    if (api == null) {
      return Future.error(
          EngineApiException.of(EngineApiException.codeUnreachable));
    }
    return api.request(method, path, body: body);
  }

  Future<void> _shutdownCurrent() async {
    final api = _api;
    if (api != null) {
      try {
        await api.request('POST', '/v1/shutdown');
      } catch (_) {}
      api.close();
    }
    _unprivilegedProc?.kill();
    _unprivilegedProc = null;
    _api = null;
    _isElevatedSession = false;
  }

  /// Liveness and build of the engine (`/v1/health` or mobile Health()).
  /// Kept off the [EngineBridge] interface so existing test fakes still
  /// compile.
  Future<Map<String, dynamic>> health() async {
    if (_api == null) return {'ok': false, 'state': 'disconnected'};
    return _request('GET', '/v1/health');
  }

  @override
  Future<Map<String, dynamic>> connect({
    required TunnelModeOption tunnelMode,
    required EngineModeOption engineMode,
    required CountryChoice country,
    required bool batterySaver,
    required bool killSwitch,
  }) async {
    await _ensureStarted(tunnelMode);
    try {
      return await _request('POST', '/v1/connect', {
        'tunnel_mode': tunnelMode.wireValue,
        'engine_mode': engineMode.wireValue,
        'country': {
          'auto': country.isAuto,
          'code': country.isAuto ? '' : country.code
        },
        'battery_saver': batterySaver,
        'kill_switch': killSwitch,
      });
    } on EngineApiException catch (e) {
      // A connect cancelled by the user's disconnect is not a failure.
      if (e.isAborted) {
        return {...?e.status, 'state': 'disconnected', 'aborted': true};
      }
      rethrow;
    }
  }

  @override
  Future<Map<String, dynamic>> disconnect() async {
    if (_api == null) {
      return {'state': 'disconnected'};
    }
    try {
      await _request('POST', '/v1/disconnect');
    } finally {
      // Elevated TUN process closes immediately on disconnect so no background admin process persists.
      if (_isElevatedSession) {
        await _shutdownCurrent();
      }
    }
    return {'state': 'disconnected'};
  }

  @override
  Future<Map<String, dynamic>> getAsiStatus() async {
    if (_api == null) {
      return {
        'mode': 'recommendation_only',
        'read_only': true,
        'decision': {
          'code': 'DATA_UNTRUSTED',
          'requires_human_approval': true,
          'reasons': ['engine_not_started'],
        },
      };
    }
    return _request('GET', '/v1/asi/status');
  }

  @override
  Future<Map<String, dynamic>> getStatus() async {
    if (_api == null) return {'state': 'disconnected'};
    return _request('GET', '/v1/status');
  }

  @override
  Future<IpTestResultModel> testIpHealth() async {
    if (_api == null) {
      await _ensureStarted(TunnelModeOption.proxy);
    }
    final res = await _request('POST', '/v1/test-ip');
    return IpTestResultModel.fromJson(res);
  }

  @override
  Future<DiagnosticsReportModel> runDiagnostics() async {
    if (_api == null) {
      await _ensureStarted(TunnelModeOption.proxy);
    }
    final res = await _request('POST', '/v1/diagnostics');
    return DiagnosticsReportModel.fromJson(res);
  }

  @override
  Future<DiagnosticsReportModel> autoHealDiagnostics({
    required TunnelModeOption tunnelMode,
  }) async {
    await _ensureStarted(tunnelMode);
    final res = await _request('POST', '/v1/diagnostics/heal', {
      'tunnel_mode': tunnelMode == TunnelModeOption.tun ? 'tun' : 'proxy',
    });
    return DiagnosticsReportModel.fromJson(res);
  }

  @override
  Future<LanShareModel> toggleLanShare(
      {required bool enabled, required bool usePin}) async {
    if (_api == null) {
      await _ensureStarted(TunnelModeOption.proxy);
    }
    final res = await _request(
        'POST', '/v1/lan', {'enabled': enabled, 'use_pin': usePin});
    return LanShareModel.fromJson(res);
  }

  @override
  Future<AppUpdateInfo?> checkUpdate() async {
    if (_api == null) {
      await _ensureStarted(TunnelModeOption.proxy);
    }
    final res = await _request('GET', '/v1/updates');
    final available = (res['update_available'] as bool?) ?? false;
    final manifest = res['manifest'] as Map<String, dynamic>?;
    if (!available || manifest == null) return null;

    final assetKey = (res['asset_key'] as String?) ?? 'windows_x64_setup';
    return AppUpdateInfo(
      updateAvailable: true,
      version: (manifest['version'] as String?) ?? '1.0.0',
      changelogFA: ((manifest['changelog_fa'] as List<dynamic>?) ?? const [])
          .map((e) => e.toString())
          .toList(),
      assetKey: assetKey,
    );
  }

  @override
  Future<void> downloadAndInstallUpdate(AppUpdateInfo info) async {
    if (_api == null) {
      await _ensureStarted(TunnelModeOption.proxy);
    }
    // The engine re-fetches and Ed25519-verifies the release manifest and
    // downloads only the URL/SHA-256 listed there; the UI sends just the key.
    final res = await _request('POST', '/v1/download-update', {
      if (info.assetKey.isNotEmpty) 'asset_key': info.assetKey,
    });
    final path = res['path'] as String?;
    if (path == null || path.isEmpty) return;
    if (path.toLowerCase().endsWith('.exe')) {
      // The per-machine NSIS installer (Program Files) requires admin, so it
      // is started through ShellExecute "runas" (UAC prompt). It closes the
      // running app, replaces files, and the new build starts on next launch.
      _launchElevatedRunAs(path, '');
    } else {
      await launchUrl(Uri.file(File(path).parent.path));
    }
  }

  @override
  Future<void> dispose() => _shutdownCurrent();
}
