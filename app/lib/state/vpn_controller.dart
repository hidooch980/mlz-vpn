import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'package:material_ui/material_ui.dart';
// Riverpod 3 moved StateNotifier to the legacy bridge (wave 2.0.0
// dependency upgrade); behaviour is unchanged.
import 'package:flutter_riverpod/legacy.dart';
import 'package:package_info_plus/package_info_plus.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../l10n/app_strings.dart';
import '../models/user_features.dart';
import '../models/vpn_models.dart';
import '../services/auto_connect.dart';
import '../services/engine_bridge.dart';
import '../services/engine_errors.dart';

class MlzAppState {
  final VpnConnectionState connState;
  final ThemeMode themeMode;
  final TunnelModeOption tunnelMode;
  final EngineModeOption engineMode;
  final CountryChoice country;

  /// Country rows reported by the engine (server count + measured ping).
  final List<CountryChoice> countries;
  final bool batterySaver;
  final bool killSwitch;

  /// Wave 1.1.0: connect by itself after device boot / Windows sign-in.
  /// Default OFF (safe): only the user's explicit opt-in enables it.
  final bool autoConnectOnBoot;

  /// Wave 1.1.0: reconnect automatically after a network change while
  /// connected. Default ON; it never connects a disconnected app.
  final bool autoReconnect;

  /// Unix seconds when the engine last tested servers (health report).
  final int lastProbeUnix;
  final bool appLockEnabled;
  final bool isUnlocked;
  final int realDelayMs;
  final int uploadBps;
  final int downloadBps;
  final int uploadTotalBytes;
  final int downloadTotalBytes;
  final int connectedSeconds;
  final bool ipTesting;
  final IpTestResultModel? lastIpTest;
  final DiagnosticsReportModel? diagnosticsReport;
  final bool diagnosticsRunning;
  final bool diagnosticsHealing;
  final bool lanBusy;
  final bool updateChecking;
  final bool updateDownloading;
  final LanShareModel lanShare;
  final AppUpdateInfo? availableUpdate;
  final String appVersion;
  final String? errorMessageFA;

  /// Persian status of the emergency fallback (WARP / Psiphon / Tor) that is
  /// active or being tried; null while connected through a feed server.
  final String? fallbackStatusFA;

  /// Wave 1.2.0 honest protocol status (e.g. ByeDPI binary missing) and
  /// multipath pair info from the engine snapshot.
  final String? protocolStatusFA;
  final bool multipath;
  final bool feedStale;
  final int feedAgeSeconds;
  final String? feedSource;
  final String? secondaryNodeName;

  /// Wave 1.3.0 user features.
  final AppLanguage language;
  final SplitTunnelSettings splitTunnel;
  final List<PersonalServer> personalServers;
  final List<PersonalTestResult> personalTestResults;
  final bool personalBusy;
  final bool activePersonal;

  /// Wave 2.0.0 dedicated MLZ servers (adapter-ready: 0/false until a
  /// real dedicated server is in the signed feed).
  final int dedicatedCount;
  final bool activeDedicated;
  final UsageSummary? usage;

  AppStrings get strings => AppStrings(language);

  const MlzAppState({
    this.connState = VpnConnectionState.disconnected,
    this.themeMode = ThemeMode.system,
    this.tunnelMode = TunnelModeOption.tun,
    this.engineMode = EngineModeOption.auto,
    this.country = CountryChoice.auto,
    this.countries = const [],
    this.batterySaver = true,
    this.killSwitch = true,
    this.autoConnectOnBoot = false,
    this.autoReconnect = true,
    this.lastProbeUnix = 0,
    this.appLockEnabled = false,
    this.isUnlocked = true,
    this.realDelayMs = 0,
    this.uploadBps = 0,
    this.downloadBps = 0,
    this.uploadTotalBytes = 0,
    this.downloadTotalBytes = 0,
    this.connectedSeconds = 0,
    this.ipTesting = false,
    this.lastIpTest,
    this.diagnosticsReport,
    this.diagnosticsRunning = false,
    this.diagnosticsHealing = false,
    this.lanBusy = false,
    this.updateChecking = false,
    this.updateDownloading = false,
    this.lanShare = const LanShareModel(
      enabled: false,
      primaryIp: '192.168.137.1',
      port: 10808,
      username: '',
      pin: '',
      firewallManaged: false,
    ),
    this.availableUpdate,
    this.appVersion = '1.0.0',
    this.errorMessageFA,
    this.fallbackStatusFA,
    this.protocolStatusFA,
    this.multipath = false,
    this.feedStale = false,
    this.feedAgeSeconds = 0,
    this.feedSource,
    this.secondaryNodeName,
    this.language = AppLanguage.fa,
    this.splitTunnel = SplitTunnelSettings.off,
    this.personalServers = const [],
    this.personalTestResults = const [],
    this.personalBusy = false,
    this.activePersonal = false,
    this.dedicatedCount = 0,
    this.activeDedicated = false,
    this.usage,
  });

  static const Object _unset = Object();

