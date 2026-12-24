import 'dart:async';

import 'package:flutter/services.dart' show Clipboard, ClipboardData;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../models/vpn_models.dart';
import '../state/vpn_controller.dart';
import '../theme/mlz_theme.dart';

/// Full-screen smart diagnostics workspace. Runs the 9-step pipeline
/// automatically on open, shows a health score, a step timeline and one-tap
/// auto-healing — all on the Aurora canvas.
class DiagnosticsScreen extends ConsumerStatefulWidget {
  const DiagnosticsScreen({super.key});

  @override
  ConsumerState<DiagnosticsScreen> createState() => _DiagnosticsScreenState();
}

class _DiagnosticsScreenState extends ConsumerState<DiagnosticsScreen> {
  static const _stages = <String>[
    'بررسی اتصال پایه و کارت شبکه',
    'هماهنگی ساعت و گواهی‌های TLS',
    'آزمون DNS و تشخیص مسمومیت',
    'بررسی تداخل پراکسی و پورت',
    'تشخیص محدودیت UDP و DPI',
    'آزمون دسترسی مستقیم به سایت‌های ایرانی',
    'بازبینی فید امضاشده و سرورها',
    'آزمون آی‌پی خروج و تأخیر واقعی',
    'بررسی آماده‌باش هسته‌ها و مسیر پشتیبان',
  ];

