/// Wave 2.4.0 cards: in-app announcements, invite-a-friend (with the
/// download QR), settings backup export/import and the better-server
/// banner. All texts are honest about source and limits; nothing here
/// invents a server credential or an announcement.
library;

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:qr_flutter/qr_flutter.dart';
import 'package:url_launcher/url_launcher.dart';

import '../models/wave240.dart';
import '../state/vpn_controller.dart';
import '../theme/mlz_theme.dart';

const _engineChannel = MethodChannel('com.mlzvpn.app/engine');

void _snack(BuildContext context, String text) {
  ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(text)));
}

// ── Announcements ─────────────────────────────────────────────────────

/// Announcement card. On home ([compact]) it shows the latest
/// undismissed announcement with a dismiss button; in settings it
/// lists the announcements with their honest source label and a
/// refresh button. Mounting tries one throttled fetch of the fresh
/// copy; failure keeps the bundled list and says so.
class AnnouncementCard extends ConsumerStatefulWidget {
  final bool compact;
  const AnnouncementCard({super.key, this.compact = false});

  @override
  ConsumerState<AnnouncementCard> createState() => _AnnouncementCardState();
}

class _AnnouncementCardState extends ConsumerState<AnnouncementCard> {
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) {
        ref.read(vpnControllerProvider.notifier).refreshAnnouncements();
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final state = ref.watch(vpnControllerProvider);
    final ctrl = ref.read(vpnControllerProvider.notifier);
    final c = context.mlz;

    if (widget.compact) {
      final a = state.visibleAnnouncement;
      if (a == null) return const SizedBox.shrink();
      return SpatialGlassCard(
        padding: const EdgeInsets.fromLTRB(16, 14, 10, 14),
        accent: c.auroraViolet,
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            IconBadge(
                icon: Icons.campaign_rounded, color: c.auroraViolet, size: 42),
            const SizedBox(width: 11),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(a.titleFA,
                      style: TextStyle(
                          color: c.textPrimary,
                          fontSize: 14,
                          fontWeight: FontWeight.w900,
                          height: 1.45)),
                  const SizedBox(height: 3),
                  Text(a.bodyFA,
                      style: TextStyle(
                          color: c.textMuted, fontSize: 11.5, height: 1.7)),
                  const SizedBox(height: 4),
                  Text(_sourceLabel(state),
                      style: TextStyle(color: c.textMuted, fontSize: 10.5)),
                ],
              ),
            ),
            GlassIconButton(
              tooltip: 'بستن اطلاعیه',
              onPressed: () => ctrl.dismissAnnouncement(a.id),
              icon: Icons.close_rounded,
            ),
          ],
        ),
      );
    }

    return SpatialGlassCard(
      padding: const EdgeInsets.all(18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              const Expanded(
                child: SectionHeader(
                  title: 'اطلاعیه‌های MLZ VPN',
                  subtitle: 'خبرهای مهم برنامه، بدون نیاز به حساب کاربری',
                ),
              ),
              IconButton(
                tooltip: 'خواندن اطلاعیه تازه',
                onPressed: state.announcementRefreshing
                    ? null
                    : () => ctrl.refreshAnnouncements(force: true),
                icon: state.announcementRefreshing
                    ? const SizedBox(
                        width: 18,
                        height: 18,
                        child: CircularProgressIndicator(strokeWidth: 2))
                    : Icon(Icons.refresh_rounded, color: c.textMuted),
              ),
            ],
          ),
          const SizedBox(height: 6),
          Text(_sourceLabel(state),
              style: TextStyle(color: c.textMuted, fontSize: 11, height: 1.6)),
          const SizedBox(height: 10),
          for (final a in state.announcements.take(3)) ...[
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                IconBadge(
                    icon: Icons.campaign_rounded,
                    color: c.auroraViolet,
                    size: 38),
                const SizedBox(width: 11),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(a.titleFA,
                          style: TextStyle(
                              color: c.textPrimary,
                              fontSize: 13.5,
                              fontWeight: FontWeight.w900,
                              height: 1.5)),
                      const SizedBox(height: 2),
                      Text(a.bodyFA,
                          style: TextStyle(
                              color: c.textMuted, fontSize: 11.5, height: 1.7)),
                      if (a.date.isNotEmpty) ...[
                        const SizedBox(height: 2),
                        Text(a.date,
                            textDirection: TextDirection.ltr,
                            style:
                                TextStyle(color: c.textMuted, fontSize: 10.5)),
                      ],
                    ],
                  ),
                ),
              ],
            ),
            const SizedBox(height: 12),
          ],
        ],
      ),
    );
  }

  String _sourceLabel(MlzAppState state) {
    if (state.announcementSource == AnnouncementSource.remote) {
      return 'منبع: اطلاعیه تازه از مخزن عمومی MLZ VPN خوانده شد.';
    }
    if (state.announcementFetchFailed) {
      return 'اطلاعیه تازه خوانده نشد (شاید اینترنت یا گیت‌هاب در دسترس '
          'نیست)؛ این متن همراه خود برنامه است و چیزی جعل نشده است.';
    }
    return 'منبع: اطلاعیه همراه برنامه.';
  }
}