  MlzAppState copyWith({
    VpnConnectionState? connState,
    ThemeMode? themeMode,
    TunnelModeOption? tunnelMode,
    EngineModeOption? engineMode,
    CountryChoice? country,
    List<CountryChoice>? countries,
    bool? batterySaver,
    bool? killSwitch,
    bool? autoConnectOnBoot,
    bool? autoReconnect,
    int? lastProbeUnix,
    bool? appLockEnabled,
    bool? isUnlocked,
    int? realDelayMs,
    int? uploadBps,
    int? downloadBps,
    int? uploadTotalBytes,
    int? downloadTotalBytes,
    int? connectedSeconds,
    bool? ipTesting,
    Object? lastIpTest = _unset,
    Object? diagnosticsReport = _unset,
    bool? diagnosticsRunning,
    bool? diagnosticsHealing,
    bool? lanBusy,
    bool? updateChecking,
    bool? updateDownloading,
    LanShareModel? lanShare,
    Object? availableUpdate = _unset,
    String? appVersion,
    Object? errorMessageFA = _unset,
    Object? fallbackStatusFA = _unset,
    Object? protocolStatusFA = _unset,
    bool? multipath,
    bool? feedStale,
    int? feedAgeSeconds,
    Object? feedSource = _unset,
    Object? secondaryNodeName = _unset,
    AppLanguage? language,
    SplitTunnelSettings? splitTunnel,
    List<PersonalServer>? personalServers,
    List<PersonalTestResult>? personalTestResults,
    bool? personalBusy,
    bool? activePersonal,
    int? dedicatedCount,
    bool? activeDedicated,
    Object? usage = _unset,
  }) {
    return MlzAppState(
      connState: connState ?? this.connState,
      themeMode: themeMode ?? this.themeMode,
      tunnelMode: tunnelMode ?? this.tunnelMode,
      engineMode: engineMode ?? this.engineMode,
      country: country ?? this.country,
      countries: countries ?? this.countries,
      batterySaver: batterySaver ?? this.batterySaver,
      killSwitch: killSwitch ?? this.killSwitch,
      autoConnectOnBoot: autoConnectOnBoot ?? this.autoConnectOnBoot,
      autoReconnect: autoReconnect ?? this.autoReconnect,
      lastProbeUnix: lastProbeUnix ?? this.lastProbeUnix,
      appLockEnabled: appLockEnabled ?? this.appLockEnabled,
      isUnlocked: isUnlocked ?? this.isUnlocked,
      realDelayMs: realDelayMs ?? this.realDelayMs,
      uploadBps: uploadBps ?? this.uploadBps,
      downloadBps: downloadBps ?? this.downloadBps,
      uploadTotalBytes: uploadTotalBytes ?? this.uploadTotalBytes,
      downloadTotalBytes: downloadTotalBytes ?? this.downloadTotalBytes,
      connectedSeconds: connectedSeconds ?? this.connectedSeconds,
      ipTesting: ipTesting ?? this.ipTesting,
      lastIpTest: identical(lastIpTest, _unset)
          ? this.lastIpTest
          : lastIpTest as IpTestResultModel?,
      diagnosticsReport: identical(diagnosticsReport, _unset)
          ? this.diagnosticsReport
          : diagnosticsReport as DiagnosticsReportModel?,
      diagnosticsRunning: diagnosticsRunning ?? this.diagnosticsRunning,
      diagnosticsHealing: diagnosticsHealing ?? this.diagnosticsHealing,
      lanBusy: lanBusy ?? this.lanBusy,
      updateChecking: updateChecking ?? this.updateChecking,
      updateDownloading: updateDownloading ?? this.updateDownloading,
      lanShare: lanShare ?? this.lanShare,
      availableUpdate: identical(availableUpdate, _unset)
          ? this.availableUpdate
          : availableUpdate as AppUpdateInfo?,
      appVersion: appVersion ?? this.appVersion,
      errorMessageFA: identical(errorMessageFA, _unset)
          ? this.errorMessageFA
          : errorMessageFA as String?,
      fallbackStatusFA: identical(fallbackStatusFA, _unset)
          ? this.fallbackStatusFA
          : fallbackStatusFA as String?,
      protocolStatusFA: identical(protocolStatusFA, _unset)
          ? this.protocolStatusFA
          : protocolStatusFA as String?,
      multipath: multipath ?? this.multipath,
      feedStale: feedStale ?? this.feedStale,
      feedAgeSeconds: feedAgeSeconds ?? this.feedAgeSeconds,
      feedSource: identical(feedSource, _unset)
          ? this.feedSource
          : feedSource as String?,
      secondaryNodeName: identical(secondaryNodeName, _unset)
          ? this.secondaryNodeName
          : secondaryNodeName as String?,
      language: language ?? this.language,
      splitTunnel: splitTunnel ?? this.splitTunnel,
      personalServers: personalServers ?? this.personalServers,
      personalTestResults: personalTestResults ?? this.personalTestResults,
      personalBusy: personalBusy ?? this.personalBusy,
      activePersonal: activePersonal ?? this.activePersonal,
      dedicatedCount: dedicatedCount ?? this.dedicatedCount,
      activeDedicated: activeDedicated ?? this.activeDedicated,
      usage: identical(usage, _unset) ? this.usage : usage as UsageSummary?,
    );
  }
}

final vpnControllerProvider =
    StateNotifierProvider<VpnController, MlzAppState>((ref) {
  return VpnController(EngineBridge.create());
});

