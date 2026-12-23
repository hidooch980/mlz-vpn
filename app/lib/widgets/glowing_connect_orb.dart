import 'dart:math' as math;

import 'package:material_ui/material_ui.dart';

import '../models/vpn_models.dart';
import '../theme/mlz_theme.dart';

/// The Aurora connect orb: a gradient core wrapped in a tick ring, a dashed
/// orbit and a breathing halo. Colour, motion and copy all follow the
/// connection state, so the state is readable from across the room.
class GlowingConnectOrb extends StatefulWidget {
  final VpnConnectionState state;
  final int connectedSeconds;

  /// Wave 2.7.0 elapsed seconds of the current connecting attempt,
  /// shown ticking inside the orb so the search is visibly alive.
  final int connectingSeconds;
  final VoidCallback onTap;

  /// Wave 2.4.0 lite mode: no breathing halo or turning orbit (the
  /// connecting arc still turns so progress stays visible).
  final bool reducedMotion;

  const GlowingConnectOrb({
    super.key,
    required this.state,
    required this.connectedSeconds,
    this.connectingSeconds = 0,
    required this.onTap,
    this.reducedMotion = false,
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
  late final AnimationController _orbit = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 9000),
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
    // The orbit only turns while the tunnel is alive or searching; at rest
    // the dashed ring is still, which also lets the UI fully settle.
    if ((_connected || _busy) && !widget.reducedMotion) {
      if (!_orbit.isAnimating) _orbit.repeat();
    } else {
      _orbit.stop();
    }
  }

