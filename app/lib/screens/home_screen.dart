import 'dart:math' as math;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../models/vpn_models.dart';
import '../state/vpn_controller.dart';
import '../theme/mlz_theme.dart';
import '../widgets/error_banner.dart';
import '../widgets/glowing_connect_orb.dart';
import 'diagnostics_screen.dart';

/// Wave 3.3.0 black-gold luxury home (owner design 2), one screen
/// with NO scrolling on mobile and desktop: matte-black canvas, thin
/// gold accents, the large gold-ring connect orb with the
/// Shahin-Homa logo, live stage line, download/upload/speed cards,
/// the wide YOUR IP card and the server card. Sizes scale from the
/// available height (LayoutBuilder); when an error/update banner is
/// present the orb shrinks instead of pushing content off-screen.
/// Every number comes from the live snapshot; missing data shows
/// «—», never an invented value. Nothing was removed: selectors,
/// profiles and telemetry stay on the Servers tab.
class HomeScreen extends ConsumerWidget {
  /// Opens the Servers tab (server card tap).
  final VoidCallback? onOpenServers;

  const HomeScreen({super.key, this.onOpenServers});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final state = ref.watch(vpnControllerProvider);
    final ctrl = ref.read(vpnControllerProvider.notifier);
    final c = context.mlz;
    final strings = state.strings;
    final connected = state.connState == VpnConnectionState.connected;

    final (headline, subline) = switch (state.connState) {
      VpnConnectionState.connected => (
        strings.connectedHeadline,
        '${state.country.flag} ${state.country.nameFA} • ${state.engineMode.titleFA}'
            '${state.activePersonal ? ' • ${strings.personalLabel}' : ''}'
            '${state.activeDedicated ? ' • ${strings.dedicatedLabel}' : ''}',
      ),
      VpnConnectionState.connecting => (
        strings.connectingHeadline,
        strings.connectingSubline,
      ),
      VpnConnectionState.healing => (
        strings.healingHeadline,
        'مسیر جایگزین بدون نیاز به دخالت شما آماده می‌شود',
      ),
      VpnConnectionState.error => (
        strings.errorHeadline,
        'می‌توانید دوباره تلاش کنید یا عیب‌یابی هوشمند را اجرا کنید',
      ),
      VpnConnectionState.disconnected => (
        strings.disconnectedHeadline,
        strings.disconnectedSubline,
      ),
    };

    // Live stage line under the orb. Wave 2.7.0: while connecting the
    // engine stage (`stage_fa`, else `fallback_status_fa`) plus the
    // ticking elapsed time is always visible; connected shows the
    // fallback/protocol status when the engine reports one.
    final stage = switch (state.connState) {
      VpnConnectionState.connecting =>
        'مرحله: ${state.connectStageFA ?? state.fallbackStatusFA ?? 'در حال جستجوی بهترین مسیر…'}'
            ' • زمان سپری‌شده: ${formatConnectingElapsedFA(state.connectingSeconds)}',
      VpnConnectionState.healing =>
        'مرحله: ${state.connectStageFA ?? state.fallbackStatusFA ?? 'در حال ترمیم اتصال…'}',
      VpnConnectionState.connected =>
        state.fallbackStatusFA ??
            state.protocolStatusFA ??
            'مرحله: تونل فعال و پایدار',
      VpnConnectionState.error =>
        'مرحله: ${state.connectStageFA ?? state.fallbackStatusFA ?? 'اتصال برقرار نشد'}',
      VpnConnectionState.disconnected => 'مرحله: آمادهٔ اتصال',
    };

    // Card 1: current server + real ping.
    final serverValue = connected && state.activeNodeName.isNotEmpty
        ? state.activeNodeName
        : state.country.isAuto
        ? 'انتخاب خودکار'
        : '${state.country.flag} ${state.country.nameFA}';
    final pingValue = connected && state.realDelayMs > 0
        ? '${state.realDelayMs} ms'
        : '—';

    // Card 2: exit IP + real download rate from the snapshot.
    final ipValue = state.lastIpTest?.publicIp ?? '—';

    const gold = Color(0xFFD4AF37);
    final hasBanner =
        state.errorMessageFA != null || state.availableUpdate != null;