/// QA-only: simulate an Iranian exit so the IP card and .ir checks can be
/// exercised without a real Iranian node. Enable with
/// `--dart-define=MLZ_TEST_IRAN_MOCK=true`; release builds leave it false.
const bool kQaIranMock =
    bool.fromEnvironment('MLZ_TEST_IRAN_MOCK', defaultValue: false);

class VpnController extends StateNotifier<MlzAppState> {
  final EngineBridge _bridge;
  Timer? _pollTimer;
  bool _ipAutoTested = false;
  bool _pollInFlight = false;
  int _pollFailures = 0;

  /// Incremented on every connect/disconnect so a slow connect reply that
  /// arrives after the user cancelled cannot flip the UI back to "connected".
  int _connectGeneration = 0;

  /// Consecutive status failures tolerated before the UI reports that the
  /// engine is gone instead of showing a stale "connected".
  static const int maxPollFailures = 3;

  VpnController(this._bridge) : super(const MlzAppState()) {
    _ready = _loadPrefs();
  }

  late final Future<void> _ready;

  /// Completes when persisted settings are loaded (tests / autostart).
  @visibleForTesting
  Future<void> get ready => _ready;

  /// Called by main() when the app was launched from the Windows startup
  /// entry (--autostart). Connects only if the user opted in.
  Future<void> handleAutostartLaunch() async {
    await _ready;
    final busy = state.connState == VpnConnectionState.connected ||
        state.connState == VpnConnectionState.connecting ||
        state.connState == VpnConnectionState.healing;
    if (shouldAutoConnectOnLaunch(
      settingEnabled: state.autoConnectOnBoot,
      fromAutostart: true,
      alreadyConnectedOrConnecting: busy,
    )) {
      await toggleConnection();
    }
  }

  Future<void> _loadPrefs() async {
    final prefs = await SharedPreferences.getInstance();
    final themeIndex = prefs.getInt('theme_mode') ?? 0;
    final appLock = prefs.getBool('app_lock') ?? false;
    final battery = prefs.getBool('battery_saver') ?? true;
    final killSwitch = prefs.getBool('kill_switch') ?? true;
    final autoBoot = prefs.getBool('auto_connect_boot') ?? false;
    final autoReconnect = prefs.getBool('auto_reconnect_network') ?? true;
    final tunnelIdx = prefs.getInt('tunnel_mode') ?? 0;
    final language = AppLanguage.fromCode(prefs.getString('app_language'));
    var splitTunnel = SplitTunnelSettings.off;
    final splitRaw = prefs.getString('split_tunnel_json');
    if (splitRaw != null) {
      try {
        splitTunnel = SplitTunnelSettings.fromJson(
            (jsonDecode(splitRaw) as Map).cast<String, dynamic>());
      } catch (_) {
        splitTunnel = SplitTunnelSettings.off; // safe default
      }
    }
    String version = '1.0.0';
    try {
      final info = await PackageInfo.fromPlatform();
      if (info.version.isNotEmpty) version = info.version;
    } catch (_) {}

    state = state.copyWith(
      themeMode: ThemeMode.values[themeIndex.clamp(0, 2)],
      appLockEnabled: appLock,
      isUnlocked: !appLock,
      batterySaver: battery,
      killSwitch: killSwitch,
      autoConnectOnBoot: autoBoot,
      autoReconnect: autoReconnect,
      tunnelMode: TunnelModeOption.values[tunnelIdx.clamp(0, 1)],
      appVersion: version,
      language: language,
      splitTunnel: splitTunnel,
    );
    // Keep the platform wiring in sync with the persisted settings (the
    // Android BootReceiver and the engine read their own stores).
    final bridge = _bridge;
    if (bridge is AutoConnectBridge) {
      unawaited((bridge as AutoConnectBridge).setAutoConnectOnBoot(autoBoot));
      unawaited((bridge as AutoConnectBridge).setAutoReconnect(autoReconnect));
    }
    // Wave 1.3.0: on Android the core stores are readable while
    // disconnected; on desktop (Windows/Linux/macOS) the settings screen
    // refreshes on open so no engine process starts just to show home.
    if (Platform.isAndroid) {
      unawaited(refreshUserFeatures());
    }
    unawaited(_checkUpdateOnStartup());
  }

  Future<void> _checkUpdateOnStartup() async {
    try {
      final prefs = await SharedPreferences.getInstance();
      final last = prefs.getInt('last_update_check_ms') ?? 0;
      final now = DateTime.now().millisecondsSinceEpoch;
      if (now - last < const Duration(minutes: 10).inMilliseconds) return;
    } catch (_) {}
    await checkForUpdates(silent: true);
  }

