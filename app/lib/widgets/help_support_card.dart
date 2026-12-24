/// Competitor-gap wave: in-app help & support card for settings —
/// step-by-step tutorial, smart diagnostics, a copyable problem report
/// (no personal data, no server configs) and the official links.
/// Nothing here invents a support channel: the only destinations are
/// the public repository, its issue tracker and the release page the
/// app already publishes.
library;

import 'package:flutter/services.dart' show Clipboard, ClipboardData;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:url_launcher/url_launcher.dart';

import '../models/vpn_models.dart';
import '../models/wave240.dart';
import '../screens/tutorial_screen.dart';
import '../state/vpn_controller.dart';
import '../theme/mlz_theme.dart';
import 'settings_sheets.dart';

class HelpSupportCard extends ConsumerWidget {
  const HelpSupportCard({super.key});

  Future<void> _copyReport(BuildContext context, MlzAppState state) async {
    final text = buildShareableDiagnosticsReport(
      appVersion: state.appVersion,
      connectionState: state.connState.name,
      feedStale: state.feedStale,
      feedAgeSeconds: state.feedAgeSeconds,
      feedSource: state.feedSource,
      errorFA: state.errorMessageFA,
      fallbackStatusFA: state.fallbackStatusFA,
      stageFA: state.connectStageFA,
      report: state.diagnosticsReport,
    );
    await Clipboard.setData(ClipboardData(text: text));
    if (context.mounted) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(
          content: Text(
            'گزارش مشکل کپی شد؛ بدون اطلاعات شخصی و کانفیگ سرور. '
            'آن را در بخش Issues مخزن رسمی بچسبانید.',
          ),
        ),
      );
    }
  }

  Future<void> _open(BuildContext context, String url) async {
    final ok = await launchUrl(
      Uri.parse(url),
      mode: LaunchMode.externalApplication,
    );
    if (!ok && context.mounted) {
      await Clipboard.setData(ClipboardData(text: url));
      if (context.mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('لینک باز نشد؛ نشانی آن کپی شد.')),
        );
      }
    }
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final state = ref.watch(vpnControllerProvider);
    final ctrl = ref.read(vpnControllerProvider.notifier);
    final c = context.mlz;
    final strings = state.strings;

    return SpatialGlassCard(
      padding: const EdgeInsets.all(18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SectionHeader(
            title: strings.helpTitle,
            subtitle: strings.helpSubtitle,
          ),
          const SizedBox(height: 14),
          _tile(
            c,
            icon: Icons.school_rounded,
            iconColor: c.connectedGlow,
            title: 'آموزش گام‌به‌گام فارسی',
            subtitle: 'وصل‌شدن، انتخاب کشور، قطعی اینترنت و عیب‌یابی',
            onTap: () => Navigator.of(context).push(
              MaterialPageRoute<void>(builder: (_) => const TutorialScreen()),
            ),
          ),
          const SizedBox(height: 10),
          _tile(
            c,
            icon: Icons.health_and_safety_outlined,
            iconColor: c.auroraTeal,
            title: 'عیب‌یابی هوشمند و خودترمیمی',
            subtitle: '۹ بررسی خودکار و رفع مشکلات با یک لمس',
            onTap: () => openDiagnosticsSheet(context, state, ctrl),
          ),
          const SizedBox(height: 10),
          _tile(
            c,
            icon: Icons.copy_rounded,
            iconColor: c.warning,
            title: 'گزارش مشکل (کپی گزارش)',
            subtitle:
                'گزارش بدون اطلاعات شخصی و کانفیگ، آمادهٔ چسباندن در Issues',
            onTap: () => _copyReport(context, state),
          ),
          const SizedBox(height: 10),
          _tile(
            c,
            icon: Icons.bug_report_rounded,
            iconColor: c.auroraViolet,
            title: 'ثبت مشکل در مخزن رسمی (Issues)',
            subtitle: kOfficialIssuesUrl,
            subtitleLtr: true,
            onTap: () => _open(context, kOfficialIssuesUrl),
          ),
          const SizedBox(height: 10),
          _tile(
            c,
            icon: Icons.code_rounded,
            iconColor: c.brandPrimary,
            title: 'مخزن رسمی و دانلود نسخهٔ جدید',
            subtitle: kOfficialDownloadUrl,
            subtitleLtr: true,
            onTap: () => _open(context, kOfficialDownloadUrl),
          ),
          const SizedBox(height: 10),
          Text(
            'پشتیبانی MLZ VPN همین مسیرهای عمومی است؛ حساب کاربری یا '
            'پشتیبانی پولی وجود ندارد و هیچ‌کس از طرف MLZ از شما رمز یا '
            'کانفیگ سرور شخصی نمی‌خواهد.',
            style: TextStyle(color: c.textMuted, fontSize: 11.5, height: 1.7),
          ),
        ],
      ),
    );
  }

  Widget _tile(
    MlzColors c, {
    required IconData icon,
    required Color iconColor,
    required String title,
    required String subtitle,
    required VoidCallback onTap,
    bool subtitleLtr = false,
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
                      textDirection: subtitleLtr ? TextDirection.ltr : null,
                      style: TextStyle(color: c.textMuted, fontSize: 11.5),
                    ),
                  ],
                ),
              ),
              const SizedBox(width: 8),
              Icon(Icons.chevron_left_rounded, size: 18, color: c.textMuted),
            ],
          ),
        ),
      ),
    );
  }
}
