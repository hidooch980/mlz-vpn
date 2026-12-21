import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:qr_flutter/qr_flutter.dart';

import '../screens/diagnostics_screen.dart';
import '../state/vpn_controller.dart';
import '../theme/mlz_theme.dart';

void openDiagnosticsSheet(
    BuildContext context, MlzAppState _, VpnController ctrl) {
  // The full-screen workspace runs the 9-step suite automatically and exposes
  // detailed findings plus one-tap auto-healing.
  Navigator.of(context).push(
    MaterialPageRoute<void>(builder: (_) => const DiagnosticsScreen()),
  );
}

void openLanShareSheet(
    BuildContext context, MlzAppState _, VpnController ctrl) {
  bool usePin = true;

  showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    builder: (ctx) {
      return Consumer(
        builder: (ctx, ref, _) {
          final c = ctx.mlz;
          final liveState = ref.watch(vpnControllerProvider);
          final lan = liveState.lanShare;
          final qrData =
              'http://${lan.username.isNotEmpty ? '${lan.username}:${lan.pin}@' : ''}${lan.primaryIp}:${lan.port}';

          return AuroraSheet(
            title: 'اشتراک نقطه اتصال (LAN / Hotspot)',
            subtitle: 'دستگاه‌های دیگر شبکه از تونل این دستگاه عبور می‌کنند',
            trailing: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (liveState.lanBusy)
                  const Padding(
                    padding: EdgeInsetsDirectional.only(end: 8),
                    child: SizedBox(
                      width: 16,
                      height: 16,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    ),
                  ),
                Switch.adaptive(
                  value: lan.enabled,
                  onChanged: liveState.lanBusy
                      ? null
                      : (v) =>
                          ctrl.toggleLanSharing(enabled: v, usePin: usePin),
                ),
              ],
            ),
            child: SingleChildScrollView(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  if (liveState.errorMessageFA != null) ...[
                    Container(
                      padding: const EdgeInsets.all(12),
                      decoration: BoxDecoration(
                        color: c.error.withValues(alpha: 0.10),
                        borderRadius: BorderRadius.circular(MlzRadii.small),
                        border:
                            Border.all(color: c.error.withValues(alpha: 0.35)),
                      ),
                      child: Text(
                        liveState.errorMessageFA!,
                        textAlign: TextAlign.center,
                        style: TextStyle(
                            color: c.error, fontSize: 12, height: 1.6),
                      ),
                    ),
                    const SizedBox(height: 12),
                  ],
                  SpatialGlassCard(
                    padding: const EdgeInsets.all(16),
                    accent: lan.enabled ? c.connectedGlow : null,
                    child: Column(
                      children: [
                        _kvRow(
                            c, 'آدرس پراکسی:', '${lan.primaryIp}:${lan.port}',
                            valueColor: c.textPrimary),
                        if (lan.pin.isNotEmpty) ...[
                          const SizedBox(height: 10),
                          _kvRow(
                              c, 'پین امنیتی:', '${lan.username} / ${lan.pin}',
                              valueColor: c.brandPrimary),
                        ],
                        const SizedBox(height: 16),
                        if (lan.enabled)
                          Container(
                            padding: const EdgeInsets.all(12),
                            decoration: BoxDecoration(
                              color: Colors.white,
                              borderRadius:
                                  BorderRadius.circular(MlzRadii.medium),
                              boxShadow: [
                                BoxShadow(
                                  color:
                                      c.connectedGlow.withValues(alpha: 0.25),
                                  blurRadius: 24,
                                  offset: const Offset(0, 8),
                                ),
                              ],
                            ),
                            child: QrImageView(
                                data: qrData,
                                version: QrVersions.auto,
                                size: 140),
                          )
                        else
                          Column(
                            children: [
                              Icon(Icons.wifi_tethering_off_rounded,
                                  size: 34, color: c.textMuted),
                              const SizedBox(height: 8),
                              Text(
                                'اشتراک خاموش است؛ با کلید بالا آن را روشن کنید',
                                textAlign: TextAlign.center,
                                style:
                                    TextStyle(color: c.textMuted, fontSize: 12),
                              ),
                            ],
                          ),
                        const SizedBox(height: 14),
                        SizedBox(
                          width: double.infinity,
                          child: OutlinedButton.icon(
                            onPressed: () =>
                                Clipboard.setData(ClipboardData(text: qrData)),
                            icon: const Icon(Icons.copy_rounded, size: 16),
                            label: const Text('کپی آدرس اتصال'),
                          ),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
          );
        },
      );
    },
  );
}

Widget _kvRow(MlzColors c, String label, String value,
    {required Color valueColor}) {
  return Row(
    mainAxisAlignment: MainAxisAlignment.spaceBetween,
    children: [
      Text(label,
          style: TextStyle(
              color: c.textMuted, fontSize: 12, fontWeight: FontWeight.w700)),
      const SizedBox(width: 12),
      Flexible(
        child: Directionality(
          textDirection: TextDirection.ltr,
          child: Text(
            value,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              color: valueColor,
              fontSize: 14,
              fontWeight: FontWeight.w900,
              fontFeatures: const [FontFeature.tabularFigures()],
            ),
          ),
        ),
      ),
    ],
  );
}

void openChangelogSheet(
    BuildContext context, MlzAppState _, VpnController ctrl) {
  ctrl.checkForUpdates();

  showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    constraints:
        BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * 0.86),
    builder: (ctx) {
      return Consumer(
        builder: (ctx, ref, _) {
          final c = ctx.mlz;
          final liveState = ref.watch(vpnControllerProvider);
          final upd = liveState.availableUpdate;
          final hasUpdate = upd != null && upd.updateAvailable;
          final lines = upd != null && upd.changelogFA.isNotEmpty
              ? upd.changelogFA
              : const [
                  'هسته ترکیبی sing-box + Xray-core + پکیج کامل سایدکارها',
                  'تست Real Delay واقعی و مسیریابی مستقیم سایت‌های .ir',
                  'بررسی خودکار فید هر ۵ دقیقه با تایید امضای Ed25519',
                ];

          return AuroraSheet(
            title: 'به‌روزرسانی و تغییرات (GitHub Releases)',
            subtitle: 'دانلود مستقیم و امن، بدون مراجعه به گیت‌هاب',
            child: SingleChildScrollView(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  if (liveState.errorMessageFA != null) ...[
                    Container(
                      padding: const EdgeInsets.all(12),
                      decoration: BoxDecoration(
                        color: c.error.withValues(alpha: 0.10),
                        borderRadius: BorderRadius.circular(MlzRadii.small),
                        border:
                            Border.all(color: c.error.withValues(alpha: 0.35)),
                      ),
                      child: Text(
                        liveState.errorMessageFA!,
                        style: TextStyle(
                            color: c.error, fontSize: 12, height: 1.6),
                      ),
                    ),
                    const SizedBox(height: 12),
                  ],
                  SpatialGlassCard(
                    padding: const EdgeInsets.all(16),
                    accent: hasUpdate ? c.brandPrimary : c.connectedGlow,
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        Row(
                          children: [
                            IconBadge(
                              icon: hasUpdate
                                  ? Icons.system_update_alt_rounded
                                  : Icons.verified_rounded,
                              color:
                                  hasUpdate ? c.brandPrimary : c.connectedGlow,
                              size: 44,
                            ),
                            const SizedBox(width: 12),
                            Expanded(
                              child: Text(
                                hasUpdate
                                    ? 'نسخه جدید ${upd.version} آماده است!'
                                    : 'نسخه فعلی ${liveState.appVersion} (به‌روز است)',
                                style: TextStyle(
                                  color: c.textPrimary,
                                  fontSize: 15,
                                  fontWeight: FontWeight.w900,
                                  height: 1.45,
                                ),
                              ),
                            ),
                            if (liveState.updateChecking)
                              const SizedBox(
                                width: 18,
                                height: 18,
                                child:
                                    CircularProgressIndicator(strokeWidth: 2),
                              ),
                          ],
                        ),
                        const SizedBox(height: 14),
                        for (final line in lines)
                          Padding(
                            padding: const EdgeInsets.only(bottom: 8),
                            child: Row(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Container(
                                  width: 6,
                                  height: 6,
                                  margin: const EdgeInsets.only(top: 7),
                                  decoration: BoxDecoration(
                                    shape: BoxShape.circle,
                                    gradient: LinearGradient(
                                        colors: c.auroraGradient),
                                  ),
                                ),
                                const SizedBox(width: 9),
                                Expanded(
                                  child: Text(
                                    line,
                                    style: TextStyle(
                                      color: c.textMuted,
                                      fontSize: 12,
                                      height: 1.7,
                                    ),
                                  ),
                                ),
                              ],
                            ),
                          ),
                        if (hasUpdate) ...[
                          const SizedBox(height: 8),
                          SizedBox(
                            width: double.infinity,
                            child: FilledButton.icon(
                              onPressed: liveState.updateDownloading
                                  ? null
                                  : ctrl.downloadAndInstallUpdate,
                              icon: liveState.updateDownloading
                                  ? const SizedBox(
                                      width: 16,
                                      height: 16,
                                      child: CircularProgressIndicator(
                                          strokeWidth: 2, color: Colors.white),
                                    )
                                  : const Icon(Icons.download_rounded,
                                      size: 18),
                              label: Text(liveState.updateDownloading
                                  ? 'در حال دانلود و بررسی امضا...'
                                  : 'دانلود امن و نصب نسخه جدید'),
                            ),
                          ),
                        ],
                      ],
                    ),
                  ),
                ],
              ),
            ),
          );
        },
      );
    },
  );
}
