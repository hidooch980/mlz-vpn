/// Wave 1.3.0 settings cards: per-app split tunneling, personal
/// servers, and usage history with a daily chart. Data comes only from
/// the engine (measured/persisted there); empty states say so honestly.
library;

import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:qr_flutter/qr_flutter.dart';

import '../models/user_features.dart';
import '../state/vpn_controller.dart';
import '../theme/mlz_theme.dart';

// ── Split tunneling ───────────────────────────────────────────────────

class SplitTunnelCard extends ConsumerStatefulWidget {
  const SplitTunnelCard({super.key});

  @override
  ConsumerState<SplitTunnelCard> createState() => _SplitTunnelCardState();
}

class _SplitTunnelCardState extends ConsumerState<SplitTunnelCard> {
  final _appController = TextEditingController();
  String? _error;

  @override
  void dispose() {
    _appController.dispose();
    super.dispose();
  }

  Future<void> _add() async {
    final ctrl = ref.read(vpnControllerProvider.notifier);
    final error = await ctrl.addSplitApp(_appController.text);
    setState(() => _error = error);
    if (error == null) _appController.clear();
  }

  @override
  Widget build(BuildContext context) {
    final state = ref.watch(vpnControllerProvider);
    final ctrl = ref.read(vpnControllerProvider.notifier);
    final c = context.mlz;
    final strings = state.strings;
    final split = state.splitTunnel;
    final hint = Platform.isAndroid
        ? 'نام پکیج، مثل org.telegram.messenger'
        : (Platform.isWindows
              ? 'نام پردازه، مثل chrome.exe'
              : 'نام پردازه، مثل chrome');

    return SpatialGlassCard(
      padding: const EdgeInsets.all(18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SectionHeader(
            title: strings.splitTitle,
            subtitle: strings.splitSubtitle,
          ),
          const SizedBox(height: 12),
          RadioGroup<SplitTunnelMode>(
            groupValue: split.mode,
            onChanged: (m) {
              if (m != null) ctrl.setSplitTunnelMode(m);
            },
            child: Column(
              children: [
                for (final mode in SplitTunnelMode.values)
                  RadioListTile<SplitTunnelMode>(
                    dense: true,
                    contentPadding: EdgeInsets.zero,
                    value: mode,
                    title: Text(
                      mode.labelFA,
                      style: TextStyle(color: c.textPrimary, fontSize: 13),
                    ),
                  ),
              ],
            ),
          ),
          const SizedBox(height: 6),
          Row(
            children: [
              Expanded(
                child: TextField(
                  controller: _appController,
                  textDirection: TextDirection.ltr,
                  decoration: InputDecoration(
                    hintText: hint,
                    isDense: true,
                    border: const OutlineInputBorder(),
                  ),
                  onSubmitted: (_) => _add(),
                ),
              ),
              const SizedBox(width: 8),
              FilledButton(onPressed: _add, child: Text(strings.add)),
            ],
          ),
          if (_error != null) ...[
            const SizedBox(height: 6),
            Text(
              _error!,
              style: TextStyle(color: c.error, fontSize: 12, height: 1.6),
            ),
          ],
          if (split.apps.isEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 10),
              child: Text(
                split.mode == SplitTunnelMode.off
                    ? 'پیش‌فرض امن: همهٔ برنامه‌ها از تونل می‌روند.'
                    : 'هنوز برنامه‌ای انتخاب نشده؛ تا انتخاب نکنید همه‌چیز از تونل می‌رود.',
                style: TextStyle(color: c.textMuted, fontSize: 12, height: 1.6),
              ),
            )
          else
            Padding(
              padding: const EdgeInsets.only(top: 10),
              child: Wrap(
                spacing: 8,
                runSpacing: 8,
                children: [
                  for (final app in split.apps)
                    Chip(
                      label: Text(app, textDirection: TextDirection.ltr),
                      onDeleted: () => ctrl.removeSplitApp(app),
                    ),
                ],
              ),
            ),
          const SizedBox(height: 8),
          Text(
            'تغییر در اتصال بعدی اعمال می‌شود.',
            style: TextStyle(color: c.textMuted, fontSize: 11.5),
          ),
        ],
      ),
    );
  }
}

