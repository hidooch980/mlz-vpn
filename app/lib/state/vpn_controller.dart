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
import '../models/wave240.dart';
import '../services/announcements.dart';
import '../services/auto_connect.dart';
import '../services/engine_bridge.dart';
import '../services/engine_errors.dart';
import '../services/widget_state.dart';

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

  /// Wave 2.7.0 live connect progress: the engine's `stage_fa` when it
  /// reports one, otherwise its `fallback_status_fa`. Null outside a
  /// connecting attempt, so the home screen never shows a stale stage.
  final String? connectStageFA;

  /// Wave 2.7.0 seconds spent in the current connecting attempt. The
  /// home screen shows it ticking so a long search is visibly alive
  /// instead of a frozen «در حال اتصال».
  final int connectingSeconds;

  /// Wave 1.2.0 honest protocol status (e.g. ByeDPI binary missing) and
  /// multipath pair info from the engine snapshot.
  final String? protocolStatusFA;
  final bool multipath;
  final bool feedStale;
  final int feedAgeSeconds;
  final bool feedUrgent;
  final int feedNextRetrySeconds;
  final String? feedSource;
  final String? secondaryNodeName;

  /// Wave 1.3.0 user features.
  final AppLanguage language;
  final SplitTunnelSettings splitTunnel;
  final List<PersonalServer> personalServers;
  final List<PersonalTestResult> personalTestResults;
  final bool personalBusy;
  final bool activePersonal;

  /// Wave 2.0.0 dedicated SHAH servers (adapter-ready: 0/false until a
  /// real dedicated server is in the signed feed).
  final int dedicatedCount;
  final bool activeDedicated;
  final UsageSummary? usage;

  /// Wave 2.3.0 selected usage range (7 or 30 days). Always reflects
  /// the range [usage] actually covers; if the engine cannot serve
  /// the requested range this stays on the range still shown.
  final int usageDays;
  final bool usageRangeLoading;
  final String? usageRangeErrorFA;

  /// Wave 2.2.0 operator profile + auto-reconnect counters from the
  /// engine snapshot (unknown/zero until the engine reports them).
  final OperatorStatusModel operatorStatus;

  /// Wave 2.2.0 tunnel speed test.
  final bool speedTestRunning;
  final SpeedTestResultModel? speedTestResult;
  final String? speedTestErrorFA;

  /// Wave 2.4.0 full anonymous mode (no logs). The engine snapshot is
  /// the source of truth once it reports `anonymous_mode`; the local
  /// preference only seeds the switch before the first snapshot.
  final bool anonymousMode;
  final bool anonymousBusy;
  final String? anonymousErrorFA;

  /// Wave 2.4.0 lite mode for weak phones: fewer animations/effects
  /// and less frequent background checks. Default off, stored locally,
  /// coordinated with battery saver (lite implies battery saver).
  final bool liteMode;

  /// Wave 2.6.0 anonymous server-health reporting opt-in. Default
  /// off; nothing is recorded or sent without explicit consent.
  final bool healthReportOptIn;

  /// Wave 2.4.0 current shutdown plan from the engine snapshot
  /// (`shutdown_plan_fa`); null when the engine reports none.
  final String? shutdownPlanFA;

  /// Wave 2.4.0 DNS/IP leak check + kill-switch self-test.
  final bool leakCheckRunning;
  final LeakCheckResultModel? leakCheckResult;
  final String? leakCheckErrorFA;
  final bool killSwitchSelfTestRunning;
  final KillSwitchSelfTestModel? killSwitchSelfTestResult;
  final String? killSwitchSelfTestErrorFA;

  /// Wave 2.4.0 in-app announcements: bundled fallback until a fresh
  /// copy is read from the public repo. [announcementFetchFailed]
  /// makes the fallback label honest instead of pretending freshness.
  final List<Announcement> announcements;
  final AnnouncementSource announcementSource;
  final bool announcementFetchFailed;
  final bool announcementRefreshing;
  final String? dismissedAnnouncementId;

  /// Wave 2.4.0 better-server banner dismissal (cooldown gate).
  final String? betterServerDismissedKey;
  final int betterServerDismissedAtUnix;

  /// Active server name from the snapshot ('' when none reported).
  final String activeNodeName;

  /// Competitor-gap wave: ad/malware block (default on) and multihop
  /// two-server chain (default off). The engine snapshot is the source
  /// of truth once it reports `block_ads`/`multihop`; the local
  /// preference only seeds the switches before the first snapshot.
  /// [multihopActive]/[multihopExitNodeName] describe the live chain
  /// only; [multihopStatusFA] is the engine's honest line (active
  /// chain, or why this connection stayed single-hop).
  final bool blockAds;
  final bool blockAdsBusy;
  final String? blockAdsErrorFA;
  final bool multihop;
  final bool multihopBusy;
  final String? multihopErrorFA;
  final bool multihopActive;
  final String? multihopExitNodeName;
  final String? multihopStatusFA;
  /// Bundled core versions from the engine snapshot (inside the app).
  final List<CoreVersionInfo> coreVersions;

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
    this.connectStageFA,
    this.connectingSeconds = 0,
    this.protocolStatusFA,
    this.multipath = false,
    this.feedStale = false,
    this.feedAgeSeconds = 0,
    this.feedUrgent = false,
    this.feedNextRetrySeconds = 0,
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
    this.usageDays = 7,
    this.usageRangeLoading = false,
    this.usageRangeErrorFA,
    this.operatorStatus = OperatorStatusModel.unknown,
    this.speedTestRunning = false,
    this.speedTestResult,
    this.speedTestErrorFA,
    this.anonymousMode = false,
    this.anonymousBusy = false,
    this.anonymousErrorFA,
    this.liteMode = false,
    this.healthReportOptIn = false,
    this.shutdownPlanFA,
    this.leakCheckRunning = false,
    this.leakCheckResult,
    this.leakCheckErrorFA,
    this.killSwitchSelfTestRunning = false,
    this.killSwitchSelfTestResult,
    this.killSwitchSelfTestErrorFA,
    this.announcements = bundledAnnouncements,
    this.announcementSource = AnnouncementSource.bundled,
    this.announcementFetchFailed = false,
    this.announcementRefreshing = false,
    this.dismissedAnnouncementId,
    this.betterServerDismissedKey,
    this.betterServerDismissedAtUnix = 0,
    this.activeNodeName = '',
    this.blockAds = true,
    this.blockAdsBusy = false,
    this.blockAdsErrorFA,
    this.multihop = false,
    this.multihopBusy = false,
    this.multihopErrorFA,
    this.multihopActive = false,
    this.multihopExitNodeName,
    this.multihopStatusFA,
    this.coreVersions = const [],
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
    Object? connectStageFA = _unset,
    int? connectingSeconds,
    Object? protocolStatusFA = _unset,
    bool? multipath,
    bool? feedStale,
    int? feedAgeSeconds,
    bool? feedUrgent,
    int? feedNextRetrySeconds,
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
    int? usageDays,
    bool? usageRangeLoading,
    Object? usageRangeErrorFA = _unset,
    OperatorStatusModel? operatorStatus,
    bool? speedTestRunning,
    Object? speedTestResult = _unset,
    Object? speedTestErrorFA = _unset,
    bool? anonymousMode,
    bool? anonymousBusy,
    Object? anonymousErrorFA = _unset,
    bool? liteMode,
    bool? healthReportOptIn,
    Object? shutdownPlanFA = _unset,
    bool? leakCheckRunning,
    Object? leakCheckResult = _unset,
    Object? leakCheckErrorFA = _unset,
    bool? killSwitchSelfTestRunning,
    Object? killSwitchSelfTestResult = _unset,
    Object? killSwitchSelfTestErrorFA = _unset,
    List<Announcement>? announcements,
    AnnouncementSource? announcementSource,
    bool? announcementFetchFailed,
    bool? announcementRefreshing,
    Object? dismissedAnnouncementId = _unset,
    Object? betterServerDismissedKey = _unset,
    int? betterServerDismissedAtUnix,
    String? activeNodeName,
    bool? blockAds,
    bool? blockAdsBusy,
    Object? blockAdsErrorFA = _unset,
    bool? multihop,
    bool? multihopBusy,
    Object? multihopErrorFA = _unset,
    bool? multihopActive,
    Object? multihopExitNodeName = _unset,
    Object? multihopStatusFA = _unset,
    List<CoreVersionInfo>? coreVersions,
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
      connectStageFA: identical(connectStageFA, _unset)
          ? this.connectStageFA
          : connectStageFA as String?,
      connectingSeconds: connectingSeconds ?? this.connectingSeconds,
      protocolStatusFA: identical(protocolStatusFA, _unset)
          ? this.protocolStatusFA
          : protocolStatusFA as String?,
      multipath: multipath ?? this.multipath,
      feedStale: feedStale ?? this.feedStale,
      feedAgeSeconds: feedAgeSeconds ?? this.feedAgeSeconds,
      feedUrgent: feedUrgent ?? this.feedUrgent,
      feedNextRetrySeconds: feedNextRetrySeconds ?? this.feedNextRetrySeconds,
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
      usageDays: usageDays ?? this.usageDays,
      usageRangeLoading: usageRangeLoading ?? this.usageRangeLoading,
      usageRangeErrorFA: identical(usageRangeErrorFA, _unset)
          ? this.usageRangeErrorFA
          : usageRangeErrorFA as String?,
      operatorStatus: operatorStatus ?? this.operatorStatus,
      speedTestRunning: speedTestRunning ?? this.speedTestRunning,
      speedTestResult: identical(speedTestResult, _unset)
          ? this.speedTestResult
          : speedTestResult as SpeedTestResultModel?,
      speedTestErrorFA: identical(speedTestErrorFA, _unset)
          ? this.speedTestErrorFA
          : speedTestErrorFA as String?,
      anonymousMode: anonymousMode ?? this.anonymousMode,
      anonymousBusy: anonymousBusy ?? this.anonymousBusy,
      anonymousErrorFA: identical(anonymousErrorFA, _unset)
          ? this.anonymousErrorFA
          : anonymousErrorFA as String?,
      liteMode: liteMode ?? this.liteMode,
      healthReportOptIn: healthReportOptIn ?? this.healthReportOptIn,
      shutdownPlanFA: identical(shutdownPlanFA, _unset)
          ? this.shutdownPlanFA
          : shutdownPlanFA as String?,
      leakCheckRunning: leakCheckRunning ?? this.leakCheckRunning,
      leakCheckResult: identical(leakCheckResult, _unset)
          ? this.leakCheckResult
          : leakCheckResult as LeakCheckResultModel?,
      leakCheckErrorFA: identical(leakCheckErrorFA, _unset)
          ? this.leakCheckErrorFA
          : leakCheckErrorFA as String?,
      killSwitchSelfTestRunning:
          killSwitchSelfTestRunning ?? this.killSwitchSelfTestRunning,
      killSwitchSelfTestResult: identical(killSwitchSelfTestResult, _unset)
          ? this.killSwitchSelfTestResult
          : killSwitchSelfTestResult as KillSwitchSelfTestModel?,
      killSwitchSelfTestErrorFA: identical(killSwitchSelfTestErrorFA, _unset)
          ? this.killSwitchSelfTestErrorFA
          : killSwitchSelfTestErrorFA as String?,
      announcements: announcements ?? this.announcements,
      announcementSource: announcementSource ?? this.announcementSource,
      announcementFetchFailed:
          announcementFetchFailed ?? this.announcementFetchFailed,
      announcementRefreshing:
          announcementRefreshing ?? this.announcementRefreshing,
      dismissedAnnouncementId: identical(dismissedAnnouncementId, _unset)
          ? this.dismissedAnnouncementId
          : dismissedAnnouncementId as String?,
      betterServerDismissedKey: identical(betterServerDismissedKey, _unset)
          ? this.betterServerDismissedKey
          : betterServerDismissedKey as String?,
      betterServerDismissedAtUnix:
          betterServerDismissedAtUnix ?? this.betterServerDismissedAtUnix,
      activeNodeName: activeNodeName ?? this.activeNodeName,
      blockAds: blockAds ?? this.blockAds,
      blockAdsBusy: blockAdsBusy ?? this.blockAdsBusy,
      blockAdsErrorFA: identical(blockAdsErrorFA, _unset)
          ? this.blockAdsErrorFA
          : blockAdsErrorFA as String?,
      multihop: multihop ?? this.multihop,
      multihopBusy: multihopBusy ?? this.multihopBusy,
      multihopErrorFA: identical(multihopErrorFA, _unset)
          ? this.multihopErrorFA
          : multihopErrorFA as String?,
      multihopActive: multihopActive ?? this.multihopActive,
      multihopExitNodeName: identical(multihopExitNodeName, _unset)
          ? this.multihopExitNodeName
          : multihopExitNodeName as String?,
      multihopStatusFA: identical(multihopStatusFA, _unset)
          ? this.multihopStatusFA
          : multihopStatusFA as String?,
      coreVersions: coreVersions ?? this.coreVersions,
    );
  }

  /// Latest announcement the user has not dismissed (home card).
  Announcement? get visibleAnnouncement {
    for (final a in announcements) {
      if (a.id != dismissedAnnouncementId) return a;
    }
    return null;
  }

  /// Wave 2.4.0 better-server banner content, or null when no much
  /// faster measured country exists or the suggestion is in its
  /// dismissal cooldown. Pure logic lives in wave240.dart.
  BetterServerSuggestion? get betterServer {
    final suggestion = betterServerSuggestion(
      connected: connState == VpnConnectionState.connected,
      connectedSeconds: connectedSeconds,
      currentPingMs: realDelayMs,
      selectedCountryCode: country.code,
      countries: countries,
    );
    if (suggestion == null) return null;
    return shouldShowBetterServer(
          suggestion,
          dismissedKey: betterServerDismissedKey,
          dismissedAtUnix: betterServerDismissedAtUnix,
        )
        ? suggestion
        : null;
  }
}