  Timer? _stageTimer;
  Timer? _watchTimer;
  int _stage = 0;
  bool _autoWatch = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      final ctrl = ref.read(vpnControllerProvider.notifier);
      // Operator profile lives in the status snapshot; pull it fresh so
      // the card is right even before the diagnostics run finishes.
      ctrl.refreshEngineStatus();
      ctrl.runDiagnostics();
    });
    _stageTimer = Timer.periodic(const Duration(milliseconds: 1400), (_) {
      if (!mounted) return;
      if (ref.read(vpnControllerProvider).diagnosticsRunning ||
          ref.read(vpnControllerProvider).diagnosticsHealing) {
        setState(() => _stage = (_stage + 1) % _stages.length);
      }
    });
  }

  @override
  void dispose() {
    _stageTimer?.cancel();
    _watchTimer?.cancel();
    super.dispose();
  }

  void _toggleAutoWatch(bool value) {
    setState(() => _autoWatch = value);
    _watchTimer?.cancel();
    if (!value) return;
    _watchTimer = Timer.periodic(const Duration(seconds: 60), (_) {
      if (!mounted) return;
      final ctrl = ref.read(vpnControllerProvider.notifier);
      final state = ref.read(vpnControllerProvider);
      if (!state.diagnosticsRunning && !state.diagnosticsHealing) {
        ctrl.runDiagnostics();
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final state = ref.watch(vpnControllerProvider);
    final ctrl = ref.read(vpnControllerProvider.notifier);
    final c = context.mlz;
    final report = state.diagnosticsReport;
    final busy = state.diagnosticsRunning || state.diagnosticsHealing;
    final accent =
        report == null ? c.brandPrimary : _scoreColor(report.healthScore, c);

    return Scaffold(
      backgroundColor: c.canvas,
      body: AuroraBackground(
        accent: accent,
        child: SafeArea(
          child: Directionality(
            textDirection: TextDirection.rtl,
            child: Center(
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 660),
                child: ListView(
                  padding: const EdgeInsets.fromLTRB(18, 12, 18, 34),
                  children: [
                    Row(
                      children: [
                        GlassIconButton(
                          tooltip: 'بازگشت',
                          onPressed: () => Navigator.of(context).maybePop(),
                          icon: Icons.arrow_forward_rounded,
                        ),
                        const SizedBox(width: 12),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                'عیب‌یاب هوشمند و خودترمیمی',
                                style: TextStyle(
                                  color: c.textPrimary,
                                  fontSize: 19,
                                  fontWeight: FontWeight.w900,
                                  height: 1.35,
                                ),
                              ),
                              Text(
                                'تشخیص خودکار علت قطعی و ترمیم بی‌خطر',
                                style: TextStyle(
                                    color: c.textMuted, fontSize: 11.5),
                              ),
                            ],
                          ),
                        ),
                        if (busy)
                          StatusPill(
                            label: state.diagnosticsHealing
                                ? 'در حال ترمیم'
                                : 'در حال بررسی',
                            color: c.warning,
                            pulsing: true,
                          ),
                      ],
                    ),
                    const SizedBox(height: 18),
                    if (state.feedStale && !busy) ...[
                      _ErrorBanner(
                          message:
                              'فید سرورها کهنه است (حدود ${(state.feedAgeSeconds / 3600).toStringAsFixed(1)} ساعت)؛ برنامه با سرورهای شروع و مسیر اضطراری ادامه می‌دهد و از همه آینه‌ها خودکار دوباره می‌گیرد${state.feedNextRetrySeconds > 0 ? ' (تلاش بعدی تا ${state.feedNextRetrySeconds} ثانیه دیگر)' : ''}.',
                          c: c),
                      const SizedBox(height: 12),
                    ],
                    if (state.errorMessageFA != null && !busy) ...[
                      _ErrorBanner(
                          message: 'آخرین خطای اتصال: ${state.errorMessageFA!}',
                          c: c),
                      const SizedBox(height: 12),
                    ],
                    OutlinedButton.icon(
                      onPressed: () async {
                        final text = buildShareableDiagnosticsReport(
                          appVersion: state.appVersion,
                          connectionState: state.connState.name,
                          feedStale: state.feedStale,
                          feedAgeSeconds: state.feedAgeSeconds,
                          feedSource: state.feedSource,
                          errorFA: state.errorMessageFA,
                          fallbackStatusFA: state.fallbackStatusFA,
                          stageFA: state.connectStageFA,
                          report: report,
                        );
                        await Clipboard.setData(ClipboardData(text: text));
                        if (context.mounted) {
                          ScaffoldMessenger.of(context).showSnackBar(
                            const SnackBar(
                                content: Text(
                                    'گزارش عیب‌یابی کپی شد؛ بدون اطلاعات شخصی و کانفیگ سرور.')),
                          );
                        }
                      },
                      icon: const Icon(Icons.copy_rounded),
                      label: const Text('کپی گزارش عیب‌یابی'),
                    ),
                    const SizedBox(height: 12),
                    _SpeedTestCard(state: state, c: c, ctrl: ctrl),
                    const SizedBox(height: 12),
                    if (state.shutdownPlanFA != null) ...[
                      _ShutdownPlanCard(planFA: state.shutdownPlanFA!, c: c),
                      const SizedBox(height: 12),
                    ],
                    _OperatorProfileCard(operator: state.operatorStatus, c: c),
                    const SizedBox(height: 12),
                    if (report == null && busy)
                      _ScanningPanel(stages: _stages, stageIndex: _stage, c: c)
                    else if (report == null)
                      _EmptyPanel(c: c, ctrl: ctrl, error: state.errorMessageFA)
                    else
                      _ReportBody(
                        report: report,
                        c: c,
                        busy: busy,
                        healing: state.diagnosticsHealing,
                        stage: _stages[_stage],
                        onRerun: busy ? null : ctrl.runDiagnostics,
                        onHeal: busy ? null : ctrl.autoHealDiagnostics,
                        onRetryConnect: (busy ||
                                state.connState ==
                                    VpnConnectionState.connecting)
                            ? null
                            : ctrl.retryConnectionAndDiagnose,
                        connected:
                            state.connState == VpnConnectionState.connected,
                        autoWatch: _autoWatch,
                        onAutoWatch: _toggleAutoWatch,
                      ),
                    // Wave 2.4.0 checks below the main report so the
                    // health score stays the first thing on screen.
                    const SizedBox(height: 12),
                    _LeakCheckCard(state: state, c: c, ctrl: ctrl),
                    const SizedBox(height: 12),
                    _KillSwitchSelfTestCard(state: state, c: c, ctrl: ctrl),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

Color _scoreColor(int score, MlzColors c) {
  if (score >= 90) return c.connectedGlow;
  if (score >= 75) return c.brandPrimary;
  if (score >= 55) return c.warning;
  return c.error;
}

/// Wave 2.2.0 real speed test through the tunnel: start button, running
/// state, and download/upload/ping/jitter with honest «اندازه‌گیری نشد»
/// for any part the engine could not measure.
class _SpeedTestCard extends StatelessWidget {
  final MlzAppState state;
  final MlzColors c;
  final VpnController ctrl;

  const _SpeedTestCard(
      {required this.state, required this.c, required this.ctrl});

  @override
  Widget build(BuildContext context) {
    final connected = state.connState == VpnConnectionState.connected;
    final running = state.speedTestRunning;
    final result = state.speedTestResult;
    return SpatialGlassCard(
      padding: const EdgeInsets.all(18),
      accent: c.auroraTeal,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SectionHeader(
            title: 'تست سرعت واقعی',
            subtitle:
                'دانلود، آپلود و پینگ از مسیر تونل؛ ممکن است تا حدود ۴۰ ثانیه طول بکشد',
            trailing: running
                ? StatusPill(
                    label: 'در حال اندازه‌گیری',
                    color: c.warning,
                    pulsing: true,
                  )
                : null,
          ),
          const SizedBox(height: 14),
          if (!connected && !running) ...[
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Icon(Icons.info_outline_rounded, size: 17, color: c.textMuted),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    'اول وصل شوید؛ تست سرعت از مسیر تونل انجام می‌شود تا سرعت واقعی اتصال امن سنجیده شود، نه سرعت خط مستقیم.',
                    style: TextStyle(
                        color: c.textMuted, fontSize: 11.5, height: 1.7),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 12),
          ],
          if (running) ...[
            ClipRRect(
              borderRadius: BorderRadius.circular(MlzRadii.chip),
              child: LinearProgressIndicator(
                minHeight: 5,
                color: c.auroraTeal,
                backgroundColor: c.borderHairline,
              ),
            ),
            const SizedBox(height: 8),
            Text(
              'در حال اندازه‌گیری سرعت از مسیر تونل... در طول تست اتصال را قطع نکنید.',
              style: TextStyle(
                  color: c.auroraTeal,
                  fontSize: 11.5,
                  fontWeight: FontWeight.w700,
                  height: 1.6),
            ),
            const SizedBox(height: 12),
          ],
          if (result != null) ...[
            Row(
              children: [
                Expanded(
                  child: _metric(
                    icon: Icons.download_rounded,
                    label: 'دانلود',
                    value: result.downloadLabelFA,
                    measured: result.downloadMeasured,
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: _metric(
                    icon: Icons.upload_rounded,
                    label: 'آپلود',
                    value: result.uploadLabelFA,
                    measured: result.uploadMeasured,
                  ),
                ),
              ],
            ),
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: _metric(
                    icon: Icons.network_ping_rounded,
                    label: 'پینگ',
                    value: result.pingLabelFA,
                    measured: result.pingMeasured,
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: _metric(
                    icon: Icons.graphic_eq_rounded,
                    label: 'جیتر (نوسان پینگ)',
                    value: result.jitterLabelFA,
                    measured: result.pingMeasured,
                  ),
                ),
              ],
            ),
            const SizedBox(height: 12),
            Row(
              children: [
                Icon(Icons.dns_outlined, size: 14, color: c.textMuted),
                const SizedBox(width: 6),
                Expanded(
                  child: Text(
                    'سرور تست: ${result.serverLabelFA}',
                    style: TextStyle(color: c.textMuted, fontSize: 11.5),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 4),
            Row(
              children: [
                Icon(Icons.schedule_rounded, size: 14, color: c.textMuted),
                const SizedBox(width: 6),
                Text(
                  'زمان اندازه‌گیری: ${result.measuredAtLabelFA}',
                  style: TextStyle(color: c.textMuted, fontSize: 11.5),
                ),
              ],
            ),
            const SizedBox(height: 12),
          ],
          if (state.speedTestErrorFA != null) ...[
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Icon(Icons.error_outline_rounded, size: 17, color: c.error),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    state.speedTestErrorFA!,
                    style:
                        TextStyle(color: c.error, fontSize: 11.5, height: 1.7),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 12),
          ],
          FilledButton.icon(
            onPressed: (connected && !running) ? ctrl.runSpeedTest : null,
            icon: const Icon(Icons.speed_rounded, size: 18),
            label: Text(running
                ? 'در حال اندازه‌گیری...'
                : result == null
                    ? 'شروع تست سرعت'
                    : 'اجرای دوبارهٔ تست سرعت'),
          ),
        ],
      ),
    );
  }

  Widget _metric({
    required IconData icon,
    required String label,
    required String value,
    required bool measured,
  }) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 13, vertical: 12),
      decoration: BoxDecoration(
        color: c.elevatedSurface.withValues(alpha: 0.55),
        borderRadius: BorderRadius.circular(MlzRadii.medium),
        border: Border.all(color: c.borderHairline),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(icon,
                  size: 15, color: measured ? c.auroraTeal : c.textMuted),
              const SizedBox(width: 6),
              Expanded(
                child: Text(
                  label,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                      color: c.textMuted,
                      fontSize: 11,
                      fontWeight: FontWeight.w700),
                ),
              ),
            ],
          ),
          const SizedBox(height: 6),
          Text(
            value,
            style: TextStyle(
              color: measured ? c.textPrimary : c.textMuted,
              fontSize: measured ? 15 : 13,
              fontWeight: FontWeight.w900,
              height: 1.4,
              fontFeatures: const [FontFeature.tabularFigures()],
            ),
          ),
        ],
      ),
    );
  }
}

