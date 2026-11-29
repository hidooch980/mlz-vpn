import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import '../models/vpn_models.dart';
import '../state/vpn_controller.dart';
import '../theme/mlz_theme.dart';

/// Two aligned selector cards opening sliding drawers:
/// 1) Country selector (Auto / Manual)
/// 2) Connection mode selector (Auto / Core-based strategies)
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
    final c = Theme.of(context).extension<MlzColors>()!;

    return Row(
      children: [
        Expanded(
          child: SpatialGlassCard(
            onTap: () => _openCountryDrawer(context),
            padding: const EdgeInsets.all(14),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Expanded(
                      child: Text(
                        'کشور اتصال',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(color: c.textMuted, fontSize: 12),
                      ),
                    ),
                    Icon(Icons.keyboard_arrow_down_rounded, size: 18, color: c.textMuted),
                  ],
                ),
                const SizedBox(height: 6),
                Text(
                  selectedCountry.bestPingMs > 0
                      ? '${selectedCountry.flag} ${selectedCountry.nameFA} • ${selectedCountry.bestPingMs}ms'
                      : '${selectedCountry.flag} ${selectedCountry.nameFA}',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: c.textPrimary, fontSize: 13, fontWeight: FontWeight.w700),
                ),
              ],
            ),
          ),
        ),
        const SizedBox(width: 12),
        Expanded(
          child: SpatialGlassCard(
            onTap: () => _openEngineDrawer(context),
            padding: const EdgeInsets.all(14),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Expanded(
                      child: Text(
                        'حالت / هسته',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(color: c.textMuted, fontSize: 12),
                      ),
                    ),
                    Icon(Icons.keyboard_arrow_down_rounded, size: 18, color: c.textMuted),
                  ],
                ),
                const SizedBox(height: 6),
                Text(
                  selectedMode.titleFA,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: c.textPrimary, fontSize: 13, fontWeight: FontWeight.w700),
                ),
              ],
            ),
          ),
        ),
      ],
    );
  }

  Widget _sheetFrame(BuildContext context, {required String title, required String subtitle, required Widget list}) {
    final c = Theme.of(context).extension<MlzColors>()!;
    return Directionality(
      textDirection: TextDirection.rtl,
      child: SafeArea(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 20),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Center(
                child: Container(width: 42, height: 4, decoration: BoxDecoration(color: c.textMuted.withValues(alpha: 0.4), borderRadius: BorderRadius.circular(8))),
              ),
              const SizedBox(height: 14),
              Text(title, style: TextStyle(color: c.textPrimary, fontSize: 16, fontWeight: FontWeight.w800)),
              const SizedBox(height: 4),
              Text(subtitle, style: TextStyle(color: c.textMuted, fontSize: 12)),
              const SizedBox(height: 12),
              Flexible(child: list),
            ],
          ),
        ),
      ),
    );
  }

  void _openCountryDrawer(BuildContext context) {
    final c = Theme.of(context).extension<MlzColors>()!;
    onCountryPickerOpened?.call();
    showModalBottomSheet<void>(
      context: context,
      backgroundColor: c.canvas,
      isScrollControlled: true,
      constraints: BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * 0.85),
      shape: const RoundedRectangleBorder(borderRadius: BorderRadius.vertical(top: Radius.circular(28))),
      builder: (ctx) {
        return Consumer(builder: (ctx, ref, _) {
          final rows = CountryChoice.pickerOrder(ref.watch(vpnControllerProvider.select((s) => s.countries)));
          final selectedCode = ref.watch(vpnControllerProvider.select((s) => s.country.code));
          return _sheetFrame(
            ctx,
            title: 'انتخاب کشور (اتوماتیک یا دستی)',
            subtitle: 'مرتب بر اساس پینگ واقعی و تعداد سرور؛ سرورهای بدون پرچم در انتها',
            list: ListView.separated(
              shrinkWrap: true,
              itemCount: rows.length,
              separatorBuilder: (_, idx) {
                // Visual break before the trailing "unknown" group.
                final next = rows[idx + 1];
                return next.isUnknown ? Divider(height: 20, color: c.textMuted.withValues(alpha: 0.25)) : const SizedBox(height: 8);
              },
              itemBuilder: (_, idx) {
                final item = rows[idx];
                final active = item.code == selectedCode;
                return SpatialGlassCard(
                  key: ValueKey('country-${item.code}'),
                  onTap: () {
                    Navigator.of(ctx).pop();
                    onCountryChanged(item);
                  },
                  padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
                  borderColorOverride: active ? c.brandPrimary : null,
                  child: Row(
                    children: [
                      Text(item.flag, style: const TextStyle(fontSize: 20)),
                      const SizedBox(width: 10),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(item.nameFA, maxLines: 1, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.textPrimary, fontWeight: active ? FontWeight.w800 : FontWeight.w600)),
                            const SizedBox(height: 2),
                            Text(item.detailFA, maxLines: 1, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.textMuted, fontSize: 11)),
                          ],
                        ),
                      ),
                      const SizedBox(width: 8),
                      Directionality(
                        textDirection: TextDirection.ltr,
                        child: Text(item.pingLabel, style: TextStyle(color: active ? c.brandPrimary : c.textMuted, fontSize: 12, fontWeight: FontWeight.w700)),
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
    final c = Theme.of(context).extension<MlzColors>()!;
    final android = isAndroid ?? Platform.isAndroid;
    final groups = EngineModeOption.grouped();
    showModalBottomSheet<void>(
      context: context,
      backgroundColor: c.canvas,
      isScrollControlled: true,
      constraints: BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * 0.85),
      shape: const RoundedRectangleBorder(borderRadius: BorderRadius.vertical(top: Radius.circular(28))),
      builder: (ctx) {
        final children = <Widget>[];
        for (final entry in groups) {
          final group = entry.key;
          final groupDisabled = android && entry.value.every((m) => !m.supportedOnAndroid);
          children.add(Padding(
            padding: EdgeInsets.only(top: children.isEmpty ? 0 : 14, bottom: 6),
            child: Row(
              children: [
                Text(group.titleFA, style: TextStyle(color: groupDisabled ? c.textMuted : c.brandPrimary, fontSize: 13, fontWeight: FontWeight.w800)),
                if (group.protocolsHint.isNotEmpty) ...[
                  const SizedBox(width: 8),
                  Expanded(
                    child: Directionality(
                      textDirection: TextDirection.ltr,
                      child: Text(group.protocolsHint, textAlign: TextAlign.right, maxLines: 1, overflow: TextOverflow.ellipsis, style: TextStyle(color: c.textMuted, fontSize: 11)),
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
                  padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
                  borderColorOverride: active ? c.brandPrimary : null,
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          Expanded(child: Text(mode.titleFA, style: TextStyle(color: active ? c.brandPrimary : c.textPrimary, fontSize: 14, fontWeight: FontWeight.w800))),
                          if (!enabled) Text('فقط ویندوز', style: TextStyle(color: c.textMuted, fontSize: 11, fontWeight: FontWeight.w700)),
                        ],
                      ),
                      const SizedBox(height: 4),
                      Text(mode.subtitleFA, style: TextStyle(color: c.textMuted, fontSize: 12)),
                    ],
                  ),
                ),
              ),
            ));
          }
        }
        return _sheetFrame(
          ctx,
          title: 'حالت اتصال (اتوماتیک یا بر اساس هسته‌ها)',
          subtitle: 'اتوماتیک خودش بین Reality، XHTTP، Hysteria2 و بقیه بهترین را انتخاب می‌کند',
          list: ListView(shrinkWrap: true, children: children),
        );
      },
    );
  }
}