    return DecoratedBox(
      decoration: BoxDecoration(
        gradient: RadialGradient(
          center: const Alignment(0, -1.1),
          radius: 1.3,
          colors: c.isDark
              ? const [Color(0xFF1C1810), Color(0xFF050505)]
              : [c.canvasGlow, c.canvas],
          stops: const [0, 0.65],
        ),
      ),
      child: LayoutBuilder(
        builder: (context, constraints) {
          final h = constraints.maxHeight;
          final compact = h < 760;
          // Orb takes the flexible space; banners shrink it, never
          // scroll. Clamp keeps it large on tall phones/desktops and
          // usable on short windows.
          // Reserve the fixed cards/headline/banner height first;
          // the orb gets what is left (FittedBox below is the final
          // guard). This keeps one screen with no scrolling even
          // with an error banner on a short window.
          final fixedEstimate =
              445.0 + (hasBanner ? 150.0 : 0.0) - (compact ? 35.0 : 0.0);
          final orbSize = (h - fixedEstimate).clamp(110.0, 262.0).toDouble();
          final gap = compact ? 6.0 : 12.0;
          return Padding(
            padding: EdgeInsets.fromLTRB(
              22,
              compact ? 6 : 12,
              22,
              compact ? 8 : 12,
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                AnimatedSwitcher(
                  duration: const Duration(milliseconds: 300),
                  child: Column(
                    key: ValueKey(headline),
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        headline,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          color: c.isDark
                              ? const Color(0xFFF5E7C1)
                              : c.textPrimary,
                          fontSize: compact ? 23 : 27,
                          fontWeight: FontWeight.w800,
                          height: 1.3,
                        ),
                      ),
                      const SizedBox(height: 3),
                      Text(
                        subline,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          color: c.textMuted,
                          fontSize: 12.5,
                          height: 1.6,
                        ),
                      ),
                      const SizedBox(height: 8),
                      Container(
                        height: 1,
                        decoration: BoxDecoration(
                          gradient: LinearGradient(
                            colors: [
                              gold.withValues(alpha: 0.7),
                              gold.withValues(alpha: 0),
                            ],
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
                Expanded(
                  child: Center(
                    // Scale down to the space actually left after the
                    // fixed cards/banners: never overflow, never scroll.
                    child: FittedBox(
                      fit: BoxFit.scaleDown,
                      child: GlowingConnectOrb(
                        state: state.connState,
                        connectedSeconds: state.connectedSeconds,
                        connectingSeconds: state.connectingSeconds,
                        onTap: ctrl.toggleConnection,
                        reducedMotion: state.liteMode,
                        size: orbSize,
                      ),
                    ),
                  ),
                ),
                Text(
                  stage,
                  textAlign: TextAlign.center,
                  maxLines: hasBanner ? 1 : 2,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: c.isDark ? gold : c.brandPrimary,
                    fontSize: 12.5,
                    height: 1.6,
                  ),
                ),
                if (state.errorMessageFA != null) ...[
                  SizedBox(height: gap),
                  ErrorBanner(
                    message: state.errorMessageFA!,
                    onDismiss: ctrl.clearError,
                    onRetry: state.connState == VpnConnectionState.error
                        ? ctrl.toggleConnection
                        : null,
                    onDiagnose: () => Navigator.of(context).push(
                      MaterialPageRoute<void>(
                        builder: (_) => const DiagnosticsScreen(),
                      ),
                    ),
                  ),
                ],
                if (state.availableUpdate != null) ...[
                  SizedBox(height: gap),
                  UpdateAnnouncementCard(
                    info: state.availableUpdate!,
                    downloading: state.updateDownloading,
                    onInstall: ctrl.downloadAndInstallUpdate,
                    onDismiss: ctrl.dismissUpdate,
                  ),
                ],
                SizedBox(height: gap + 2),
                Row(
                  children: [
                    Expanded(
                      child: _StatCard(
                        label: 'دانلود',
                        value: connected
                            ? _formatDownload(state.downloadBps)
                            : '—',
                        icon: Icons.arrow_downward_rounded,
                        compact: compact,
                      ),
                    ),
                    const SizedBox(width: 10),
                    Expanded(
                      child: _StatCard(
                        label: 'آپلود',
                        value: connected
                            ? _formatDownload(state.uploadBps)
                            : '—',
                        icon: Icons.arrow_upward_rounded,
                        compact: compact,
                      ),
                    ),
                    const SizedBox(width: 10),
                    Expanded(
                      child: _StatCard(
                        label: 'سرعت',
                        value: connected && state.realDelayMs > 0
                            ? '${state.realDelayMs} ms'
                            : '—',
                        icon: Icons.speed_rounded,
                        compact: compact,
                      ),
                    ),
                  ],
                ),
                SizedBox(height: gap),
                _IpCard(
                  ip: ipValue,
                  flag: _flagFor(state.lastIpTest?.countryCode),
                  country: state.lastIpTest == null
                      ? 'در انتظار اتصال'
                      : '${state.lastIpTest!.countryNameFA} • ${state.lastIpTest!.countryCode}',
                  checking: state.ipTesting,
                  onTap: ctrl.testIpRectangle,
                  compact: compact,
                ),
                SizedBox(height: gap),
                _HomeInfoCard(
                  label: 'سرور',
                  value: serverValue,
                  metric: pingValue,
                  metricLabel: 'پینگ واقعی',
                  onTap: onOpenServers,
                  compact: compact,
                ),
              ],
            ),
          );
        },
      ),
    );
  }

  String _formatDownload(int bps) {
    final mbps = bps * 8 / 1000000;
    if (mbps >= 1) return '${mbps.toStringAsFixed(mbps >= 10 ? 0 : 1)} Mbps';
    final kbps = bps / 1024;
    return '${kbps.toStringAsFixed(0)} KB/s';
  }
}

