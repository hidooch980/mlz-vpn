import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../models/vpn_models.dart';
import '../state/vpn_controller.dart';
import '../theme/mlz_theme.dart';

/// Two aligned selector cards — country and connection mode/core — opening
/// Aurora bottom sheets. Selection logic and ordering are unchanged.
class DualSelectorRow extends StatelessWidget {
  final CountryChoice selectedCountry;
  final EngineModeOption selectedMode;
  final ValueChanged<CountryChoice> onCountryChanged;
  final ValueChanged<EngineModeOption> onModeChanged;

  /// Called when the country picker opens so fresh server counts/pings load.
  final VoidCallback? onCountryPickerOpened;

  /// Overrides platform detection (tests render the Android layout on Linux).
  final bool? isAndroid;

  const DualSelectorRow({
    super.key,
    required this.selectedCountry,
    required this.selectedMode,
    required this.onCountryChanged,
    required this.onModeChanged,
    this.onCountryPickerOpened,
    this.isAndroid,
  });

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    return IntrinsicHeight(
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Expanded(
            child: _SelectorCard(
              icon: Icons.public_rounded,
              iconColor: c.auroraTeal,
              label: 'کشور اتصال',
              value: selectedCountry.bestPingMs > 0
                  ? '${selectedCountry.flag} ${selectedCountry.nameFA} • ${selectedCountry.bestPingMs}ms'
                  : '${selectedCountry.flag} ${selectedCountry.nameFA}',
              detail: selectedCountry.detailFA,
              onTap: () => _openCountryDrawer(context),
            ),
          ),
          const SizedBox(width: 12),
          Expanded(
            child: _SelectorCard(
              icon: Icons.hub_outlined,
              iconColor: c.auroraViolet,
              label: 'حالت / هسته',
              value: selectedMode.titleFA,
              detail: selectedMode.subtitleFA,
              onTap: () => _openEngineDrawer(context),
            ),
          ),
        ],
      ),
    );
  }

  void _openCountryDrawer(BuildContext context) {
    onCountryPickerOpened?.call();
    showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      constraints:
          BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * 0.86),
      builder: (ctx) {
        final c = ctx.mlz;
        return Consumer(builder: (ctx, ref, _) {
          final rows = CountryChoice.pickerOrder(
              ref.watch(vpnControllerProvider.select((s) => s.countries)));
          final selectedCode =
              ref.watch(vpnControllerProvider.select((s) => s.country.code));
          return AuroraSheet(
            title: 'انتخاب کشور (اتوماتیک یا دستی)',
            subtitle:
                'مرتب بر اساس پینگ واقعی و تعداد سرور؛ سرورهای بدون پرچم در انتها',
            child: ListView.separated(
              shrinkWrap: true,
              itemCount: rows.length,
              separatorBuilder: (_, idx) {
                // Visual break before the trailing "unknown" group.
                final next = rows[idx + 1];
                return next.isUnknown
                    ? Padding(
                        padding: const EdgeInsets.symmetric(vertical: 6),
                        child: Row(
                          children: [
                            Expanded(child: Divider(color: c.borderHairline)),
                            const SizedBox(width: 10),
                            Text('کشور نامشخص',
                                style: TextStyle(
                                    color: c.textMuted,
                                    fontSize: 10.5,
                                    fontWeight: FontWeight.w700)),
                            const SizedBox(width: 10),
                            Expanded(child: Divider(color: c.borderHairline)),
                          ],
                        ),
                      )
                    : const SizedBox(height: 8);
              },
              itemBuilder: (_, idx) {
                final item = rows[idx];
                final active = item.code == selectedCode;
                final pingColor = item.bestPingMs <= 0
                    ? c.textMuted
                    : item.bestPingMs < 100
                        ? c.connectedGlow
                        : item.bestPingMs < 200
                            ? c.warning
                            : c.error;
                return SpatialGlassCard(
                  key: ValueKey('country-${item.code}'),
                  onTap: () {
                    Navigator.of(ctx).pop();
                    onCountryChanged(item);
                  },
                  padding:
                      const EdgeInsets.symmetric(horizontal: 13, vertical: 11),
                  borderRadius: MlzRadii.medium,
                  accent: active ? c.brandPrimary : null,
                  child: Row(
                    children: [
                      Container(
                        width: 42,
                        height: 42,
                        alignment: Alignment.center,
                        decoration: BoxDecoration(
                          shape: BoxShape.circle,
                          color: c.elevatedSurface,
                          border: Border.all(
                            color: active
                                ? c.brandPrimary.withValues(alpha: 0.55)
                                : c.borderHairline,
                          ),
                        ),
                        child: Text(item.flag,
                            style: const TextStyle(fontSize: 19)),
                      ),
                      const SizedBox(width: 11),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(
                              item.nameFA,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: TextStyle(
                                color: c.textPrimary,
                                fontSize: 13.5,
                                fontWeight:
                                    active ? FontWeight.w900 : FontWeight.w700,
                              ),
                            ),
                            const SizedBox(height: 2),
                            Text(
                              item.detailFA,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style:
                                  TextStyle(color: c.textMuted, fontSize: 11),
                            ),
                          ],
                        ),
                      ),
                      const SizedBox(width: 8),
                      if (active) ...[
                        Icon(Icons.check_circle_rounded,
                            size: 19, color: c.brandPrimary),
                        const SizedBox(width: 8),
                      ],
                      Container(
                        padding: const EdgeInsets.symmetric(
                            horizontal: 9, vertical: 4),
                        decoration: BoxDecoration(
                          color: pingColor.withValues(alpha: 0.12),
                          borderRadius: BorderRadius.circular(MlzRadii.chip),
                          border: Border.all(
                              color: pingColor.withValues(alpha: 0.32)),
                        ),
                        child: Directionality(
                          textDirection: TextDirection.ltr,
                          child: Text(
                            item.pingLabel,
                            style: TextStyle(
                              color: pingColor,
                              fontSize: 11.5,
                              fontWeight: FontWeight.w800,
                              fontFeatures: const [
                                FontFeature.tabularFigures()
                              ],
                            ),
                          ),
                        ),
                      ),
                    ],
                  ),
                );
              },
            ),
          );
        });
      },
    );
  }

  void _openEngineDrawer(BuildContext context) {
    final android = isAndroid ?? Platform.isAndroid;
    final groups = EngineModeOption.grouped();
    showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      constraints:
          BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * 0.86),
      builder: (ctx) {
        final c = ctx.mlz;
        final children = <Widget>[];
        for (final entry in groups) {
          final group = entry.key;
          final groupDisabled =
              android && entry.value.every((m) => !m.supportedOnAndroid);
          children.add(Padding(
            padding: EdgeInsets.only(top: children.isEmpty ? 0 : 16, bottom: 8),
            child: Row(
              children: [
                Container(
                  width: 4,
                  height: 16,
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(MlzRadii.chip),
                    gradient: LinearGradient(
                      begin: Alignment.topCenter,
                      end: Alignment.bottomCenter,
                      colors: groupDisabled
                          ? [c.textMuted, c.textMuted]
                          : c.auroraGradient,
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                Flexible(
                  child: Text(
                    group.titleFA,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: groupDisabled ? c.textMuted : c.textPrimary,
                      fontSize: 13,
                      fontWeight: FontWeight.w900,
                    ),
                  ),
                ),
                if (group.protocolsHint.isNotEmpty) ...[
                  const SizedBox(width: 8),
                  Expanded(
                    child: Directionality(
                      textDirection: TextDirection.ltr,
                      child: Text(
                        group.protocolsHint,
                        textAlign: TextAlign.right,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(color: c.textMuted, fontSize: 10.5),
                      ),
                    ),
                  ),
                ],
              ],
            ),
          ));
          for (final mode in entry.value) {
            final active = mode == selectedMode;
            final enabled = !android || mode.supportedOnAndroid;
            children.add(Padding(
              padding: const EdgeInsets.only(bottom: 8),
              child: Opacity(
                opacity: enabled ? 1 : 0.45,
                child: SpatialGlassCard(
                  key: ValueKey('mode-${mode.wireValue}'),
                  onTap: enabled
                      ? () {
                          Navigator.of(ctx).pop();
                          onModeChanged(mode);
                        }
                      : null,
                  padding:
                      const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
                  borderRadius: MlzRadii.medium,
                  accent: active ? c.brandPrimary : null,
                  child: Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Padding(
                        padding: const EdgeInsets.only(top: 1),
                        child: Icon(
                          active
                              ? Icons.radio_button_checked_rounded
                              : Icons.radio_button_unchecked_rounded,
                          size: 19,
                          color: active ? c.brandPrimary : c.textMuted,
                        ),
                      ),
                      const SizedBox(width: 10),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(
                              mode.titleFA,
                              style: TextStyle(
                                color: active ? c.brandPrimary : c.textPrimary,
                                fontSize: 13.5,
                                fontWeight: FontWeight.w900,
                                height: 1.4,
                              ),
                            ),
                            const SizedBox(height: 3),
                            Text(
                              mode.subtitleFA,
                              style: TextStyle(
                                  color: c.textMuted,
                                  fontSize: 11.5,
                                  height: 1.55),
                            ),
                          ],
                        ),
                      ),
                      if (!enabled) ...[
                        const SizedBox(width: 8),
                        StatusPill(
                          label: 'فقط ویندوز',
                          color: c.textMuted,
                          icon: Icons.desktop_windows_outlined,
                        ),
                      ],
                    ],
                  ),
                ),
              ),
            ));
          }
        }
        return AuroraSheet(
          title: 'حالت اتصال (اتوماتیک یا بر اساس هسته‌ها)',
          subtitle:
              'اتوماتیک خودش بین Reality، XHTTP، Hysteria2 و بقیه بهترین را انتخاب می‌کند',
          child: ListView(shrinkWrap: true, children: children),
        );
      },
    );
  }
}

