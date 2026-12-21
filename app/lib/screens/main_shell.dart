import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../models/vpn_models.dart';
import '../state/vpn_controller.dart';
import '../theme/mlz_theme.dart';
import '../widgets/biometric_lock_gate.dart';
import 'home_screen.dart';
import 'settings_screen.dart';

/// Root shell with exactly two destinations — خانه and تنظیمات — over the
/// living Aurora backdrop. Desktop gets a floating glass sidebar, mobile a
/// floating pill bar; the halo colour follows the connection state.
class MainShell extends ConsumerStatefulWidget {
  const MainShell({super.key});

  @override
  ConsumerState<MainShell> createState() => _MainShellState();
}

class _MainShellState extends ConsumerState<MainShell> {
  int _tabIndex = 0; // 0 = Home, 1 = Settings

  Color _stateColor(MlzColors c, VpnConnectionState s) => switch (s) {
        VpnConnectionState.connected => c.connectedGlow,
        VpnConnectionState.connecting ||
        VpnConnectionState.healing =>
          c.warning,
        VpnConnectionState.error => c.error,
        VpnConnectionState.disconnected => c.brandPrimary,
      };

  String _stateLabel(VpnConnectionState s, MlzAppState state) {
    final strings = state.strings;
    return switch (s) {
      VpnConnectionState.connected => strings.protectedLabel,
      VpnConnectionState.connecting => 'در حال جستجوی مسیر',
      VpnConnectionState.healing => 'در حال ترمیم اتصال',
      VpnConnectionState.error => 'اتصال ناموفق',
      VpnConnectionState.disconnected => strings.readyLabel,
    };
  }

  void _toggleTheme(BuildContext context, VpnController ctrl) {
    final next = Theme.of(context).brightness == Brightness.dark
        ? ThemeMode.light
        : ThemeMode.dark;
    ctrl.setThemeMode(next);
  }