/// Wave 2.4.0 current shutdown plan from the engine snapshot, shown
/// verbatim when the engine reports one.
class _ShutdownPlanCard extends StatelessWidget {
  final String planFA;
  final MlzColors c;
  const _ShutdownPlanCard({required this.planFA, required this.c});

  @override
  Widget build(BuildContext context) {
    return SpatialGlassCard(
      padding: const EdgeInsets.all(18),
      accent: c.warning,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const SectionHeader(
            title: 'برنامهٔ قطعی جاری',
            subtitle: 'مسیری که هسته هنگام قطعی یا فیلترینگ شدید دنبال می‌کند',
          ),
          const SizedBox(height: 12),
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              IconBadge(icon: Icons.route_rounded, color: c.warning, size: 42),
              const SizedBox(width: 11),
              Expanded(
                child: Text(
                  planFA,
                  style: TextStyle(
                      color: c.textPrimary, fontSize: 12.5, height: 1.8),
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }
}

/// Wave 2.4.0 DNS/IP leak check: button + the engine's measured
/// result, shown honestly (not connected / not measured / leak).
class _LeakCheckCard extends StatelessWidget {
  final MlzAppState state;
  final MlzColors c;
  final VpnController ctrl;
  const _LeakCheckCard(
      {required this.state, required this.c, required this.ctrl});

  @override
  Widget build(BuildContext context) {
    final running = state.leakCheckRunning;
    final result = state.leakCheckResult;
    final connected = state.connState == VpnConnectionState.connected;
    return SpatialGlassCard(
      padding: const EdgeInsets.all(18),
      accent: c.auroraTeal,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SectionHeader(
            title: 'بررسی نشت DNS/IP',
            subtitle:
                'آی‌پی خروج و مسیر DNS از داخل تونل سنجیده می‌شود تا نشتی پنهان نماند',
            trailing: running
                ? StatusPill(
                    label: 'در حال بررسی', color: c.warning, pulsing: true)
                : null,
          ),
          const SizedBox(height: 14),
          if (!connected && result == null && !running) ...[
            Text(
              'برای نتیجهٔ واقعی اول وصل شوید؛ بررسی در حالت قطع فقط می‌گوید تونلی در کار نیست.',
              style: TextStyle(color: c.textMuted, fontSize: 11.5, height: 1.7),
            ),
            const SizedBox(height: 12),
          ],
          if (result != null) ...[
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                IconBadge(
                  icon: result.clean
                      ? Icons.verified_user_rounded
                      : Icons.warning_amber_rounded,
                  color: result.clean ? c.connectedGlow : c.warning,
                  size: 42,
                ),
                const SizedBox(width: 11),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        result.clean
                            ? 'نشتی دیده نشد'
                            : !result.connected
                                ? 'تونل وصل نیست'
                                : 'نتیجه نیاز به توجه دارد',
                        style: TextStyle(
                            color: c.textPrimary,
                            fontSize: 14,
                            fontWeight: FontWeight.w900,
                            height: 1.45),
                      ),
                      const SizedBox(height: 4),
                      Text('آی‌پی خروج: ${result.exitIpLabelFA}',
                          textDirection: TextDirection.rtl,
                          style: TextStyle(
                              color: c.textMuted, fontSize: 12, height: 1.7)),
                      if (result.ipDetailFA.isNotEmpty)
                        Text(result.ipDetailFA,
                            style: TextStyle(
                                color: c.textMuted,
                                fontSize: 11.5,
                                height: 1.7)),
                      const SizedBox(height: 6),
                      Row(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Icon(
                              result.dnsOk
                                  ? Icons.check_circle_rounded
                                  : Icons.cancel_rounded,
                              size: 16,
                              color: result.dnsOk ? c.connectedGlow : c.error),
                          const SizedBox(width: 7),
                          Expanded(
                            child: Text(
                              result.dnsDetailFA.isNotEmpty
                                  ? result.dnsDetailFA
                                  : result.dnsOk
                                      ? 'DNS از مسیر امن می‌رود.'
                                      : 'وضعیت DNS سالم گزارش نشد.',
                              style: TextStyle(
                                  color: c.textMuted,
                                  fontSize: 11.5,
                                  height: 1.7),
                            ),
                          ),
                        ],
                      ),
                      const SizedBox(height: 6),
                      Text('زمان بررسی: ${result.checkedAtLabelFA}',
                          style: TextStyle(color: c.textMuted, fontSize: 11)),
                    ],
                  ),
                ),
              ],
            ),
            const SizedBox(height: 12),
          ],
          if (state.leakCheckErrorFA != null) ...[
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Icon(Icons.error_outline_rounded, size: 17, color: c.error),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(state.leakCheckErrorFA!,
                      style: TextStyle(
                          color: c.error, fontSize: 11.5, height: 1.7)),
                ),
              ],
            ),
            const SizedBox(height: 12),
          ],
          FilledButton.icon(
            onPressed: running ? null : ctrl.runLeakCheck,
            icon: const Icon(Icons.shield_rounded, size: 18),
            label: Text(running
                ? 'در حال بررسی نشت...'
                : result == null
                    ? 'بررسی نشت DNS/IP'
                    : 'بررسی دوبارهٔ نشت'),
          ),
        ],
      ),
    );
  }
}

