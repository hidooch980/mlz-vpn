import 'package:material_ui/material_ui.dart';

import '../models/vpn_models.dart';
import '../theme/mlz_theme.dart';

/// Live telemetry strip: real-delay ping with a quality meter, upload and
/// download rates. Values stay LTR with tabular figures.
class TelemetryBar extends StatelessWidget {
  final VpnConnectionState connState;
  final int realDelayMs;
  final int uploadBps;
  final int downloadBps;

  const TelemetryBar({
    super.key,
    required this.connState,
    required this.realDelayMs,
    required this.uploadBps,
    required this.downloadBps,
  });

  String _formatRate(int bps) {
    if (bps <= 0) return '0 KB/s';
    final kbps = bps / 1024.0;
    if (kbps < 1024) return '${kbps.toStringAsFixed(0)} KB/s';
    return '${(kbps / 1024.0).toStringAsFixed(1)} MB/s';
  }

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    final isConnected = connState == VpnConnectionState.connected;

    Color pingColor = c.textMuted;
    if (isConnected && realDelayMs > 0) {
      pingColor = realDelayMs < 100
          ? c.connectedGlow
          : (realDelayMs < 200 ? c.warning : c.error);
    }
    // 0 ms = full meter, 300 ms and above = empty.
    final pingQuality = isConnected && realDelayMs > 0
        ? (1 - (realDelayMs / 300)).clamp(0.06, 1.0)
        : 0.0;

    return SpatialGlassCard(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 15),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          _metric(
            c,
            'پینگ واقعی',
            icon: Icons.speed_rounded,
            iconColor: pingColor,
            value: isConnected && realDelayMs > 0 ? '$realDelayMs ms' : '--',
            valueColor: pingColor,
            meter: pingQuality,
            meterColor: pingColor,
          ),
          _divider(c),
          _metric(
            c,
            'ارسال',
            icon: Icons.arrow_upward_rounded,
            iconColor: c.auroraViolet,
            value: isConnected ? _formatRate(uploadBps) : '0 KB/s',
            valueColor: c.textPrimary,
          ),
          _divider(c),
          _metric(
            c,
            'دریافت',
            icon: Icons.arrow_downward_rounded,
            iconColor: c.auroraTeal,
            value: isConnected ? _formatRate(downloadBps) : '0 KB/s',
            valueColor: c.textPrimary,
          ),
        ],
      ),
    );
  }

  Widget _divider(MlzColors c) {
    return Container(
      width: 1,
      height: 52,
      margin: const EdgeInsets.symmetric(horizontal: 4),
      decoration: BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topCenter,
          end: Alignment.bottomCenter,
          colors: [
            c.borderHairline.withValues(alpha: 0),
            c.borderHairline,
            c.borderHairline.withValues(alpha: 0),
          ],
        ),
      ),
    );
  }

  // Arrow glyphs are not in every Persian font; icons are font-independent.
  Widget _metric(
    MlzColors c,
    String label, {
    required IconData icon,
    required Color iconColor,
    required String value,
    required Color valueColor,
    double? meter,
    Color? meterColor,
  }) {
    return Expanded(
      child: Column(
        children: [
          Container(
            width: 30,
            height: 30,
            decoration: BoxDecoration(
              shape: BoxShape.circle,
              color: iconColor.withValues(alpha: 0.12),
              border: Border.all(color: iconColor.withValues(alpha: 0.28)),
            ),
            child: Icon(icon, size: 15, color: iconColor),
          ),
          const SizedBox(height: 7),
          Directionality(
            textDirection: TextDirection.ltr,
            child: Text(
              value,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: valueColor,
                fontSize: 15,
                fontWeight: FontWeight.w900,
                fontFeatures: const [FontFeature.tabularFigures()],
              ),
            ),
          ),
          const SizedBox(height: 2),
          Text(
            label,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              color: c.textMuted,
              fontSize: 11,
              fontWeight: FontWeight.w700,
            ),
          ),
          if (meter != null) ...[
            const SizedBox(height: 7),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 12),
              child: ClipRRect(
                borderRadius: BorderRadius.circular(MlzRadii.chip),
                child: LinearProgressIndicator(
                  value: meter,
                  minHeight: 4,
                  color: meterColor,
                  backgroundColor: c.borderHairline,
                ),
              ),
            ),
          ],
        ],
      ),
    );
  }
}