String _flagFor(String? code) {
  if (code == null || code.length != 2) return '🌐';
  final up = code.toUpperCase();
  return String.fromCharCodes(up.codeUnits.map((u) => 0x1F1E6 + u - 65));
}

class _StatCard extends StatelessWidget {
  final String label;
  final String value;
  final IconData icon;
  final bool compact;
  const _StatCard({
    required this.label,
    required this.value,
    required this.icon,
    this.compact = false,
  });
  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    return SpatialGlassCard(
      accent: const Color(0xFFD4AF37),
      padding: EdgeInsets.symmetric(horizontal: 10, vertical: compact ? 9 : 13),
      child: Column(
        children: [
          Icon(icon, color: const Color(0xFFD4AF37), size: 18),
          const SizedBox(height: 5),
          Directionality(
            textDirection: TextDirection.ltr,
            child: Text(
              value,
              maxLines: 1,
              style: TextStyle(
                color: c.textPrimary,
                fontSize: 15,
                fontWeight: FontWeight.w900,
                fontFeatures: const [FontFeature.tabularFigures()],
              ),
            ),
          ),
          const SizedBox(height: 2),
          Text(label, style: TextStyle(color: c.textMuted, fontSize: 11.5)),
        ],
      ),
    );
  }
}

/// Wide YOUR-IP card: flag, big real exit IP, country, small wave.
class _IpCard extends StatelessWidget {
  final String ip;
  final String flag;
  final String country;
  final bool checking;
  final VoidCallback onTap;
  final bool compact;
  const _IpCard({
    required this.ip,
    required this.flag,
    required this.country,
    required this.checking,
    required this.onTap,
    this.compact = false,
  });
  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    return SpatialGlassCard(
      onTap: onTap,
      accent: const Color(0xFFD4AF37),
      padding: EdgeInsets.symmetric(
        horizontal: 20,
        vertical: compact ? 11 : 15,
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Text(flag, style: TextStyle(fontSize: compact ? 24 : 28)),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      'YOUR IP',
                      style: TextStyle(
                        color: c.textMuted,
                        fontSize: 11,
                        fontWeight: FontWeight.w800,
                        letterSpacing: 1.4,
                      ),
                    ),
                    const SizedBox(height: 3),
                    Directionality(
                      textDirection: TextDirection.ltr,
                      child: Text(
                        ip,
                        maxLines: 1,
                        style: TextStyle(
                          color: c.isDark
                              ? const Color(0xFFF5E7C1)
                              : c.textPrimary,
                          fontSize: compact ? 20 : 23,
                          fontWeight: FontWeight.w900,
                          fontFeatures: const [FontFeature.tabularFigures()],
                        ),
                      ),
                    ),
                    Text(
                      checking ? 'در حال چک آی‌پی…' : country,
                      style: TextStyle(color: c.textMuted, fontSize: 12.5),
                    ),
                  ],
                ),
              ),
              const Icon(
                Icons.refresh_rounded,
                color: Color(0xFFD4AF37),
                size: 20,
              ),
            ],
          ),
          SizedBox(height: compact ? 6 : 9),
          CustomPaint(
            size: Size(double.infinity, compact ? 10 : 13),
            painter: const _WavePainter(color: Color(0xFFD4AF37)),
          ),
        ],
      ),
    );
  }
}

class _WavePainter extends CustomPainter {
  final Color color;
  const _WavePainter({required this.color});
  @override
  void paint(Canvas canvas, Size size) {
    final path = Path();
    for (var x = 0.0; x <= size.width; x += 4) {
      final y = size.height / 2 + 5 * math.sin(x / 14);
      x == 0 ? path.moveTo(x, y) : path.lineTo(x, y);
    }
    canvas.drawPath(
      path,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 2
        ..color = color.withValues(alpha: 0.55),
    );
  }

  @override
  bool shouldRepaint(_WavePainter old) => old.color != color;
}

