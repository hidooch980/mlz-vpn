import 'package:material_ui/material_ui.dart';

import '../theme/mlz_theme.dart';

/// Readable error banner under the connect orb: the engine's Persian reason
/// with the two useful next steps — auto-diagnose or retry.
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
    final c = context.mlz;
    return Semantics(
      liveRegion: true,
      container: true,
      label: 'خطا: $message',
      child: SpatialGlassCard(
        padding: const EdgeInsets.fromLTRB(14, 13, 10, 12),
        accent: c.error,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                IconBadge(
                    icon: Icons.error_outline_rounded,
                    color: c.error,
                    size: 38),
                const SizedBox(width: 11),
                Expanded(
                  child: Padding(
                    padding: const EdgeInsets.only(top: 2),
                    child: Text(
                      message,
                      textAlign: TextAlign.start,
                      style: TextStyle(
                        color: c.textPrimary,
                        fontSize: 13,
                        height: 1.65,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                ),
                GlassIconButton(
                  tooltip: 'بستن',
                  onPressed: onDismiss,
                  icon: Icons.close_rounded,
                ),
              ],
            ),
            const SizedBox(height: 12),
            Wrap(
              alignment: WrapAlignment.end,
              spacing: 8,
              runSpacing: 8,
              children: [
                OutlinedButton.icon(
                  onPressed: onDiagnose,
                  icon: const Icon(Icons.health_and_safety_outlined, size: 16),
                  label: const Text('عیب‌یابی و رفع خودکار'),
                ),
                if (onRetry != null)
                  FilledButton.icon(
                    onPressed: onRetry,
                    icon: const Icon(Icons.refresh_rounded, size: 16),
                    label: const Text('تلاش دوباره'),
                  ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}