/// Wave 2.4.0 kill-switch self-test: the engine's own verdict,
/// including an honest "not supported here".
class _KillSwitchSelfTestCard extends StatelessWidget {
  final MlzAppState state;
  final MlzColors c;
  final VpnController ctrl;
  const _KillSwitchSelfTestCard(
      {required this.state, required this.c, required this.ctrl});

  @override
  Widget build(BuildContext context) {
    final running = state.killSwitchSelfTestRunning;
    final result = state.killSwitchSelfTestResult;
    return SpatialGlassCard(
      padding: const EdgeInsets.all(18),
      accent: c.error,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SectionHeader(
            title: 'خودآزمایی کلید قطع (Kill Switch)',
            subtitle:
                'هسته خودش می‌سنجد که اگر تونل ناگهان بیفتد، اینترنت تا اتصال دوباره مسدود می‌ماند یا نه',
            trailing: running
                ? StatusPill(
                    label: 'در حال خودآزمایی', color: c.warning, pulsing: true)
                : null,
          ),
          const SizedBox(height: 14),
          if (result != null) ...[
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                IconBadge(
                  icon: result.passed
                      ? Icons.verified_rounded
                      : Icons.info_outline_rounded,
                  color: result.passed ? c.connectedGlow : c.warning,
                  size: 42,
                ),
                const SizedBox(width: 11),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        result.passed
                            ? 'کلید قطع سالم است'
                            : !result.supported
                                ? 'در این حالت پشتیبانی نمی‌شود'
                                : 'خودآزمایی موفق نبود',
                        style: TextStyle(
                            color: c.textPrimary,
                            fontSize: 14,
                            fontWeight: FontWeight.w900,
                            height: 1.45),
                      ),
                      const SizedBox(height: 4),
                      Text(
                        result.detailFA.isNotEmpty
                            ? result.detailFA
                            : 'هسته جزئیات بیشتری گزارش نکرد.',
                        style: TextStyle(
                            color: c.textMuted, fontSize: 11.5, height: 1.7),
                      ),
                    ],
                  ),
                ),
              ],
            ),
            const SizedBox(height: 12),
          ],
          if (state.killSwitchSelfTestErrorFA != null) ...[
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Icon(Icons.error_outline_rounded, size: 17, color: c.error),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(state.killSwitchSelfTestErrorFA!,
                      style: TextStyle(
                          color: c.error, fontSize: 11.5, height: 1.7)),
                ),
              ],
            ),
            const SizedBox(height: 12),
          ],
          FilledButton.icon(
            onPressed: running ? null : ctrl.runKillSwitchSelfTest,
            icon: const Icon(Icons.block_rounded, size: 18),
            label: Text(running
                ? 'در حال خودآزمایی...'
                : result == null
                    ? 'اجرای خودآزمایی کلید قطع'
                    : 'اجرای دوبارهٔ خودآزمایی'),
          ),
        ],
      ),
    );
  }
}