  Future<void> toggleConnection() async {
    if (state.connState == VpnConnectionState.connected ||
        state.connState == VpnConnectionState.connecting ||
        state.connState == VpnConnectionState.healing) {
      await _disconnect();
      return;
    }

    // Wave 1.3.0: an active split choice must reach the engine before
    // connecting; connecting with the wrong routing would leak the
    // bypassed apps (or tunnel everything in only-mode), so fail closed.
    final bridge = _bridge;
    if (bridge is UserFeaturesBridge) {
      try {
        await (bridge as UserFeaturesBridge).setSplitTunnel(state.splitTunnel);
      } catch (e) {
        if (state.splitTunnel.active) {
          state = state.copyWith(
            connState: VpnConnectionState.error,
            errorMessageFA:
                'تنظیم تقسیم تونل به هسته نرسید؛ برای جلوگیری از نشت ترافیک اتصال انجام نشد: ${_cleanError(e)}',
          );
          return;
        }
      }
    }
    _ipAutoTested = false;
    final generation = ++_connectGeneration;
    state = state.copyWith(
        connState: VpnConnectionState.connecting,
        errorMessageFA: null,
        fallbackStatusFA: null,
        lastIpTest: null,
        connectedSeconds: 0);
    // While the engine walks feed servers and then the emergency chain
    // (WARP -> Psiphon -> Tor), surface which fallback is being tried.
    final progressTimer = Timer.periodic(const Duration(seconds: 2), (_) async {
      if (state.connState != VpnConnectionState.connecting) return;
      try {
        final snap = await _bridge.getStatus();
        final status = fallbackStatusFromSnapshot(snap);
        if (generation == _connectGeneration &&
            state.connState == VpnConnectionState.connecting) {
          state = state.copyWith(fallbackStatusFA: status);
        }
      } catch (_) {}
    });
    try {
      final snap = await _bridge.connect(
        tunnelMode: state.tunnelMode,
        engineMode: state.engineMode,
        country: state.country,
        batterySaver: state.batterySaver,
        killSwitch: state.killSwitch,
      );
      progressTimer.cancel();
      if (generation != _connectGeneration || snap['aborted'] == true) return;
      _applySnapshot(snap, connecting: true);
      _startTelemetryPoll();
    } catch (e) {
      progressTimer.cancel();
      if (generation != _connectGeneration) return;
      if (e is EngineApiException && e.isAborted) return;
      _ipAutoTested = false;
      state = state.copyWith(
        connState: VpnConnectionState.error,
        errorMessageFA: _cleanError(e),
        fallbackStatusFA: null,
        lastIpTest: null,
      );
      // Automatic invisible diagnosis after a failed connection: the report is
      // ready when the user opens the diagnostics screen, without hiding the
      // original connection error.
      unawaited(_diagnoseAfterFailure());
    }
  }

  Future<void> _diagnoseAfterFailure() async {
    if (state.diagnosticsRunning || state.diagnosticsHealing) return;
    state = state.copyWith(diagnosticsRunning: true);
    try {
      final report =
          await _bridge.runDiagnostics().timeout(const Duration(seconds: 100));
      state = state.copyWith(
        diagnosticsRunning: false,
        diagnosticsReport: report,
      );
    } catch (_) {
      state = state.copyWith(diagnosticsRunning: false);
    }
  }

  Future<void> _disconnect() async {
    _connectGeneration++;
    _stopTelemetryPoll();
    String? failure;
    try {
      await _bridge.disconnect();
    } catch (e) {
      // The UI still shows "disconnected" (the engine tears down on its own
      // when it is gone), but the user learns that the stop was not confirmed.
      failure = 'قطع اتصال تأیید نشد: ${_cleanError(e)}';
    }
    _ipAutoTested = false;
    state = state.copyWith(
      connState: VpnConnectionState.disconnected,
      lastIpTest: null,
      connectedSeconds: 0,
      uploadBps: 0,
      downloadBps: 0,
      errorMessageFA: failure,
      fallbackStatusFA: null,
    );
  }

  void _stopTelemetryPoll() {
    _pollTimer?.cancel();
    _pollTimer = null;
    _pollFailures = 0;
  }

  void _startTelemetryPoll() {
    _stopTelemetryPoll();
    _pollTimer = Timer.periodic(const Duration(seconds: 1), (_) => pollOnce());
  }

  /// One status poll. Exposed for tests. Overlapping polls are skipped (a slow
  /// engine used to pile up one request per second), and repeated failures end
  /// in a clear error instead of a frozen "connected" screen.
  /// Current state, for tests (StateNotifier.state is protected).
  @visibleForTesting
  MlzAppState get current => state;

  @visibleForTesting
  Future<void> pollOnce() async {
    if (state.connState == VpnConnectionState.connected) {
      state = state.copyWith(connectedSeconds: state.connectedSeconds + 1);
    }
    if (_pollInFlight) return;
    _pollInFlight = true;
    final generation = _connectGeneration;
    final wasConnecting = state.connState == VpnConnectionState.connecting ||
        state.connState == VpnConnectionState.healing;
    try {
      final snap = await _bridge.getStatus();
      if (generation != _connectGeneration) return;
      _pollFailures = 0;
      _applySnapshot(snap, connecting: wasConnecting);
      final st = state.connState;
      if (st == VpnConnectionState.disconnected ||
          st == VpnConnectionState.error) {
        _stopTelemetryPoll();
      }
    } catch (e) {
      if (generation != _connectGeneration) return;
      _pollFailures++;
      if (_pollFailures >= maxPollFailures) {
        _stopTelemetryPoll();
        state = state.copyWith(
          connState: VpnConnectionState.error,
          uploadBps: 0,
          downloadBps: 0,
          errorMessageFA: 'ارتباط با هستهٔ برنامه قطع شد؛ دوباره وصل شوید.',
        );
      }
    } finally {
      _pollInFlight = false;
    }
  }

