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
  if (state == VpnConnectionState.connected && node.isNotEmpty) {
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
