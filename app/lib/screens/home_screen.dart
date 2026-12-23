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
import '../widgets/wave240_cards.dart';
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

    final strings = state.strings;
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
                    color: c.textMuted,
                    fontSize: 12.5,
                    height: 1.6,
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: 10),
          Center(
            child: GlowingConnectOrb(
              state: state.connState,
              connectedSeconds: state.connectedSeconds,
              connectingSeconds: state.connectingSeconds,
              onTap: ctrl.toggleConnection,
              reducedMotion: state.liteMode,
            ),
          ),
          // Wave 2.7.0: while connecting, always show live progress —
          // the engine stage (`stage_fa`, else `fallback_status_fa`)
          // plus ticking elapsed time — instead of a static
          // «در حال اتصال». The fallback banner below then only
          // covers the connected state, so nothing is duplicated.
          if (state.connState == VpnConnectionState.connecting) ...[
            const SizedBox(height: 14),
            FallbackStatusBanner(
              message:
                  '${state.connectStageFA ?? state.fallbackStatusFA ?? 'در حال جستجوی بهترین مسیر…'}'
                  ' • زمان سپری‌شده: ${formatConnectingElapsedFA(state.connectingSeconds)}',
            ),
          ] else if (state.fallbackStatusFA != null) ...[
            const SizedBox(height: 14),
            FallbackStatusBanner(message: state.fallbackStatusFA!),
          ],
          if (state.protocolStatusFA != null) ...[
            const SizedBox(height: 14),
            FallbackStatusBanner(message: state.protocolStatusFA!),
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
                  builder: (_) => const DiagnosticsScreen(),
                ),
              ),
            ),
          ],
          if (state.shutdownPlanFA != null) ...[
            const SizedBox(height: 14),
            FallbackStatusBanner(
              message: 'برنامهٔ قطعی جاری: ${state.shutdownPlanFA!}',
            ),
          ],
          if (state.betterServer != null) ...[
            const SizedBox(height: 14),
            const BetterServerBanner(),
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
          // Wave 1.3.0 one-tap user profiles.
          _UserProfileChips(state: state, ctrl: ctrl),
          const SizedBox(height: 12),
          TelemetryBar(
            connState: state.connState,
            realDelayMs: state.realDelayMs,
            uploadBps: state.uploadBps,
            downloadBps: state.downloadBps,
          ),
          // Announcements sit below the primary controls so the
          // connect orb and selectors stay above the fold.
          if (state.visibleAnnouncement != null) ...[
            const SizedBox(height: 14),
            const AnnouncementCard(compact: true),
          ],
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
                    ? const SizedBox(
                        width: 14,
                        height: 14,
                        child: CircularProgressIndicator(
                          strokeWidth: 2,
                          color: Colors.white,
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

/// One-tap ready profiles (wave 1.3.0): gaming, streaming, banking and
/// anti-filter, layered on the 1.2.0 protocol profiles.
class _UserProfileChips extends StatelessWidget {
  final MlzAppState state;
  final VpnController ctrl;
  const _UserProfileChips({required this.state, required this.ctrl});

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    final strings = state.strings;
    final profiles = <(EngineModeOption, String, IconData)>[
      (
        EngineModeOption.profileGaming,
        strings.profileGaming,
        Icons.sports_esports_rounded,
      ),
      (
        EngineModeOption.profileStreaming,
        strings.profileStreaming,
        Icons.play_circle_rounded,
      ),
      (
        EngineModeOption.profileBanking,
        strings.profileBanking,
        Icons.account_balance_rounded,
      ),
      (
        EngineModeOption.profileAntiFilter,
        strings.profileAntiFilter,
        Icons.shield_rounded,
      ),
    ];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(
          strings.profiles,
          style: TextStyle(
            color: c.textMuted,
            fontSize: 12,
            fontWeight: FontWeight.w700,
          ),
        ),
        const SizedBox(height: 8),
        Row(
          children: [
            for (final (mode, label, icon) in profiles) ...[
              Expanded(child: _chip(c, mode, label, icon)),
              if (mode != profiles.last.$1) const SizedBox(width: 8),
            ],
          ],
        ),
      ],
    );
  }

  Widget _chip(
    MlzColors c,
    EngineModeOption mode,
    String label,
    IconData icon,
  ) {
    final selected = state.engineMode == mode;
    return Material(
      color: Colors.transparent,
      borderRadius: BorderRadius.circular(MlzRadii.chip),
      child: InkWell(
        key: ValueKey('user-profile-${mode.wireValue}'),
        onTap: () => ctrl.selectUserProfile(mode),
        borderRadius: BorderRadius.circular(MlzRadii.chip),
        child: Container(
          padding: const EdgeInsets.symmetric(vertical: 10, horizontal: 4),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(MlzRadii.chip),
            gradient: selected
                ? LinearGradient(colors: [c.brandPrimary, c.brandSecondary])
                : null,
            color: selected ? null : c.elevatedSurface.withValues(alpha: 0.55),
            border: Border.all(color: c.borderHairline),
          ),
          child: Column(
            children: [
              Icon(
                icon,
                size: 19,
                color: selected ? Colors.white : c.textMuted,
              ),
              const SizedBox(height: 4),
              Text(
                label,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: selected ? Colors.white : c.textMuted,
                  fontSize: 11.5,
                  fontWeight: FontWeight.w800,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