  void _applySnapshot(Map<String, dynamic> snap, {bool connecting = false}) {
    var st = VpnConnectionState.fromWire(snap['state'] as String?);
    final stats = (snap['stats'] as Map<String, dynamic>?) ?? const {};
    final lanRaw = snap['lan'] as Map<String, dynamic>?;
    final ipRaw = snap['last_ip_test'] as Map<String, dynamic>?;
    final rawServerError = (snap['error_message_fa'] as String?)?.trim();
    final serverError = (rawServerError == null || rawServerError.isEmpty)
        ? rawServerError
        : _cleanError(rawServerError);
    // Android reports a failed start as "disconnected" plus the reason; while
    // the user is waiting for a connection that is a failure, not an idle app.
    if (connecting &&
        st == VpnConnectionState.disconnected &&
        serverError != null &&
        serverError.isNotEmpty) {
      st = VpnConnectionState.error;
    }
    final keepError = st == VpnConnectionState.error &&
        (serverError == null || serverError.isEmpty);

    final countries = CountryChoice.listFromStatus(snap['countries']);
    state = state.copyWith(
      lastProbeUnix:
          (snap['last_probe_unix'] as num?)?.toInt() ?? state.lastProbeUnix,
      countries: countries,
      country: countries == null ? null : _refreshSelected(countries),
      connState: st,
      realDelayMs:
          (stats['real_delay_ms'] as num?)?.toInt() ?? state.realDelayMs,
      uploadBps: (stats['upload_bps'] as num?)?.toInt() ?? 0,
      downloadBps: (stats['download_bps'] as num?)?.toInt() ?? 0,
      uploadTotalBytes: (stats['upload_total_bytes'] as num?)?.toInt() ??
          state.uploadTotalBytes,
      downloadTotalBytes: (stats['download_total_bytes'] as num?)?.toInt() ??
          state.downloadTotalBytes,
      lanShare:
          lanRaw != null ? LanShareModel.fromJson(lanRaw) : state.lanShare,
      lastIpTest:
          ipRaw != null ? IpTestResultModel.fromJson(ipRaw) : state.lastIpTest,
      errorMessageFA: keepError
          ? state.errorMessageFA
          : (serverError == null || serverError.isEmpty ? null : serverError),
      fallbackStatusFA: st == VpnConnectionState.connected ||
              st == VpnConnectionState.connecting
          ? fallbackStatusFromSnapshot(snap)
          : null,
      protocolStatusFA: protocolStatusFromSnapshot(snap),
      multipath: snap['multipath'] == true,
      feedStale: snap['feed_stale'] == true,
      feedAgeSeconds: (snap['feed_age_seconds'] as num?)?.toInt() ?? 0,
      feedSource: (snap['feed_source'] as String?)?.trim(),
      secondaryNodeName: (snap['secondary_node_name'] as String?)?.trim(),
      personalServers: snap['personal_servers'] == null
          ? null
          : PersonalServer.listFromJson(snap['personal_servers']),
      activePersonal: snap['active_personal'] == true,
      dedicatedCount: (snap['dedicated_count'] as num?)?.toInt() ?? 0,
      activeDedicated: snap['active_dedicated'] == true,
      usage: UsageSummary.fromSnapshot(snap['usage']) ?? state.usage,
    );
    if (st == VpnConnectionState.connected &&
        !_ipAutoTested &&
        !state.ipTesting) {
      _ipAutoTested = true;
      unawaited(testIpRectangle());
    }
  }

  /// Keeps the selected country's counts/ping in sync with fresh engine rows.
  CountryChoice _refreshSelected(List<CountryChoice> rows) {
    if (state.country.isAuto) return state.country;
    for (final row in rows) {
      if (row.code == state.country.code) return row;
    }
    return state.country;
  }

  /// Picker rows in display order (Auto first, unknown last).
  List<CountryChoice> get countryPickerRows =>
      CountryChoice.pickerOrder(state.countries);

  /// Pulls fresh country rows when the picker opens while disconnected (the
  /// telemetry poll only runs during a session). Failures keep the old rows.
  Future<void> refreshCountries() async {
    try {
      final snap = await _bridge.getStatus();
      final rows = CountryChoice.listFromStatus(snap['countries']);
      if (rows != null) {
        state =
            state.copyWith(countries: rows, country: _refreshSelected(rows));
      }
    } catch (_) {}
  }

  /// Triggered when the user clicks on the IP display rectangle.
  Future<void> testIpRectangle() async {
    if (state.ipTesting) return;
    state = state.copyWith(ipTesting: true);
    try {
      final IpTestResultModel res;
      if (kQaIranMock) {
        await Future<void>.delayed(const Duration(milliseconds: 700));
        res = const IpTestResultModel(
          publicIp: '5.57.38.194',
          countryCode: 'IR',
          countryNameFA: 'ایران (شبیه‌سازی تست)',
          realDelayMs: 38,
          dnsProtected: true,
          iranDirectOk: true,
        );
      } else {
        res = await _bridge.testIpHealth().timeout(const Duration(seconds: 20));
      }
      state = state.copyWith(
        ipTesting: false,
        lastIpTest: res,
        realDelayMs: res.realDelayMs > 0 ? res.realDelayMs : state.realDelayMs,
      );
    } catch (e) {
      state = state.copyWith(
        ipTesting: false,
        errorMessageFA: e is TimeoutException
            ? 'تست آی‌پی بیش از حد طول کشید؛ دوباره تلاش کنید.'
            : 'تست آی‌پی ناموفق بود: ${_cleanError(e)}',
      );
    }
  }