final vpnControllerProvider = StateNotifierProvider<VpnController, MlzAppState>(
  (ref) {
    return VpnController(EngineBridge.create());
  },
);

/// QA-only: simulate an Iranian exit so the IP card and .ir checks can be
/// exercised without a real Iranian node. Enable with
/// `--dart-define=MLZ_TEST_IRAN_MOCK=true`; release builds leave it false.
const bool kQaIranMock = bool.fromEnvironment(
  'MLZ_TEST_IRAN_MOCK',
  defaultValue: false,
);

class VpnController extends StateNotifier<MlzAppState> {
  final EngineBridge _bridge;
  Timer? _pollTimer;

  /// Set once by [dispose]. StateNotifier throws a StateError on any
  /// state access (and on a second dispose) after disposal, but this
  /// controller has many in-flight futures (prefs load, polls, connect
  /// replies) that can legitimately finish after teardown — in tests
  /// and when the provider is recreated. Those late completions must
  /// be harmless no-ops, not crashes, so state reads/writes after
  /// dispose are served from [_lastState] and never reach super.
  bool _disposed = false;
  MlzAppState _lastState = const MlzAppState();

  @override
  MlzAppState get state => _disposed ? _lastState : super.state;

  @override
  set state(MlzAppState value) {
    _lastState = value;
    if (_disposed) return;
    super.state = value;
  }

  /// Wave 2.7.0 connecting watchdog + elapsed ticker + stage poll.
  /// All three live only while an attempt is connecting; every exit
  /// from that state (connected / error / disconnected / cancel /
  /// dispose) cancels them.
  Timer? _connectWatchdogTimer;
  Timer? _connectElapsedTimer;
  Timer? _connectProgressTimer;

  /// Hard cap on one connecting attempt. The engine's own connect
  /// budget is ~170 s and the Android bridge timeout 190 s, so 200 s
  /// here only fires when neither produced a clear outcome.
  static const Duration defaultConnectWatchdog = Duration(seconds: 200);
  final Duration _connectWatchdogDuration;
  bool _ipAutoTested = false;
  Timer? _ipRefreshTimer;
  static const Duration ipRefreshInterval = Duration(seconds: 5);
  static const Duration ipRefreshIntervalLite = Duration(seconds: 15);
  bool _pollInFlight = false;
  int _pollFailures = 0;