/// Wave 2.2.0 operator profile: detected operator, what its profile
/// means, and the best protocol family learned on this network. The
/// learning stays on this device; nothing is sent out.
class _OperatorProfileCard extends StatelessWidget {
  final OperatorStatusModel operator;
  final MlzColors c;

  const _OperatorProfileCard({required this.operator, required this.c});

  @override
  Widget build(BuildContext context) {
    final known = operator.isKnown;
    return SpatialGlassCard(
      padding: const EdgeInsets.all(18),
      accent: c.brandPrimary,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const SectionHeader(
            title: 'پروفایل اپراتور',
            subtitle: 'تشخیص شبکه و یادگیری بهترین پروتکل روی همین دستگاه',
          ),
          const SizedBox(height: 14),
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              IconBadge(
                icon: Icons.signal_cellular_alt_rounded,
                color: known ? c.connectedGlow : c.warning,
                size: 42,
              ),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      operator.titleLabelFA,
                      style: TextStyle(
                        color: c.textPrimary,
                        fontSize: 14.5,
                        fontWeight: FontWeight.w900,
                        height: 1.45,
                      ),
                    ),
                    const SizedBox(height: 3),
                    Text(
                      operator.profileLabelFA,
                      style: TextStyle(
                          color: c.textMuted, fontSize: 11.5, height: 1.7),
                    ),
                  ],
                ),
              ),
              const SizedBox(width: 8),
              StatusPill(
                label: known ? 'تشخیص داده شد' : 'نامشخص',
                color: known ? c.connectedGlow : c.warning,
                icon: known ? Icons.check_rounded : Icons.help_outline_rounded,
              ),
            ],
          ),
          const SizedBox(height: 12),
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 13, vertical: 11),
            decoration: BoxDecoration(
              color: c.elevatedSurface.withValues(alpha: 0.55),
              borderRadius: BorderRadius.circular(MlzRadii.medium),
              border: Border.all(color: c.borderHairline),
            ),
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Icon(Icons.psychology_outlined,
                    size: 17,
                    color: operator.hasLearned ? c.brandPrimary : c.textMuted),
                const SizedBox(width: 9),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        'بهترین پروتکل یادگرفته‌شده روی این شبکه',
                        style: TextStyle(
                            color: c.textMuted,
                            fontSize: 11,
                            fontWeight: FontWeight.w700),
                      ),
                      const SizedBox(height: 3),
                      Text(
                        operator.learnedLabelFA,
                        style: TextStyle(
                          color:
                              operator.hasLearned ? c.textPrimary : c.textMuted,
                          fontSize: 12.5,
                          fontWeight: FontWeight.w800,
                          height: 1.6,
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
          if (operator.autoReconnectCount > 0) ...[
            const SizedBox(height: 10),
            Row(
              children: [
                Icon(Icons.autorenew_rounded, size: 15, color: c.textMuted),
                const SizedBox(width: 7),
                Expanded(
                  child: Text(
                    'وصل مجدد خودکار: ${operator.autoReconnectCount} بار • '
                    '${operator.lastAutoReconnectLabelFA()}',
                    style: TextStyle(
                        color: c.textMuted, fontSize: 11.5, height: 1.6),
                  ),
                ),
              ],
            ),
          ],
          const SizedBox(height: 12),
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Icon(Icons.lock_outline_rounded,
                  size: 15, color: c.connectedGlow),
              const SizedBox(width: 7),
              Expanded(
                child: Text(
                  'این یادگیری فقط روی همین دستگاه می‌ماند و هیچ داده‌ای از آن به بیرون فرستاده نمی‌شود.',
                  style: TextStyle(
                      color: c.textMuted, fontSize: 11.5, height: 1.7),
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }
}

class _ReportBody extends StatelessWidget {
  final DiagnosticsReportModel report;
  final MlzColors c;
  final bool busy;
  final bool healing;
  final String stage;
  final VoidCallback? onRerun;
  final VoidCallback? onHeal;
  final VoidCallback? onRetryConnect;
  final bool connected;
  final bool autoWatch;
  final ValueChanged<bool> onAutoWatch;

  const _ReportBody({
    required this.report,
    required this.c,
    required this.busy,
    required this.healing,
    required this.stage,
    required this.onRerun,
    required this.onHeal,
    required this.onRetryConnect,
    required this.connected,
    required this.autoWatch,
    required this.onAutoWatch,
  });

  @override
  Widget build(BuildContext context) {
    final scoreColor = _scoreColor(report.healthScore, c);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        SpatialGlassCard(
          padding: const EdgeInsets.all(20),
          accent: scoreColor,
          borderRadius: 30,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              LayoutBuilder(
                builder: (context, constraints) {
                  final ring = AuroraRing(
                    value: report.healthScore / 100,
                    color: scoreColor,
                    size: 132,
                    stroke: 11,
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Text(
                          '${report.healthScore}',
                          style: TextStyle(
                            color: c.textPrimary,
                            fontSize: 36,
                            fontWeight: FontWeight.w900,
                            height: 1.1,
                            fontFeatures: const [FontFeature.tabularFigures()],
                          ),
                        ),
                        Text(
                          report.healthLabelFA,
                          style: TextStyle(
                            color: scoreColor,
                            fontSize: 11,
                            fontWeight: FontWeight.w800,
                          ),
                        ),
                      ],
                    ),
                  );
                  final text = Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        report.headlineFA,
                        style: TextStyle(
                          color: c.textPrimary,
                          fontSize: 18,
                          height: 1.45,
                          fontWeight: FontWeight.w900,
                        ),
                      ),
                      const SizedBox(height: 6),
                      Text(
                        report.summaryFA,
                        style: TextStyle(
                            color: c.textMuted, fontSize: 12, height: 1.75),
                      ),
                      const SizedBox(height: 10),
                      Wrap(
                        spacing: 6,
                        runSpacing: 6,
                        children: [
                          StatusPill(
                            label: 'سلامت ${report.healthScore} از ۱۰۰',
                            color: scoreColor,
                            icon: Icons.verified_outlined,
                          ),
                          if (report.autoFixCount > 0)
                            StatusPill(
                              label:
                                  '${report.autoFixCount} مورد خودکار اصلاح شد',
                              color: c.connectedGlow,
                              icon: Icons.auto_fix_high_rounded,
                            ),
                          if (report.needsAction)
                            StatusPill(
                              label: 'نیاز به اقدام',
                              color: c.warning,
                              icon: Icons.priority_high_rounded,
                            ),
                        ],
                      ),
                    ],
                  );
                  if (constraints.maxWidth < 430) {
                    return Column(
                      children: [
                        ring,
                        const SizedBox(height: 16),
                        text,
                      ],
                    );
                  }
                  return Row(
                    crossAxisAlignment: CrossAxisAlignment.center,
                    children: [
                      ring,
                      const SizedBox(width: 18),
                      Expanded(child: text),
                    ],
                  );
                },
              ),
              if (busy) ...[
                const SizedBox(height: 16),
                ClipRRect(
                  borderRadius: BorderRadius.circular(MlzRadii.chip),
                  child: LinearProgressIndicator(
                    minHeight: 5,
                    color: c.brandPrimary,
                    backgroundColor: c.borderHairline,
                  ),
                ),
                const SizedBox(height: 8),
                Text(
                  healing ? 'در حال ترمیم و آزمون دوباره...' : stage,
                  style: TextStyle(
                      color: c.brandPrimary,
                      fontSize: 11.5,
                      fontWeight: FontWeight.w700),
                ),
              ],
              const SizedBox(height: 16),
              Wrap(
                spacing: 9,
                runSpacing: 9,
                children: [
                  if (report.hasAutoFixable && connected)
                    FilledButton.icon(
                      onPressed: busy ? null : onHeal,
                      icon: const Icon(Icons.build_circle_outlined, size: 18),
                      label: Text(healing
                          ? 'در حال خودترمیمی...'
                          : 'رفع خودکار مشکلات'),
                    )
                  else if (!connected && onRetryConnect != null)
                    FilledButton.icon(
                      onPressed: busy ? null : onRetryConnect,
                      icon: const Icon(Icons.power_settings_new_rounded,
                          size: 18),
                      label: const Text('تلاش دوباره برای اتصال'),
                    )
                  else
                    FilledButton.icon(
                      onPressed: null,
                      icon: const Icon(Icons.build_circle_outlined, size: 18),
                      label: Text(healing
                          ? 'در حال خودترمیمی...'
                          : 'رفع خودکار مشکلات'),
                    ),
                  OutlinedButton.icon(
                    onPressed: onRerun,
                    icon: const Icon(Icons.refresh_rounded, size: 18),
                    label: const Text('اجرای دوبارهٔ ۹ بررسی'),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              Row(
                children: [
                  Icon(Icons.schedule_rounded, size: 14, color: c.textMuted),
                  const SizedBox(width: 6),
                  Text(
                    _formatTimestamp(report.timestamp),
                    style: TextStyle(color: c.textMuted, fontSize: 11),
                  ),
                ],
              ),
            ],
          ),
        ),
        const SizedBox(height: 20),
        SectionHeader(
          title: 'نتیجهٔ هر بررسی',
          subtitle: 'مراحل به ترتیب اجرا، با وضعیت هر کدام',
          trailing: StatusPill(
            label: '${report.steps.length} بررسی',
            color: c.brandPrimary,
            icon: Icons.fact_check_outlined,
          ),
        ),
        const SizedBox(height: 14),
        for (var i = 0; i < report.steps.length; i++)
          _TimelineStep(
            step: report.steps[i],
            c: c,
            isFirst: i == 0,
            isLast: i == report.steps.length - 1,
          ),
        const SizedBox(height: 6),
        SpatialGlassCard(
          padding: const EdgeInsets.all(15),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              IconBadge(
                  icon: Icons.privacy_tip_outlined,
                  color: c.connectedGlow,
                  size: 38),
              const SizedBox(width: 11),
              Expanded(
                child: Text(
                  'همهٔ بررسی‌ها روی همین دستگاه انجام می‌شود و گزارش به هیچ سروری فرستاده نمی‌شود. '
                  'خودترمیمی هرگز پراکسی یا تنظیمات شبکهٔ سیستم را بدون اجازه تغییر نمی‌دهد.',
                  style: TextStyle(
                      color: c.textMuted, fontSize: 11.5, height: 1.75),
                ),
              ),
            ],
          ),
        ),
        const SizedBox(height: 12),
        SpatialGlassCard(
          padding: const EdgeInsets.symmetric(horizontal: 15, vertical: 12),
          child: Row(
            children: [
              IconBadge(
                  icon: Icons.monitor_heart_outlined,
                  color: c.auroraViolet,
                  size: 38),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      'پایش خودکار هر ۶۰ ثانیه',
                      style: TextStyle(
                        color: c.textPrimary,
                        fontSize: 13.5,
                        fontWeight: FontWeight.w800,
                      ),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      'تا وقتی این صفحه باز است، بررسی‌ها تکرار می‌شوند و مشکلات جدید گزارش می‌شوند.',
                      style: TextStyle(
                          color: c.textMuted, fontSize: 11.5, height: 1.6),
                    ),
                  ],
                ),
              ),
              const SizedBox(width: 8),
              Switch.adaptive(value: autoWatch, onChanged: onAutoWatch),
            ],
          ),
        ),
      ],
    );
  }

  String _formatTimestamp(int timestamp) {
    if (timestamp <= 0) return 'زمان اجرا نامشخص';
    final d = DateTime.fromMillisecondsSinceEpoch(timestamp * 1000);
    String two(int v) => v.toString().padLeft(2, '0');
    return 'آخرین اجرا: ${d.year}/${two(d.month)}/${two(d.day)} • '
        '${two(d.hour)}:${two(d.minute)}';
  }
}