// ── Personal servers ──────────────────────────────────────────────────

class PersonalServersCard extends ConsumerStatefulWidget {
  const PersonalServersCard({super.key});

  @override
  ConsumerState<PersonalServersCard> createState() =>
      _PersonalServersCardState();
}

class _PersonalServersCardState extends ConsumerState<PersonalServersCard> {
  /// Guide QR is hidden by default; only an explicit tap shows it.
  bool _showGuideQr = false;

  @override
  Widget build(BuildContext context) {
    final state = ref.watch(vpnControllerProvider);
    final ctrl = ref.read(vpnControllerProvider.notifier);
    final c = context.mlz;
    final strings = state.strings;

    return SpatialGlassCard(
      padding: const EdgeInsets.all(18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Expanded(
                child: SectionHeader(
                  title: strings.personalTitle,
                  subtitle: strings.personalSubtitle,
                ),
              ),
              IconButton(
                tooltip: strings.add,
                onPressed: state.personalBusy
                    ? null
                    : () => _showPersonalDialog(context, ref),
                icon: Icon(Icons.add_circle_rounded, color: c.brandPrimary),
              ),
            ],
          ),
          const SizedBox(height: 8),
          if (state.personalServers.isEmpty)
            Text(
              'هنوز سرور شخصی اضافه نشده است. کانفیگ تکی یا لینک اشتراک HTTPS خودتان را اضافه کنید؛ کنار فید عمومی با همان تست و رتبه‌بندی استفاده می‌شود و اعتبار شما هرگز منتشر نمی‌شود.',
              style: TextStyle(color: c.textMuted, fontSize: 12, height: 1.7),
            )
          else ...[
            for (final server in state.personalServers) ...[
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 7),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    IconBadge(
                      icon: server.isSubscription
                          ? Icons.rss_feed_rounded
                          : Icons.dns_rounded,
                      color: c.auroraViolet,
                      size: 38,
                    ),
                    const SizedBox(width: 11),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Row(
                            children: [
                              Flexible(
                                child: Text(
                                  server.name,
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
                              StatusPill(
                                label: strings.personalLabel,
                                color: c.auroraViolet,
                                icon: Icons.person_rounded,
                              ),
                            ],
                          ),
                          const SizedBox(height: 2),
                          Text(
                            '${server.detail} • ${server.nodeCount} سرور',
                            textDirection: TextDirection.ltr,
                            style: TextStyle(
                              color: c.textMuted,
                              fontSize: 11.5,
                            ),
                          ),
                        ],
                      ),
                    ),
                    IconButton(
                      tooltip: strings.edit,
                      onPressed: state.personalBusy
                          ? null
                          : () => _showPersonalDialog(
                              context,
                              ref,
                              existing: server,
                            ),
                      icon: Icon(
                        Icons.edit_rounded,
                        size: 19,
                        color: c.textMuted,
                      ),
                    ),
                    IconButton(
                      tooltip: strings.delete,
                      onPressed: state.personalBusy
                          ? null
                          : () => ctrl.deletePersonalServer(server.id),
                      icon: Icon(
                        Icons.delete_outline_rounded,
                        size: 19,
                        color: c.error,
                      ),
                    ),
                  ],
                ),
              ),
              Divider(height: 1, color: c.borderHairline),
            ],
            const SizedBox(height: 10),
            OutlinedButton.icon(
              onPressed: state.personalBusy ? null : ctrl.testPersonalServers,
              icon: state.personalBusy
                  ? const SizedBox(
                      width: 15,
                      height: 15,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : const Icon(Icons.speed_rounded, size: 17),
              label: Text(strings.testServers),
            ),
            const SizedBox(height: 12),
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Icon(Icons.qr_code_2_rounded, size: 17, color: c.warning),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    'محدودیت صادقانه: هسته اعتبار سرور شخصی ذخیره‌شده را '
                    'هرگز به رابط برنامه برنمی‌گرداند، پس از روی ورودی '
                    'ذخیره‌شده QR واقعی نمی‌شود ساخت و QR جعلی هم ساخته '
                    'نمی‌شود. QR کانفیگ فقط هنگام افزودن/ویرایش، از متنی '
                    'که خودتان همان لحظه وارد کرده‌اید و فقط با زدن دکمهٔ '
                    'نمایش ساخته می‌شود. اگر کانفیگ اصلی را دستی برای کسی '
                    'می‌فرستید، بدانید حاوی اعتبار سرور شماست و فقط به '
                    'آدم مطمئن بدهید.',
                    style: TextStyle(
                      color: c.textMuted,
                      fontSize: 11.5,
                      height: 1.75,
                    ),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 10),
            OutlinedButton.icon(
              key: const ValueKey('personalGuideQrToggle'),
              onPressed: () => setState(() => _showGuideQr = !_showGuideQr),
              icon: const Icon(Icons.qr_code_2_rounded, size: 17),
              label: Text(
                _showGuideQr
                    ? 'پنهان‌کردن QR راهنما'
                    : 'نمایش QR راهنمای ساخت سرور شخصی',
              ),
            ),
            if (_showGuideQr) ...[
              const SizedBox(height: 12),
              Center(
                child: Container(
                  padding: const EdgeInsets.all(10),
                  decoration: BoxDecoration(
                    color: Colors.white,
                    borderRadius: BorderRadius.circular(MlzRadii.medium),
                  ),
                  child: QrImageView(
                    data: kPersonalServerGuideUrl,
                    version: QrVersions.auto,
                    size: 148,
                  ),
                ),
              ),
              const SizedBox(height: 8),
              Text(
                'این QR فقط لینک راهنمای رسمی ساخت سرور شخصی است و '
                'هیچ اعتبار سروری در آن نیست:',
                textAlign: TextAlign.center,
                style: TextStyle(
                  color: c.textMuted,
                  fontSize: 11.5,
                  height: 1.7,
                ),
              ),
              Text(
                kPersonalServerGuideUrl,
                textAlign: TextAlign.center,
                textDirection: TextDirection.ltr,
                style: TextStyle(color: c.brandPrimary, fontSize: 10.5),
              ),
            ],
            if (state.personalTestResults.isNotEmpty) ...[
              const SizedBox(height: 10),
              for (final r in state.personalTestResults)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 3),
                  child: Row(
                    children: [
                      Icon(
                        r.ok
                            ? Icons.check_circle_rounded
                            : Icons.cancel_rounded,
                        size: 16,
                        color: r.ok ? c.connectedGlow : c.error,
                      ),
                      const SizedBox(width: 8),
                      Expanded(
                        child: Text(
                          '${r.name} • ${r.detail}',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(color: c.textPrimary, fontSize: 12),
                        ),
                      ),
                      Text(
                        r.delayLabelFA,
                        textDirection: TextDirection.ltr,
                        style: TextStyle(color: c.textMuted, fontSize: 12),
                      ),
                    ],
                  ),
                ),
            ],
          ],
        ],
      ),
    );
  }

  Future<void> _showPersonalDialog(
    BuildContext context,
    WidgetRef ref, {
    PersonalServer? existing,
  }) async {
    final ctrl = ref.read(vpnControllerProvider.notifier);
    final strings = ref.read(vpnControllerProvider).strings;
    final nameController = TextEditingController(text: existing?.name ?? '');
    final secretController = TextEditingController();
    var kind = existing?.kind ?? 'config';
    // Credential QR: hidden by default, shown only on explicit tap,
    // and built only from the text typed in this dialog right now —
    // the stored credential is never returned by the engine.
    var showSecretQr = false;

    final saved = await showDialog<bool>(
      context: context,
      builder: (dialogContext) {
        return StatefulBuilder(
          builder: (dialogContext, setLocal) => AlertDialog(
            title: Text(
              existing == null ? 'افزودن سرور شخصی' : 'ویرایش سرور شخصی',
            ),
            content: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  SegmentedButton<String>(
                    segments: const [
                      ButtonSegment(value: 'config', label: Text('کانفیگ تکی')),
                      ButtonSegment(
                        value: 'subscription',
                        label: Text('لینک اشتراک'),
                      ),
                    ],
                    selected: {kind},
                    onSelectionChanged: (s) => setLocal(() => kind = s.first),
                  ),
                  const SizedBox(height: 12),
                  TextField(
                    controller: nameController,
                    decoration: const InputDecoration(
                      labelText: 'نام (اختیاری)',
                      border: OutlineInputBorder(),
                    ),
                  ),
                  const SizedBox(height: 12),
                  TextField(
                    controller: secretController,
                    textDirection: TextDirection.ltr,
                    minLines: 2,
                    maxLines: 4,
                    obscureText: true,
                    decoration: InputDecoration(
                      labelText: kind == 'config'
                          ? 'کانفیگ (مثل vless://…)'
                          : 'لینک اشتراک HTTPS',
                      hintText: existing == null
                          ? null
                          : 'خالی بگذارید تا همان قبلی بماند',
                      border: const OutlineInputBorder(),
                    ),
                  ),
                  const SizedBox(height: 8),
                  const Text(
                    'اعتبار شما فقط روی همین دستگاه ذخیره می‌شود و هرگز در فید عمومی یا لاگ نمی‌رود. اشتراک HTTP یا ناامن پذیرفته نمی‌شود.',
                    style: TextStyle(fontSize: 11.5, height: 1.6),
                  ),
                  ValueListenableBuilder<TextEditingValue>(
                    valueListenable: secretController,
                    builder: (context, value, _) {
                      final typed = value.text.trim();
                      if (typed.isEmpty) return const SizedBox.shrink();
                      return Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [
                          const SizedBox(height: 10),
                          OutlinedButton.icon(
                            key: const ValueKey('personalSecretQrToggle'),
                            onPressed: () =>
                                setLocal(() => showSecretQr = !showSecretQr),
                            icon: Icon(
                              showSecretQr
                                  ? Icons.visibility_off_rounded
                                  : Icons.qr_code_2_rounded,
                              size: 17,
                            ),
                            label: Text(
                              showSecretQr
                                  ? 'پنهان‌کردن QR'
                                  : 'نمایش QR کانفیگ واردشده',
                            ),
                          ),
                          if (showSecretQr) ...[
                            const SizedBox(height: 10),
                            const Text(
                              'هشدار: این QR حاوی اعتبار سرور شماست؛ '
                              'هرکس اسکنش کند به سرورتان وصل می‌شود. '
                              'فقط به دستگاه یا آدم مطمئن نشان دهید.',
                              style: TextStyle(fontSize: 11.5, height: 1.6),
                            ),
                            const SizedBox(height: 8),
                            Center(
                              child: Container(
                                padding: const EdgeInsets.all(10),
                                decoration: BoxDecoration(
                                  color: Colors.white,
                                  borderRadius: BorderRadius.circular(12),
                                ),
                                child: QrImageView(
                                  data: typed,
                                  version: QrVersions.auto,
                                  size: 168,
                                ),
                              ),
                            ),
                          ],
                        ],
                      );
                    },
                  ),
                ],
              ),
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.of(dialogContext).pop(false),
                child: Text(strings.cancel),
              ),
              FilledButton(
                onPressed: () => Navigator.of(dialogContext).pop(true),
                child: Text(strings.save),
              ),
            ],
          ),
        );
      },
    );
    try {
      if (saved != true) return;
      if (existing == null) {
        await ctrl.addPersonalServer(
          name: nameController.text,
          kind: kind,
          secret: secretController.text,
        );
      } else {
        await ctrl.updatePersonalServer(
          id: existing.id,
          name: nameController.text,
          kind: kind,
          secret: secretController.text,
        );
      }
    } finally {
      nameController.dispose();
      secretController.dispose();
    }
  }
}

