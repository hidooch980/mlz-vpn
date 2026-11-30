import 'package:material_ui/material_ui.dart';

import '../theme/mlz_theme.dart';

/// Readable error banner under the connect button: icon, the engine's Persian
/// reason aligned to the reading direction, and the two useful next steps.
class ErrorBanner extends StatelessWidget {
  final String message;
  final VoidCallback onDismiss;
  final VoidCallback? onRetry;
  final VoidCallback onDiagnose;

  const ErrorBanner({
    super.key,
    required this.message,
    required this.onDismiss,
    required this.onDiagnose,
    this.onRetry,
  });

  @override
  Widget build(BuildContext context) {
    final c = Theme.of(context).extension<MlzColors>()!;
    return Semantics(
      liveRegion: true,
      container: true,
      label: 'خطا: $message',
      child: SpatialGlassCard(
        padding: const EdgeInsetsDirectional.fromSTEB(14, 12, 6, 8),
        borderColorOverride: c.error.withValues(alpha: 0.55),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Padding(
                  padding: const EdgeInsets.only(top: 1),
                  child: Icon(Icons.error_outline_rounded,
                      size: 20, color: c.error),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: Text(
                    message,
                    textAlign: TextAlign.start,
                    style: TextStyle(
                      color: c.textPrimary,
                      fontSize: 13,
                      height: 1.6,
                      fontWeight: FontWeight.w500,
                    ),
                  ),
                ),
                IconButton(
                  tooltip: 'بستن',
                  visualDensity: VisualDensity.compact,
                  iconSize: 18,
                  color: c.textMuted,
                  onPressed: onDismiss,
                  icon: const Icon(Icons.close_rounded),
                ),
              ],
            ),
            const SizedBox(height: 4),
            Wrap(
              alignment: WrapAlignment.end,
              spacing: 8,
              runSpacing: 4,
              children: [
                TextButton.icon(
                  style: TextButton.styleFrom(
                    visualDensity: VisualDensity.compact,
                    foregroundColor: c.brandPrimary,
                  ),
                  onPressed: onDiagnose,
                  icon: const Icon(Icons.health_and_safety_outlined, size: 16),
                  label: const Text('عیب‌یابی و رفع خودکار',
                      style: TextStyle(fontSize: 12)),
                ),
                if (onRetry != null)
                  FilledButton.tonalIcon(
                    style: FilledButton.styleFrom(
                      visualDensity: VisualDensity.compact,
                    ),
                    onPressed: onRetry,
                    icon: const Icon(Icons.refresh_rounded, size: 16),
                    label: const Text('تلاش دوباره',
                        style: TextStyle(fontSize: 12)),
                  ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}
