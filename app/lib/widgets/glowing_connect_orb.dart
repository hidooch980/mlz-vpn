import 'dart:math' as math;

import 'package:material_ui/material_ui.dart';

import '../models/vpn_models.dart';
import '../theme/mlz_theme.dart';

/// Wave 3.3.0 black-gold luxury connect orb (owner design 2): a large
/// gold ring with the Shahin-Homa logo, title and live timer inside,
/// over a matte-black home. Ring stays gold; ticks/arc follow the
/// connection state (teal connected/ready, amber searching, rose
/// error). [size] scales the whole orb so the home fits one screen
/// with no scrolling on mobile and desktop.
class GlowingConnectOrb extends StatefulWidget {
  final VpnConnectionState state;
  final int connectedSeconds;

  /// Wave 2.7.0 elapsed seconds of the current connecting attempt,
  /// shown ticking inside the orb so the search is visibly alive.
  final int connectingSeconds;
  final VoidCallback onTap;

  /// Wave 2.4.0 lite mode: no breathing halo (the connecting arc
  /// still turns so progress stays visible).
  final bool reducedMotion;

  /// Overall orb height in logical pixels (default 252). Everything
  /// inside scales from it.
  final double size;

  const GlowingConnectOrb({
    super.key,
    required this.state,
    required this.connectedSeconds,
    this.connectingSeconds = 0,
    required this.onTap,
    this.reducedMotion = false,
    this.size = 252,
  });

  @override
  State<GlowingConnectOrb> createState() => _GlowingConnectOrbState();
}