// ── Invite a friend ───────────────────────────────────────────────────

/// Invite card: Persian text + official download link, native share
/// sheet on Android (existing channel, no new dependency), copy
/// everywhere, and a QR of the download link. The QR is for the
/// download page only — a personal-server QR cannot be made because
/// the engine never returns the credential to the UI (see the note in
/// the personal-servers card).
class InviteFriendCard extends StatelessWidget {
  const InviteFriendCard({super.key});

  Future<void> _share(BuildContext context) async {
    final text = buildInviteText();
    var shared = false;
    try {
      shared = await _engineChannel
              .invokeMethod<bool>('shareText', {'text': text}) ??
          false;
    } catch (_) {
      shared = false;
    }
    if (!shared) {
      await Clipboard.setData(ClipboardData(text: text));
      if (context.mounted) {
        _snack(context, 'متن معرفی کپی شد؛ هرجا خواستید بچسبانید و بفرستید.');
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    return SpatialGlassCard(
      padding: const EdgeInsets.all(18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const SectionHeader(
            title: 'معرفی به دوست',
            subtitle: 'MLZ VPN رایگان است؛ لینک دانلود رسمی را بفرستید',
          ),
          const SizedBox(height: 14),
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Container(
                padding: const EdgeInsets.all(10),
                decoration: BoxDecoration(
                  color: Colors.white,
                  borderRadius: BorderRadius.circular(MlzRadii.medium),
                ),
                child: QrImageView(
                  data: kOfficialDownloadUrl,
                  version: QrVersions.auto,
                  size: 108,
                ),
              ),
              const SizedBox(width: 14),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      'دوستتان با اسکن این QR به صفحهٔ دانلود رسمی می‌رسد.',
                      style: TextStyle(
                          color: c.textMuted, fontSize: 12, height: 1.7),
                    ),
                    const SizedBox(height: 6),
                    Text(
                      kOfficialDownloadUrl,
                      textDirection: TextDirection.ltr,
                      style: TextStyle(
                          color: c.brandPrimary,
                          fontSize: 11,
                          fontWeight: FontWeight.w700,
                          height: 1.5),
                    ),
                  ],
                ),
              ),
            ],
          ),
          const SizedBox(height: 14),
          Row(
            children: [
              Expanded(
                child: FilledButton.icon(
                  onPressed: () => _share(context),
                  icon: const Icon(Icons.share_rounded, size: 17),
                  label: const Text('اشتراک‌گذاری متن معرفی'),
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: OutlinedButton.icon(
                  onPressed: () async {
                    await Clipboard.setData(
                        ClipboardData(text: buildInviteText()));
                    if (context.mounted) _snack(context, 'متن معرفی کپی شد.');
                  },
                  icon: const Icon(Icons.copy_rounded, size: 16),
                  label: const Text('کپی متن و لینک'),
                ),
              ),
            ],
          ),
          const SizedBox(height: 10),
          OutlinedButton.icon(
            onPressed: () => launchUrl(Uri.parse(kOfficialDownloadUrl),
                mode: LaunchMode.externalApplication),
            icon: const Icon(Icons.open_in_new_rounded, size: 16),
            label: const Text('باز کردن صفحهٔ دانلود رسمی'),
          ),
        ],
      ),
    );
  }
}

// ── Settings backup ───────────────────────────────────────────────────

