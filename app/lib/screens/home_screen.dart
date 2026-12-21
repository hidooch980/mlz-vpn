import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../models/vpn_models.dart';
import '../state/vpn_controller.dart';
import '../theme/mlz_theme.dart';
import '../widgets/clickable_ip_card.dart';
import '../widgets/dual_selector_row.dart';
import '../widgets/error_banner.dart';
import '../widgets/glowing_connect_orb.dart';
import '../widgets/telemetry_bar.dart';
import 'diagnostics_screen.dart';

/// Home: one big decision (connect), then the evidence around it — exit IP,
/// country / core selectors and live telemetry, all on the Aurora canvas.
class HomeScreen extends ConsumerWidget {
  const HomeScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final state = ref.watch(vpnControllerProvider);
    final ctrl = ref.read(vpnControllerProvider.notifier);
    final c = context.mlz;

    final (headline, subline) = switch (state.connState) {
      VpnConnectionState.connected => (
          'اتصال شما امن است',
          '${state.country.flag} ${state.country.nameFA} • ${state.engineMode.titleFA}'
        ),
      VpnConnectionState.connecting => (
          'در حال یافتن بهترین مسیر',
          'سرورها آزموده می‌شوند تا سریع‌ترین مسیر امن انتخاب شود'
        ),
      VpnConnectionState.healing => (
          'در حال ترمیم خودکار',
          'مسیر جایگزین بدون نیاز به دخالت شما آماده می‌شود'
        ),
      VpnConnectionState.error => (
          'اتصال برقرار نشد',
          'می‌توانید دوباره تلاش کنید یا عیب‌یابی هوشمند را اجرا کنید'
        ),
      VpnConnectionState.disconnected => (
          'آمادهٔ اتصال امن',
          'بدون هیچ تنظیم دستی؛ بهترین سرور خودکار انتخاب می‌شود'
        ),
    };

    return SingleChildScrollView(
      padding: const EdgeInsets.fromLTRB(18, 10, 18, 22),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const SizedBox(height: 6),
          AnimatedSwitcher(
            duration: const Duration(milliseconds: 300),
            child: Column(
              key: ValueKey(headline),
              children: [
                Text(
                  headline,
                  textAlign: TextAlign.center,
                  style: TextStyle(
                    color: c.textPrimary,
                    fontSize: 25,
                    fontWeight: FontWeight.w900,
                    height: 1.3,
                  ),
                ),
                const SizedBox(height: 5),
                Text(
                  subline,
                  textAlign: TextAlign.center,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                      color: c.textMuted, fontSize: 12.5, height: 1.6),
                ),
              ],
            ),
          ),
          const SizedBox(height: 10),
          Center(
            child: GlowingConnectOrb(
              state: state.connState,
              connectedSeconds: state.connectedSeconds,
              onTap: ctrl.toggleConnection,
            ),
          ),
          if (state.fallbackStatusFA != null) ...[
            const SizedBox(height: 14),
            FallbackStatusBanner(message: state.fallbackStatusFA!),
          ],
          if (state.errorMessageFA != null) ...[
            const SizedBox(height: 14),
            ErrorBanner(
              message: state.errorMessageFA!,
              onDismiss: ctrl.clearError,
              onRetry: state.connState == VpnConnectionState.error
                  ? ctrl.toggleConnection
                  : null,
              onDiagnose: () => Navigator.of(context).push(
                MaterialPageRoute<void>(
                    builder: (_) => const DiagnosticsScreen()),
              ),
            ),
          ],
          if (state.availableUpdate != null) ...[
            const SizedBox(height: 14),
            _UpdateAnnouncement(
              info: state.availableUpdate!,
              downloading: state.updateDownloading,
              onInstall: ctrl.downloadAndInstallUpdate,
              onDismiss: ctrl.dismissUpdate,
            ),
          ],
          const SizedBox(height: 18),
          ClickableIpCard(
            connState: state.connState,
            isTesting: state.ipTesting,
            lastResult: state.lastIpTest,
            onTapTest: ctrl.testIpRectangle,
          ),
          const SizedBox(height: 12),
          DualSelectorRow(
            selectedCountry: state.country,
            selectedMode: state.engineMode,
            onCountryChanged: ctrl.selectCountry,
            onModeChanged: ctrl.selectEngineMode,
            onCountryPickerOpened: ctrl.refreshCountries,
          ),
          const SizedBox(height: 12),
          TelemetryBar(
            connState: state.connState,
            realDelayMs: state.realDelayMs,
            uploadBps: state.uploadBps,
            downloadBps: state.downloadBps,
          ),
          const SizedBox(height: 16),
          Row(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              Icon(Icons.verified_user_outlined, size: 14, color: c.textMuted),
              const SizedBox(width: 6),
              Flexible(
                child: Text(
                  'مسیریابی مستقیم سایت‌های ایرانی • فید سرور امضاشده',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: c.textMuted, fontSize: 11),
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }
}

class _UpdateAnnouncement extends StatelessWidget {
  final AppUpdateInfo info;
  final bool downloading;
  final VoidCallback onInstall;
  final VoidCallback onDismiss;

  const _UpdateAnnouncement({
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
                  size: 42),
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
                          color: c.textMuted, fontSize: 11.5, height: 1.6),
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
                    ? const SizedBox(
                        width: 14,
                        height: 14,
                        child: CircularProgressIndicator(
                            strokeWidth: 2, color: Colors.white),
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
/// is being tried or carries the connection.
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
              icon: Icons.shield_moon_outlined, color: c.warning, size: 38),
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