  @override
  void dispose() {
    _breath.dispose();
    _orbit.dispose();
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

    final List<Color> coreColors;
    final Color glow;
    final String title;
    final String sub;
    final String hint;
    final IconData icon;

    if (_connected) {
      coreColors = [c.auroraTeal, c.connectedGlow, const Color(0xFF047857)];
      glow = c.connectedGlow;
      title = 'متصل';
      sub = _formatDuration(widget.connectedSeconds);
      hint = 'لمس برای قطع اتصال';
      icon = Icons.shield_rounded;
    } else if (_busy) {
      coreColors = [
        const Color(0xFFFCD34D),
        c.warning,
        const Color(0xFFB45309),
      ];
      glow = c.warning;
      title = widget.state == VpnConnectionState.healing
          ? 'در حال ترمیم'
          : 'در حال اتصال';
      sub = widget.connectingSeconds > 0
          ? 'جستجوی بهترین مسیر… • ${_formatDuration(widget.connectingSeconds)}'
          : 'جستجوی بهترین مسیر…';
      // Tapping while connecting cancels; say so, or users tap repeatedly
      // thinking the first tap did nothing.
      hint = 'لمس برای لغو';
      icon = Icons.radar_rounded;
    } else if (isError) {
      coreColors = [const Color(0xFFFDA4AF), c.error, const Color(0xFF9F1239)];
      glow = c.error;
      title = 'تلاش دوباره';
      sub = 'اتصال برقرار نشد';
      hint = 'لمس برای اتصال دوباره';
      icon = Icons.refresh_rounded;
    } else {
      coreColors = [c.auroraTeal, c.brandPrimary, c.brandSecondary];
      glow = c.brandPrimary;
      title = 'اتصال';
      sub = 'لمس برای شروع';
      hint = 'اتصال خودکار به بهترین سرور';
      icon = Icons.power_settings_new_rounded;
    }

    final orb = AnimatedBuilder(
      animation: Listenable.merge([_breath, _orbit, _spin]),
      builder: (context, _) {
        final breath = _connected ? 1.0 + _breath.value * 0.035 : 1.0;
        final haloAlpha = _connected
            ? 0.34 + _breath.value * 0.22
            : (_busy ? 0.30 : 0.20);
        return SizedBox(
          width: 238,
          height: 238,
          child: Stack(
            alignment: Alignment.center,
            children: [
              // Breathing halo.
              AnimatedContainer(
                duration: const Duration(milliseconds: 600),
                width: 208 * breath,
                height: 208 * breath,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  gradient: RadialGradient(
                    colors: [
                      glow.withValues(alpha: haloAlpha),
                      glow.withValues(alpha: 0),
                    ],
                    stops: const [0.35, 1],
                  ),
                ),
              ),
              // Slow dashed orbit with two satellites.
              Transform.rotate(
                angle: _orbit.value * 2 * math.pi,
                child: CustomPaint(
                  size: const Size.square(224),
                  painter: _OrbitPainter(
                    color: glow.withValues(alpha: c.isDark ? 0.5 : 0.45),
                    satellite: c.auroraViolet,
                  ),
                ),
              ),
              // Fast progress arc while searching / healing.
              if (_busy)
                Transform.rotate(
                  angle: _spin.value * 2 * math.pi,
                  child: CustomPaint(
                    size: const Size.square(196),
                    painter: _ArcPainter(color: glow),
                  ),
                ),
              // Tick ring framing the core.
              CustomPaint(
                size: const Size.square(184),
                painter: _TickPainter(
                  color: c.textPrimary.withValues(
                    alpha: c.isDark ? 0.16 : 0.14,
                  ),
                  activeColor: glow,
                  active: _connected || _busy,
                ),
              ),
              // Gradient core.
              AnimatedScale(
                scale: _pressed ? 0.955 : breath,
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
                    splashColor: Colors.white.withValues(alpha: 0.18),
                    child: AnimatedContainer(
                      duration: const Duration(milliseconds: 550),
                      curve: Curves.easeOutCubic,
                      width: 158,
                      height: 158,
                      decoration: BoxDecoration(
                        shape: BoxShape.circle,
                        gradient: LinearGradient(
                          begin: Alignment.topRight,
                          end: Alignment.bottomLeft,
                          colors: coreColors,
                        ),
                        border: Border.all(
                          color: Colors.white.withValues(
                            alpha: _connected ? 0.55 : 0.32,
                          ),
                          width: 1.6,
                        ),
                        boxShadow: [
                          BoxShadow(
                            color: glow.withValues(alpha: 0.45),
                            blurRadius: 34,
                            spreadRadius: -4,
                            offset: const Offset(0, 12),
                          ),
                        ],
                      ),
                      child: Stack(
                        alignment: Alignment.center,
                        children: [
                          // Specular sheen across the top of the sphere.
                          Positioned(
                            top: 12,
                            child: Container(
                              width: 92,
                              height: 44,
                              decoration: BoxDecoration(
                                borderRadius: BorderRadius.circular(999),
                                gradient: LinearGradient(
                                  begin: Alignment.topCenter,
                                  end: Alignment.bottomCenter,
                                  colors: [
                                    Colors.white.withValues(alpha: 0.34),
                                    Colors.white.withValues(alpha: 0),
                                  ],
                                ),
                              ),
                            ),
                          ),
                          Column(
                            mainAxisAlignment: MainAxisAlignment.center,
                            children: [
                              Icon(
                                icon,
                                size: 27,
                                color: Colors.white.withValues(alpha: 0.95),
                              ),
                              const SizedBox(height: 5),
                              AnimatedSwitcher(
                                duration: const Duration(milliseconds: 240),
                                child: Text(
                                  title,
                                  key: ValueKey(title),
                                  style: const TextStyle(
                                    color: Colors.white,
                                    fontSize: 23,
                                    fontWeight: FontWeight.w900,
                                    height: 1.25,
                                  ),
                                ),
                              ),
                              const SizedBox(height: 3),
                              Directionality(
                                textDirection: _connected
                                    ? TextDirection.ltr
                                    : TextDirection.rtl,
                                child: Text(
                                  sub,
                                  style: TextStyle(
                                    color: Colors.white.withValues(alpha: 0.92),
                                    fontSize: _connected ? 15 : 12,
                                    fontWeight: _connected
                                        ? FontWeight.w800
                                        : FontWeight.w600,
                                    fontFeatures: const [
                                      FontFeature.tabularFigures(),
                                    ],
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
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          orb,
          AnimatedSwitcher(
            duration: const Duration(milliseconds: 220),
            child: StatusPill(
              key: ValueKey(hint),
              label: hint,
              color: isError ? c.error : glow,
              pulsing: _busy,
            ),
          ),
        ],
      ),
    );
  }
}

/// Dashed orbit ring with two satellite dots.
class _OrbitPainter extends CustomPainter {
  final Color color;
  final Color satellite;
  const _OrbitPainter({required this.color, required this.satellite});

  @override
  void paint(Canvas canvas, Size size) {
    final center = size.center(Offset.zero);
    final radius = size.width / 2 - 4;
    final paint = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1.4
      ..strokeCap = StrokeCap.round
      ..color = color;
    const dashes = 42;
    for (var i = 0; i < dashes; i++) {
      final start = (i / dashes) * math.pi * 2;
      canvas.drawArc(
        Rect.fromCircle(center: center, radius: radius),
        start,
        math.pi * 2 / dashes * 0.45,
        false,
        paint,
      );
    }
    for (final (angle, r, col) in [
      (-math.pi / 2, 4.5, color),
      (math.pi * 0.78, 3.2, satellite),
    ]) {
      final p =
          center + Offset(math.cos(angle) * radius, math.sin(angle) * radius);
      canvas.drawCircle(p, r + 5, Paint()..color = col.withValues(alpha: 0.22));
      canvas.drawCircle(p, r, Paint()..color = col);
    }
  }

  @override
  bool shouldRepaint(_OrbitPainter old) =>
      old.color != color || old.satellite != satellite;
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
      ..strokeWidth = 4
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

/// Fine tick marks around the core; lit in the state colour when active.
class _TickPainter extends CustomPainter {
  final Color color;
  final Color activeColor;
  final bool active;
  const _TickPainter({
    required this.color,
    required this.activeColor,
    required this.active,
  });

  @override
  void paint(Canvas canvas, Size size) {
    final center = size.center(Offset.zero);
    final outer = size.width / 2 - 2;
    const ticks = 60;
    for (var i = 0; i < ticks; i++) {
      final angle = (i / ticks) * math.pi * 2;
      final major = i % 5 == 0;
      final inner = outer - (major ? 9 : 5);
      final lit = active && i % 5 == 0;
      final paint = Paint()
        ..strokeWidth = major ? 2 : 1.2
        ..strokeCap = StrokeCap.round
        ..color = lit ? activeColor.withValues(alpha: 0.8) : color;
      canvas.drawLine(
        center + Offset(math.cos(angle) * inner, math.sin(angle) * inner),
        center + Offset(math.cos(angle) * outer, math.sin(angle) * outer),
        paint,
      );
    }
  }

  @override
  bool shouldRepaint(_TickPainter old) =>
      old.color != color ||
      old.activeColor != activeColor ||
      old.active != active;
}
