import 'dart:io';
import '../models/user_features.dart';
import '../models/vpn_models.dart';
import '../models/wave240.dart';
import 'engine_bridge_android.dart';
import 'engine_bridge_windows.dart';

/// Platform-neutral contract between Flutter UI and the Go core engine.
abstract class EngineBridge {
  factory EngineBridge.create() {
    if (Platform.isWindows || Platform.isLinux || Platform.isMacOS) {
      return DesktopEngineBridge();
    }
    return AndroidEngineBridge();
  }

  Future<Map<String, dynamic>> connect({
    required TunnelModeOption tunnelMode,
    required EngineModeOption engineMode,
    required CountryChoice country,
    required bool batterySaver,
    required bool killSwitch,
  });

  Future<Map<String, dynamic>> disconnect();

  Future<Map<String, dynamic>> getStatus();

  Future<IpTestResultModel> testIpHealth();

  Future<DiagnosticsReportModel> runDiagnostics();

  Future<DiagnosticsReportModel> autoHealDiagnostics({
    required TunnelModeOption tunnelMode,
  });

  Future<LanShareModel> toggleLanShare(
      {required bool enabled, required bool usePin});

  Future<AppUpdateInfo?> checkUpdate();

  Future<void> downloadAndInstallUpdate(AppUpdateInfo info);

  Future<void> dispose();
}

/// Optional wave 1.1.0 capability: platform auto-connect wiring. Kept off
/// [EngineBridge] so existing fakes keep compiling; the controller checks
/// for it dynamically.
abstract class AutoConnectBridge {
  /// Windows: register/remove the HKCU Run startup entry. Android: store
  /// the flag the BootReceiver reads after reboot.
  Future<void> setAutoConnectOnBoot(bool enabled);

  /// Push the auto-reconnect-after-network-change preference to the engine
  /// (and, on Android, to the native store the service reads at start).
  Future<void> setAutoReconnect(bool enabled);
}

/// Optional wave 2.3.0 capability: publish the connection state to the
/// Android home widget / Quick Settings tile. The VpnService publishes
/// start/connected/error/stop itself, but only the app sees the engine
/// snapshot transitions in between (healing, engine gone), so the
/// controller forwards those. Kept off [EngineBridge] so existing
/// fakes keep compiling.
abstract class WidgetStateBridge {
  /// [nodeName] null keeps the stored server name, '' clears it.
  Future<void> publishWidgetState(String wireState, {String? nodeName});
}

/// Optional wave 2.2.0 capability: real speed test through the tunnel.
/// Kept off [EngineBridge] so existing fakes keep compiling; the
/// controller checks for it dynamically. May take up to ~40 seconds.
abstract class SpeedTestBridge {
  Future<SpeedTestResultModel> runSpeedTest();
}

/// Optional wave 2.4.0 capability: full anonymous mode (no logs),
/// DNS/IP leak check and kill-switch self-test. Kept off
/// [EngineBridge] so existing fakes keep compiling; the controller
/// checks for it dynamically and refuses honestly when absent.
abstract class Wave240Bridge {
  /// Returns the enabled state the engine actually applied.
  Future<bool> setAnonymousMode(bool enabled);

  Future<LeakCheckResultModel> leakCheck();

  Future<KillSwitchSelfTestModel> killSwitchSelfTest();
}

/// Optional wave 1.3.0 capability: split tunneling, personal servers and
/// usage history. Kept off [EngineBridge] so existing fakes keep
/// compiling; the controller checks for it dynamically. Personal
/// credentials only ever travel UI -> local engine; list results never
/// contain them.
abstract class UserFeaturesBridge {
  Future<void> setSplitTunnel(SplitTunnelSettings settings);

  Future<List<PersonalServer>> listPersonalServers();

  Future<List<PersonalServer>> addPersonalServer({
    required String name,
    required String kind, // config | subscription
    required String secret,
  });

  Future<List<PersonalServer>> updatePersonalServer({
    required String id,
    required String name,
    required String kind,
    required String secret, // empty keeps the stored secret
  });

  Future<List<PersonalServer>> deletePersonalServer(String id);

  Future<List<PersonalTestResult>> testPersonalServers();

  Future<UsageSummary?> usageSummary({int days = 7});
}

/// Optional competitor-gap capability: ad/malware block (default on)
/// and multihop two-server chain (default off). Kept off [EngineBridge]
/// so existing fakes keep compiling; the controller checks for it
/// dynamically and the switch only moves on the engine's confirmation.
/// Both apply on the next connect.
abstract class GapsBridge {
  Future<bool> getBlockAds();
  Future<bool> setBlockAds(bool enabled);
  Future<bool> getMultihop();
  Future<bool> setMultihop(bool enabled);
}