// ── Usage history + daily chart ───────────────────────────────────────

class UsageCard extends ConsumerWidget {
  const UsageCard({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final state = ref.watch(vpnControllerProvider);
    final c = context.mlz;
    final strings = state.strings;
    final usage = state.usage;

    return SpatialGlassCard(
      padding: const EdgeInsets.all(18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SectionHeader(
            title: strings.usageTitle,
            subtitle: strings.usageSubtitle,
          ),
          const SizedBox(height: 14),
          // Wave 2.3.0: 7/30-day range. The selected segment always
          // matches the data actually shown (controller only moves it
          // when the engine returned that many days).
          Row(
            children: [
              SegmentedButton<int>(
                segments: const [
                  ButtonSegment(value: 7, label: Text('۷ روزه')),
                  ButtonSegment(value: 30, label: Text('۳۰ روزه')),
                ],
                selected: {state.usageDays},
                onSelectionChanged: state.usageRangeLoading
                    ? null
                    : (s) => ref
                          .read(vpnControllerProvider.notifier)
                          .setUsageDays(s.first),
              ),
              if (state.usageRangeLoading) ...[
                const SizedBox(width: 12),
                const SizedBox(
                  width: 16,
                  height: 16,
                  child: CircularProgressIndicator(strokeWidth: 2),
                ),
              ],
            ],
          ),
          if (state.usageRangeErrorFA != null) ...[
            const SizedBox(height: 8),
            Text(
              state.usageRangeErrorFA!,
              style: TextStyle(color: c.textMuted, fontSize: 12, height: 1.7),
            ),
          ],
          const SizedBox(height: 14),
          if (usage == null || !usage.hasAnyData)
            Text(
              'هنوز دادهٔ مصرفی ثبت نشده است؛ بعد از اولین اتصال، حجم واقعی روزانه اینجا نمودار می‌شود.',
              style: TextStyle(color: c.textMuted, fontSize: 12, height: 1.7),
            )
          else ...[
            Row(
              children: [
                Expanded(
                  child: _usageStat(
                    c,
                    '${strings.today} • ${strings.download}',
                    formatBytesFA(
                      usage.todayDownloadBytes + usage.currentDownloadBytes,
                    ),
                  ),
                ),
                Expanded(
                  child: _usageStat(
                    c,
                    '${strings.today} • ${strings.upload}',
                    formatBytesFA(
                      usage.todayUploadBytes + usage.currentUploadBytes,
                    ),
                  ),
                ),
                Expanded(
                  child: _usageStat(c, 'جلسه‌ها', '${usage.totalSessions}'),
                ),
              ],
            ),
            const SizedBox(height: 16),
            Row(
              children: [
                Expanded(
                  child: _usageStat(
                    c,
                    'مجموع ${state.usageDays} روز • ${strings.download}',
                    formatBytesFA(
                      usage.rangeDownloadBytes + usage.currentDownloadBytes,
                    ),
                  ),
                ),
                Expanded(
                  child: _usageStat(
                    c,
                    'مجموع ${state.usageDays} روز • ${strings.upload}',
                    formatBytesFA(
                      usage.rangeUploadBytes + usage.currentUploadBytes,
                    ),
                  ),
                ),
                Expanded(
                  child: _usageStat(
                    c,
                    'روز دارای داده',
                    '${usage.rangeDaysWithData} از ${usage.days.length}',
                  ),
                ),
              ],
            ),
            const SizedBox(height: 16),
            UsageDailyChart(days: usage.days, noDataLabel: strings.noData),
            if (usage.days.any((d) => !d.hasData)) ...[
              const SizedBox(height: 6),
              Text(
                'ستون‌های خالی یعنی برای آن روز دادهٔ ثبت‌شده‌ای نیست؛ عددی برایشان ساخته نمی‌شود.',
                style: TextStyle(color: c.textMuted, fontSize: 11, height: 1.7),
              ),
            ],
            if (usage.recentSessions.isNotEmpty) ...[
              const SizedBox(height: 14),
              Text(
                'جلسه‌های اخیر',
                style: TextStyle(
                  color: c.textPrimary,
                  fontSize: 13,
                  fontWeight: FontWeight.w800,
                ),
              ),
              const SizedBox(height: 6),
              for (final session in usage.recentSessions.take(8))
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 4),
                  child: Row(
                    children: [
                      Icon(
                        session.personal
                            ? Icons.person_rounded
                            : Icons.public_rounded,
                        size: 16,
                        color: c.textMuted,
                      ),
                      const SizedBox(width: 8),
                      Expanded(
                        child: Text(
                          session.nodeName.isEmpty ? 'سرور' : session.nodeName,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(color: c.textPrimary, fontSize: 12),
                        ),
                      ),
                      Text(
                        '${formatDurationFA(session.durationSeconds)} • ↓ ${formatBytesFA(session.downloadBytes)} • ↑ ${formatBytesFA(session.uploadBytes)}',
                        style: TextStyle(color: c.textMuted, fontSize: 11.5),
                      ),
                    ],
                  ),
                ),
            ],
          ],
        ],
      ),
    );
  }

  Widget _usageStat(MlzColors c, String label, String value) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(label, style: TextStyle(color: c.textMuted, fontSize: 11)),
        const SizedBox(height: 3),
        Text(
          value,
          textDirection: TextDirection.ltr,
          style: TextStyle(
            color: c.textPrimary,
            fontSize: 15,
            fontWeight: FontWeight.w900,
          ),
        ),
      ],
    );
  }
}

