import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../l10n/app_strings.dart';
import '../models/vpn_models.dart';
import '../services/desktop_platform.dart';
import '../state/vpn_controller.dart';
import '../theme/mlz_theme.dart';
import '../widgets/help_support_card.dart';
import '../widgets/settings_sheets.dart';
import '../widgets/user_features_cards.dart';
import '../widgets/wave240_cards.dart';
import 'tutorial_screen.dart';

/// Settings, grouped the way people think about it: appearance, network &
/// safety, then the smart tools. Every control keeps its original behaviour.
class SettingsScreen extends ConsumerStatefulWidget {
  const SettingsScreen({super.key});

  @override
  ConsumerState<SettingsScreen> createState() => _SettingsScreenState();
}

class _SettingsScreenState extends ConsumerState<SettingsScreen> {
  @override
  void initState() {
    super.initState();
    // Wave 1.3.0: load personal servers + usage from the engine when
    // settings first opens (on Windows this starts the proxy engine).
    WidgetsBinding.instance.addPostFrameCallback((_) {
      ref.read(vpnControllerProvider.notifier).refreshUserFeatures();
    });
  }

  @override
  Widget build(BuildContext context) {
    final state = ref.watch(vpnControllerProvider);
    final ctrl = ref.read(vpnControllerProvider.notifier);
    final c = context.mlz;

    return SingleChildScrollView(
      padding: const EdgeInsets.fromLTRB(18, 12, 18, 24),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            state.strings.settingsTitle,
            style: TextStyle(
              color: c.textPrimary,
              fontSize: 24,
              fontWeight: FontWeight.w900,
              height: 1.3,
            ),
          ),
          const SizedBox(height: 4),
          Text(
            state.strings.settingsSubtitle,
            style: TextStyle(color: c.textMuted, fontSize: 12.5),
          ),
          const SizedBox(height: 18),

          // ── Appearance ──────────────────────────────────────────────
          SpatialGlassCard(
            padding: const EdgeInsets.all(18),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                const SectionHeader(
                  title: 'ظاهر و رفتار شبکه',
                  subtitle: 'تم برنامه و روش برقراری تونل',
                ),
                const SizedBox(height: 16),
                Text(
                  state.strings.theme,
                  style: TextStyle(
                    color: c.textMuted,
                    fontSize: 12,
                    fontWeight: FontWeight.w700,
                  ),
                ),
                const SizedBox(height: 8),
                _segmented<ThemeMode>(
                  c: c,
                  current: state.themeMode,
                  items: const [
                    (ThemeMode.system, 'سیستم', Icons.brightness_auto_rounded),
                    (ThemeMode.dark, 'تاریک', Icons.dark_mode_rounded),
                    (ThemeMode.light, 'روشن', Icons.light_mode_rounded),
                  ],
                  onSelect: ctrl.setThemeMode,
                ),
                const SizedBox(height: 18),
                Text(
                  state.strings.languageLabel,
                  style: TextStyle(
                    color: c.textMuted,
                    fontSize: 12,
                    fontWeight: FontWeight.w700,
                  ),
                ),
                const SizedBox(height: 8),
                Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  children: [
                    for (final language in AppLanguage.values)
                      ChoiceChip(
                        key: ValueKey('languageChip-${language.code}'),
                        label: Text(language.nativeName),
                        selected: state.language == language,
                        onSelected: (_) => ctrl.setLanguage(language),
                      ),
                  ],
                ),
                if (state.language.isDraft) ...[
                  const SizedBox(height: 6),
                  Text(
                    state.strings.balochiDraftNote,
                    style: TextStyle(
                      color: c.warning,
                      fontSize: 11.5,
                      height: 1.6,
                    ),
                  ),
                ],
                if (state.language.isPartial) ...[
                  const SizedBox(height: 6),
                  Text(
                    state.strings.partialTranslationNote,
                    style: TextStyle(
                      color: c.warning,
                      fontSize: 11.5,
                      height: 1.6,
                    ),
                  ),
                ],
                if (isDesktopPlatform(currentDesktopPlatform())) ...[
                  const SizedBox(height: 18),
                  Text(
                    desktopConnectionMethodTitleFA(currentDesktopPlatform()),
                    style: TextStyle(
                      color: c.textMuted,
                      fontSize: 12,
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 8),
                  _segmented<TunnelModeOption>(
                    c: c,
                    current: state.tunnelMode,
                    items: [
                      (
                        TunnelModeOption.tun,
                        tunElevationHintFA(currentDesktopPlatform()),
                        Icons.shield_rounded,
                      ),
                      (
                        TunnelModeOption.proxy,
                        'Proxy (بدون ادمین)',
                        Icons.alt_route_rounded,
                      ),
                    ],
                    onSelect: ctrl.setTunnelMode,
                  ),
                  if (state.tunnelMode == TunnelModeOption.tun) ...[
                    const SizedBox(height: 6),
                    _switchRow(
                      c,
                      icon: Icons.block_rounded,
                      iconColor: c.error,
                      title: 'قطع‌کن اضطراری (Kill Switch)',
                      subtitle: 'اگر تونل ناگهان قطع شود، اینترنت تا اتصال دوباره مسدود می‌ماند تا IP واقعی نشت نکند',
                      value: state.killSwitch,
                      onChanged: ctrl.setKillSwitch,
                    ),
                  ],
                ],
              ],
            ),
          ),
          const SizedBox(height: 12),

          // ── Network & safety ────────────────────────────────────────
          SpatialGlassCard(
            padding: const EdgeInsets.all(18),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                const SectionHeader(
                  title: 'شبکه و امنیت',
                  subtitle: 'مسیریابی داخلی، باتری و قفل برنامه',
                ),
                const SizedBox(height: 8),
                _infoRow(
                  c,
                  icon: Icons.route_rounded,
                  iconColor: c.connectedGlow,
                  title: 'مسیریابی سایت‌های ایرانی (.ir)',
                  trailing: StatusPill(
                    label: 'مستقیم و فعال',
                    color: c.connectedGlow,
                    icon: Icons.check_rounded,
                  ),
                ),
                Divider(height: 1, color: c.borderHairline),
                _switchRow(
                  c,
                  switchKey: const ValueKey('blockAdsSwitch'),
                  icon: Icons.shield_rounded,
                  iconColor: c.auroraTeal,
                  title: state.strings.blockAdsTitle,
                  subtitle: state.strings.blockAdsSubtitle,
                  value: state.blockAds,
                  onChanged: state.blockAdsBusy ? null : ctrl.setBlockAds,
                ),
                if (state.blockAdsErrorFA != null)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 8),
                    child: Text(
                      state.blockAdsErrorFA!,
                      style: TextStyle(
                        color: c.error,
                        fontSize: 11.5,
                        height: 1.7,
                      ),
                    ),
                  ),
                Divider(height: 1, color: c.borderHairline),
                _switchRow(
                  c,
                  switchKey: const ValueKey('multihopSwitch'),
                  icon: Icons.alt_route_rounded,
                  iconColor: c.auroraViolet,
                  title: state.strings.multihopTitle,
                  subtitle: state.strings.multihopSubtitle,
                  value: state.multihop,
                  onChanged: state.multihopBusy ? null : ctrl.setMultihop,
                ),
                if (state.multihopStatusFA != null)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 8),
                    child: Text(
                      state.multihopStatusFA!,
                      style: TextStyle(
                        color: state.multihopActive
                            ? c.connectedGlow
                            : c.warning,
                        fontSize: 11.5,
                        height: 1.7,
                      ),
                    ),
                  ),
                if (state.multihopErrorFA != null)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 8),
                    child: Text(
                      state.multihopErrorFA!,
                      style: TextStyle(
                        color: c.error,
                        fontSize: 11.5,
                        height: 1.7,
                      ),
                    ),
                  ),
                Divider(height: 1, color: c.borderHairline),
                _switchRow(
                  c,
                  icon: Icons.battery_saver_rounded,
                  iconColor: c.warning,
                  title: 'حالت صرفه‌جویی باتری',
                  subtitle: 'تنظیم تطبیقی تست‌ها و همگام‌سازی ۱۵ دقیقه‌ای',
                  value: state.batterySaver,
                  onChanged: ctrl.setBatterySaver,
                ),
                Divider(height: 1, color: c.borderHairline),
                _switchRow(
                  c,
                  icon: Icons.visibility_off_rounded,
                  iconColor: c.auroraViolet,
                  title: 'حالت ناشناس کامل (بدون لاگ)',
                  subtitle: 'یادگیری بهترین پروتکل، تاریخچهٔ اتصال و آمار مصرف ثبت نمی‌شوند و داده‌های قبلی پاک می‌شوند؛ اتصال ممکن است کمی کندتر بهترین مسیر را پیدا کند',
                  value: state.anonymousMode,
                  onChanged: state.anonymousBusy ? null : ctrl.setAnonymousMode,
                ),
                if (state.anonymousBusy)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 8),
                    child: Text(
                      'در حال اعمال حالت ناشناس در هسته...',
                      style: TextStyle(color: c.textMuted, fontSize: 11.5),
                    ),
                  ),
                if (state.anonymousErrorFA != null)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 8),
                    child: Text(
                      state.anonymousErrorFA!,
                      style: TextStyle(
                        color: c.error,
                        fontSize: 11.5,
                        height: 1.7,
                      ),
                    ),
                  ),
                Divider(height: 1, color: c.borderHairline),
                _switchRow(
                  c,
                  icon: Icons.monitor_heart_rounded,
                  iconColor: c.auroraTeal,
                  title: 'گزارش ناشناس سلامت سرورها',
                  subtitle: 'فقط با اجازه شما: شمارش تجمیعی موفقیت پروتکل و اپراتور، بدون آی‌پی و شناسه و کانفیگ. پیش‌فرض خاموش است و گیرنده هنوز راه‌اندازی نشده، پس فعلاً چیزی از گوشی بیرون نمی‌رود',
                  value: state.healthReportOptIn,
                  onChanged: ctrl.setHealthReportOptIn,
                ),
                Divider(height: 1, color: c.borderHairline),
                _switchRow(
                  c,
                  icon: Icons.speed_rounded,
                  iconColor: c.auroraTeal,
                  title: 'نسخه سبک (گوشی‌های ضعیف)',
                  subtitle: 'انیمیشن و جلوه‌های تصویری کمتر و بررسی پس‌زمینهٔ کمتر؛ صرفه‌جویی باتری را هم روشن می‌کند (پیش‌فرض خاموش)',
                  value: state.liteMode,
                  onChanged: ctrl.setLiteMode,
                ),
                Divider(height: 1, color: c.borderHairline),
                _switchRow(
                  c,
                  icon: Icons.power_settings_new_rounded,
                  iconColor: c.connectedGlow,
                  title: 'اتصال خودکار هنگام روشن‌شدن',
                  subtitle: 'پس از روشن‌شدن دستگاه یا ورود به ویندوز، خودش وصل می‌شود (پیش‌فرض خاموش)',
                  value: state.autoConnectOnBoot,
                  onChanged: ctrl.setAutoConnectOnBoot,
                ),
                Divider(height: 1, color: c.borderHairline),
                _switchRow(
                  c,
                  icon: Icons.wifi_find_rounded,
                  iconColor: c.brandPrimary,
                  title: 'وصل مجدد پس از تغییر شبکه',
                  subtitle: 'اگر شبکه عوض شود (وای‌فای/داده) و تونل قطع شده باشد، خودش دوباره وصل می‌شود',
                  value: state.autoReconnect,
                  onChanged: ctrl.setAutoReconnect,
                ),
                Divider(height: 1, color: c.borderHairline),
                _switchRow(
                  c,
                  icon: Icons.fingerprint_rounded,
                  iconColor: c.auroraViolet,
                  title: 'قفل برنامه با اثرانگشت / PIN',
                  subtitle: 'هنگام باز شدن برنامه احراز هویت می‌خواهد',
                  value: state.appLockEnabled,
                  onChanged: ctrl.setAppLock,
                ),
              ],
            ),
          ),
          const SizedBox(height: 12),

          // ── Wave 1.3.0 user features ────────────────────────────────
          const SplitTunnelCard(),
          const SizedBox(height: 12),
          const UsageCard(),
          const SizedBox(height: 12),
          const AnnouncementCard(),
          const SizedBox(height: 12),
          const InviteFriendCard(),
          const SizedBox(height: 12),
          const SettingsBackupCard(),
          const SizedBox(height: 12),
          const HelpSupportCard(),
          const SizedBox(height: 12),

          // ── Smart tools ─────────────────────────────────────────────
          SpatialGlassCard(
            padding: const EdgeInsets.all(18),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                const SectionHeader(
                  title: 'ابزارهای هوشمند و به‌روزرسانی',
                  subtitle: 'عیب‌یابی، اشتراک اتصال و نسخهٔ جدید',
                ),
                const SizedBox(height: 14),
                _actionTile(
                  c,
                  icon: Icons.health_and_safety_outlined,
                  iconColor: c.auroraTeal,
                  title: 'عیب‌یابی هوشمند و خودترمیمی',
                  subtitle: '۹ بررسی خودکار و رفع مشکلات با یک لمس',
                  onTap: () => openDiagnosticsSheet(context, state, ctrl),
                ),
                const SizedBox(height: 10),
                _actionTile(
                  c,
                  icon: Icons.school_rounded,
                  iconColor: c.connectedGlow,
                  title: 'آموزش گام‌به‌گام فارسی',
                  subtitle: 'وصل‌شدن، انتخاب کشور، قطعی اینترنت و عیب‌یابی',
                  onTap: () => Navigator.of(context).push(
                    MaterialPageRoute<void>(
                      builder: (_) => const TutorialScreen(),
                    ),
                  ),
                ),
                const SizedBox(height: 10),
                _actionTile(
                  c,
                  icon: Icons.wifi_tethering_rounded,
                  iconColor: c.brandPrimary,
                  title: 'اشتراک نقطه اتصال (LAN / Hotspot)',
                  subtitle: 'اتصال دستگاه‌های دیگر از طریق این دستگاه',
                  onTap: () => openLanShareSheet(context, state, ctrl),
                ),
                const SizedBox(height: 10),
                _actionTile(
                  c,
                  icon: Icons.system_update_alt_rounded,
                  iconColor: c.auroraViolet,
                  title: 'آپدیت از گیت‌هاب و Changelog',
                  subtitle: 'بررسی نسخهٔ جدید و دیدن تغییرات',
                  onTap: () => openChangelogSheet(context, state, ctrl),
                ),
              ],
            ),
          ),
          const SizedBox(height: 20),
          // Bundled cores: versions shipped inside the app. Cores update
          // automatically with a signed app release; no separate install.
          SpatialGlassCard(
            padding: const EdgeInsets.all(18),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                const SectionHeader(
                  title: 'هسته‌های داخل برنامه',
                  subtitle: 'همه هسته‌ها داخل خود اپ هستند و با آپدیت برنامه خودکار تازه می‌شوند؛ نصب جدا روی گوشی لازم نیست',
                ),
                const SizedBox(height: 12),
                if (state.coreVersions.isEmpty)
                  Text(
                    'نسخه هسته‌ها پس از اولین اتصال موتور نمایش داده می‌شود.',
                    style: TextStyle(color: c.textMuted, fontSize: 12.5),
                  )
                else
                  for (final core in state.coreVersions)
                    Padding(
                      padding: const EdgeInsets.symmetric(vertical: 5),
                      child: Row(
                        children: [
                          Icon(
                            Icons.memory_rounded,
                            size: 18,
                            color: c.auroraTeal,
                          ),
                          const SizedBox(width: 10),
                          Expanded(
                            child: Text(
                              core.name,
                              style: TextStyle(
                                color: c.textPrimary,
                                fontSize: 13,
                                fontWeight: FontWeight.w700,
                              ),
                            ),
                          ),
                          Directionality(
                            textDirection: TextDirection.ltr,
                            child: Text(
                              core.version,
                              style: TextStyle(
                                color: c.textMuted,
                                fontSize: 12.5,
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
              ],
            ),
          ),
          const SizedBox(height: 20),
          Center(
            child: Column(
              children: [
                const BrandMark(size: 34),
                const SizedBox(height: 9),
                Text(
                  'MLZ VPN • نسخه ${state.appVersion}',
                  style: TextStyle(
                    color: c.textPrimary,
                    fontSize: 12,
                    fontWeight: FontWeight.w800,
                  ),
                ),
                const SizedBox(height: 3),
                Text(
                  'MLZ VPN • متن‌باز تحت مجوز GPL-3.0',
                  style: TextStyle(color: c.textMuted, fontSize: 11.5),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _segmented<T>({
    required MlzColors c,
    required T current,
    required List<(T, String, IconData)> items,
    required ValueChanged<T> onSelect,
  }) {
    return Container(
      padding: const EdgeInsets.all(4),
      decoration: BoxDecoration(
        color: c.elevatedSurface.withValues(alpha: 0.65),
        borderRadius: BorderRadius.circular(MlzRadii.chip),
        border: Border.all(color: c.borderHairline),
      ),
      child: Row(
        children: items.map((item) {
          final selected = item.$1 == current;
          return Expanded(
            child: Material(
              color: Colors.transparent,
              borderRadius: BorderRadius.circular(MlzRadii.chip),
              child: InkWell(
                onTap: () => onSelect(item.$1),
                borderRadius: BorderRadius.circular(MlzRadii.chip),
                child: AnimatedContainer(
                  duration: const Duration(milliseconds: 260),
                  curve: Curves.easeOutCubic,
                  padding: const EdgeInsets.symmetric(
                    vertical: 10,
                    horizontal: 6,
                  ),
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(MlzRadii.chip),
                    color: selected ? c.brandPrimary : null,
                  ),
                  child: Row(
                    mainAxisAlignment: MainAxisAlignment.center,
                    children: [
                      Icon(
                        item.$3,
                        size: 15,
                        color: selected ? c.onBrand : c.textMuted,
                      ),
                      const SizedBox(width: 6),
                      Flexible(
                        child: Text(
                          item.$2,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            color: selected ? c.onBrand : c.textMuted,
                            fontSize: 12,
                            fontWeight: selected
                                ? FontWeight.w900
                                : FontWeight.w700,
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          );
        }).toList(),
      ),
    );
  }

  Widget _switchRow(
    MlzColors c, {
    Key? switchKey,
    required IconData icon,
    required Color iconColor,
    required String title,
    required String subtitle,
    required bool value,
    required ValueChanged<bool>? onChanged,
  }) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 10),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          IconBadge(icon: icon, color: iconColor, size: 38),
          const SizedBox(width: 11),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  title,
                  style: TextStyle(
                    color: c.textPrimary,
                    fontSize: 13.5,
                    fontWeight: FontWeight.w800,
                    height: 1.45,
                  ),
                ),
                const SizedBox(height: 2),
                Text(
                  subtitle,
                  style: TextStyle(
                    color: c.textMuted,
                    fontSize: 11.5,
                    height: 1.6,
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(width: 8),
          Switch.adaptive(key: switchKey, value: value, onChanged: onChanged),
        ],
      ),
    );
  }

  Widget _infoRow(
    MlzColors c, {
    required IconData icon,
    required Color iconColor,
    required String title,
    required Widget trailing,
  }) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 10),
      child: Row(
        children: [
          IconBadge(icon: icon, color: iconColor, size: 38),
          const SizedBox(width: 11),
          Expanded(
            child: Text(
              title,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: c.textPrimary,
                fontSize: 13.5,
                fontWeight: FontWeight.w800,
              ),
            ),
          ),
          const SizedBox(width: 8),
          trailing,
        ],
      ),
    );
  }

  Widget _actionTile(
    MlzColors c, {
    required IconData icon,
    required Color iconColor,
    required String title,
    required String subtitle,
    required VoidCallback onTap,
  }) {
    return Material(
      color: Colors.transparent,
      borderRadius: BorderRadius.circular(MlzRadii.medium),
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(MlzRadii.medium),
        child: Ink(
          padding: const EdgeInsets.symmetric(horizontal: 13, vertical: 12),
          decoration: BoxDecoration(
            color: c.elevatedSurface.withValues(alpha: 0.55),
            borderRadius: BorderRadius.circular(MlzRadii.medium),
            border: Border.all(color: c.borderHairline),
          ),
          child: Row(
            children: [
              IconBadge(icon: icon, color: iconColor, size: 42),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      title,
                      style: TextStyle(
                        color: c.textPrimary,
                        fontSize: 13.5,
                        fontWeight: FontWeight.w900,
                        height: 1.45,
                      ),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      subtitle,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(color: c.textMuted, fontSize: 11.5),
                    ),
                  ],
                ),
              ),
              const SizedBox(width: 8),
              Container(
                width: 28,
                height: 28,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  color: c.glassCard,
                  border: Border.all(color: c.borderHairline),
                ),
                child: Icon(
                  Icons.chevron_left_rounded,
                  size: 18,
                  color: c.textMuted,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
