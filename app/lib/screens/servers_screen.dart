import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../models/vpn_models.dart';
import '../state/vpn_controller.dart';
import '../theme/mlz_theme.dart';
import '../widgets/clickable_ip_card.dart';
import '../widgets/dual_selector_row.dart';
import '../widgets/telemetry_bar.dart';
import '../widgets/user_features_cards.dart';
import '../widgets/wave240_cards.dart';
import 'home_screen.dart';

/// Wave 2.9.0 Servers tab: everything server-related that used to
/// crowd the home screen — current server and its real quality,
/// country / core / mode selectors, ready profiles, live telemetry,
/// the full exit-IP test card, personal servers and the per-country
/// health report. No feature was removed in the redesign.
class ServersScreen extends ConsumerStatefulWidget {
  const ServersScreen({super.key});

  @override
  ConsumerState<ServersScreen> createState() => _ServersScreenState();
}

class _ServersScreenState extends ConsumerState<ServersScreen> {
  @override
  void initState() {
    super.initState();
    // Personal servers + usage come from the engine (on Windows this
    // starts the proxy engine); load when the tab first opens.
    WidgetsBinding.instance.addPostFrameCallback((_) {
      ref.read(vpnControllerProvider.notifier).refreshUserFeatures();
    });
  }

  @override
  Widget build(BuildContext context) {
    final state = ref.watch(vpnControllerProvider);
    final ctrl = ref.read(vpnControllerProvider.notifier);
    final c = context.mlz;
    final connected = state.connState == VpnConnectionState.connected;

    return SingleChildScrollView(
      padding: const EdgeInsets.fromLTRB(18, 12, 18, 24),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            state.strings.servers,
            style: TextStyle(
              color: c.textPrimary,
              fontSize: 24,
              fontWeight: FontWeight.w900,
              height: 1.3,
            ),
          ),
          const SizedBox(height: 4),
          Text(
            'سرور فعلی، انتخاب کشور و هسته، کیفیت واقعی و سرور شخصی',
            style: TextStyle(color: c.textMuted, fontSize: 12.5),
          ),
          const SizedBox(height: 18),

          // ── Current server + real quality ─────────────────────────
          SpatialGlassCard(
            padding: const EdgeInsets.all(18),
            accent: connected ? c.connectedGlow : null,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                const SectionHeader(
                  title: 'سرور فعلی',
                  subtitle: 'همان سروری که موتور واقعاً گزارش می‌کند',
                ),
                const SizedBox(height: 12),
                Text(
                  connected && state.activeNodeName.isNotEmpty
                      ? state.activeNodeName
                      : state.country.isAuto
                      ? 'انتخاب خودکار بهترین سرور'
                      : '${state.country.flag} ${state.country.nameFA}',
                  style: TextStyle(
                    color: c.textPrimary,
                    fontSize: 16,
                    fontWeight: FontWeight.w900,
                    height: 1.5,
                  ),
                ),
                const SizedBox(height: 3),
                Text(
                  '${state.country.flag} ${state.country.nameFA} • ${state.engineMode.titleFA}'
                  '${state.activePersonal ? ' • ${state.strings.personalLabel}' : ''}'
                  '${state.activeDedicated ? ' • ${state.strings.dedicatedLabel}' : ''}'
                  '${connected && state.realDelayMs > 0 ? ' • پینگ واقعی ${state.realDelayMs} ms' : ''}',
                  style: TextStyle(
                    color: c.textMuted,
                    fontSize: 12,
                    height: 1.7,
                  ),
                ),
              ],
            ),
          ),
          if (state.fallbackStatusFA != null &&
              state.connState != VpnConnectionState.connecting) ...[
            const SizedBox(height: 12),
            FallbackStatusBanner(message: state.fallbackStatusFA!),
          ],
          if (state.protocolStatusFA != null) ...[
            const SizedBox(height: 12),
            FallbackStatusBanner(message: state.protocolStatusFA!),
          ],
          if (state.shutdownPlanFA != null) ...[
            const SizedBox(height: 12),
            FallbackStatusBanner(
              message: 'برنامهٔ قطعی جاری: ${state.shutdownPlanFA!}',
            ),
          ],
          if (state.betterServer != null) ...[
            const SizedBox(height: 12),
            const BetterServerBanner(),
          ],
          const SizedBox(height: 12),

          // ── Country / core / mode + ready profiles ────────────────
          DualSelectorRow(
            selectedCountry: state.country,
            selectedMode: state.engineMode,
            onCountryChanged: ctrl.selectCountry,
            onModeChanged: ctrl.selectEngineMode,
            onCountryPickerOpened: ctrl.refreshCountries,
          ),
          const SizedBox(height: 12),
          _UserProfileChips(state: state, ctrl: ctrl),
          const SizedBox(height: 12),

          // ── Live telemetry + full exit-IP test ────────────────────
          TelemetryBar(
            connState: state.connState,
            realDelayMs: state.realDelayMs,
            uploadBps: state.uploadBps,
            downloadBps: state.downloadBps,
          ),
          const SizedBox(height: 12),
          ClickableIpCard(
            connState: state.connState,
            isTesting: state.ipTesting,
            lastResult: state.lastIpTest,
            onTapTest: ctrl.testIpRectangle,
          ),
          const SizedBox(height: 12),

          // ── Personal servers ──────────────────────────────────────
          const PersonalServersCard(),
          const SizedBox(height: 12),

          // ── Server health (wave 1.1.0) ──────────────────────────────
          SpatialGlassCard(
            padding: const EdgeInsets.all(18),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Row(
                  children: [
                    const Expanded(
                      child: SectionHeader(
                        title: 'سلامت سرورها',
                        subtitle: 'سرور سالم هر کشور و زمان آخرین تست',
                      ),
                    ),
                    IconButton(
                      tooltip: 'تازه‌سازی',
                      onPressed: ctrl.refreshCountries,
                      icon: Icon(Icons.refresh_rounded, color: c.textMuted),
                    ),
                  ],
                ),
                const SizedBox(height: 8),
                if (state.countries.isEmpty)
                  Text(
                    'هنوز گزارشی از موتور دریافت نشده؛ یک بار وصل شوید یا تازه‌سازی کنید.',
                    style: TextStyle(color: c.textMuted, fontSize: 12),
                  )
                else
                  for (final row in ctrl.countryPickerRows.skip(1)) ...[
                    Padding(
                      padding: const EdgeInsets.symmetric(vertical: 7),
                      child: Row(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(row.flag, style: const TextStyle(fontSize: 18)),
                          const SizedBox(width: 10),
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(
                                  row.nameFA,
                                  style: TextStyle(
                                    color: c.textPrimary,
                                    fontSize: 13,
                                    fontWeight: FontWeight.w800,
                                  ),
                                ),
                                const SizedBox(height: 2),
                                Text(
                                  row.healthDetailFA(),
                                  style: TextStyle(
                                    color: c.textMuted,
                                    fontSize: 11.5,
                                    height: 1.6,
                                  ),
                                ),
                              ],
                            ),
                          ),
                          StatusPill(
                            label: row.healthyCount > 0
                                ? '${row.healthyCount} سالم'
                                : 'تست‌نشده',
                            color: row.healthyCount > 0
                                ? c.connectedGlow
                                : c.warning,
                            icon: row.healthyCount > 0
                                ? Icons.check_rounded
                                : Icons.schedule_rounded,
                          ),
                        ],
                      ),
                    ),
                    Divider(height: 1, color: c.borderHairline),
                  ],
              ],
            ),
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

/// One-tap ready profiles (wave 1.3.0): gaming, streaming, banking and
/// anti-filter, layered on the 1.2.0 protocol profiles. Moved from
/// home to the Servers tab in wave 2.9.0.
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
            color: selected
                ? c.brandPrimary
                : c.elevatedSurface.withValues(alpha: 0.55),
            border: Border.all(color: c.borderHairline),
          ),
          child: Column(
            children: [
              Icon(icon, size: 19, color: selected ? c.onBrand : c.textMuted),
              const SizedBox(height: 4),
              Text(
                label,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: selected ? c.onBrand : c.textMuted,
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