/// One node on the diagnostics timeline: status orb, connecting rail, card.
class _TimelineStep extends StatelessWidget {
  final DiagnosticStepModel step;
  final MlzColors c;
  final bool isFirst;
  final bool isLast;

  const _TimelineStep({
    required this.step,
    required this.c,
    required this.isFirst,
    required this.isLast,
  });

  (Color, IconData, String) get _visual => switch (step.status) {
        'ok' => (c.connectedGlow, Icons.check_rounded, 'سالم'),
        'fixed' => (c.brandPrimary, Icons.build_circle_outlined, 'اصلاح شد'),
        'info' => (c.brandPrimary, Icons.info_outline_rounded, 'اطلاع'),
        _ => (c.error, Icons.priority_high_rounded, 'نیاز به بررسی'),
      };

  @override
  Widget build(BuildContext context) {
    final (color, icon, label) = _visual;
    return IntrinsicHeight(
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SizedBox(
            width: 34,
            child: Column(
              children: [
                Container(
                  width: 2,
                  height: 14,
                  color: isFirst ? Colors.transparent : c.borderHairline,
                ),
                Container(
                  width: 30,
                  height: 30,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    color: color.withValues(alpha: 0.14),
                    border: Border.all(color: color.withValues(alpha: 0.45)),
                    boxShadow: [
                      BoxShadow(
                        color: color.withValues(alpha: 0.30),
                        blurRadius: 10,
                      ),
                    ],
                  ),
                  child: Icon(icon, size: 16, color: color),
                ),
                Expanded(
                  child: Container(
                    width: 2,
                    color: isLast ? Colors.transparent : c.borderHairline,
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(width: 8),
          Expanded(
            child: Padding(
              padding: const EdgeInsets.only(bottom: 10),
              child: SpatialGlassCard(
                padding: const EdgeInsets.all(14),
                borderRadius: MlzRadii.medium,
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Row(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Expanded(
                          child: Text(
                            step.titleFA,
                            style: TextStyle(
                              color: c.textPrimary,
                              fontSize: 13.5,
                              height: 1.55,
                              fontWeight: FontWeight.w800,
                            ),
                          ),
                        ),
                        const SizedBox(width: 8),
                        StatusPill(label: label, color: color),
                      ],
                    ),
                    const SizedBox(height: 6),
                    Text(
                      step.detailFA,
                      style: TextStyle(
                          color: c.textMuted, fontSize: 11.5, height: 1.75),
                    ),
                    if (step.isFailed &&
                        step.canAutoFix &&
                        step.fixLabelFA.isNotEmpty) ...[
                      const SizedBox(height: 9),
                      Container(
                        padding: const EdgeInsets.symmetric(
                            horizontal: 10, vertical: 7),
                        decoration: BoxDecoration(
                          color: c.brandPrimary.withValues(alpha: 0.10),
                          borderRadius: BorderRadius.circular(MlzRadii.small),
                          border: Border.all(
                              color: c.brandPrimary.withValues(alpha: 0.30)),
                        ),
                        child: Row(
                          children: [
                            Icon(Icons.auto_fix_high_rounded,
                                size: 14, color: c.brandPrimary),
                            const SizedBox(width: 6),
                            Expanded(
                              child: Text(
                                'قابل رفع خودکار: ${step.fixLabelFA}',
                                style: TextStyle(
                                  color: c.brandPrimary,
                                  fontSize: 11,
                                  fontWeight: FontWeight.w700,
                                ),
                              ),
                            ),
                          ],
                        ),
                      ),
                    ],
                  ],
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _ScanningPanel extends StatelessWidget {
  final List<String> stages;
  final int stageIndex;
  final MlzColors c;

  const _ScanningPanel({
    required this.stages,
    required this.stageIndex,
    required this.c,
  });

  @override
  Widget build(BuildContext context) {
    return SpatialGlassCard(
      padding: const EdgeInsets.all(22),
      borderRadius: 30,
      child: Column(
        children: [
          AuroraRing(
            value: (stageIndex + 1) / stages.length,
            color: c.brandPrimary,
            size: 104,
            stroke: 8,
            child: Icon(Icons.radar_rounded, size: 34, color: c.brandPrimary),
          ),
          const SizedBox(height: 18),
          Text(
            'در حال اجرای ۹ بررسی هوشمند',
            textAlign: TextAlign.center,
            style: TextStyle(
              color: c.textPrimary,
              fontSize: 16,
              fontWeight: FontWeight.w900,
            ),
          ),
          const SizedBox(height: 6),
          AnimatedSwitcher(
            duration: const Duration(milliseconds: 260),
            child: Text(
              stages[stageIndex],
              key: ValueKey(stageIndex),
              textAlign: TextAlign.center,
              style: TextStyle(
                color: c.brandPrimary,
                fontSize: 12.5,
                fontWeight: FontWeight.w800,
              ),
            ),
          ),
          const SizedBox(height: 18),
          for (var i = 0; i < stages.length; i++)
            Padding(
              padding: const EdgeInsets.only(bottom: 7),
              child: Row(
                children: [
                  Icon(
                    i < stageIndex
                        ? Icons.check_circle_rounded
                        : i == stageIndex
                            ? Icons.radio_button_checked_rounded
                            : Icons.radio_button_unchecked_rounded,
                    size: 16,
                    color: i < stageIndex
                        ? c.connectedGlow
                        : i == stageIndex
                            ? c.brandPrimary
                            : c.textMuted.withValues(alpha: 0.55),
                  ),
                  const SizedBox(width: 9),
                  Expanded(
                    child: Text(
                      stages[i],
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: i == stageIndex ? c.textPrimary : c.textMuted,
                        fontSize: 12,
                        fontWeight:
                            i == stageIndex ? FontWeight.w800 : FontWeight.w500,
                      ),
                    ),
                  ),
                ],
              ),
            ),
          const SizedBox(height: 8),
          Text(
            'DNS، محدودیت UDP/DPI، ساعت، تداخل پراکسی، فید امضاشده و خروج تونل بررسی می‌شوند.',
            textAlign: TextAlign.center,
            style: TextStyle(color: c.textMuted, fontSize: 11, height: 1.7),
          ),
        ],
      ),
    );
  }
}

class _EmptyPanel extends StatelessWidget {
  final MlzColors c;
  final VpnController ctrl;
  final String? error;

  const _EmptyPanel({required this.c, required this.ctrl, this.error});

  @override
  Widget build(BuildContext context) {
    return SpatialGlassCard(
      padding: const EdgeInsets.all(24),
      borderRadius: 30,
      child: Column(
        children: [
          IconBadge(
              icon: Icons.health_and_safety_outlined,
              color: c.brandPrimary,
              size: 56),
          const SizedBox(height: 16),
          Text(
            error ?? 'هنوز گزارشی در دسترس نیست.',
            textAlign: TextAlign.center,
            style: TextStyle(color: c.textMuted, fontSize: 12.5, height: 1.7),
          ),
          const SizedBox(height: 16),
          FilledButton.icon(
            onPressed: ctrl.runDiagnostics,
            icon: const Icon(Icons.refresh_rounded, size: 18),
            label: const Text('اجرای عیب‌یابی'),
          ),
        ],
      ),
    );
  }
}

class _ErrorBanner extends StatelessWidget {
  final String message;
  final MlzColors c;

  const _ErrorBanner({required this.message, required this.c});

  @override
  Widget build(BuildContext context) {
    return SpatialGlassCard(
      padding: const EdgeInsets.all(13),
      borderRadius: MlzRadii.medium,
      accent: c.error,
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(Icons.error_outline_rounded, color: c.error, size: 19),
          const SizedBox(width: 9),
          Expanded(
            child: Text(
              message,
              style: TextStyle(color: c.error, fontSize: 12, height: 1.65),
            ),
          ),
        ],
      ),
    );
  }
}