  @override
  Widget build(BuildContext context) {
    final state = ref.watch(vpnControllerProvider);
    final ctrl = ref.read(vpnControllerProvider.notifier);
    final c = context.mlz;
    final accent = _stateColor(c, state.connState);
    final busy = state.connState == VpnConnectionState.connecting ||
        state.connState == VpnConnectionState.healing;

    if (state.appLockEnabled && !state.isUnlocked) {
      return BiometricLockGate(onUnlocked: ctrl.markUnlocked);
    }

    final isDesktop = MediaQuery.of(context).size.width >= 760;
    final body = IndexedStack(
      index: _tabIndex,
      children: const [HomeScreen(), SettingsScreen()],
    );

    if (isDesktop) {
      return Scaffold(
        backgroundColor: c.canvas,
        body: AuroraBackground(
          accent: accent,
          child: SafeArea(
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Padding(
                  padding: const EdgeInsetsDirectional.fromSTEB(16, 16, 0, 16),
                  child: SizedBox(
                    width: 236,
                    child: SpatialGlassCard(
                      padding: const EdgeInsets.fromLTRB(16, 20, 16, 16),
                      borderRadius: 30,
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [
                          Row(
                            children: [
                              const BrandMark(size: 44),
                              const SizedBox(width: 11),
                              Expanded(
                                child: Column(
                                  crossAxisAlignment: CrossAxisAlignment.start,
                                  children: [
                                    Text(
                                      'MLZ VPN',
                                      style: TextStyle(
                                        color: c.textPrimary,
                                        fontSize: 17,
                                        fontWeight: FontWeight.w900,
                                        height: 1.2,
                                      ),
                                    ),
                                    Text(
                                      state.strings.secureAuto,
                                      style: TextStyle(
                                        color: c.textMuted,
                                        fontSize: 11,
                                      ),
                                    ),
                                  ],
                                ),
                              ),
                            ],
                          ),
                          const SizedBox(height: 26),
                          _navItem(
                              c, 0, Icons.shield_rounded, state.strings.home),
                          const SizedBox(height: 8),
                          _navItem(
                              c, 1, Icons.tune_rounded, state.strings.settings),
                          const Spacer(),
                          Container(
                            padding: const EdgeInsets.all(13),
                            decoration: BoxDecoration(
                              color: accent.withValues(alpha: 0.09),
                              borderRadius:
                                  BorderRadius.circular(MlzRadii.medium),
                              border: Border.all(
                                  color: accent.withValues(alpha: 0.30)),
                            ),
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                StatusPill(
                                  label: _stateLabel(state.connState, state),
                                  color: accent,
                                  pulsing: busy,
                                ),
                                const SizedBox(height: 9),
                                Text(
                                  state.tunnelMode.labelFA,
                                  style: TextStyle(
                                    color: c.textMuted,
                                    fontSize: 11,
                                    height: 1.6,
                                  ),
                                ),
                              ],
                            ),
                          ),
                          const SizedBox(height: 12),
                          Row(
                            children: [
                              GlassIconButton(
                                tooltip: 'تغییر تم',
                                onPressed: () => _toggleTheme(context, ctrl),
                                icon: Theme.of(context).brightness ==
                                        Brightness.dark
                                    ? Icons.light_mode_rounded
                                    : Icons.dark_mode_rounded,
                              ),
                              const SizedBox(width: 10),
                              Expanded(
                                child: Text(
                                  'نسخه ${state.appVersion}',
                                  style: TextStyle(
                                    color: c.textMuted,
                                    fontSize: 11,
                                    fontWeight: FontWeight.w600,
                                  ),
                                ),
                              ),
                            ],
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
                Expanded(
                  child: Center(
                    child: ConstrainedBox(
                      constraints: const BoxConstraints(maxWidth: 580),
                      child: body,
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      );
    }

    return Scaffold(
      backgroundColor: c.canvas,
      body: AuroraBackground(
        accent: accent,
        child: SafeArea(
          bottom: false,
          child: Column(
            children: [
              Padding(
                padding: const EdgeInsets.fromLTRB(18, 12, 18, 4),
                child: Row(
                  children: [
                    const BrandMark(size: 40),
                    const SizedBox(width: 10),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            'MLZ VPN',
                            style: TextStyle(
                              color: c.textPrimary,
                              fontSize: 16.5,
                              fontWeight: FontWeight.w900,
                              height: 1.2,
                            ),
                          ),
                          Text(
                            state.strings.secureAuto,
                            style:
                                TextStyle(color: c.textMuted, fontSize: 10.5),
                          ),
                        ],
                      ),
                    ),
                    StatusPill(
                      label: _stateLabel(state.connState, state),
                      color: accent,
                      pulsing: busy,
                    ),
                    const SizedBox(width: 9),
                    GlassIconButton(
                      tooltip: 'تغییر تم',
                      onPressed: () => _toggleTheme(context, ctrl),
                      icon: Theme.of(context).brightness == Brightness.dark
                          ? Icons.light_mode_rounded
                          : Icons.dark_mode_rounded,
                    ),
                  ],
                ),
              ),
              Expanded(child: body),
            ],
          ),
        ),
      ),
      bottomNavigationBar: Container(
        color: c.canvasDeep,
        child: SafeArea(
          top: false,
          child: Padding(
            padding: const EdgeInsets.fromLTRB(22, 6, 22, 14),
            child: SpatialGlassCard(
              borderRadius: MlzRadii.chip,
              padding: const EdgeInsets.all(5),
              child: Row(
                children: [
                  Expanded(
                      child: _navItem(
                          c, 0, Icons.shield_rounded, state.strings.home)),
                  const SizedBox(width: 6),
                  Expanded(
                      child: _navItem(
                          c, 1, Icons.tune_rounded, state.strings.settings)),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }

  Widget _navItem(MlzColors c, int index, IconData icon, String label) {
    final active = _tabIndex == index;
    return Semantics(
      button: true,
      selected: active,
      label: label,
      child: Material(
        color: Colors.transparent,
        borderRadius: BorderRadius.circular(MlzRadii.chip),
        child: InkWell(
          onTap: () => setState(() => _tabIndex = index),
          borderRadius: BorderRadius.circular(MlzRadii.chip),
          child: AnimatedContainer(
            duration: const Duration(milliseconds: 280),
            curve: Curves.easeOutCubic,
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(MlzRadii.chip),
              gradient: active
                  ? LinearGradient(
                      begin: Alignment.topRight,
                      end: Alignment.bottomLeft,
                      colors: [
                        c.auroraTeal.withValues(alpha: 0.85),
                        c.brandPrimary,
                        c.brandSecondary,
                      ],
                    )
                  : null,
              boxShadow: active
                  ? [
                      BoxShadow(
                        color: c.brandPrimary.withValues(alpha: 0.38),
                        blurRadius: 18,
                        offset: const Offset(0, 6),
                      ),
                    ]
                  : null,
            ),
            child: Row(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                Icon(icon,
                    size: 19, color: active ? Colors.white : c.textMuted),
                const SizedBox(width: 8),
                Flexible(
                  child: Text(
                    label,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: active ? Colors.white : c.textMuted,
                      fontSize: 13.5,
                      fontWeight: active ? FontWeight.w900 : FontWeight.w700,
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