class _SelectorCard extends StatelessWidget {
  final IconData icon;
  final Color iconColor;
  final String label;
  final String value;
  final String detail;
  final VoidCallback onTap;

  const _SelectorCard({
    required this.icon,
    required this.iconColor,
    required this.label,
    required this.value,
    required this.detail,
    required this.onTap,
  });

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    return SpatialGlassCard(
      onTap: onTap,
      padding: const EdgeInsets.all(14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              IconBadge(icon: icon, color: iconColor, size: 34),
              const Spacer(),
              Container(
                width: 26,
                height: 26,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  color: c.elevatedSurface,
                  border: Border.all(color: c.borderHairline),
                ),
                child: Icon(Icons.keyboard_arrow_down_rounded,
                    size: 17, color: c.textMuted),
              ),
            ],
          ),
          const SizedBox(height: 11),
          Text(
            label,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              color: c.textMuted,
              fontSize: 11.5,
              fontWeight: FontWeight.w700,
            ),
          ),
          const SizedBox(height: 3),
          Text(
            value,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              color: c.textPrimary,
              fontSize: 13.5,
              fontWeight: FontWeight.w900,
              height: 1.4,
            ),
          ),
          const SizedBox(height: 3),
          Text(
            detail,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(color: c.textMuted, fontSize: 10.5),
          ),
        ],
      ),
    );
  }
}