  Future<void> selectCountry(CountryChoice choice) async {
    state = state.copyWith(country: choice);
    if (state.connState == VpnConnectionState.connected) {
      await _disconnect();
      await toggleConnection();
    }
  }

  Future<void> selectEngineMode(EngineModeOption mode) async {
    state = state.copyWith(engineMode: mode);
    if (state.connState == VpnConnectionState.connected) {
      await _disconnect();
      await toggleConnection();
    }
  }

  Future<void> setThemeMode(ThemeMode mode) async {
    state = state.copyWith(themeMode: mode);
    final prefs = await SharedPreferences.getInstance();
    await prefs.setInt('theme_mode', mode.index);
  }

  Future<void> setTunnelMode(TunnelModeOption mode) async {
    state = state.copyWith(tunnelMode: mode);
    final prefs = await SharedPreferences.getInstance();
    await prefs.setInt('tunnel_mode', mode.index);
  }

  Future<void> setBatterySaver(bool enabled) async {
    state = state.copyWith(batterySaver: enabled);
    final prefs = await SharedPreferences.getInstance();
    await prefs.setBool('battery_saver', enabled);
  }

  /// Desktop TUN kill switch; applied on the next connect.
  Future<void> setKillSwitch(bool enabled) async {
    state = state.copyWith(killSwitch: enabled);
    final prefs = await SharedPreferences.getInstance();
    await prefs.setBool('kill_switch', enabled);
  }

  /// Wave 1.1.0 auto-connect on boot/sign-in (default off). Persists the
  /// setting and registers/removes the platform startup entry; a platform
  /// failure surfaces in Persian and the setting stays as the user chose
  /// only when registration succeeded.
  Future<void> setAutoConnectOnBoot(bool enabled) async {
    final bridge = _bridge;
    if (bridge is AutoConnectBridge) {
      try {
        await (bridge as AutoConnectBridge).setAutoConnectOnBoot(enabled);
      } catch (e) {
        state = state.copyWith(errorMessageFA: _cleanError(e));
        return;
      }
    }
    state = state.copyWith(autoConnectOnBoot: enabled);
    final prefs = await SharedPreferences.getInstance();
    await prefs.setBool('auto_connect_boot', enabled);
  }

  /// Wave 1.1.0 auto-reconnect after a network change (default on).
  Future<void> setAutoReconnect(bool enabled) async {
    state = state.copyWith(autoReconnect: enabled);
    final prefs = await SharedPreferences.getInstance();
    await prefs.setBool('auto_reconnect_network', enabled);
    final bridge = _bridge;
    if (bridge is AutoConnectBridge) {
      await (bridge as AutoConnectBridge).setAutoReconnect(enabled);
    }
  }

  Future<void> setAppLock(bool enabled) async {
    state = state.copyWith(appLockEnabled: enabled);
    final prefs = await SharedPreferences.getInstance();
    await prefs.setBool('app_lock', enabled);
  }

  void markUnlocked() => state = state.copyWith(isUnlocked: true);

  void clearError() => state = state.copyWith(errorMessageFA: null);

  /// Re-enters the real platform connection path from the diagnostics screen.
  /// Calling the Go auto-healer while disconnected cannot recreate Android's
  /// VpnService TUN, so a failed attempt must be retried through the normal
  /// connect flow. The method waits for the asynchronous Android service, then
  /// refreshes the report with the outcome.
  Future<void> retryConnectionAndDiagnose() async {
    if (state.connState == VpnConnectionState.connecting ||
        state.connState == VpnConnectionState.healing ||
        state.diagnosticsRunning ||
        state.diagnosticsHealing) {
      return;
    }
    await toggleConnection();
    final deadline = DateTime.now().add(const Duration(seconds: 150));
    while (DateTime.now().isBefore(deadline)) {
      await Future<void>.delayed(const Duration(milliseconds: 900));
      await _refreshStatusSnapshot();
      if (state.connState == VpnConnectionState.connected ||
          state.connState == VpnConnectionState.error ||
          (state.connState == VpnConnectionState.disconnected &&
              (state.errorMessageFA ?? '').isNotEmpty)) {
        break;
      }
    }
    if (state.connState == VpnConnectionState.connecting) {
      state = state.copyWith(
        connState: VpnConnectionState.error,
        errorMessageFA:
            'اتصال در زمان مورد انتظار برقرار نشد؛ چند لحظه بعد دوباره تلاش کنید.',
      );
    }
    // The engine triggers the IP test as soon as it reports connected. Give it
    // a moment so the refreshed report can show the real exit instead of a
    // stale "tap the IP card" warning.
    if (state.connState == VpnConnectionState.connected) {
      final ipDeadline = DateTime.now().add(const Duration(seconds: 22));
      while (state.lastIpTest == null && DateTime.now().isBefore(ipDeadline)) {
        await Future<void>.delayed(const Duration(milliseconds: 700));
      }
    }
    await runDiagnostics();
  }

  Future<void> runDiagnostics() async {
    if (state.diagnosticsRunning || state.diagnosticsHealing) return;
    state = state.copyWith(
      diagnosticsRunning: true,
      diagnosticsHealing: false,
    );
    try {
      final report =
          await _bridge.runDiagnostics().timeout(const Duration(seconds: 100));
      state = state.copyWith(
        diagnosticsRunning: false,
        diagnosticsReport: report,
      );
      unawaited(_refreshStatusSnapshot());
    } catch (e) {
      state = state.copyWith(
        diagnosticsRunning: false,
        errorMessageFA: 'عیب‌یابی ناموفق بود: ${_cleanError(e)}',
      );
    }
  }