  /// Incremented on every connect/disconnect so a slow connect reply that
  /// arrives after the user cancelled cannot flip the UI back to "connected".
  int _connectGeneration = 0;

  /// Last state forwarded to the Android widget/tile (wave 2.3.0), so
  /// the 1-second poll only republishes real transitions.
  VpnConnectionState? _publishedWidgetState;
  String? _publishedWidgetNode;

  /// Forwards a transition to the home widget / Quick Settings tile.
  /// The VpnService publishes start/connected/stop itself; this covers
  /// what only the app sees: healing, engine-gone errors, in-app
  /// disconnect and the active server name changing mid-session.
  void _publishWidget(VpnConnectionState next, {String? nodeName}) {
    final bridge = _bridge;
    if (bridge is! WidgetStateBridge) return;
    if (!shouldPublishWidgetState(
      previousState: _publishedWidgetState,
      previousNode: _publishedWidgetNode,
      nextState: next,
      nextNode: nodeName,
    )) {
      return;
    }
    _publishedWidgetState = next;
    if (nodeName != null) _publishedWidgetNode = nodeName.trim();
    unawaited(
      (bridge as WidgetStateBridge).publishWidgetState(
        widgetWireState(next),
        nodeName: nodeName,
      ),
    );
  }

  /// Consecutive status failures tolerated before the UI reports that the
  /// engine is gone instead of showing a stale "connected".
  static const int maxPollFailures = 3;

  final Future<List<Announcement>?> Function() _announcementFetcher;