/// Export/import of app settings as JSON via copy/paste. The file
/// holds settings only — no personal-server credential, no token,
/// no app-lock flag — and import validates everything before
/// changing anything.
class SettingsBackupCard extends ConsumerWidget {
  const SettingsBackupCard({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final ctrl = ref.read(vpnControllerProvider.notifier);
    final c = context.mlz;
    return SpatialGlassCard(
      padding: const EdgeInsets.all(18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const SectionHeader(
            title: 'پشتیبان‌گیری تنظیمات',
            subtitle: 'خروجی و ورودی JSON تنظیمات برنامه با کپی و چسباندن',
          ),
          const SizedBox(height: 10),
          Text(
            'پشتیبان فقط تنظیمات برنامه را دارد؛ اعتبار سرور شخصی، رمز و '
            'توکنی در آن نیست و قفل برنامه هم منتقل نمی‌شود.',
            style: TextStyle(color: c.textMuted, fontSize: 11.5, height: 1.7),
          ),
          const SizedBox(height: 14),
          Row(
            children: [
              Expanded(
                child: FilledButton.icon(
                  onPressed: () async {
                    await Clipboard.setData(
                        ClipboardData(text: ctrl.exportSettingsBackup()));
                    if (context.mounted) {
                      _snack(context,
                          'پشتیبان تنظیمات کپی شد؛ در جای امنی نگهش دارید.');
                    }
                  },
                  icon: const Icon(Icons.upload_rounded, size: 17),
                  label: const Text('کپی خروجی تنظیمات'),
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: OutlinedButton.icon(
                  onPressed: () => _showImportDialog(context, ref),
                  icon: const Icon(Icons.download_rounded, size: 17),
                  label: const Text('برگرداندن تنظیمات'),
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Future<void> _showImportDialog(BuildContext context, WidgetRef ref) async {
    final ctrl = ref.read(vpnControllerProvider.notifier);
    final textController = TextEditingController();
    String? error;
    final clipboard = await Clipboard.getData(Clipboard.kTextPlain);
    final pasted = clipboard?.text?.trim() ?? '';
    if (pasted.startsWith('{')) textController.text = pasted;
    if (!context.mounted) return;
    await showDialog<void>(
      context: context,
      builder: (dialogContext) => StatefulBuilder(
        builder: (dialogContext, setLocal) => AlertDialog(
          title: const Text('برگرداندن تنظیمات'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                const Text(
                  'متن پشتیبان تنظیمات را بچسبانید. قبل از هر تغییری '
                  'اعتبارسنجی می‌شود؛ فایل خراب یا حاوی رمز/توکن رد می‌شود '
                  'و هیچ تنظیمی عوض نمی‌شود.',
                  style: TextStyle(fontSize: 12, height: 1.7),
                ),
                const SizedBox(height: 12),
                TextField(
                  controller: textController,
                  textDirection: TextDirection.ltr,
                  minLines: 5,
                  maxLines: 9,
                  decoration: const InputDecoration(
                    hintText: '{"format": "mlz-vpn-settings", ...}',
                    border: OutlineInputBorder(),
                  ),
                ),
                if (error != null) ...[
                  const SizedBox(height: 10),
                  Text(error!,
                      style: TextStyle(
                          color: Theme.of(dialogContext).colorScheme.error,
                          fontSize: 12,
                          height: 1.7)),
                ],
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.of(dialogContext).pop(),
              child: const Text('انصراف'),
            ),
            FilledButton(
              onPressed: () async {
                final result =
                    await ctrl.importSettingsBackup(textController.text);
                if (result != null) {
                  setLocal(() => error = result);
                  return;
                }
                if (dialogContext.mounted) {
                  Navigator.of(dialogContext).pop();
                }
                if (context.mounted) {
                  _snack(context,
                      'تنظیمات برگردانده شد؛ کشور و حالت اتصال در اتصال بعدی اعمال می‌شوند.');
                }
              },
              child: const Text('بررسی و برگرداندن'),
            ),
          ],
        ),
      ),
    );
    textController.dispose();
  }
}

// ── Better-server banner ──────────────────────────────────────────────

/// Shown on home only when the health report has a measured country
/// much faster than the current connection (pure gate in
/// wave240.dart, with dismissal cooldown). Switching reconnects
/// through the normal country-pick path.
class BetterServerBanner extends ConsumerWidget {
  const BetterServerBanner({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final state = ref.watch(vpnControllerProvider);
    final ctrl = ref.read(vpnControllerProvider.notifier);
    final c = context.mlz;
    final suggestion = state.betterServer;
    if (suggestion == null) return const SizedBox.shrink();
    return SpatialGlassCard(
      padding: const EdgeInsets.fromLTRB(16, 14, 10, 14),
      accent: c.connectedGlow,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              IconBadge(
                  icon: Icons.rocket_launch_rounded,
                  color: c.connectedGlow,
                  size: 42),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text('سرور سریع‌تری پیدا شد',
                        style: TextStyle(
                            color: c.textPrimary,
                            fontSize: 14,
                            fontWeight: FontWeight.w900,
                            height: 1.45)),
                    const SizedBox(height: 3),
                    Text(suggestion.messageFA,
                        style: TextStyle(
                            color: c.textMuted, fontSize: 11.5, height: 1.7)),
                  ],
                ),
              ),
              GlassIconButton(
                tooltip: 'بستن پیشنهاد',
                onPressed: () => ctrl.dismissBetterServer(suggestion),
                icon: Icons.close_rounded,
              ),
            ],
          ),
          const SizedBox(height: 12),
          FilledButton.icon(
            onPressed: () => ctrl.switchToBetterServer(suggestion),
            icon: const Icon(Icons.swap_horiz_rounded, size: 17),
            label: Text(
                'جابه‌جایی به ${suggestion.country.nameFA} و اتصال دوباره'),
          ),
        ],
      ),
    );
  }
}