/// Daily bar chart. Days without recorded sessions render as an empty
/// slot with the no-data label — heights are strictly proportional to
/// measured bytes, nothing is interpolated or invented.
class UsageDailyChart extends StatelessWidget {
  final List<UsageDay> days;
  final String noDataLabel;
  const UsageDailyChart({
    super.key,
    required this.days,
    this.noDataLabel = 'بدون داده',
  });

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    final maxBytes = days.fold(
      0,
      (m, d) => d.totalBytes > m ? d.totalBytes : m,
    );
    // 30 bars cannot each carry a value + date label; dense mode keeps
    // the tallest day's value and every fifth date. No-data days stay
    // empty slots (explained under the chart), never fake bars.
    final dense = days.length > 14;
    return SizedBox(
      height: 132,
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.end,
        children: [
          for (var i = 0; i < days.length; i++)
            Builder(
              builder: (context) {
                final day = days[i];
                final showValue =
                    day.hasData && (!dense || day.totalBytes == maxBytes);
                final showDate = !dense || i % 5 == 0 || i == days.length - 1;
                return Expanded(
                  child: Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 3),
                    child: Column(
                      mainAxisAlignment: MainAxisAlignment.end,
                      children: [
                        if (showValue)
                          Text(
                            formatBytesFA(day.totalBytes),
                            textDirection: TextDirection.ltr,
                            maxLines: 1,
                            softWrap: false,
                            overflow: TextOverflow.visible,
                            style: TextStyle(color: c.textMuted, fontSize: 9),
                          )
                        else if (!dense && !day.hasData)
                          Text(
                            noDataLabel,
                            style: TextStyle(color: c.textMuted, fontSize: 9),
                          )
                        else
                          const Text(' ', style: TextStyle(fontSize: 9)),
                        const SizedBox(height: 4),
                        Container(
                          height: day.hasData && maxBytes > 0
                              ? (72 * day.totalBytes / maxBytes).clamp(4, 72)
                              : 4,
                          decoration: BoxDecoration(
                            borderRadius: BorderRadius.circular(6),
                            color: day.hasData
                                ? c.brandPrimary
                                : c.borderHairline.withValues(alpha: 0.5),
                          ),
                        ),
                        const SizedBox(height: 6),
                        Text(
                          showDate
                              ? (day.date.length >= 10
                                    ? day.date.substring(5)
                                    : day.date)
                              : ' ',
                          textDirection: TextDirection.ltr,
                          maxLines: 1,
                          softWrap: false,
                          overflow: TextOverflow.visible,
                          style: TextStyle(color: c.textMuted, fontSize: 9.5),
                        ),
                      ],
                    ),
                  ),
                );
              },
            ),
        ],
      ),
    );
  }
}