  VpnController(
    this._bridge, {
    Future<List<Announcement>?> Function()? announcementFetcher,
    Duration connectWatchdogDuration = defaultConnectWatchdog,
  }) : _announcementFetcher = announcementFetcher ?? fetchRemoteAnnouncements,
       _connectWatchdogDuration = connectWatchdogDuration,
       super(const MlzAppState()) {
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
    final busy =
        state.connState == VpnConnectionState.connected ||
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
    final anonymous = prefs.getBool('anonymous_mode') ?? false;
    final lite = prefs.getBool('lite_mode') ?? false;
    final healthOptIn = prefs.getBool('health_report_opt_in') ?? false;
    final blockAds = prefs.getBool('block_ads') ?? true;
    final multihop = prefs.getBool('multihop') ?? false;
    final language = AppLanguage.fromCode(prefs.getString('app_language'));
    var splitTunnel = SplitTunnelSettings.off;
    final splitRaw = prefs.getString('split_tunnel_json');
    if (splitRaw != null) {
      try {
        splitTunnel = SplitTunnelSettings.fromJson(
          (jsonDecode(splitRaw) as Map).cast<String, dynamic>(),
        );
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
      killSwitch: killSwitch,
      autoConnectOnBoot: autoBoot,
      autoReconnect: autoReconnect,
      tunnelMode: TunnelModeOption.values[tunnelIdx.clamp(0, 1)],
      appVersion: version,
      language: language,
      splitTunnel: splitTunnel,
      anonymousMode: anonymous,
      liteMode: lite,
      healthReportOptIn: healthOptIn,
      blockAds: blockAds,
      multihop: multihop,
      // Lite implies battery saver; heal a stored pair that drifted.
      batterySaver: lite ? true : battery,
      dismissedAnnouncementId: prefs.getString('dismissed_announcement_id'),
      betterServerDismissedKey: prefs.getString('better_server_dismissed_key'),
      betterServerDismissedAtUnix:
          prefs.getInt('better_server_dismissed_at_unix') ?? 0,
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
      // Wave 2.5.0: reconcile with the real engine state at startup.
      // The VPN service may already be connecting/connected (tile,
      // widget, boot) or may hold a persisted failure from a killed
      // process; without this the reopened app showed a false idle
      // "disconnected" with no error and no polling.
      unawaited(syncStatusFromEngine());
    }
    unawaited(_checkUpdateOnStartup());
  }

  Future<void> _checkUpdateOnStartup() async {
    try {
      final prefs = await SharedPreferences.getInstance();
      final last = prefs.getInt('last_update_check_ms') ?? 0;
      final now = DateTime.now().millisecondsSinceEpoch;
      final interval = state.liteMode
          ? backgroundCheckInterval(liteMode: true)
          : const Duration(minutes: 10);
      if (now - last < interval.inMilliseconds) return;
    } catch (_) {}
    await checkForUpdates(silent: true);
  }

  Future<void> toggleConnection() async {
    if (state.connState == VpnConnectionState.connected ||
        state.connState == VpnConnectionState.connecting ||
        state.connState == VpnConnectionState.healing) {
      // Wave 2.7.0: tapping during connecting cancels the attempt;
      // say so in the banner instead of silently dropping to idle
      // (the user could not tell a cancel from a failure).
      await _disconnect(
        noticeFA: state.connState == VpnConnectionState.connecting
            ? 'تلاش اتصال لغو شد.'
            : null,
      );
      return;
    }

    // Wave 2.8.0: claim the attempt synchronously before any await, so
    // a fast double-tap cannot start two connects.
    _ipAutoTested = false;
    final generation = ++_connectGeneration;
    state = state.copyWith(
      connState: VpnConnectionState.connecting,
      errorMessageFA: null,
      fallbackStatusFA: null,
      connectStageFA: null,
      connectingSeconds: 0,
      lastIpTest: null,
      connectedSeconds: 0,
    );
    _publishWidget(VpnConnectionState.connecting, nodeName: '');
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
          _publishWidget(VpnConnectionState.error);
          return;
        }
      }
    }
    if (_disposed) return;
    _startConnectingTimers(generation);
    // While the engine walks feed servers and then the emergency chain
    // (WARP -> Psiphon -> Tor), surface the current stage
    // (`stage_fa`, else `fallback_status_fa`) instead of a static
    // «در حال اتصال».
    _connectProgressTimer?.cancel();
    _connectProgressTimer = Timer.periodic(const Duration(seconds: 2), (
      _,
    ) async {
      if (_disposed || state.connState != VpnConnectionState.connecting) {
        return;
      }
      try {
        final snap = await _bridge.getStatus();
        if (generation == _connectGeneration &&
            state.connState == VpnConnectionState.connecting) {
          state = state.copyWith(
            fallbackStatusFA: fallbackStatusFromSnapshot(snap),
            connectStageFA: connectStageFromSnapshot(snap),
            operatorStatus:
                OperatorStatusModel.fromSnapshot(snap) ?? state.operatorStatus,
          );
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
      _connectProgressTimer?.cancel();
      _connectProgressTimer = null;
      if (generation != _connectGeneration) return;
      if (snap['aborted'] == true) {
        // The engine reports the attempt was aborted (cancelled):
        // land on disconnected with the reason visible, never leave
        // the UI spinning in connecting forever.
        _finishCancelledAttempt();
        return;
      }
      _applySnapshot(snap, connecting: true);
      _startTelemetryPoll();
    } catch (e) {
      _connectProgressTimer?.cancel();
      _connectProgressTimer = null;
      if (generation != _connectGeneration) return;
      if (e is EngineApiException && e.isAborted) {
        _finishCancelledAttempt();
        return;
      }
      // Wave 2.5.0: a connect-call timeout (e.g. the permission dialog
      // outlived the bridge timeout) or a second-connect rejection does
      // not mean the attempt failed — the service may still be
      // connecting. Reconcile by polling the real status instead of
      // flashing a false error over a live attempt.
      if (e is EngineApiException &&
          (e.code == EngineApiException.codeTimeout ||
              e.code == 'connect_in_progress')) {
        state = state.copyWith(connState: VpnConnectionState.connecting);
        await syncStatusFromEngine();
        if (state.connState == VpnConnectionState.connecting) {
          _startConnectingTimers(generation);
          _startTelemetryPoll();
        }
        return;
      }
      _ipAutoTested = false;
      _stopConnectingTimers();
      state = state.copyWith(
        connState: VpnConnectionState.error,
        errorMessageFA: _cleanError(e),
        fallbackStatusFA: null,
        connectStageFA: null,
        connectingSeconds: 0,
        lastIpTest: null,
      );
      _publishWidget(VpnConnectionState.error);
      // Automatic invisible diagnosis after a failed connection: the report is
      // ready when the user opens the diagnostics screen, without hiding the
      // original connection error.
      unawaited(_diagnoseAfterFailure());
    }
  }

  /// Wave 2.5.0 status reconciliation: read the engine's real snapshot
  /// (startup, app resume, or after a connect-call timeout) and adopt
  /// it. A connecting/connected/healing engine starts the telemetry
  /// poll; a disconnected snapshot carrying a persisted Persian error
  /// becomes the visible error state instead of a silent idle screen.
  /// Failures to reach the engine keep the current state (the poll's
  /// own failure counter reports a dead engine during a session).
  Future<void> syncStatusFromEngine() async {
    final generation = _connectGeneration;
    try {
      final snap = await _bridge.getStatus();
      if (generation != _connectGeneration) return;
      _applySnapshot(snap, connecting: true);
      final st = state.connState;
      if (st == VpnConnectionState.connecting ||
          st == VpnConnectionState.connected ||
          st == VpnConnectionState.healing) {
        _startTelemetryPoll();
      }
    } catch (_) {
      // Engine not reachable yet (fresh start): stay as-is.
    }
  }

  Future<void> _diagnoseAfterFailure() async {
    if (state.diagnosticsRunning || state.diagnosticsHealing) return;
    state = state.copyWith(diagnosticsRunning: true);
    try {
      final report = await _bridge.runDiagnostics().timeout(
        const Duration(seconds: 100),
      );
      state = state.copyWith(
        diagnosticsRunning: false,
        diagnosticsReport: report,
      );
    } catch (_) {
      state = state.copyWith(diagnosticsRunning: false);
    }
  }

  Future<void> _disconnect({String? noticeFA}) async {
    _connectGeneration++;
    _stopTelemetryPoll();
    _stopConnectingTimers();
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
      connectingSeconds: 0,
      uploadBps: 0,
      downloadBps: 0,
      // A failed stop outranks the cancel notice; either way the
      // banner explains why the attempt ended.
      errorMessageFA: failure ?? noticeFA,
      fallbackStatusFA: null,
      connectStageFA: null,
    );
    _publishWidget(VpnConnectionState.disconnected, nodeName: '');
  }

  /// Engine-reported abort of the current attempt (same generation):
  /// disconnected, with the cancel reason in the banner.
  void _finishCancelledAttempt() {
    _stopTelemetryPoll();
    _stopConnectingTimers();
    _ipAutoTested = false;
    state = state.copyWith(
      connState: VpnConnectionState.disconnected,
      errorMessageFA: 'تلاش اتصال لغو شد.',
      fallbackStatusFA: null,
      connectStageFA: null,
      connectingSeconds: 0,
      connectedSeconds: 0,
      uploadBps: 0,
      downloadBps: 0,
      lastIpTest: null,
    );
    _publishWidget(VpnConnectionState.disconnected, nodeName: '');
  }

  /// Starts (or keeps) the connecting watchdog + 1-second elapsed
  /// ticker for [generation]. Re-entering while already armed for the
  /// same attempt is a no-op, so snapshot polls never reset the cap.
  void _startConnectingTimers(int generation) {
    if (_disposed) return;
    if (_connectWatchdogTimer?.isActive ?? false) return;
    _connectElapsedTimer?.cancel();
    _connectElapsedTimer = Timer.periodic(const Duration(seconds: 1), (_) {
      if (generation != _connectGeneration ||
          state.connState != VpnConnectionState.connecting) {
        return;
      }
      state = state.copyWith(connectingSeconds: state.connectingSeconds + 1);
    });
    _connectWatchdogTimer = Timer(
      _connectWatchdogDuration,
      () => unawaited(_onConnectWatchdog(generation)),
    );
  }

  void _stopConnectingTimers() {
    _connectWatchdogTimer?.cancel();
    _connectWatchdogTimer = null;
    _connectElapsedTimer?.cancel();
    _connectElapsedTimer = null;
    _connectProgressTimer?.cancel();
    _connectProgressTimer = null;
  }

  /// Wave 2.7.0: an attempt still connecting at the cap has produced
  /// no clear outcome from engine or bridge. Force-stop it, land on
  /// the error state with a Persian reason and a retry path, and run
  /// the same invisible diagnosis as a normal connect failure.
  Future<void> _onConnectWatchdog(int generation) async {
    if (generation != _connectGeneration ||
        state.connState != VpnConnectionState.connecting) {
      return;
    }
    // Invalidate the in-flight connect reply so a late "connected"
    // cannot resurrect an attempt we just force-stopped.
    _connectGeneration++;
    _stopTelemetryPoll();
    _stopConnectingTimers();
    _ipAutoTested = false;
    var message =
        'اتصال بیش از ${_connectWatchdogDuration.inSeconds} ثانیه طول کشید و '
        'نتیجهٔ روشنی از هسته نیامد؛ تلاش به‌صورت اجباری متوقف شد. '
        'دوباره تلاش کنید یا عیب‌یابی را اجرا کنید.';
    state = state.copyWith(
      connState: VpnConnectionState.error,
      errorMessageFA: message,
      fallbackStatusFA: null,
      connectStageFA: null,
      connectingSeconds: 0,
      connectedSeconds: 0,
      uploadBps: 0,
      downloadBps: 0,
      lastIpTest: null,
    );
    _publishWidget(VpnConnectionState.error);
    try {
      await _bridge.disconnect();
    } catch (e) {
      message = '$message قطع اجباری تأیید نشد: ${_cleanError(e)}';
      if (state.connState == VpnConnectionState.error) {
        state = state.copyWith(errorMessageFA: message);
      }
    }
    unawaited(_diagnoseAfterFailure());
  }

  void _stopTelemetryPoll() {
    _pollTimer?.cancel();
    _pollTimer = null;
    _pollFailures = 0;
  }

  void _startTelemetryPoll() {
    if (_disposed) return;
    _stopTelemetryPoll();
    _pollTimer = Timer.periodic(
      telemetryPollInterval(liteMode: state.liteMode),
      (_) => pollOnce(),
    );
  }

  /// One status poll. Exposed for tests. Overlapping polls are skipped (a slow
  /// engine used to pile up one request per second), and repeated failures end
  /// in a clear error instead of a frozen "connected" screen.
  /// Current state, for tests (StateNotifier.state is protected).
  @visibleForTesting
  MlzAppState get current => state;

  @visibleForTesting
  Future<void> pollOnce() async {
    if (_disposed) return;
    if (state.connState == VpnConnectionState.connected) {
      state = state.copyWith(
        connectedSeconds:
            state.connectedSeconds +
            telemetryPollInterval(liteMode: state.liteMode).inSeconds,
      );
    }
    if (_pollInFlight) return;
    _pollInFlight = true;
    final generation = _connectGeneration;
    final wasConnecting =
        state.connState == VpnConnectionState.connecting ||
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
        _stopConnectingTimers();
        state = state.copyWith(
          connState: VpnConnectionState.error,
          uploadBps: 0,
          downloadBps: 0,
          connectStageFA: null,
          connectingSeconds: 0,
          errorMessageFA: 'ارتباط با هستهٔ برنامه قطع شد؛ دوباره وصل شوید.',
        );
        _publishWidget(VpnConnectionState.error);
      }
    } finally {
      _pollInFlight = false;
    }
  }

  void _applySnapshot(Map<String, dynamic> snap, {bool connecting = false}) {
    final previous = state.connState;
    var st = VpnConnectionState.fromWire(snap['state'] as String?);
    final stats = (snap['stats'] as Map<String, dynamic>?) ?? const {};
    final lanRaw = snap['lan'] as Map<String, dynamic>?;
    final ipRaw = snap['last_ip_test'] as Map<String, dynamic>?;
    final rawServerError =
        ((snap['error_message_fa'] as String?)?.trim().isNotEmpty == true
                ? snap['error_message_fa'] as String?
                : snap['last_attempt_fa'] as String?)
            ?.trim();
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
    // Wave 2.7.0: an attempt that ends disconnected with no reason at
    // all used to look like a silent idle app — the user could not
    // tell it had even tried. Name it as a failed attempt. Only a
    // real connecting/healing -> disconnected transition counts, so a
    // startup sync of an idle engine stays quiet.
    final silentAttemptEnd =
        (previous == VpnConnectionState.connecting ||
            previous == VpnConnectionState.healing) &&
        st == VpnConnectionState.disconnected &&
        (serverError == null || serverError.isEmpty);
    if (silentAttemptEnd) {
      st = VpnConnectionState.error;
    }
    final keepError =
        st == VpnConnectionState.error &&
        (serverError == null || serverError.isEmpty) &&
        !silentAttemptEnd;
    // An error state must always carry a visible Persian reason.
    final lastStage =
        connectStageFromSnapshot(snap) ??
        fallbackStatusFromSnapshot(snap) ??
        state.connectStageFA ??
        state.fallbackStatusFA;
    final effectiveError = silentAttemptEnd
        ? 'اتصال در مرحلهٔ «${lastStage ?? 'نامشخص'}» پایان یافت و هسته '
              'دلیل دقیق‌تری نفرستاد؛ گزارش عیب‌یابی همین مرحله را ثبت '
              'می‌کند. دوباره تلاش کنید.'
        : keepError
        ? (state.errorMessageFA ??
              'اتصال در مرحلهٔ «${lastStage ?? 'نامشخص'}» برقرار نشد و '
                  'هسته دلیل دقیق‌تری نفرستاد؛ عیب‌یابی را اجرا کنید.')
        : (serverError == null || serverError.isEmpty ? null : serverError);

    final countries = CountryChoice.listFromStatus(snap['countries']);
    // Wave 2.3.0: snapshots always carry the 7-day usage summary. It
    // may replace the shown summary only when it covers the selected
    // range; otherwise the selected range stays and just its live
    // counters refresh, so the 30-day chart never silently shrinks.
    final snapUsage = UsageSummary.fromSnapshot(snap['usage']);
    UsageSummary? nextUsage = state.usage;
    var nextUsageDays = state.usageDays;
    if (snapUsage != null) {
      if (snapshotUsageMatchesRange(
        selectedDays: state.usageDays,
        snapshotDays: snapUsage.days.length,
      )) {
        nextUsage = snapUsage;
      } else if (state.usage != null) {
        nextUsage = state.usage!.withLiveCounters(snapUsage);
      } else {
        // Nothing shown yet: show what the engine sent and label the
        // range as what it really is.
        nextUsage = snapUsage;
        nextUsageDays = normalizeUsageDays(snapUsage.days.length);
      }
    }
    state = state.copyWith(
      usageDays: nextUsageDays,
      lastProbeUnix:
          (snap['last_probe_unix'] as num?)?.toInt() ?? state.lastProbeUnix,
      countries: countries,
      country: countries == null ? null : _refreshSelected(countries),
      coreVersions:
          CoreVersionInfo.listFromSnapshot(snap['core_versions']).isEmpty
          ? state.coreVersions
          : CoreVersionInfo.listFromSnapshot(snap['core_versions']),
      connState: st,
      realDelayMs:
          (stats['real_delay_ms'] as num?)?.toInt() ?? state.realDelayMs,
      uploadBps: (stats['upload_bps'] as num?)?.toInt() ?? 0,
      downloadBps: (stats['download_bps'] as num?)?.toInt() ?? 0,
      uploadTotalBytes:
          (stats['upload_total_bytes'] as num?)?.toInt() ??
          state.uploadTotalBytes,
      downloadTotalBytes:
          (stats['download_total_bytes'] as num?)?.toInt() ??
          state.downloadTotalBytes,
      lanShare: lanRaw != null
          ? LanShareModel.fromJson(lanRaw)
          : state.lanShare,
      lastIpTest: ipRaw != null
          ? IpTestResultModel.fromJson(ipRaw)
          : state.lastIpTest,
      errorMessageFA: effectiveError,
      fallbackStatusFA:
          st == VpnConnectionState.connected ||
              st == VpnConnectionState.connecting
          ? fallbackStatusFromSnapshot(snap)
          : null,
      connectStageFA:
          st == VpnConnectionState.connecting || st == VpnConnectionState.error
          ? (connectStageFromSnapshot(snap) ?? lastStage)
          : null,
      connectingSeconds: st == VpnConnectionState.connecting
          ? (previous == VpnConnectionState.connecting
                ? state.connectingSeconds
                : 0)
          : 0,
      protocolStatusFA: protocolStatusFromSnapshot(snap),
      multipath: snap['multipath'] == true,
      feedStale: snap['feed_stale'] == true,
      feedAgeSeconds: (snap['feed_age_seconds'] as num?)?.toInt() ?? 0,
      feedUrgent: snap['feed_urgent'] == true,
      feedNextRetrySeconds:
          (snap['feed_next_retry_seconds'] as num?)?.toInt() ?? 0,
      feedSource: (snap['feed_source'] as String?)?.trim(),
      secondaryNodeName: (snap['secondary_node_name'] as String?)?.trim(),
      personalServers: snap['personal_servers'] == null
          ? null
          : PersonalServer.listFromJson(snap['personal_servers']),
      activePersonal: snap['active_personal'] == true,
      dedicatedCount: (snap['dedicated_count'] as num?)?.toInt() ?? 0,
      activeDedicated: snap['active_dedicated'] == true,
      usage: nextUsage,
      // Null (older engine / disconnected stub) keeps the previous
      // operator profile instead of wiping it.
      operatorStatus:
          OperatorStatusModel.fromSnapshot(snap) ?? state.operatorStatus,
      // Wave 2.4.0: only a snapshot that actually carries the keys may
      // move these; an older engine keeps the previous values.
      anonymousMode: snap['anonymous_mode'] is bool
          ? snap['anonymous_mode'] as bool
          : state.anonymousMode,
      shutdownPlanFA: snap.containsKey('shutdown_plan_fa')
          ? _nonEmptyOrNull(snap['shutdown_plan_fa'])
          : state.shutdownPlanFA,
      activeNodeName:
          (snap['active_node_name'] as String?)?.trim() ?? state.activeNodeName,
      // Competitor-gap wave: only a snapshot carrying the keys may
      // move these; an older engine keeps the previous values.
      blockAds: snap['block_ads'] is bool
          ? snap['block_ads'] as bool
          : state.blockAds,
      multihop: snap['multihop'] is bool
          ? snap['multihop'] as bool
          : state.multihop,
      multihopActive: snap['multihop_active'] == true,
      multihopExitNodeName: _nonEmptyOrNull(snap['multihop_exit_node_name']),
      multihopStatusFA: snap.containsKey('multihop_status_fa')
          ? _nonEmptyOrNull(snap['multihop_status_fa'])
          : state.multihopStatusFA,
    );
    // Wave 2.7.0: arm the connecting watchdog/elapsed ticker for an
    // adopted attempt (tile/boot/reopen) and disarm on every exit
    // from connecting, whatever path produced the snapshot.
    if (st == VpnConnectionState.connecting) {
      _startConnectingTimers(_connectGeneration);
    } else {
      _stopConnectingTimers();
    }
    // Wave 2.3.0: forward every snapshot transition (healing, engine
    // error/disconnected mid-session, server change) to widget/tile.
    final activeNode = (snap['active_node_name'] as String?)?.trim();
    _publishWidget(
      st,
      nodeName: (activeNode != null && activeNode.isNotEmpty)
          ? activeNode
          : (st == VpnConnectionState.disconnected ? '' : null),
    );
    if (st == VpnConnectionState.connected) {
      _startIpRefresh();
    } else {
      _stopIpRefresh();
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
      final operator = OperatorStatusModel.fromSnapshot(snap);
      if (rows != null || operator != null) {
        state = state.copyWith(
          countries: rows,
          country: rows == null ? null : _refreshSelected(rows),
          operatorStatus: operator ?? state.operatorStatus,
        );
      }
    } catch (_) {}
  }

  /// Wave 3.0.1: exit IP on home refreshes every few seconds while
  /// connected (15s in lite mode). Silent: a failed refresh keeps the
  /// last real IP and never raises a banner or overlaps a running test.
  void _startIpRefresh() {
    if (_disposed) return;
    if (_ipRefreshTimer?.isActive ?? false) return;
    if (!_ipAutoTested && !state.ipTesting) {
      _ipAutoTested = true;
      unawaited(testIpRectangle(silent: true));
    }
    _ipRefreshTimer = Timer.periodic(
      state.liteMode ? ipRefreshIntervalLite : ipRefreshInterval,
      (_) {
        if (state.connState == VpnConnectionState.connected &&
            !state.ipTesting) {
          unawaited(testIpRectangle(silent: true));
        }
      },
    );
  }

  void _stopIpRefresh() {
    _ipRefreshTimer?.cancel();
    _ipRefreshTimer = null;
  }

  /// Triggered when the user clicks on the IP display rectangle.
  Future<void> testIpRectangle({bool silent = false}) async {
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
        errorMessageFA: silent
            ? state.errorMessageFA
            : e is TimeoutException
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

  /// Wave 2.6.0: explicit consent for anonymous aggregate health
  /// reports. The receiver is adapter-ready (no SHAH server yet), so
  /// even with consent nothing leaves the phone until it exists.
  Future<void> setHealthReportOptIn(bool enabled) async {
    state = state.copyWith(healthReportOptIn: enabled);
    final prefs = await SharedPreferences.getInstance();
    await prefs.setBool('health_report_opt_in', enabled);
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
    // Lite mode includes battery saver; turning battery saver off
    // therefore turns lite off too, so the two never contradict.
    final liteOff = !enabled && state.liteMode;
    state = state.copyWith(
      batterySaver: enabled,
      liteMode: liteOff ? false : state.liteMode,
    );
    final prefs = await SharedPreferences.getInstance();
    await prefs.setBool('battery_saver', enabled);
    if (liteOff) {
      await prefs.setBool('lite_mode', false);
      if (_pollTimer != null) _startTelemetryPoll();
    }
  }

  /// Wave 2.4.0 lite mode for weak phones. Turning it on also turns
  /// battery saver on (lite is the stronger setting); turning it off
  /// leaves battery saver as it is.
  Future<void> setLiteMode(bool enabled) async {
    state = state.copyWith(
      liteMode: enabled,
      batterySaver: enabled ? true : state.batterySaver,
    );
    final prefs = await SharedPreferences.getInstance();
    await prefs.setBool('lite_mode', enabled);
    if (enabled) await prefs.setBool('battery_saver', true);
    if (_pollTimer != null) _startTelemetryPoll();
  }

  /// Wave 2.4.0 full anonymous mode. The switch only moves when the
  /// engine confirms the applied state; a failure keeps the previous
  /// state and explains itself in Persian. Nothing is faked locally.
  Future<void> setAnonymousMode(bool enabled) async {
    if (state.anonymousBusy) return;
    final bridge = _bridge;
    if (bridge is! Wave240Bridge) {
      state = state.copyWith(
        anonymousErrorFA: 'حالت ناشناس کامل در این نسخه در دسترس نیست.',
      );
      return;
    }
    state = state.copyWith(anonymousBusy: true, anonymousErrorFA: null);
    try {
      final applied = await (bridge as Wave240Bridge)
          .setAnonymousMode(enabled)
          .timeout(const Duration(seconds: 30));
      state = state.copyWith(anonymousBusy: false, anonymousMode: applied);
      final prefs = await SharedPreferences.getInstance();
      await prefs.setBool('anonymous_mode', applied);
    } catch (e) {
      state = state.copyWith(
        anonymousBusy: false,
        anonymousErrorFA:
            'تغییر حالت ناشناس به هسته نرسید و وضعیت قبلی ماند: ${_cleanError(e)}',
      );
    }
  }

  /// Competitor-gap wave ad/malware block. The switch only moves when
  /// the engine confirms the applied state (next connect); a failure
  /// keeps the previous state and explains itself in Persian.
  Future<void> setBlockAds(bool enabled) async {
    if (state.blockAdsBusy) return;
    final bridge = _bridge;
    if (bridge is! GapsBridge) {
      state = state.copyWith(
        blockAdsErrorFA: 'مسدودکننده تبلیغ در این نسخه در دسترس نیست.',
      );
      return;
    }
    state = state.copyWith(blockAdsBusy: true, blockAdsErrorFA: null);
    try {
      final applied = await (bridge as GapsBridge)
          .setBlockAds(enabled)
          .timeout(const Duration(seconds: 30));
      state = state.copyWith(blockAdsBusy: false, blockAds: applied);
      final prefs = await SharedPreferences.getInstance();
      await prefs.setBool('block_ads', applied);
    } catch (e) {
      state = state.copyWith(
        blockAdsBusy: false,
        blockAdsErrorFA:
            'تغییر مسدودکننده تبلیغ به هسته نرسید و وضعیت قبلی ماند: ${_cleanError(e)}',
      );
    }
  }

  /// Competitor-gap wave multihop (two servers in a row). Same
  /// confirm-then-move rule as [setBlockAds]; applies next connect.
  Future<void> setMultihop(bool enabled) async {
    if (state.multihopBusy) return;
    final bridge = _bridge;
    if (bridge is! GapsBridge) {
      state = state.copyWith(
        multihopErrorFA: 'چندپرشی در این نسخه در دسترس نیست.',
      );
      return;
    }
    state = state.copyWith(multihopBusy: true, multihopErrorFA: null);
    try {
      final applied = await (bridge as GapsBridge)
          .setMultihop(enabled)
          .timeout(const Duration(seconds: 30));
      state = state.copyWith(multihopBusy: false, multihop: applied);
      final prefs = await SharedPreferences.getInstance();
      await prefs.setBool('multihop', applied);
    } catch (e) {
      state = state.copyWith(
        multihopBusy: false,
        multihopErrorFA:
            'تغییر چندپرشی به هسته نرسید و وضعیت قبلی ماند: ${_cleanError(e)}',
      );
    }
  }

  /// Wave 2.4.0 DNS/IP leak check, exactly as the engine measures it.
  Future<void> runLeakCheck() async {
    if (state.leakCheckRunning) return;
    final bridge = _bridge;
    if (bridge is! Wave240Bridge) {
      state = state.copyWith(
        leakCheckErrorFA: 'بررسی نشت در این نسخه در دسترس نیست.',
      );
      return;
    }
    state = state.copyWith(leakCheckRunning: true, leakCheckErrorFA: null);
    try {
      final result = await (bridge as Wave240Bridge).leakCheck().timeout(
        const Duration(seconds: 90),
      );
      state = state.copyWith(
        leakCheckRunning: false,
        leakCheckResult: result,
        leakCheckErrorFA: result.errorFA.isEmpty ? null : result.errorFA,
      );
    } catch (e) {
      state = state.copyWith(
        leakCheckRunning: false,
        leakCheckErrorFA: e is TimeoutException
            ? 'بررسی نشت بیش از حد طول کشید؛ دوباره تلاش کنید.'
            : 'بررسی نشت ناموفق بود: ${_cleanError(e)}',
      );
    }
  }

  /// Wave 2.4.0 kill-switch self-test, exactly as the engine reports.
  Future<void> runKillSwitchSelfTest() async {
    if (state.killSwitchSelfTestRunning) return;
    final bridge = _bridge;
    if (bridge is! Wave240Bridge) {
      state = state.copyWith(
        killSwitchSelfTestErrorFA:
            'خودآزمایی کلید قطع در این نسخه در دسترس نیست.',
      );
      return;
    }
    state = state.copyWith(
      killSwitchSelfTestRunning: true,
      killSwitchSelfTestErrorFA: null,
    );
    try {
      final result = await (bridge as Wave240Bridge)
          .killSwitchSelfTest()
          .timeout(const Duration(seconds: 60));
      state = state.copyWith(
        killSwitchSelfTestRunning: false,
        killSwitchSelfTestResult: result,
      );
    } catch (e) {
      state = state.copyWith(
        killSwitchSelfTestRunning: false,
        killSwitchSelfTestErrorFA: e is TimeoutException
            ? 'خودآزمایی کلید قطع بیش از حد طول کشید؛ دوباره تلاش کنید.'
            : 'خودآزمایی کلید قطع ناموفق بود: ${_cleanError(e)}',
      );
    }
  }

  /// Wave 2.4.0 announcements: try the public repo, fall back to the
  /// bundled list and label it. Throttled (6 h, 24 h in lite mode)
  /// unless [force]; a failed fetch never invents an announcement.
  Future<void> refreshAnnouncements({bool force = false}) async {
    if (state.announcementRefreshing) return;
    final prefs = await SharedPreferences.getInstance();
    if (!force) {
      final last = prefs.getInt('last_announcement_check_ms') ?? 0;
      final now = DateTime.now().millisecondsSinceEpoch;
      if (now - last <
          backgroundCheckInterval(liteMode: state.liteMode).inMilliseconds) {
        return;
      }
    }
    state = state.copyWith(announcementRefreshing: true);
    List<Announcement>? remote;
    try {
      remote = await _announcementFetcher();
    } catch (_) {
      remote = null;
    }
    await prefs.setInt(
      'last_announcement_check_ms',
      DateTime.now().millisecondsSinceEpoch,
    );
    if (remote != null && remote.isNotEmpty) {
      state = state.copyWith(
        announcements: remote,
        announcementSource: AnnouncementSource.remote,
        announcementFetchFailed: false,
        announcementRefreshing: false,
      );
    } else {
      state = state.copyWith(
        announcementFetchFailed: true,
        announcementRefreshing: false,
      );
    }
  }

  Future<void> dismissAnnouncement(String id) async {
    state = state.copyWith(dismissedAnnouncementId: id);
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString('dismissed_announcement_id', id);
  }

  /// Wave 2.4.0: hide this better-server suggestion for the cooldown.
  Future<void> dismissBetterServer(BetterServerSuggestion suggestion) async {
    final nowUnix = DateTime.now().millisecondsSinceEpoch ~/ 1000;
    state = state.copyWith(
      betterServerDismissedKey: suggestion.key,
      betterServerDismissedAtUnix: nowUnix,
    );
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString('better_server_dismissed_key', suggestion.key);
    await prefs.setInt('better_server_dismissed_at_unix', nowUnix);
  }

  /// Wave 2.4.0: switch to the suggested country (reconnects through
  /// the normal path, exactly like picking the country by hand).
  Future<void> switchToBetterServer(BetterServerSuggestion suggestion) =>
      selectCountry(suggestion.country);

  /// Wave 2.4.0 settings backup export: settings only, no personal
  /// server credential, no token, no app-lock flag.
  String exportSettingsBackup() {
    return SettingsBackup(
      theme: state.themeMode.name,
      language: state.language.code,
      tunnelMode: state.tunnelMode.wireValue,
      engineMode: state.engineMode.wireValue,
      countryCode: state.country.code,
      batterySaver: state.batterySaver,
      killSwitch: state.killSwitch,
      autoConnectOnBoot: state.autoConnectOnBoot,
      autoReconnect: state.autoReconnect,
      anonymousMode: state.anonymousMode,
      liteMode: state.liteMode,
      splitTunnel: state.splitTunnel,
    ).encode();
  }

  /// Wave 2.4.0 settings backup import. Returns a Persian error or
  /// null. Validation is all-or-nothing: a bad file changes nothing.
  /// Country/engine-mode apply on the next connect (no silent
  /// reconnect); anonymous mode is pushed to the engine first and a
  /// failure there aborts the whole import.
  Future<String?> importSettingsBackup(String raw) async {
    final (backup, error) = SettingsBackup.decode(raw);
    if (backup == null) return error;
    if (backup.anonymousMode != state.anonymousMode) {
      await setAnonymousMode(backup.anonymousMode);
      if (state.anonymousMode != backup.anonymousMode) {
        return state.anonymousErrorFA ??
            'حالت ناشناس پشتیبان به هسته نرسید؛ هیچ تنظیم دیگری هم عوض نشد.';
      }
    }
    final theme = ThemeMode.values.firstWhere((t) => t.name == backup.theme);
    final tunnel = TunnelModeOption.values.firstWhere(
      (t) => t.wireValue == backup.tunnelMode,
    );
    final engine = EngineModeOption.values.firstWhere(
      (m) => m.wireValue == backup.engineMode,
    );
    CountryChoice country = CountryChoice.auto;
    if (backup.countryCode != CountryChoice.autoCode) {
      country = state.countries.firstWhere(
        (c) => c.code == backup.countryCode,
        orElse: () => CountryChoice(
          code: backup.countryCode,
          nameFA: backup.countryCode,
          flag: '',
        ),
      );
    }
    state = state.copyWith(
      themeMode: theme,
      language: AppLanguage.fromCode(backup.language),
      tunnelMode: tunnel,
      engineMode: engine,
      country: country,
      batterySaver: backup.liteMode ? true : backup.batterySaver,
      killSwitch: backup.killSwitch,
      autoConnectOnBoot: backup.autoConnectOnBoot,
      autoReconnect: backup.autoReconnect,
      liteMode: backup.liteMode,
      splitTunnel: backup.splitTunnel,
    );
    final prefs = await SharedPreferences.getInstance();
    await prefs.setInt('theme_mode', theme.index);
    await prefs.setString('app_language', backup.language);
    await prefs.setInt('tunnel_mode', tunnel.index);
    await prefs.setBool(
      'battery_saver',
      backup.liteMode ? true : backup.batterySaver,
    );
    await prefs.setBool('kill_switch', backup.killSwitch);
    await prefs.setBool('auto_connect_boot', backup.autoConnectOnBoot);
    await prefs.setBool('auto_reconnect_network', backup.autoReconnect);
    await prefs.setBool('lite_mode', backup.liteMode);
    await prefs.setString(
      'split_tunnel_json',
      jsonEncode(backup.splitTunnel.toJson()),
    );
    final bridge = _bridge;
    if (bridge is AutoConnectBridge) {
      unawaited(
        (bridge as AutoConnectBridge).setAutoConnectOnBoot(
          backup.autoConnectOnBoot,
        ),
      );
      unawaited(
        (bridge as AutoConnectBridge).setAutoReconnect(backup.autoReconnect),
      );
    }
    if (bridge is UserFeaturesBridge) {
      try {
        await (bridge as UserFeaturesBridge).setSplitTunnel(backup.splitTunnel);
      } catch (e) {
        return 'تنظیمات برگردانده شد، ولی تقسیم تونل به هسته نرسید: ${_cleanError(e)}';
      }
    }
    if (_pollTimer != null) _startTelemetryPoll();
    return null;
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
        errorMessageFA: 'اتصال در زمان مورد انتظار برقرار نشد؛ چند لحظه بعد دوباره تلاش کنید.',
      );
      _publishWidget(VpnConnectionState.error);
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
    state = state.copyWith(diagnosticsRunning: true, diagnosticsHealing: false);
    try {
      final report = await _bridge.runDiagnostics().timeout(
        const Duration(seconds: 100),
      );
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

  /// Pulls a fresh status snapshot (operator profile, countries) when a
  /// screen that shows them opens. Failures keep the previous values.
  Future<void> refreshEngineStatus() => _refreshStatusSnapshot();

  /// Wave 2.2.0 real speed test through the tunnel. Refuses honestly
  /// while disconnected: measuring the direct line and calling it the
  /// VPN speed would be a lie. Partial results (some metrics not
  /// measured) are stored as-is; the model labels them honestly.
  Future<void> runSpeedTest() async {
    if (state.speedTestRunning) return;
    if (state.connState != VpnConnectionState.connected) {
      state = state.copyWith(
        speedTestErrorFA: 'تست سرعت از مسیر تونل انجام می‌شود؛ اول وصل شوید، بعد تست را اجرا کنید.',
      );
      return;
    }
    final bridge = _bridge;
    if (bridge is! SpeedTestBridge) {
      state = state.copyWith(
        speedTestErrorFA: 'تست سرعت در این نسخه در دسترس نیست.',
      );
      return;
    }
    state = state.copyWith(speedTestRunning: true, speedTestErrorFA: null);
    try {
      final result = await (bridge as SpeedTestBridge).runSpeedTest().timeout(
        const Duration(seconds: 100),
      );
      state = state.copyWith(
        speedTestRunning: false,
        speedTestResult: result,
        speedTestErrorFA: result.ok
            ? null
            : (result.errorFA.isNotEmpty
                  ? result.errorFA
                  : 'تست سرعت کامل نشد؛ دوباره تلاش کنید.'),
      );
    } catch (e) {
      state = state.copyWith(
        speedTestRunning: false,
        speedTestErrorFA: e is TimeoutException
            ? 'تست سرعت بیش از حد طول کشید؛ دوباره تلاش کنید.'
            : 'تست سرعت ناموفق بود: ${_cleanError(e)}',
      );
    }
  }

  Future<void> toggleLanSharing({
    required bool enabled,
    required bool usePin,
  }) async {
    if (state.lanBusy) return;
    state = state.copyWith(lanBusy: true, errorMessageFA: null);
    try {
      final info = await _bridge.toggleLanShare(
        enabled: enabled,
        usePin: usePin,
      );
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
      state = state.copyWith(updateChecking: false, availableUpdate: info);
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
      'split_tunnel_json',
      jsonEncode(state.splitTunnel.toJson()),
    );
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
    final (next, error) = state.splitTunnel.addApp(
      app,
      android: Platform.isAndroid,
    );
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
    // Competitor-gap switches read back from the engine (source of
    // truth) whenever settings opens, independent of user features.
    final gaps = _bridge;
    if (gaps is GapsBridge) {
      try {
        final blockAds = await (gaps as GapsBridge).getBlockAds();
        final multihop = await (gaps as GapsBridge).getMultihop();
        state = state.copyWith(blockAds: blockAds, multihop: multihop);
      } catch (_) {}
    }
    final bridge = _bridge;
    if (bridge is! UserFeaturesBridge) return;
    final uf = bridge as UserFeaturesBridge;
    try {
      final servers = await uf.listPersonalServers();
      state = state.copyWith(personalServers: servers);
    } catch (_) {}
    try {
      final usage = await uf.usageSummary(days: state.usageDays);
      if (usage != null && usage.days.length == state.usageDays) {
        state = state.copyWith(usage: usage);
      } else if (usage != null && state.usage == null) {
        state = state.copyWith(
          usage: usage,
          usageDays: normalizeUsageDays(usage.days.length),
        );
      }
    } catch (_) {}
  }

  /// Wave 2.3.0: switch the usage chart between 7 and 30 days. The
  /// selector only moves when the engine really returned that many
  /// days; on failure the previous range stays on screen and says so,
  /// instead of relabelling 7 days of data as 30.
  Future<void> setUsageDays(int days) async {
    final wanted = normalizeUsageDays(days);
    if (wanted == state.usageDays && state.usage != null) return;
    final bridge = _bridge;
    if (bridge is! UserFeaturesBridge) {
      state = state.copyWith(
        usageRangeErrorFA: 'آمار مصرف در این نسخه در دسترس نیست؛ همان بازهٔ قبلی نمایش داده می‌شود.',
      );
      return;
    }
    state = state.copyWith(usageRangeLoading: true, usageRangeErrorFA: null);
    try {
      final usage = await (bridge as UserFeaturesBridge).usageSummary(
        days: wanted,
      );
      if (usage == null || usage.days.length != wanted) {
        state = state.copyWith(
          usageRangeLoading: false,
          usageRangeErrorFA:
              'موتور بازهٔ $wanted روزه را برنگرداند؛ همان دادهٔ ${state.usageDays} روزهٔ قبلی نمایش داده می‌شود و عددی ساخته نشده است.',
        );
        return;
      }
      state = state.copyWith(
        usage: usage,
        usageDays: wanted,
        usageRangeLoading: false,
        usageRangeErrorFA: null,
      );
    } catch (_) {
      state = state.copyWith(
        usageRangeLoading: false,
        usageRangeErrorFA:
            'خواندن آمار $wanted روزه ممکن نشد؛ همان دادهٔ ${state.usageDays} روزهٔ قبلی نمایش داده می‌شود.',
      );
    }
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
      final servers = await (bridge as UserFeaturesBridge).addPersonalServer(
        name: name,
        kind: kind,
        secret: secret,
      );
      state = state.copyWith(personalBusy: false, personalServers: servers);
      return true;
    } catch (e) {
      state = state.copyWith(
        personalBusy: false,
        errorMessageFA: _cleanError(e),
      );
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
      final servers = await (bridge as UserFeaturesBridge).updatePersonalServer(
        id: id,
        name: name,
        kind: kind,
        secret: secret,
      );
      state = state.copyWith(personalBusy: false, personalServers: servers);
      return true;
    } catch (e) {
      state = state.copyWith(
        personalBusy: false,
        errorMessageFA: _cleanError(e),
      );
      return false;
    }
  }

  Future<void> deletePersonalServer(String id) async {
    final bridge = _bridge;
    if (bridge is! UserFeaturesBridge || state.personalBusy) return;
    state = state.copyWith(personalBusy: true, errorMessageFA: null);
    try {
      final servers = await (bridge as UserFeaturesBridge).deletePersonalServer(
        id,
      );
      state = state.copyWith(personalBusy: false, personalServers: servers);
    } catch (e) {
      state = state.copyWith(
        personalBusy: false,
        errorMessageFA: _cleanError(e),
      );
    }
  }

  Future<void> testPersonalServers() async {
    final bridge = _bridge;
    if (bridge is! UserFeaturesBridge || state.personalBusy) return;
    state = state.copyWith(personalBusy: true, errorMessageFA: null);
    try {
      final results = await (bridge as UserFeaturesBridge)
          .testPersonalServers();
      state = state.copyWith(personalBusy: false, personalTestResults: results);
    } catch (e) {
      state = state.copyWith(
        personalBusy: false,
        errorMessageFA: _cleanError(e),
      );
    }
  }

  /// One-tap user profile (gaming/streaming/banking/anti-filter):
  /// selects the engine mode and reconnects when already connected,
  /// exactly like the mode picker.
  Future<void> selectUserProfile(EngineModeOption mode) =>
      selectEngineMode(mode);

  /// Idempotent: Riverpod teardown, widget disposal and test
  /// addTearDown can all reach here, and a second call must be a
  /// no-op instead of StateNotifier's "used after dispose" StateError.
  /// Every timer is cancelled and nulled, the bridge is disposed
  /// exactly once, and super.dispose runs even if the bridge throws.
  @override
  void dispose() {
    if (_disposed) return;
    _lastState = super.state;
    _disposed = true;
    _connectGeneration++;
    _pollTimer?.cancel();
    _pollTimer = null;
    _stopIpRefresh();
    _stopConnectingTimers();
    try {
      // Best-effort: a bridge shutdown error must not crash teardown
      // or surface as an unhandled async error after disposal.
      unawaited(() async {
        try {
          await _bridge.dispose();
        } catch (_) {}
      }());
    } finally {
      super.dispose();
    }
  }
}