  Future<void> autoHealDiagnostics() async {
    if (state.diagnosticsRunning || state.diagnosticsHealing) return;
    state = state.copyWith(
      diagnosticsHealing: true,
      diagnosticsRunning: false,
      errorMessageFA: null,
    );
    try {
      final report = await _bridge
          .autoHealDiagnostics(tunnelMode: state.tunnelMode)
          .timeout(const Duration(minutes: 2));
      state = state.copyWith(
        diagnosticsHealing: false,
        diagnosticsReport: report,
      );
      await _refreshStatusSnapshot();
      if (state.connState == VpnConnectionState.connected) {
        _ipAutoTested = true;
      }
    } catch (e) {
      state = state.copyWith(
        diagnosticsHealing: false,
        errorMessageFA: 'خودترمیمی ناموفق بود: ${_cleanError(e)}',
      );
    }
  }

  Future<void> _refreshStatusSnapshot() async {
    try {
      final snap = await _bridge.getStatus();
      _applySnapshot(snap);
    } catch (_) {}
  }

  Future<void> toggleLanSharing(
      {required bool enabled, required bool usePin}) async {
    if (state.lanBusy) return;
    state = state.copyWith(lanBusy: true, errorMessageFA: null);
    try {
      final info =
          await _bridge.toggleLanShare(enabled: enabled, usePin: usePin);
      state = state.copyWith(lanBusy: false, lanShare: info);
    } catch (e) {
      state = state.copyWith(
        lanBusy: false,
        errorMessageFA: 'تغییر اشتراک LAN ناموفق بود: ${_cleanError(e)}',
      );
    }
  }

  Future<void> checkForUpdates({bool silent = false}) async {
    if (state.updateChecking) return;
    state = silent
        ? state.copyWith(updateChecking: true)
        : state.copyWith(updateChecking: true, errorMessageFA: null);
    try {
      final info = await _bridge.checkUpdate();
      state = state.copyWith(
        updateChecking: false,
        availableUpdate: info,
      );
      try {
        final prefs = await SharedPreferences.getInstance();
        await prefs.setInt(
          'last_update_check_ms',
          DateTime.now().millisecondsSinceEpoch,
        );
      } catch (_) {}
    } catch (e) {
      state = silent
          ? state.copyWith(updateChecking: false)
          : state.copyWith(
              updateChecking: false,
              errorMessageFA: 'بررسی به‌روزرسانی ناموفق بود: ${_cleanError(e)}',
            );
    }
  }

  void dismissUpdate() {
    state = state.copyWith(availableUpdate: null);
  }

  String _cleanError(Object error) {
    final wrapped = EngineApiException.wrap(error);
    if (wrapped is EngineApiException) return wrapped.messageFA;
    final raw = error
        .toString()
        .replaceFirst('Exception: ', '')
        .replaceFirst('PlatformException(', '')
        .trim();
    // The engine already phrases user-facing failures in Persian. Preserve that
    // specific explanation instead of flattening it into a generic English
    // pattern match (for example "end-to-end health check").
    if (RegExp(r'[\u0600-\u06FF]').hasMatch(raw)) return raw;
    final lower = raw.toLowerCase();
    if (lower.contains('end-to-end health check') ||
        lower.contains('no healthy') ||
        lower.contains('no candidate')) {
      return 'هیچ سروری پاسخ سالم نداد؛ چند لحظه بعد دوباره تلاش کنید.';
    }
    if (lower.contains('clash delay probe') ||
        lower.contains('timeout') ||
        lower.contains('timed out')) {
      return 'زمان پاسخ‌گویی سرور به پایان رسید؛ دوباره تلاش کنید.';
    }
    if (lower.contains('permission') || lower.contains('denied')) {
      return 'دسترسی لازم داده نشد؛ تنظیمات برنامه را بررسی کنید.';
    }
    if (RegExp(r'[A-Za-z]').hasMatch(raw)) {
      return 'اتصال برقرار نشد؛ لطفاً دوباره تلاش کنید.';
    }
    return raw;
  }

  Future<void> downloadAndInstallUpdate() async {
    final upd = state.availableUpdate;
    if (upd == null || !upd.updateAvailable || state.updateDownloading) return;
    state = state.copyWith(updateDownloading: true, errorMessageFA: null);
    try {
      await _bridge.downloadAndInstallUpdate(upd);
      state = state.copyWith(updateDownloading: false);
    } catch (e) {
      state = state.copyWith(
        updateDownloading: false,
        errorMessageFA: 'خطا در دریافت به‌روزرسانی: ${_cleanError(e)}',
      );
    }
  }

  // ── Wave 1.3.0 user features ──────────────────────────────────────

  Future<void> setLanguage(AppLanguage language) async {
    state = state.copyWith(language: language);
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString('app_language', language.code);
  }

