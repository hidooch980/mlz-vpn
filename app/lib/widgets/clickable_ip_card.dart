import 'package:material_ui/material_ui.dart';

import '../models/vpn_models.dart';
import '../theme/mlz_theme.dart';

/// Exit-IP card: tap anywhere to run the live IP / DNS / .ir / delay test.
/// The result replaces the placeholder line in place.
class ClickableIpCard extends StatelessWidget {
  final VpnConnectionState connState;
  final bool isTesting;
  final IpTestResultModel? lastResult;
  final VoidCallback onTapTest;

  const ClickableIpCard({
    super.key,
    required this.connState,
    required this.isTesting,
    required this.lastResult,
    required this.onTapTest,
  });

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    final isConnected = connState == VpnConnectionState.connected;
    final accent = isConnected ? c.connectedGlow : c.brandPrimary;

    final ipLine = lastResult != null
        ? '${lastResult!.publicIp}  •  ${lastResult!.countryNameFA}'
        : (isConnected
            ? 'برای دریافت آی‌پی خروجی، این کارت را لمس کنید'
            : 'برای بررسی آی‌پی واقعی، این کارت را لمس کنید');

    return SpatialGlassCard(
      onTap: onTapTest,
      padding: const EdgeInsets.fromLTRB(16, 14, 16, 15),
      accent: isConnected ? c.connectedGlow : null,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              IconBadge(icon: Icons.public_rounded, color: accent, size: 38),
              const SizedBox(width: 11),
              Expanded(
                child: Text(
                  'آی‌پی فعلی شما (لمس برای تست)',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: c.textMuted,
                    fontSize: 12,
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ),
              const SizedBox(width: 8),
              Container(
                padding:
                    const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
                decoration: BoxDecoration(
                  color: accent.withValues(alpha: 0.13),
                  borderRadius: BorderRadius.circular(MlzRadii.chip),
                  border: Border.all(color: accent.withValues(alpha: 0.38)),
                ),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    if (isTesting)
                      SizedBox(
                        width: 12,
                        height: 12,
                        child: CircularProgressIndicator(
                            strokeWidth: 2, color: accent),
                      )
                    else
                      Icon(Icons.radar_rounded, size: 14, color: accent),
                    const SizedBox(width: 6),
                    Text(
                      isTesting ? 'در حال تست...' : 'تست آی‌پی',
                      style: TextStyle(
                        fontSize: 12,
                        fontWeight: FontWeight.w800,
                        color: accent,
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          Directionality(
            textDirection: TextDirection.ltr,
            child: Align(
              alignment: Alignment.centerRight,
              child: AnimatedSwitcher(
                duration: const Duration(milliseconds: 260),
                child: Text(
                  ipLine,
                  key: ValueKey(ipLine),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    color: c.textPrimary,
                    fontSize: lastResult != null ? 19 : 13.5,
                    fontWeight: FontWeight.w900,
                    fontFeatures: const [FontFeature.tabularFigures()],
                  ),
                ),
              ),
            ),
          ),
          if (lastResult != null) ...[
            const SizedBox(height: 10),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              decoration: BoxDecoration(
                color: (lastResult!.dnsProtected ? c.connectedGlow : c.warning)
                    .withValues(alpha: 0.10),
                borderRadius: BorderRadius.circular(MlzRadii.small),
                border: Border.all(
                  color:
                      (lastResult!.dnsProtected ? c.connectedGlow : c.warning)
                          .withValues(alpha: 0.30),
                ),
              ),
              child: Row(
                children: [
                  Icon(
                    lastResult!.dnsProtected
                        ? Icons.verified_user_outlined
                        : Icons.warning_amber_rounded,
                    size: 15,
                    color:
                        lastResult!.dnsProtected ? c.connectedGlow : c.warning,
                  ),
                  const SizedBox(width: 7),
                  Expanded(
                    child: Text(
                      // The left-to-right marks (U+200E) keep "142 ms" and
                      // ".ir" in reading order inside the RTL line.
                      '${lastResult!.dnsProtected ? 'DNS امن' : 'بدون تونل'}  •  ${lastResult!.iranDirectOk ? 'سایت‌های \u200E.ir\u200E مستقیم' : 'بررسی مسیر داخلی'}  •  \u200E${lastResult!.realDelayMs} ms\u200E',
                      style: TextStyle(
                        color: lastResult!.dnsProtected
                            ? c.connectedGlow
                            : c.warning,
                        fontSize: 12,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ],
        ],
      ),
    );
  }
}
