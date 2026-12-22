/// Wave 1.3.0 shared logic for the Android Quick Settings tile, home
/// widget and persistent notification. The Kotlin side mirrors these
/// exact labels/states (MlzWidgetState.kt) so every surface tells the
/// same truth; this Dart copy is the tested source of the mapping.
///
/// Honesty rule: only a confirmed connected tunnel is "active"; a
/// connecting/healing tunnel is never shown as protected.
library;

import '../models/vpn_models.dart';

enum WidgetTileState {
  /// Tile highlighted, widget shows protected.
  active,

  /// Tunnel is being established; not yet protected.
  connecting,

  /// No tunnel.
  inactive,

  /// Last attempt failed.
  error,
}

/// Wire name stored by the Kotlin side (MlzWidgetState.STATE_*).
String widgetWireState(VpnConnectionState state) => switch (state) {
      VpnConnectionState.connected => 'connected',
      VpnConnectionState.connecting => 'connecting',
      VpnConnectionState.healing => 'healing',
      VpnConnectionState.error => 'error',
      VpnConnectionState.disconnected => 'disconnected',
    };

/// Inverse of [widgetWireState]; unknown values are disconnected, never
/// a protected claim.
VpnConnectionState widgetStateFromWire(String? raw) => switch (raw) {
      'connected' => VpnConnectionState.connected,
      'connecting' => VpnConnectionState.connecting,
      'healing' => VpnConnectionState.healing,
      'error' => VpnConnectionState.error,
      _ => VpnConnectionState.disconnected,
    };

/// Wave 2.3.0: what the widget/tile must show given the stored state and
/// the live service flags. Mirrors MlzWidgetState.currentState exactly.
///
/// - A starting service is "connecting" whatever was stored before.
/// - A running service trusts the stored state: the engine can be
///   healing, failed or gone while the VpnService process is still up,
///   and showing "connected and safe" then would be a lie. Only a
///   stored "connecting" (the brief race before the connected publish)
///   resolves to connected, because isRunning is set only after the
///   core confirmed the tunnel.
/// - With no live service (killed process, reboot, force-stop) a stored
///   connected/connecting/healing is stale and resolves to
///   disconnected; a stored error stays visible until the next attempt.
VpnConnectionState resolveWidgetState({
  required VpnConnectionState stored,
  required bool serviceRunning,
  required bool serviceStarting,
}) {
  if (serviceStarting) return VpnConnectionState.connecting;
  if (serviceRunning) {
    return stored == VpnConnectionState.connecting
        ? VpnConnectionState.connected
        : stored;
  }
  return switch (stored) {
    VpnConnectionState.connected ||
    VpnConnectionState.connecting ||
    VpnConnectionState.healing =>
      VpnConnectionState.disconnected,
    VpnConnectionState.error => VpnConnectionState.error,
    VpnConnectionState.disconnected => VpnConnectionState.disconnected,
  };
}

/// Server-name line on the widget. The active server stays visible
/// while connected and while the tunnel is healing (the status line
/// says it is not protected yet); a disconnected/error widget must not
/// imply a live server, so it falls back to the app name.
String widgetNodeLabelFA(VpnConnectionState state, String? nodeName) {
  final node = nodeName?.trim() ?? '';
  final showNode = state == VpnConnectionState.connected ||
      state == VpnConnectionState.healing;
  return showNode && node.isNotEmpty ? node : 'MLZ VPN';
}

/// The 1-second telemetry poll republishes only on a real transition,
/// so the widget/tile are not spammed with broadcasts. A null
/// [nextNode] means "keep the stored name" and never counts as a
/// change by itself; an empty string clears it (disconnect).
bool shouldPublishWidgetState({
  required VpnConnectionState? previousState,
  required String? previousNode,
  required VpnConnectionState nextState,
  required String? nextNode,
}) {
  if (previousState != nextState) return true;
  if (nextNode == null) return false;
  return (previousNode ?? '') != nextNode.trim();
}

WidgetTileState widgetStateFor(VpnConnectionState state) => switch (state) {
      VpnConnectionState.connected => WidgetTileState.active,
      VpnConnectionState.connecting ||
      VpnConnectionState.healing =>
        WidgetTileState.connecting,
      VpnConnectionState.error => WidgetTileState.error,
      VpnConnectionState.disconnected => WidgetTileState.inactive,
    };

/// Tile subtitle / widget status line (Persian, matches Kotlin).
String widgetStatusLabelFA(VpnConnectionState state) => switch (state) {
      VpnConnectionState.connected => 'متصل و امن است',
      VpnConnectionState.connecting => 'در حال اتصال…',
      VpnConnectionState.healing => 'در حال ترمیم اتصال…',
      VpnConnectionState.error => 'اتصال ناموفق بود',
      VpnConnectionState.disconnected => 'قطع است — برای اتصال ضربه بزنید',
    };

/// One-tap action label on the widget.
String widgetActionLabelFA(VpnConnectionState state) => switch (state) {
      VpnConnectionState.connected ||
      VpnConnectionState.connecting ||
      VpnConnectionState.healing =>
        'قطع اتصال',
      VpnConnectionState.error || VpnConnectionState.disconnected => 'اتصال',
    };

/// Persistent notification text while the tunnel runs.
String notificationTextFA(VpnConnectionState state, {String? nodeName}) {
  final base = switch (state) {
    VpnConnectionState.connected => 'MLZ VPN متصل و امن است',
    VpnConnectionState.connecting => 'در حال آماده‌سازی هسته...',
    VpnConnectionState.healing => 'در حال ترمیم خودکار اتصال...',
    VpnConnectionState.error => 'اتصال برقرار نشد',
    VpnConnectionState.disconnected => 'MLZ VPN قطع است',
  };
  final node = nodeName?.trim() ?? '';
  if ((state == VpnConnectionState.connected ||
          state == VpnConnectionState.healing) &&
      node.isNotEmpty) {
    return '$base • $node';
  }
  return base;
}

/// What a tile/widget tap should do.
enum WidgetTapAction { connect, disconnect, openApp }

/// Tap behaviour: running/starting cancels (like the in-app button);
/// disconnected connects directly when VPN permission already exists,
/// otherwise the app must open for the system permission prompt.
WidgetTapAction widgetTapAction(
  VpnConnectionState state, {
  required bool vpnPermissionGranted,
}) {
  switch (state) {
    case VpnConnectionState.connected:
    case VpnConnectionState.connecting:
    case VpnConnectionState.healing:
      return WidgetTapAction.disconnect;
    case VpnConnectionState.error:
    case VpnConnectionState.disconnected:
      return vpnPermissionGranted
          ? WidgetTapAction.connect
          : WidgetTapAction.openApp;
  }
}