class _GlowingConnectOrbState extends State<GlowingConnectOrb>
    with TickerProviderStateMixin {
  late final AnimationController _breath = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 2600),
  );
  late final AnimationController _spin = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 1600),
  );
  bool _pressed = false;

  bool get _connected => widget.state == VpnConnectionState.connected;
  bool get _busy =>
      widget.state == VpnConnectionState.connecting ||
      widget.state == VpnConnectionState.healing;

  @override
  void initState() {
    super.initState();
    _syncAnimations();
  }

  @override
  void didUpdateWidget(covariant GlowingConnectOrb oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.state != widget.state ||
        oldWidget.reducedMotion != widget.reducedMotion) {
      _syncAnimations();
    }
  }

  void _syncAnimations() {
    if (_connected && !widget.reducedMotion) {
      if (!_breath.isAnimating) _breath.repeat(reverse: true);
    } else {
      _breath.stop();
      _breath.value = 0;
    }
    if (_busy) {
      if (!_spin.isAnimating) _spin.repeat();
    } else {
      _spin.stop();
      _spin.value = 0;
    }
  }

  @override
  void dispose() {
    _breath.dispose();
    _spin.dispose();
    super.dispose();
  }

  String _formatDuration(int totalSeconds) {
    final h = (totalSeconds ~/ 3600).toString().padLeft(2, '0');
    final m = ((totalSeconds % 3600) ~/ 60).toString().padLeft(2, '0');
    final s = (totalSeconds % 60).toString().padLeft(2, '0');
    return '$h:$m:$s';
  }

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    final isError = widget.state == VpnConnectionState.error;

    final Color accent;
    final String title;
    final String sub;
    final String hint;
    final bool subIsTimer;

    if (_connected) {
      accent = c.connectedGlow;
      title = 'قطع اتصال';
      sub = _formatDuration(widget.connectedSeconds);
      hint = 'لمس برای قطع اتصال';
      subIsTimer = true;
    } else if (_busy) {
      accent = c.warning;
      title = widget.state == VpnConnectionState.healing
          ? 'در حال ترمیم'
          : 'در حال اتصال';
      sub = _formatDuration(widget.connectingSeconds);
      // Tapping while connecting cancels; say so, or users tap repeatedly
      // thinking the first tap did nothing.
      hint = 'لمس برای لغو';
      subIsTimer = true;
    } else if (isError) {
      accent = c.error;
      title = 'تلاش دوباره';
      sub = 'اتصال برقرار نشد';
      hint = 'لمس برای اتصال دوباره';
      subIsTimer = false;
    } else {
      accent = c.brandPrimary;
      title = 'اتصال';
      sub = 'لمس برای شروع';
      hint = 'اتصال خودکار به بهترین سرور';
      subIsTimer = false;
    }

    final scale = widget.size / 252;
    const gold = Color(0xFFD4AF37);
    final orb = AnimatedBuilder(
      animation: Listenable.merge([_breath, _spin]),
      builder: (context, _) {
        final haloAlpha = _connected
            ? 0.26 + _breath.value * 0.10
            : (_busy ? 0.22 : 0.18);
        return SizedBox(
          width: 300 * scale,
          height: 252 * scale,
          child: Stack(
            alignment: Alignment.center,
            children: [
              // The one soft halo of design 1.
              Container(
                width: 300 * scale,
                height: 300 * scale,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  gradient: RadialGradient(
                    colors: [
                      gold.withValues(alpha: haloAlpha),
                      c.brandSecondary.withValues(alpha: haloAlpha * 0.45),
                      accent.withValues(alpha: 0),
                    ],
                    stops: const [0, 0.55, 0.72],
                  ),
                ),
              ),
              // Wave 3.0.1: tick ring around the dark orb (owner
              // reference), lit ticks follow state colour.
              CustomPaint(
                size: Size.square(232 * scale),
                painter: _TickRingPainter(
                  color: accent,
                  active: _connected || _busy,
                ),
              ),
              // Thin progress arc while searching / healing.
              if (_busy)
                Transform.rotate(
                  angle: _spin.value * 2 * math.pi,
                  child: CustomPaint(
                    size: Size.square(218 * scale),
                    painter: _ArcPainter(color: accent),
                  ),
                ),
              // Luxury gold ring around the orb.
              CustomPaint(
                size: Size.square(212 * scale),
                painter: _GoldRingPainter(
                  gold: gold,
                  active: _connected || _busy,
                ),
              ),
              // Matte black orb, 204px at full size.
              AnimatedScale(
                scale: _pressed ? 0.97 : 1,
                duration: const Duration(milliseconds: 160),
                curve: Curves.easeOutCubic,
                child: Material(
                  color: Colors.transparent,
                  shape: const CircleBorder(),
                  child: InkWell(
                    onTap: widget.onTap,
                    onTapDown: (_) => setState(() => _pressed = true),
                    onTapUp: (_) => setState(() => _pressed = false),
                    onTapCancel: () => setState(() => _pressed = false),
                    customBorder: const CircleBorder(),
                    splashColor: accent.withValues(alpha: 0.12),
                    child: AnimatedContainer(
                      duration: const Duration(milliseconds: 550),
                      curve: Curves.easeOutCubic,
                      width: 204 * scale,
                      height: 204 * scale,
                      decoration: BoxDecoration(
                        shape: BoxShape.circle,
                        gradient: RadialGradient(
                          center: const Alignment(-0.35, -0.45),
                          radius: 1.05,
                          colors: c.isDark
                              ? const [
                                  Color(0xFF2A2417),
                                  Color(0xFF141210),
                                  Color(0xFF050505),
                                ]
                              : [
                                  Colors.white.withValues(alpha: 0.95),
                                  c.brandPrimary.withValues(alpha: 0.10),
                                  c.brandPrimary.withValues(alpha: 0.16),
                                ],
                          stops: const [0, 0.55, 1],
                        ),
                        border: Border.all(
                          color: _connected || _busy || isError
                              ? accent.withValues(alpha: 0.55)
                              : gold.withValues(alpha: 0.45),
                          width: 1,
                        ),
                        boxShadow: [
                          BoxShadow(
                            color: c.shadow,
                            blurRadius: 50,
                            offset: const Offset(0, 18),
                          ),
                        ],
                      ),
                      child: Column(
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          Image.asset(
                            'assets/icon/shah_logo.png',
                            width: 52 * scale,
                            height: 52 * scale,
                            semanticLabel: 'SHAH',
                          ),
                          SizedBox(height: 2 * scale),
                          AnimatedSwitcher(
                            duration: const Duration(milliseconds: 240),
                            child: Text(
                              title,
                              key: ValueKey(title),
                              style: TextStyle(
                                color: c.isDark
                                    ? const Color(0xFFF5E7C1)
                                    : c.textPrimary,
                                fontSize: 22 * scale,
                                fontWeight: FontWeight.w900,
                                height: 1.3,
                              ),
                            ),
                          ),
                          SizedBox(height: 5 * scale),
                          Directionality(
                            textDirection: subIsTimer
                                ? TextDirection.ltr
                                : TextDirection.rtl,
                            child: Text(
                              sub,
                              style: TextStyle(
                                color: c.isDark ? gold : c.brandPrimary,
                                fontSize: 13 * scale,
                                fontWeight: FontWeight.w700,
                                fontFeatures: const [
                                  FontFeature.tabularFigures(),
                                ],
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            ],
          ),
        );
      },
    );

    return Semantics(
      button: true,
      label: '$title، $sub',
      hint: hint,
      excludeSemantics: true,
      onTap: widget.onTap,
      child: orb,
    );
  }
}

/// Short bright arc shown while connecting / healing.
class _ArcPainter extends CustomPainter {
  final Color color;
  const _ArcPainter({required this.color});

  @override
  void paint(Canvas canvas, Size size) {
    final rect = (Offset.zero & size).deflate(5);
    final paint = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 3
      ..strokeCap = StrokeCap.round
      ..shader = SweepGradient(
        colors: [color.withValues(alpha: 0), color],
        stops: const [0.55, 1],
      ).createShader(rect);
    canvas.drawArc(rect, 0, math.pi * 2, false, paint);
  }

  @override
  bool shouldRepaint(_ArcPainter old) => old.color != color;
}

/// Tick ring: 60 short ticks around the orb; every fifth is longer.
class _TickRingPainter extends CustomPainter {
  final Color color;
  final bool active;
  const _TickRingPainter({required this.color, required this.active});
  @override
  void paint(Canvas canvas, Size size) {
    final center = Offset(size.width / 2, size.height / 2);
    final radius = size.width / 2 - 6;
    for (var i = 0; i < 60; i++) {
      final angle = i / 60 * math.pi * 2;
      final len = i % 5 == 0 ? 11.0 : 6.0;
      final lit = active && i % 5 == 0;
      final paint = Paint()
        ..strokeWidth = lit ? 2.4 : 1.6
        ..strokeCap = StrokeCap.round
        ..color = color.withValues(alpha: lit ? 0.95 : 0.35);
      canvas.drawLine(
        center +
            Offset(
              math.cos(angle) * (radius - len),
              math.sin(angle) * (radius - len),
            ),
        center + Offset(math.cos(angle) * radius, math.sin(angle) * radius),
        paint,
      );
    }
  }

  @override
  bool shouldRepaint(_TickRingPainter old) =>
      old.color != color || old.active != active;
}

/// Thin double gold ring: bright outer line, faint inner line.
class _GoldRingPainter extends CustomPainter {
  final Color gold;
  final bool active;
  const _GoldRingPainter({required this.gold, required this.active});
  @override
  void paint(Canvas canvas, Size size) {
    final center = Offset(size.width / 2, size.height / 2);
    final outer = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 2.2
      ..shader = SweepGradient(
        colors: [
          gold.withValues(alpha: 0.25),
          gold,
          const Color(0xFFF5E7C1),
          gold,
          gold.withValues(alpha: 0.25),
        ],
        stops: const [0, 0.3, 0.5, 0.7, 1],
      ).createShader(Offset.zero & size);
    canvas.drawCircle(center, size.width / 2 - 2, outer);
    final inner = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1
      ..color = gold.withValues(alpha: active ? 0.55 : 0.30);
    canvas.drawCircle(center, size.width / 2 - 9, inner);
  }

  @override
  bool shouldRepaint(_GoldRingPainter old) =>
      old.gold != gold || old.active != active;
}