  Future<void> _persistSplitTunnel() async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(
        'split_tunnel_json', jsonEncode(state.splitTunnel.toJson()));
    final bridge = _bridge;
    if (bridge is UserFeaturesBridge) {
      try {
        await (bridge as UserFeaturesBridge).setSplitTunnel(state.splitTunnel);
      } catch (e) {
        state = state.copyWith(errorMessageFA: _cleanError(e));
      }
    }
  }

  Future<void> setSplitTunnelMode(SplitTunnelMode mode) async {
    state = state.copyWith(splitTunnel: state.splitTunnel.copyWith(mode: mode));
    await _persistSplitTunnel();
  }

  /// Returns a Persian error or null. Validation mirrors the engine.
  Future<String?> addSplitApp(String app) async {
    final (next, error) =
        state.splitTunnel.addApp(app, android: Platform.isAndroid);
    if (error != null) return error;
    state = state.copyWith(splitTunnel: next);
    await _persistSplitTunnel();
    return null;
  }

  Future<void> removeSplitApp(String app) async {
    state = state.copyWith(splitTunnel: state.splitTunnel.removeApp(app));
    await _persistSplitTunnel();
  }

  /// Loads personal servers + usage from the engine (settings open /
  /// Android startup). Failures keep the previous values and stay
  /// silent here; explicit actions surface their own errors.
  Future<void> refreshUserFeatures() async {
    final bridge = _bridge;
    if (bridge is! UserFeaturesBridge) return;
    final uf = bridge as UserFeaturesBridge;
    try {
      final servers = await uf.listPersonalServers();
      state = state.copyWith(personalServers: servers);
    } catch (_) {}
    try {
      final usage = await uf.usageSummary();
      if (usage != null) state = state.copyWith(usage: usage);
    } catch (_) {}
  }

  Future<bool> addPersonalServer({
    required String name,
    required String kind,
    required String secret,
  }) async {
    final bridge = _bridge;
    if (bridge is! UserFeaturesBridge || state.personalBusy) return false;
    state = state.copyWith(personalBusy: true, errorMessageFA: null);
    try {
      final servers = await (bridge as UserFeaturesBridge)
          .addPersonalServer(name: name, kind: kind, secret: secret);
      state = state.copyWith(personalBusy: false, personalServers: servers);
      return true;
    } catch (e) {
      state =
          state.copyWith(personalBusy: false, errorMessageFA: _cleanError(e));
      return false;
    }
  }

  Future<bool> updatePersonalServer({
    required String id,
    required String name,
    required String kind,
    required String secret,
  }) async {
    final bridge = _bridge;
    if (bridge is! UserFeaturesBridge || state.personalBusy) return false;
    state = state.copyWith(personalBusy: true, errorMessageFA: null);
    try {
      final servers = await (bridge as UserFeaturesBridge)
          .updatePersonalServer(id: id, name: name, kind: kind, secret: secret);
      state = state.copyWith(personalBusy: false, personalServers: servers);
      return true;
    } catch (e) {
      state =
          state.copyWith(personalBusy: false, errorMessageFA: _cleanError(e));
      return false;
    }
  }

  Future<void> deletePersonalServer(String id) async {
    final bridge = _bridge;
    if (bridge is! UserFeaturesBridge || state.personalBusy) return;
    state = state.copyWith(personalBusy: true, errorMessageFA: null);
    try {
      final servers =
          await (bridge as UserFeaturesBridge).deletePersonalServer(id);
      state = state.copyWith(personalBusy: false, personalServers: servers);
    } catch (e) {
      state =
          state.copyWith(personalBusy: false, errorMessageFA: _cleanError(e));
    }
  }

  Future<void> testPersonalServers() async {
    final bridge = _bridge;
    if (bridge is! UserFeaturesBridge || state.personalBusy) return;
    state = state.copyWith(personalBusy: true, errorMessageFA: null);
    try {
      final results =
          await (bridge as UserFeaturesBridge).testPersonalServers();
      state = state.copyWith(personalBusy: false, personalTestResults: results);
    } catch (e) {
      state =
          state.copyWith(personalBusy: false, errorMessageFA: _cleanError(e));
    }
  }

  /// One-tap user profile (gaming/streaming/banking/anti-filter):
  /// selects the engine mode and reconnects when already connected,
  /// exactly like the mode picker.
  Future<void> selectUserProfile(EngineModeOption mode) =>
      selectEngineMode(mode);

  @override
  void dispose() {
    _connectGeneration++;
    _pollTimer?.cancel();
    _bridge.dispose();
    super.dispose();
  }
}

/// Extracts the engine's Persian fallback status (`fallback_status_fa`).
String? fallbackStatusFromSnapshot(Map<String, dynamic> snap) {
  final raw = (snap['fallback_status_fa'] as String?)?.trim();
  return (raw == null || raw.isEmpty) ? null : raw;
}

/// Extracts the engine's honest protocol status (`protocol_status_fa`),
/// e.g. a missing ByeDPI binary or the multipath pair. Wave 1.2.0.
String? protocolStatusFromSnapshot(Map<String, dynamic> snap) {
  final raw = (snap['protocol_status_fa'] as String?)?.trim();
  if (raw != null && raw.isNotEmpty) return raw;
  if (snap['multipath'] == true) {
    final secondary = (snap['secondary_node_name'] as String?)?.trim();
    return secondary == null || secondary.isEmpty
        ? 'اتصال چندمسیره با دو سرور هم‌زمان فعال است.'
        : 'اتصال چندمسیره فعال است؛ مسیر دوم: $secondary';
  }
  return null;
}