/// One of the two home cards of design 1: label + value on the start
/// side, big real number + small caption on the end side.
class _HomeInfoCard extends StatelessWidget {
  final String label;
  final String value;
  final String metric;
  final String metricLabel;
  final VoidCallback? onTap;
  final bool compact;

  const _HomeInfoCard({
    required this.label,
    required this.value,
    required this.metric,
    required this.metricLabel,
    this.onTap,
    this.compact = false,
  });

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    return SpatialGlassCard(
      onTap: onTap,
      accent: const Color(0xFFD4AF37),
      padding: EdgeInsets.symmetric(
        horizontal: 20,
        vertical: compact ? 11 : 14,
      ),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  label,
                  style: TextStyle(color: c.textMuted, fontSize: 12.5),
                ),
                const SizedBox(height: 4),
                Directionality(
                  textDirection: TextDirection.rtl,
                  child: Text(
                    value,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: c.textPrimary,
                      fontSize: 17,
                      fontWeight: FontWeight.w900,
                      fontFeatures: const [FontFeature.tabularFigures()],
                    ),
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(width: 12),
          Column(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: [
              Directionality(
                textDirection: TextDirection.ltr,
                child: Text(
                  metric,
                  maxLines: 1,
                  style: TextStyle(
                    color: c.textPrimary,
                    fontSize: 19,
                    fontWeight: FontWeight.w900,
                    fontFeatures: const [FontFeature.tabularFigures()],
                  ),
                ),
              ),
              const SizedBox(height: 3),
              Text(
                metricLabel,
                style: TextStyle(color: c.textMuted, fontSize: 11.5),
              ),
            ],
          ),
        ],
      ),
    );
  }
}

class UpdateAnnouncementCard extends StatelessWidget {
  final AppUpdateInfo info;
  final bool downloading;
  final VoidCallback onInstall;
  final VoidCallback onDismiss;

  const UpdateAnnouncementCard({
    super.key,
    required this.info,
    required this.downloading,
    required this.onInstall,
    required this.onDismiss,
  });

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    final note = info.changelogFA.isNotEmpty
        ? info.changelogFA.first
        : 'نسخه جدید با بهبود پایداری و امنیت آماده نصب است.';
    return SpatialGlassCard(
      padding: const EdgeInsets.fromLTRB(16, 14, 10, 14),
      accent: c.brandPrimary,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              IconBadge(
                icon: Icons.system_update_alt_rounded,
                color: c.brandPrimary,
                size: 42,
              ),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      'به‌روزرسانی ${info.version} منتشر شد',
                      style: TextStyle(
                        color: c.textPrimary,
                        fontSize: 14,
                        fontWeight: FontWeight.w900,
                        height: 1.4,
                      ),
                    ),
                    const SizedBox(height: 3),
                    Text(
                      note,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: c.textMuted,
                        fontSize: 11.5,
                        height: 1.6,
                      ),
                    ),
                  ],
                ),
              ),
              GlassIconButton(
                tooltip: 'بستن',
                onPressed: downloading ? null : onDismiss,
                icon: Icons.close_rounded,
              ),
            ],
          ),
          const SizedBox(height: 12),
          Row(
            children: [
              Expanded(
                child: Text(
                  'دانلود و نصب مستقیم داخل برنامه',
                  style: TextStyle(color: c.textMuted, fontSize: 11),
                ),
              ),
              FilledButton.icon(
                onPressed: downloading ? null : onInstall,
                icon: downloading
                    ? SizedBox(
                        width: 14,
                        height: 14,
                        child: CircularProgressIndicator(
                          strokeWidth: 2,
                          color: c.onBrand,
                        ),
                      )
                    : const Icon(Icons.download_rounded, size: 17),
                label: Text(downloading ? 'در حال دانلود...' : 'دریافت و نصب'),
              ),
            ],
          ),
        ],
      ),
    );
  }
}

/// Persian notice shown while an emergency fallback (WARP, Psiphon or Tor)
/// is being tried or carries the connection. Wave 2.9.0: shown on the
/// Servers tab; the home stage line carries the same live text.
class FallbackStatusBanner extends StatelessWidget {
  final String message;
  const FallbackStatusBanner({super.key, required this.message});

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    return SpatialGlassCard(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      accent: c.warning,
      child: Row(
        children: [
          IconBadge(
            icon: Icons.shield_moon_outlined,
            color: c.warning,
            size: 38,
          ),
          const SizedBox(width: 11),
          Expanded(
            child: Text(
              message,
              style: TextStyle(
                color: c.textPrimary,
                fontSize: 12.5,
                fontWeight: FontWeight.w700,
                height: 1.6,
              ),
            ),
          ),
        ],
      ),
    );
  }
}
