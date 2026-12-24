import 'dart:ffi';
import 'dart:io';
import 'dart:math';

import 'package:ffi/ffi.dart';
import 'package:path/path.dart' as p;
import 'package:url_launcher/url_launcher.dart';

import '../models/user_features.dart';
import '../models/vpn_models.dart';
import '../models/wave240.dart';
import 'auto_connect.dart';
import 'desktop_platform.dart';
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

/// Desktop bridge (Windows / Linux / macOS, wave 2.0.0) implementing the
/// user's choice:
/// - Proxy mode runs unprivileged without an admin prompt.
/// - TUN mode elevates ONLY on Connect (Windows UAC "runas", Linux pkexec,
///   macOS administrator prompt) and shuts down cleanly on Disconnect.
/// The file keeps its historical name; [WindowsEngineBridge] is an alias.
class DesktopEngineBridge
    implements
        EngineBridge,
        AutoConnectBridge,
        UserFeaturesBridge,
        SpeedTestBridge,
        Wave240Bridge,
        GapsBridge {
  Process? _unprivilegedProc;
  EngineHttpClient? _api;
  bool _isElevatedSession = false;
  bool _autoReconnect = true;
  SplitTunnelSettings? _splitTunnel;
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
      throw EngineApiException(
        code: EngineApiException.codeUnreachable,
        messageFA:
            'فایل هستهٔ برنامه (${engineExecutableName(currentDesktopPlatform())}) پیدا نشد؛ برنامه را دوباره نصب کنید.',
      );
    }
    // The installed layout puts the rules next to the executable. Pass the
    // absolute path so a Start-menu shortcut does not depend on its working
    // directory.
    final rulesDir = p.join(File(exePath).parent.path, 'rules');
    final args =
        '--mode=${wantsElevated ? 'tun' : 'proxy'} --ipc-port=$port --token=$token --ruleset-dir="$rulesDir"';

    if (wantsElevated && Platform.isWindows) {
      _launchElevatedRunAs(exePath, args);
    } else if (wantsElevated) {
      await _launchElevatedDesktop(exePath, [
        '--mode=tun',
        '--ipc-port=$port',
        '--token=$token',
        '--ruleset-dir=$rulesDir',
      ]);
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
    final name = engineExecutableName(currentDesktopPlatform());
    final appDir = File(Platform.resolvedExecutable).parent.path;
    final adjacent = p.join(appDir, name);
    if (File(adjacent).existsSync()) return adjacent;
    // macOS bundle layout: engine sits next to the app binary in
    // Contents/MacOS (adjacent above); dev fallback is engine/bin.
    return p.join(Directory.current.path, 'engine', 'bin', name);
  }

  /// Linux/macOS TUN elevation (wave 2.0.0). Fail-closed: without pkexec
  /// on Linux the engine is NOT started unprivileged, because a TUN
  /// config without root would silently capture nothing.
  Future<void> _launchElevatedDesktop(
      String exePath, List<String> engineArgs) async {
    if (Platform.isLinux) {
      final which = await Process.run('which', ['pkexec']);
      final cmd = linuxTunCommand(
        enginePath: exePath,
        engineArgs: engineArgs,
        pkexecAvailable: which.exitCode == 0,
      );
      if (cmd == null) {
        throw const EngineApiException(
          code: EngineApiException.codeUnreachable,
          messageFA:
              'حالت TUN در لینوکس به pkexec (polkit) نیاز دارد و روی این سیستم پیدا نشد؛ حالت پراکسی بدون ادمین کار می‌کند.',
        );
      }
      _unprivilegedProc = await Process.start(
        cmd.first,
        cmd.sublist(1),
        mode: ProcessStartMode.detachedWithStdio,
      );
      return;
    }
    if (Platform.isMacOS) {
      _unprivilegedProc = await Process.start(
        'osascript',
        ['-e', macosTunScript(enginePath: exePath, engineArgs: engineArgs)],
        mode: ProcessStartMode.detachedWithStdio,
      );
      return;
    }
    throw const EngineApiException(
      code: EngineApiException.codeUnreachable,
      messageFA: 'حالت TUN روی این سیستم‌عامل پشتیبانی نمی‌شود.',
    );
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
    await setAutoReconnect(_autoReconnect);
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
        if (_splitTunnel != null) 'split_tunnel': _splitTunnel!.toJson(),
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

  /// Wave 2.2.0: measured through the tunnel by the engine. Unlike
  /// diagnostics this never starts a fresh engine just to measure: with
  /// no running engine there is no tunnel, and a direct measurement
  /// would be a lie about the VPN speed. The controller tells the user
  /// to connect first; this is the fail-closed backstop.
  @override
  Future<SpeedTestResultModel> runSpeedTest() async {
    if (_api == null) {
      throw const EngineApiException(
        code: EngineApiException.codeNotInitialized,
        messageFA:
            'تست سرعت از مسیر تونل انجام می‌شود؛ اول وصل شوید، بعد تست را اجرا کنید.',
      );
    }
    final res = await _request('POST', '/v1/speedtest');
    return SpeedTestResultModel.fromJson(res);
  }

  /// Wave 2.4.0 anonymous mode. Starts the unprivileged proxy engine
  /// when none is running so the choice is persisted by the engine
  /// even while disconnected; a later TUN connect restarts the engine
  /// and reads the persisted flag back.
  @override
  Future<bool> setAnonymousMode(bool enabled) async {
    if (_api == null) {
      await _ensureStarted(TunnelModeOption.proxy);
    }
    final res = await _request('POST', '/v1/anonymous', {'enabled': enabled});
    return res['enabled'] == true;
  }

  /// Wave 2.4.0 DNS/IP leak check. With no engine running there is no
  /// tunnel to leak from; the proxy engine is started (like
  /// diagnostics) so the answer comes from the engine itself
  /// (connected=false), never invented by the UI.
  @override
  Future<LeakCheckResultModel> leakCheck() async {
    if (_api == null) {
      await _ensureStarted(TunnelModeOption.proxy);
    }
    final res = await _request('POST', '/v1/leak-check');
    return LeakCheckResultModel.fromJson(res);
  }

  @override
  Future<KillSwitchSelfTestModel> killSwitchSelfTest() async {
    if (_api == null) {
      await _ensureStarted(TunnelModeOption.proxy);
    }
    final res = await _request('POST', '/v1/killswitch/selftest');
    return KillSwitchSelfTestModel.fromJson(res);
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

  /// Wave 1.1.0 auto-connect on sign-in: per-user Run registry entry that
  /// launches the app with --autostart (no admin needed). Removing it is
  /// idempotent.
  @override
  Future<void> setAutoConnectOnBoot(bool enabled) async {
    if (Platform.isLinux || Platform.isMacOS) {
      await _setDesktopAutostart(enabled);
      return;
    }
    if (!Platform.isWindows) return;
    if (enabled) {
      final res = await Process.run('reg', [
        'add',
        kWindowsRunKey,
        '/v',
        kWindowsRunValueName,
        '/t',
        'REG_SZ',
        '/d',
        windowsRunCommand(Platform.resolvedExecutable),
        '/f',
      ]);
      if (res.exitCode != 0) {
        throw const EngineApiException(
          code: 'startup_failed',
          messageFA: 'ثبت اتصال خودکار هنگام روشن‌شدن ویندوز ناموفق بود.',
        );
      }
    } else {
      // Absent value is fine: the user may have removed it in Task Manager.
      await Process.run(
          'reg', ['delete', kWindowsRunKey, '/v', kWindowsRunValueName, '/f']);
    }
  }

  /// Pushes the auto-reconnect preference to the engine when it is running;
  /// the controller re-pushes it on every connect, so a stopped engine is
  /// not an error here.
  @override
  Future<void> setAutoReconnect(bool enabled) async {
    _autoReconnect = enabled;
    if (_api == null) return;
    try {
      await _request('POST', '/v1/auto-reconnect', {'enabled': enabled});
    } catch (_) {}
  }

  // ── Wave 1.3.0 user features ──────────────────────────────────────
  Future<void> _ensureApiForUserFeatures() async {
    if (_api == null) {
      await _ensureStarted(TunnelModeOption.proxy);
    }
  }

  @override
  Future<void> setSplitTunnel(SplitTunnelSettings settings) async {
    _splitTunnel = settings;
    // Applied immediately when the engine runs; otherwise it rides the
    // next connect body (and the engine persists it), so no extra
    // engine process or UAC prompt is needed just to save the choice.
    if (_api != null) {
      await _request(
          'POST', '/v1/split-tunnel', {'split_tunnel': settings.toJson()});
    }
  }

  @override
  Future<List<PersonalServer>> listPersonalServers() async {
    await _ensureApiForUserFeatures();
    final res = await _request('GET', '/v1/personal-servers');
    return PersonalServer.listFromJson(res['personal_servers']);
  }

  @override
  Future<List<PersonalServer>> addPersonalServer({
    required String name,
    required String kind,
    required String secret,
  }) async {
    await _ensureApiForUserFeatures();
    final res = await _request('POST', '/v1/personal-servers',
        {'name': name, 'kind': kind, 'secret': secret});
    return PersonalServer.listFromJson(res['personal_servers']);
  }

  @override
  Future<List<PersonalServer>> updatePersonalServer({
    required String id,
    required String name,
    required String kind,
    required String secret,
  }) async {
    await _ensureApiForUserFeatures();
    final res = await _request('POST', '/v1/personal-servers/update',
        {'id': id, 'name': name, 'kind': kind, 'secret': secret});
    return PersonalServer.listFromJson(res['personal_servers']);
  }

  @override
  Future<List<PersonalServer>> deletePersonalServer(String id) async {
    await _ensureApiForUserFeatures();
    final res =
        await _request('POST', '/v1/personal-servers/delete', {'id': id});
    return PersonalServer.listFromJson(res['personal_servers']);
  }

  @override
  Future<List<PersonalTestResult>> testPersonalServers() async {
    await _ensureApiForUserFeatures();
    final res = await _request('POST', '/v1/personal-servers/test');
    return ((res['results'] as List<dynamic>?) ?? const [])
        .whereType<Map>()
        .map((e) => PersonalTestResult.fromJson(e.cast<String, dynamic>()))
        .toList(growable: false);
  }

  @override
  Future<UsageSummary?> usageSummary({int days = 7}) async {
    await _ensureApiForUserFeatures();
    final res = await _request('GET', '/v1/usage?days=$days');
    return UsageSummary.fromSnapshot(res['usage']);
  }

  // ── Competitor-gap wave: ad block + multihop ─────────────────────
  // Starts the unprivileged proxy engine when none is running so the
  // choice is persisted by the engine even while disconnected; a
  // later TUN connect restarts the engine and reads it back.
  Future<bool> _boolSetting(String path, bool? enabled) async {
    await _ensureApiForUserFeatures();
    final res = enabled == null
        ? await _request('GET', path)
        : await _request('POST', path, {'enabled': enabled});
    return res['enabled'] == true;
  }

  @override
  Future<bool> getBlockAds() => _boolSetting('/v1/block-ads', null);

  @override
  Future<bool> setBlockAds(bool enabled) =>
      _boolSetting('/v1/block-ads', enabled);

  @override
  Future<bool> getMultihop() => _boolSetting('/v1/multihop', null);

  @override
  Future<bool> setMultihop(bool enabled) =>
      _boolSetting('/v1/multihop', enabled);

  @override
  Future<void> dispose() => _shutdownCurrent();

  /// Linux XDG autostart / macOS LaunchAgent (wave 2.0.0). Per-user, no
  /// admin; removal is idempotent.
  Future<void> _setDesktopAutostart(bool enabled) async {
    final home = Platform.environment['HOME'];
    if (home == null || home.isEmpty) return;
    final File file;
    final String content;
    if (Platform.isLinux) {
      file = File(p.join(home, '.config', 'autostart', 'mlz-vpn.desktop'));
      content = linuxAutostartDesktopEntry(Platform.resolvedExecutable);
    } else {
      file = File(p.join(
          home, 'Library', 'LaunchAgents', 'com.mlzvpn.app.autostart.plist'));
      content = macosAutostartPlist(Platform.resolvedExecutable);
    }
    if (enabled) {
      await file.parent.create(recursive: true);
      await file.writeAsString(content, flush: true);
    } else if (await file.exists()) {
      await file.delete();
    }
  }
}

/// Historical name kept for existing callers/tests.
typedef WindowsEngineBridge = DesktopEngineBridge;