/// Extracts the engine's Persian fallback status (`fallback_status_fa`).
String? fallbackStatusFromSnapshot(Map<String, dynamic> snap) {
  final raw = (snap['fallback_status_fa'] as String?)?.trim();
  return (raw == null || raw.isEmpty) ? null : raw;
}

/// Wave 2.7.0 connect progress text: the engine's current stage
/// (`stage_fa`) when reported, otherwise the emergency-fallback
/// status (`fallback_status_fa`). Null when the engine reports
/// neither (older core), so the UI falls back to its generic line
/// plus the elapsed timer.
String? connectStageFromSnapshot(Map<String, dynamic> snap) {
  final stage = (snap['stage_fa'] as String?)?.trim();
  if (stage != null && stage.isNotEmpty) return stage;
  return fallbackStatusFromSnapshot(snap);
}

/// Elapsed label for a connecting attempt («۱۲ ثانیه» style with
/// Latin digits, matching the connected timer): seconds under a
/// minute, then m:ss so the ticking stays visible.
String formatConnectingElapsedFA(int seconds) {
  if (seconds < 60) return '$seconds ثانیه';
  final m = seconds ~/ 60;
  final s = (seconds % 60).toString().padLeft(2, '0');
  return '$m:$s دقیقه';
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

String? _nonEmptyOrNull(Object? raw) {
  final text = raw is String ? raw.trim() : '';
  return text.isEmpty ? null : text;
}
