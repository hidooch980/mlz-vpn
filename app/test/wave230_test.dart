import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:mlz_vpn/models/user_features.dart';
import 'package:mlz_vpn/models/vpn_models.dart';
import 'package:mlz_vpn/services/engine_bridge.dart';
import 'package:mlz_vpn/services/widget_state.dart';
import 'package:mlz_vpn/state/vpn_controller.dart';
import 'package:mlz_vpn/theme/mlz_theme.dart';
import 'package:mlz_vpn/widgets/user_features_cards.dart';
import 'package:shared_preferences/shared_preferences.dart';

UsageSummary _summary(int days, {int currentDownload = 0}) => UsageSummary(
      days: [
        for (var i = 0; i < days; i++)
          UsageDay(
            date: '2026-12-${(i + 1).toString().padLeft(2, '0')}',
            // Day 0 has no data: it must stay an honest zero.
            downloadBytes: i == 0 ? 0 : 1000 * i,
            uploadBytes: i == 0 ? 0 : 100 * i,
            sessions: i == 0 ? 0 : 1,
            hasData: i != 0,
          ),
      ],
      totalSessions: days - 1,
      currentDownloadBytes: currentDownload,
    );

class _Bridge implements EngineBridge, UserFeaturesBridge, WidgetStateBridge {
  final List<(String, String?)> published = [];
  Map<String, dynamic> status = {'state': 'disconnected'};

  /// ok | short (always 7 days) | throw
  String usageMode = 'ok';
  final List<int> usageRequests = [];

  @override
  Future<void> publishWidgetState(String wireState, {String? nodeName}) async {
    published.add((wireState, nodeName));
  }

  @override
  Future<UsageSummary?> usageSummary({int days = 7}) async {
    usageRequests.add(days);
    switch (usageMode) {
      case 'throw':
        throw StateError('engine gone');
      case 'short':
        return _summary(7);
      default:
        return _summary(days);
    }
  }

  @override
  Future<Map<String, dynamic>> connect({
    required TunnelModeOption tunnelMode,
    required EngineModeOption engineMode,
    required CountryChoice country,
    required bool batterySaver,
    required bool killSwitch,
  }) async =>
      {'state': 'connected', 'active_node_name': 'DE-1'};

  @override
  Future<Map<String, dynamic>> getStatus() async => status;

  @override
  Future<Map<String, dynamic>> disconnect() async => {'state': 'disconnected'};

  @override
  dynamic noSuchMethod(Invocation invocation) => Future<void>.value();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() => SharedPreferences.setMockInitialValues({}));

  group('wave 2.3.0 widget/tile state resolution', () {
    test('wire names round-trip, unknown is disconnected', () {
      for (final state in VpnConnectionState.values) {
        expect(widgetStateFromWire(widgetWireState(state)), state);
      }
      expect(widgetStateFromWire('bogus'), VpnConnectionState.disconnected);
      expect(widgetStateFromWire(null), VpnConnectionState.disconnected);
    });

    test('killed service never leaves a stale protected claim', () {
      for (final stored in [
        VpnConnectionState.connected,
        VpnConnectionState.connecting,
        VpnConnectionState.healing,
      ]) {
        expect(
          resolveWidgetState(
              stored: stored, serviceRunning: false, serviceStarting: false),
          VpnConnectionState.disconnected,
          reason: '$stored',
        );
      }
      // A stored error is the honest last outcome and stays visible.
      expect(
        resolveWidgetState(
            stored: VpnConnectionState.error,
            serviceRunning: false,
            serviceStarting: false),
        VpnConnectionState.error,
      );
    });

    test('running service trusts healing/error/disconnected from engine', () {
      for (final stored in [
        VpnConnectionState.healing,
        VpnConnectionState.error,
        VpnConnectionState.disconnected,
        VpnConnectionState.connected,
      ]) {
        expect(
          resolveWidgetState(
              stored: stored, serviceRunning: true, serviceStarting: false),
          stored,
          reason: '$stored',
        );
      }
      // Brief race: isRunning set, connected publish not landed yet.
      expect(
        resolveWidgetState(
            stored: VpnConnectionState.connecting,
            serviceRunning: true,
            serviceStarting: false),
        VpnConnectionState.connected,
      );
      expect(
        resolveWidgetState(
            stored: VpnConnectionState.connected,
            serviceRunning: false,
            serviceStarting: true),
        VpnConnectionState.connecting,
      );
    });

    test('server name stays while connected/healing only', () {
      expect(widgetNodeLabelFA(VpnConnectionState.connected, 'DE-1'), 'DE-1');
      expect(widgetNodeLabelFA(VpnConnectionState.healing, 'DE-1'), 'DE-1');
      expect(widgetNodeLabelFA(VpnConnectionState.disconnected, 'DE-1'),
          'MLZ VPN');
      expect(widgetNodeLabelFA(VpnConnectionState.error, 'DE-1'), 'MLZ VPN');
      expect(widgetNodeLabelFA(VpnConnectionState.connected, '  '), 'MLZ VPN');
      expect(notificationTextFA(VpnConnectionState.healing, nodeName: 'DE-1'),
          contains('DE-1'));
    });

    test('publish dedupe: transitions and node changes only', () {
      expect(
        shouldPublishWidgetState(
            previousState: null,
            previousNode: null,
            nextState: VpnConnectionState.disconnected,
            nextNode: ''),
        isTrue,
      );
      expect(
        shouldPublishWidgetState(
            previousState: VpnConnectionState.connected,
            previousNode: 'DE-1',
            nextState: VpnConnectionState.connected,
            nextNode: 'DE-1'),
        isFalse,
      );
      expect(
        shouldPublishWidgetState(
            previousState: VpnConnectionState.connected,
            previousNode: 'DE-1',
            nextState: VpnConnectionState.connected,
            nextNode: 'NL-2'),
        isTrue,
      );
      // Null node = keep stored name, not a change by itself.
      expect(
        shouldPublishWidgetState(
            previousState: VpnConnectionState.healing,
            previousNode: 'DE-1',
            nextState: VpnConnectionState.healing,
            nextNode: null),
        isFalse,
      );
      expect(
        shouldPublishWidgetState(
            previousState: VpnConnectionState.connected,
            previousNode: 'DE-1',
            nextState: VpnConnectionState.healing,
            nextNode: null),
        isTrue,
      );
    });

    test('controller forwards healing/error/disconnect to widget', () async {
      final bridge = _Bridge();
      final ctrl = VpnController(bridge);
      await ctrl.ready;
      await ctrl.toggleConnection();
      expect(bridge.published, contains(('connecting', '')));
      expect(bridge.published, contains(('connected', 'DE-1')));

      bridge.status = {'state': 'healing', 'active_node_name': 'DE-1'};
      await ctrl.pollOnce();
      expect(bridge.published.last, ('healing', 'DE-1'));

      // Same snapshot again: no broadcast spam from the 1s poll.
      final count = bridge.published.length;
      await ctrl.pollOnce();
      expect(bridge.published.length, count);

      bridge.status = {'state': 'error', 'error_message_fa': 'قطع شد'};
      await ctrl.pollOnce();
      expect(bridge.published.last.$1, 'error');

      await ctrl.toggleConnection(); // error -> connect again
      await ctrl.toggleConnection(); // connected -> disconnect
      expect(bridge.published.last, ('disconnected', ''));
      ctrl.dispose();
    });
  });

  group('wave 2.3.0 usage range', () {
    test('only 7/30 are real ranges', () {
      expect(normalizeUsageDays(7), 7);
      expect(normalizeUsageDays(30), 30);
      expect(normalizeUsageDays(14), 7);
      expect(normalizeUsageDays(0), 7);
      expect(snapshotUsageMatchesRange(selectedDays: 30, snapshotDays: 7),
          isFalse);
      expect(
          snapshotUsageMatchesRange(selectedDays: 7, snapshotDays: 7), isTrue);
    });

    test('range totals sum recorded days, no-data day stays zero', () {
      final usage = _summary(30);
      // sum 1000*i for i=1..29
      expect(usage.rangeDownloadBytes, 1000 * (29 * 30 ~/ 2));
      expect(usage.rangeUploadBytes, 100 * (29 * 30 ~/ 2));
      expect(usage.rangeDaysWithData, 29);
      expect(usage.days.first.hasData, isFalse);
      expect(usage.days.first.totalBytes, 0);
    });

    test('live counters merge without shrinking the range', () {
      final month = _summary(30);
      final live = _summary(7, currentDownload: 555);
      final merged = month.withLiveCounters(live);
      expect(merged.days.length, 30);
      expect(merged.currentDownloadBytes, 555);
      expect(merged.rangeDownloadBytes, month.rangeDownloadBytes);
    });

    test('controller switches range only when engine serves it', () async {
      final bridge = _Bridge();
      final ctrl = VpnController(bridge);
      await ctrl.ready;
      await ctrl.refreshUserFeatures();
      expect(ctrl.current.usageDays, 7);
      expect(ctrl.current.usage!.days.length, 7);

      // Engine that only ever returns 7 days: stay honestly on 7.
      bridge.usageMode = 'short';
      await ctrl.setUsageDays(30);
      expect(ctrl.current.usageDays, 7);
      expect(ctrl.current.usage!.days.length, 7);
      expect(ctrl.current.usageRangeErrorFA, isNotNull);
      expect(ctrl.current.usageRangeLoading, isFalse);

      // Engine failure: previous range stays.
      bridge.usageMode = 'throw';
      await ctrl.setUsageDays(30);
      expect(ctrl.current.usageDays, 7);
      expect(ctrl.current.usageRangeErrorFA, isNotNull);

      // Real 30-day reply: selector and data move together.
      bridge.usageMode = 'ok';
      await ctrl.setUsageDays(30);
      expect(ctrl.current.usageDays, 30);
      expect(ctrl.current.usage!.days.length, 30);
      expect(ctrl.current.usageRangeErrorFA, isNull);
      expect(bridge.usageRequests, contains(30));

      // A 7-day snapshot must not shrink the 30-day chart, but its
      // live counters still land.
      await ctrl.toggleConnection();
      bridge.status = {
        'state': 'connected',
        'active_node_name': 'DE-1',
        'usage': {
          'days': [
            for (var i = 0; i < 7; i++)
              {
                'date': '2026-12-0${i + 1}',
                'download_bytes': 10,
                'upload_bytes': 1,
                'sessions': 1,
                'has_data': true,
              },
          ],
          'total_sessions': 42,
          'current_download_bytes': 777,
          'current_upload_bytes': 88,
        },
      };
      await ctrl.pollOnce();
      expect(ctrl.current.usageDays, 30);
      expect(ctrl.current.usage!.days.length, 30);
      expect(ctrl.current.usage!.currentDownloadBytes, 777);
      expect(ctrl.current.usage!.totalSessions, 42);
      ctrl.dispose();
    });
  });

  testWidgets('30-day chart renders dense without overflow', (tester) async {
    await tester.pumpWidget(
      MaterialApp(
        theme: MlzTheme.dark(),
        home: Scaffold(
          body: Padding(
            padding: const EdgeInsets.all(16),
            child: UsageDailyChart(days: _summary(30).days),
          ),
        ),
      ),
    );
    expect(tester.takeException(), isNull);
  });
}
