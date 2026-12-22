import 'dart:math' as math;
import 'dart:ui';

import 'package:material_ui/material_ui.dart';

/// Aurora design system for MLZ VPN.
///
/// One identity across Windows and Android: a deep canvas lit by a soft
/// aurora halo whose colour follows the connection state, glass cards with a
/// luminous hairline edge, pill navigation and large, calm Persian type.
/// Every screen is built from the tokens and primitives in this file so the
/// two platforms and the two brightnesses never drift apart.
class MlzColors extends ThemeExtension<MlzColors> {
  final Color canvas;
  final Color canvasDeep;
  final Color glassCard;
  final Color elevatedSurface;
  final Color borderHairline;
  final Color specularHighlight;
  final Color textPrimary;
  final Color textMuted;
  final Color brandPrimary;
  final Color brandSecondary;
  final Color auroraTeal;
  final Color auroraViolet;
  final Color connectedGlow;
  final Color warning;
  final Color error;
  final Color shadow;

  const MlzColors({
    required this.canvas,
    required this.canvasDeep,
    required this.glassCard,
    required this.elevatedSurface,
    required this.borderHairline,
    required this.specularHighlight,
    required this.textPrimary,
    required this.textMuted,
    required this.brandPrimary,
    required this.brandSecondary,
    required this.auroraTeal,
    required this.auroraViolet,
    required this.connectedGlow,
    required this.warning,
    required this.error,
    required this.shadow,
  });

  static const dark = MlzColors(
    canvas: Color(0xFF070B16),
    canvasDeep: Color(0xFF04060E),
    glassCard: Color(0xB3121A2E),
    elevatedSurface: Color(0xFF1A2440),
    borderHairline: Color(0x2E9DB4D8),
    specularHighlight: Color(0x2EFFFFFF),
    textPrimary: Color(0xFFF6F9FF),
    textMuted: Color(0xFF9AA9C4),
    brandPrimary: Color(0xFF38BDF8),
    brandSecondary: Color(0xFF6366F1),
    auroraTeal: Color(0xFF2DD4BF),
    auroraViolet: Color(0xFFA78BFA),
    connectedGlow: Color(0xFF34D399),
    warning: Color(0xFFFBBF24),
    error: Color(0xFFFB7185),
    shadow: Color(0x66000000),
  );

  static const light = MlzColors(
    canvas: Color(0xFFEEF3FB),
    canvasDeep: Color(0xFFDFE9F7),
    glassCard: Color(0xD9FFFFFF),
    elevatedSurface: Color(0xFFE4EDFA),
    borderHairline: Color(0x1F1E3A5F),
    specularHighlight: Color(0xE6FFFFFF),
    textPrimary: Color(0xFF0B1730),
    textMuted: Color(0xFF52637E),
    brandPrimary: Color(0xFF0284C7),
    brandSecondary: Color(0xFF4F46E5),
    auroraTeal: Color(0xFF0D9488),
    auroraViolet: Color(0xFF7C3AED),
    connectedGlow: Color(0xFF059669),
    warning: Color(0xFFD97706),
    error: Color(0xFFE11D48),
    shadow: Color(0x1F1E3A5F),
  );

  bool get isDark => canvas.computeLuminance() < 0.2;

  /// The three-stop aurora sweep used for the logo, active pills and rings.
  List<Color> get auroraGradient => [auroraTeal, brandPrimary, auroraViolet];

  @override
  MlzColors copyWith({
    Color? canvas,
    Color? canvasDeep,
    Color? glassCard,
    Color? elevatedSurface,
    Color? borderHairline,
    Color? specularHighlight,
    Color? textPrimary,
    Color? textMuted,
    Color? brandPrimary,
    Color? brandSecondary,
    Color? auroraTeal,
    Color? auroraViolet,
    Color? connectedGlow,
    Color? warning,
    Color? error,
    Color? shadow,
  }) {
    return MlzColors(
      canvas: canvas ?? this.canvas,
      canvasDeep: canvasDeep ?? this.canvasDeep,
      glassCard: glassCard ?? this.glassCard,
      elevatedSurface: elevatedSurface ?? this.elevatedSurface,
      borderHairline: borderHairline ?? this.borderHairline,
      specularHighlight: specularHighlight ?? this.specularHighlight,
      textPrimary: textPrimary ?? this.textPrimary,
      textMuted: textMuted ?? this.textMuted,
      brandPrimary: brandPrimary ?? this.brandPrimary,
      brandSecondary: brandSecondary ?? this.brandSecondary,
      auroraTeal: auroraTeal ?? this.auroraTeal,
      auroraViolet: auroraViolet ?? this.auroraViolet,
      connectedGlow: connectedGlow ?? this.connectedGlow,
      warning: warning ?? this.warning,
      error: error ?? this.error,
      shadow: shadow ?? this.shadow,
    );
  }

  @override
  MlzColors lerp(ThemeExtension<MlzColors>? other, double t) {
    if (other is! MlzColors) return this;
    Color mix(Color a, Color b) => Color.lerp(a, b, t)!;
    return MlzColors(
      canvas: mix(canvas, other.canvas),
      canvasDeep: mix(canvasDeep, other.canvasDeep),
      glassCard: mix(glassCard, other.glassCard),
      elevatedSurface: mix(elevatedSurface, other.elevatedSurface),
      borderHairline: mix(borderHairline, other.borderHairline),
      specularHighlight: mix(specularHighlight, other.specularHighlight),
      textPrimary: mix(textPrimary, other.textPrimary),
      textMuted: mix(textMuted, other.textMuted),
      brandPrimary: mix(brandPrimary, other.brandPrimary),
      brandSecondary: mix(brandSecondary, other.brandSecondary),
      auroraTeal: mix(auroraTeal, other.auroraTeal),
      auroraViolet: mix(auroraViolet, other.auroraViolet),
      connectedGlow: mix(connectedGlow, other.connectedGlow),
      warning: mix(warning, other.warning),
      error: mix(error, other.error),
      shadow: mix(shadow, other.shadow),
    );
  }
}

/// Corner radii: one family, from chips to sheets.
abstract final class MlzRadii {
  static const double chip = 999;
  static const double small = 14;
  static const double medium = 20;
  static const double card = 26;
  static const double sheet = 32;
}

/// 4-point spacing scale.
abstract final class MlzSpace {
  static const double xs = 4;
  static const double sm = 8;
  static const double md = 12;
  static const double lg = 16;
  static const double xl = 24;
  static const double xxl = 32;
}

extension MlzColorsX on BuildContext {
  MlzColors get mlz => Theme.of(this).extension<MlzColors>()!;
}

class MlzTheme {
  static ThemeData dark() => _build(MlzColors.dark, Brightness.dark);
  static ThemeData light() => _build(MlzColors.light, Brightness.light);

  static ThemeData _build(MlzColors c, Brightness brightness) {
    final scheme = ColorScheme.fromSeed(
      seedColor: c.brandPrimary,
      brightness: brightness,
    ).copyWith(
      primary: c.brandPrimary,
      secondary: c.connectedGlow,
      tertiary: c.auroraViolet,
      error: c.error,
      surface: c.glassCard,
      onSurface: c.textPrimary,
    );

    TextStyle style(double size, FontWeight weight, Color color,
            {double height = 1.45}) =>
        TextStyle(
          fontFamily: 'Vazirmatn',
          fontSize: size,
          fontWeight: weight,
          color: color,
          height: height,
        );

    return ThemeData(
      useMaterial3: true,
      brightness: brightness,
      scaffoldBackgroundColor: c.canvas,
      canvasColor: c.canvas,
      fontFamily: 'Vazirmatn',
      colorScheme: scheme,
      extensions: [c],
      textTheme: TextTheme(
        displaySmall: style(34, FontWeight.w900, c.textPrimary, height: 1.25),
        headlineMedium: style(26, FontWeight.w900, c.textPrimary, height: 1.3),
        headlineSmall: style(21, FontWeight.w800, c.textPrimary, height: 1.35),
        titleLarge: style(18, FontWeight.w800, c.textPrimary),
        titleMedium: style(15, FontWeight.w800, c.textPrimary),
        titleSmall: style(13, FontWeight.w700, c.textPrimary),
        bodyLarge: style(14, FontWeight.w500, c.textPrimary, height: 1.65),
        bodyMedium: style(13, FontWeight.w500, c.textPrimary, height: 1.65),
        bodySmall: style(12, FontWeight.w500, c.textMuted, height: 1.6),
        labelLarge: style(13, FontWeight.w800, c.textPrimary),
        labelMedium: style(12, FontWeight.w700, c.textMuted),
        labelSmall: style(11, FontWeight.w700, c.textMuted),
      ),
      iconTheme: IconThemeData(color: c.textMuted, size: 20),
      dividerTheme: DividerThemeData(color: c.borderHairline, thickness: 1),
      filledButtonTheme: FilledButtonThemeData(
        style: FilledButton.styleFrom(
          backgroundColor: c.brandPrimary,
          foregroundColor: Colors.white,
          disabledBackgroundColor: c.elevatedSurface,
          disabledForegroundColor: c.textMuted,
          padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 13),
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(MlzRadii.chip),
          ),
          textStyle: style(13, FontWeight.w800, Colors.white),
        ),
      ),
      outlinedButtonTheme: OutlinedButtonThemeData(
        style: OutlinedButton.styleFrom(
          foregroundColor: c.textPrimary,
          side: BorderSide(color: c.borderHairline),
          padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 12),
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(MlzRadii.chip),
          ),
          textStyle: style(13, FontWeight.w700, c.textPrimary),
        ),
      ),
      textButtonTheme: TextButtonThemeData(
        style: TextButton.styleFrom(
          foregroundColor: c.brandPrimary,
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(MlzRadii.chip),
          ),
          textStyle: style(12.5, FontWeight.w700, c.brandPrimary),
        ),
      ),
      switchTheme: SwitchThemeData(
        thumbColor: WidgetStateProperty.resolveWith(
          (s) => s.contains(WidgetState.selected) ? Colors.white : c.textMuted,
        ),
        trackColor: WidgetStateProperty.resolveWith(
          (s) => s.contains(WidgetState.selected)
              ? c.connectedGlow
              : c.elevatedSurface,
        ),
        trackOutlineColor: WidgetStateProperty.all(c.borderHairline),
      ),
      progressIndicatorTheme: ProgressIndicatorThemeData(
        color: c.brandPrimary,
        linearTrackColor: c.borderHairline,
        circularTrackColor: c.borderHairline,
      ),
      bottomSheetTheme: const BottomSheetThemeData(
        backgroundColor: Colors.transparent,
        elevation: 0,
      ),
      dialogTheme: DialogThemeData(
        backgroundColor: c.canvas,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(MlzRadii.sheet),
        ),
      ),
      snackBarTheme: SnackBarThemeData(
        backgroundColor: c.elevatedSurface,
        contentTextStyle: style(12.5, FontWeight.w600, c.textPrimary),
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(MlzRadii.medium),
        ),
        behavior: SnackBarBehavior.floating,
      ),
      tooltipTheme: TooltipThemeData(
        decoration: BoxDecoration(
          color: c.elevatedSurface,
          borderRadius: BorderRadius.circular(MlzRadii.small),
          border: Border.all(color: c.borderHairline),
        ),
        textStyle: style(11.5, FontWeight.w600, c.textPrimary),
      ),
    );
  }
}

/// The living Aurora backdrop: deep canvas, two soft colour fields and a
/// faint star grid. [accent] is the connection-state colour, so the whole
/// room changes mood with the tunnel — calm blue, amber while searching,
/// emerald when protected, rose on failure.
class AuroraBackground extends StatelessWidget {
  final Widget child;
  final Color? accent;

  const AuroraBackground({super.key, required this.child, this.accent});

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    final glow = accent ?? c.brandPrimary;
    final dark = c.isDark;
    // Wave 2.4.0 lite mode: plain canvas gradient, no halos/star grid.
    if (MediaQuery.disableAnimationsOf(context)) {
      return DecoratedBox(
        decoration: BoxDecoration(
          gradient: LinearGradient(
            begin: Alignment.topCenter,
            end: Alignment.bottomCenter,
            colors: [c.canvas, c.canvasDeep],
          ),
        ),
        child: child,
      );
    }
    return Stack(
      fit: StackFit.expand,
      children: [
        AnimatedContainer(
          duration: const Duration(milliseconds: 700),
          curve: Curves.easeOutCubic,
          decoration: BoxDecoration(
            gradient: LinearGradient(
              begin: Alignment.topCenter,
              end: Alignment.bottomCenter,
              colors: [c.canvas, c.canvasDeep],
            ),
          ),
        ),
        PositionedDirectional(
          top: -190,
          start: -130,
          child: _Halo(
            size: 430,
            color: glow.withValues(alpha: dark ? 0.30 : 0.20),
          ),
        ),
        PositionedDirectional(
          top: -120,
          end: -170,
          child: _Halo(
            size: 400,
            color: c.auroraViolet.withValues(alpha: dark ? 0.20 : 0.14),
          ),
        ),
        PositionedDirectional(
          bottom: -240,
          start: -80,
          child: _Halo(
            size: 460,
            color: c.auroraTeal.withValues(alpha: dark ? 0.13 : 0.10),
          ),
        ),
        Positioned.fill(
          child: CustomPaint(
            painter: _StarGridPainter(
              color: c.textPrimary.withValues(alpha: dark ? 0.045 : 0.05),
            ),
          ),
        ),
        child,
      ],
    );
  }
}

class _Halo extends StatelessWidget {
  final double size;
  final Color color;
  const _Halo({required this.size, required this.color});

  @override
  Widget build(BuildContext context) {
    return AnimatedContainer(
      duration: const Duration(milliseconds: 700),
      curve: Curves.easeOutCubic,
      width: size,
      height: size,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        gradient: RadialGradient(
          colors: [color, color.withValues(alpha: 0)],
          stops: const [0, 1],
        ),
      ),
    );
  }
}

class _StarGridPainter extends CustomPainter {
  final Color color;
  const _StarGridPainter({required this.color});

  @override
  void paint(Canvas canvas, Size size) {
    final paint = Paint()..color = color;
    const step = 34.0;
    for (var x = step / 2; x < size.width; x += step) {
      for (var y = step / 2; y < size.height; y += step) {
        canvas.drawCircle(Offset(x, y), 1, paint);
      }
    }
  }

  @override
  bool shouldRepaint(_StarGridPainter old) => old.color != color;
}

/// Glass card: blurred fill, luminous hairline, top specular edge and a soft
/// drop shadow. [accent] tints the edge and adds a faint outer glow.
class SpatialGlassCard extends StatelessWidget {
  final Widget child;
  final EdgeInsetsGeometry padding;
  final double borderRadius;
  final VoidCallback? onTap;
  final Color? borderColorOverride;
  final Color? accent;

  const SpatialGlassCard({
    super.key,
    required this.child,
    this.padding = const EdgeInsets.all(16),
    this.borderRadius = MlzRadii.card,
    this.onTap,
    this.borderColorOverride,
    this.accent,
  });

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    final radius = BorderRadius.circular(borderRadius);
    final edge = borderColorOverride ??
        (accent != null ? accent!.withValues(alpha: 0.45) : c.borderHairline);
    // Wave 2.4.0 lite mode: no backdrop blur or soft shadows, which
    // are the expensive parts on weak GPUs.
    final lite = MediaQuery.disableAnimationsOf(context);

    return Container(
      decoration: BoxDecoration(
        borderRadius: radius,
        boxShadow: lite
            ? null
            : [
                BoxShadow(
                  color: c.shadow,
                  blurRadius: 24,
                  offset: const Offset(0, 10),
                ),
                if (accent != null)
                  BoxShadow(
                    color: accent!.withValues(alpha: c.isDark ? 0.16 : 0.10),
                    blurRadius: 30,
                    spreadRadius: -6,
                    offset: const Offset(0, 6),
                  ),
              ],
      ),
      child: ClipRRect(
        borderRadius: radius,
        child: _glassInner(context, c, radius, edge, lite),
      ),
    );
  }

  Widget _glassInner(BuildContext context, MlzColors c, BorderRadius radius,
      Color edge, bool lite) {
    final inner = AnimatedContainer(
      duration: const Duration(milliseconds: 260),
      curve: Curves.easeOutCubic,
      decoration: BoxDecoration(
        borderRadius: radius,
        border: Border.all(color: edge, width: 1),
        gradient: LinearGradient(
          begin: Alignment.topCenter,
          end: Alignment.bottomCenter,
          colors: [
            Color.alphaBlend(
                c.specularHighlight.withValues(alpha: c.isDark ? 0.10 : 0.35),
                c.glassCard),
            c.glassCard,
          ],
        ),
      ),
      child: Material(
        type: MaterialType.transparency,
        child: onTap == null
            ? Padding(padding: padding, child: child)
            : InkWell(
                onTap: onTap,
                borderRadius: radius,
                splashColor: (accent ?? c.brandPrimary).withValues(alpha: 0.10),
                highlightColor:
                    (accent ?? c.brandPrimary).withValues(alpha: 0.05),
                child: Padding(padding: padding, child: child),
              ),
      ),
    );
    if (lite) return inner;
    return BackdropFilter(
      filter: ImageFilter.blur(sigmaX: 18, sigmaY: 18),
      child: inner,
    );
  }
}

/// Gradient icon tile used at the head of cards and rows.
class IconBadge extends StatelessWidget {
  final IconData icon;
  final Color color;
  final double size;

  const IconBadge({
    super.key,
    required this.icon,
    required this.color,
    this.size = 40,
  });

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    return Container(
      width: size,
      height: size,
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(size * 0.36),
        gradient: LinearGradient(
          begin: Alignment.topRight,
          end: Alignment.bottomLeft,
          colors: [
            color.withValues(alpha: c.isDark ? 0.30 : 0.18),
            color.withValues(alpha: c.isDark ? 0.12 : 0.08),
          ],
        ),
        border: Border.all(color: color.withValues(alpha: 0.35)),
      ),
      child: Icon(icon, size: size * 0.52, color: color),
    );
  }
}

/// Small state pill: dot + label, tinted by [color].
class StatusPill extends StatelessWidget {
  final String label;
  final Color color;
  final IconData? icon;
  final bool pulsing;

  const StatusPill({
    super.key,
    required this.label,
    required this.color,
    this.icon,
    this.pulsing = false,
  });

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 5),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.13),
        borderRadius: BorderRadius.circular(MlzRadii.chip),
        border: Border.all(color: color.withValues(alpha: 0.38)),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (icon != null) ...[
            Icon(icon, size: 13, color: color),
            const SizedBox(width: 5),
          ] else ...[
            _PulseDot(color: color, pulsing: pulsing),
            const SizedBox(width: 6),
          ],
          Flexible(
            child: Text(
              label,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: color,
                fontSize: 11.5,
                fontWeight: FontWeight.w800,
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _PulseDot extends StatefulWidget {
  final Color color;
  final bool pulsing;
  const _PulseDot({required this.color, required this.pulsing});

  @override
  State<_PulseDot> createState() => _PulseDotState();
}

class _PulseDotState extends State<_PulseDot>
    with SingleTickerProviderStateMixin {
  late final AnimationController _ctrl = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 1100),
  );

  @override
  void initState() {
    super.initState();
    if (widget.pulsing) _ctrl.repeat(reverse: true);
  }

  @override
  void didUpdateWidget(_PulseDot old) {
    super.didUpdateWidget(old);
    if (widget.pulsing && !_ctrl.isAnimating) {
      _ctrl.repeat(reverse: true);
    } else if (!widget.pulsing && _ctrl.isAnimating) {
      _ctrl.stop();
      _ctrl.value = 0;
    }
  }

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return AnimatedBuilder(
      animation: _ctrl,
      builder: (_, __) => Container(
        width: 7,
        height: 7,
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          color: widget.color.withValues(
              alpha: widget.pulsing ? 0.45 + _ctrl.value * 0.55 : 1),
          boxShadow: [
            BoxShadow(
              color: widget.color.withValues(alpha: 0.55),
              blurRadius: 6,
            ),
          ],
        ),
      ),
    );
  }
}

/// Section heading with an aurora tick, title and optional trailing widget.
class SectionHeader extends StatelessWidget {
  final String title;
  final String? subtitle;
  final Widget? trailing;

  const SectionHeader({
    super.key,
    required this.title,
    this.subtitle,
    this.trailing,
  });

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Container(
          width: 4,
          height: subtitle == null ? 20 : 34,
          margin: const EdgeInsets.only(top: 2),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(MlzRadii.chip),
            gradient: LinearGradient(
              begin: Alignment.topCenter,
              end: Alignment.bottomCenter,
              colors: c.auroraGradient,
            ),
          ),
        ),
        const SizedBox(width: 10),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                title,
                style: TextStyle(
                  color: c.textPrimary,
                  fontSize: 15.5,
                  fontWeight: FontWeight.w900,
                  height: 1.35,
                ),
              ),
              if (subtitle != null) ...[
                const SizedBox(height: 2),
                Text(
                  subtitle!,
                  style: TextStyle(
                      color: c.textMuted, fontSize: 11.5, height: 1.55),
                ),
              ],
            ],
          ),
        ),
        if (trailing != null) trailing!,
      ],
    );
  }
}

/// Shared bottom-sheet frame: glass sheet, grab handle, title and subtitle.
class AuroraSheet extends StatelessWidget {
  final String title;
  final String? subtitle;
  final Widget child;
  final Widget? trailing;

  const AuroraSheet({
    super.key,
    required this.title,
    this.subtitle,
    required this.child,
    this.trailing,
  });

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    return Directionality(
      textDirection: TextDirection.rtl,
      child: Container(
        decoration: BoxDecoration(
          borderRadius: const BorderRadius.vertical(
            top: Radius.circular(MlzRadii.sheet),
          ),
          border: Border.all(color: c.borderHairline),
          gradient: LinearGradient(
            begin: Alignment.topCenter,
            end: Alignment.bottomCenter,
            colors: [
              Color.alphaBlend(
                  c.brandPrimary.withValues(alpha: c.isDark ? 0.10 : 0.06),
                  c.canvas),
              c.canvas,
            ],
          ),
        ),
        child: SafeArea(
          top: false,
          child: Padding(
            padding: const EdgeInsets.fromLTRB(18, 10, 18, 20),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Center(
                  child: Container(
                    width: 44,
                    height: 5,
                    decoration: BoxDecoration(
                      borderRadius: BorderRadius.circular(MlzRadii.chip),
                      gradient: LinearGradient(colors: c.auroraGradient),
                    ),
                  ),
                ),
                const SizedBox(height: 16),
                Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            title,
                            style: TextStyle(
                              color: c.textPrimary,
                              fontSize: 17,
                              fontWeight: FontWeight.w900,
                              height: 1.35,
                            ),
                          ),
                          if (subtitle != null) ...[
                            const SizedBox(height: 3),
                            Text(
                              subtitle!,
                              style: TextStyle(
                                color: c.textMuted,
                                fontSize: 11.5,
                                height: 1.6,
                              ),
                            ),
                          ],
                        ],
                      ),
                    ),
                    if (trailing != null) trailing!,
                  ],
                ),
                const SizedBox(height: 14),
                Flexible(child: child),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// Circular glass icon button (theme toggle, back, close).
class GlassIconButton extends StatelessWidget {
  final IconData icon;
  final VoidCallback? onPressed;
  final String? tooltip;

  const GlassIconButton({
    super.key,
    required this.icon,
    required this.onPressed,
    this.tooltip,
  });

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    final button = Material(
      color: Colors.transparent,
      shape: const CircleBorder(),
      child: InkWell(
        onTap: onPressed,
        customBorder: const CircleBorder(),
        child: Ink(
          width: 42,
          height: 42,
          decoration: BoxDecoration(
            shape: BoxShape.circle,
            color: c.glassCard,
            border: Border.all(color: c.borderHairline),
          ),
          child: Icon(icon, size: 19, color: c.textPrimary),
        ),
      ),
    );
    return tooltip == null ? button : Tooltip(message: tooltip!, child: button);
  }
}

/// Brand mark: aurora tile with the shield logo.
class BrandMark extends StatelessWidget {
  final double size;
  const BrandMark({super.key, this.size = 38});

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    return Container(
      width: size,
      height: size,
      padding: EdgeInsets.all(size * 0.16),
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(size * 0.34),
        gradient: LinearGradient(
          begin: Alignment.topRight,
          end: Alignment.bottomLeft,
          colors: [
            c.auroraTeal.withValues(alpha: 0.9),
            c.brandPrimary,
            c.brandSecondary,
          ],
        ),
        boxShadow: [
          BoxShadow(
            color: c.brandPrimary.withValues(alpha: 0.40),
            blurRadius: 16,
            offset: const Offset(0, 5),
          ),
        ],
      ),
      child:
          Image.asset('assets/icon/logo_shield.png', semanticLabel: 'MLZ VPN'),
    );
  }
}

/// Gradient arc ring used by the diagnostics health score.
class AuroraRing extends StatelessWidget {
  final double value; // 0..1
  final Color color;
  final double size;
  final double stroke;
  final Widget child;

  const AuroraRing({
    super.key,
    required this.value,
    required this.color,
    required this.child,
    this.size = 128,
    this.stroke = 10,
  });

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    return TweenAnimationBuilder<double>(
      tween: Tween(begin: 0, end: value.clamp(0, 1)),
      duration: const Duration(milliseconds: 950),
      curve: Curves.easeOutCubic,
      builder: (_, v, __) => SizedBox(
        width: size,
        height: size,
        child: Stack(
          alignment: Alignment.center,
          children: [
            CustomPaint(
              size: Size.square(size),
              painter: _RingPainter(
                value: v,
                color: color,
                track: c.borderHairline,
                stroke: stroke,
                glow: color.withValues(alpha: c.isDark ? 0.45 : 0.30),
              ),
            ),
            child,
          ],
        ),
      ),
    );
  }
}

class _RingPainter extends CustomPainter {
  final double value;
  final Color color;
  final Color track;
  final Color glow;
  final double stroke;

  const _RingPainter({
    required this.value,
    required this.color,
    required this.track,
    required this.glow,
    required this.stroke,
  });

  @override
  void paint(Canvas canvas, Size size) {
    final rect = Offset.zero & size;
    final inset = stroke / 2 + 2;
    final arcRect = rect.deflate(inset);
    final trackPaint = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = stroke
      ..strokeCap = StrokeCap.round
      ..color = track;
    canvas.drawArc(arcRect, 0, math.pi * 2, false, trackPaint);
    if (value <= 0) return;
    final sweep = math.pi * 2 * value;
    final glowPaint = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = stroke + 6
      ..strokeCap = StrokeCap.round
      ..color = glow
      ..maskFilter = const MaskFilter.blur(BlurStyle.normal, 9);
    canvas.drawArc(arcRect, -math.pi / 2, sweep, false, glowPaint);
    final arcPaint = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = stroke
      ..strokeCap = StrokeCap.round
      ..shader = SweepGradient(
        startAngle: -math.pi / 2,
        endAngle: -math.pi / 2 + sweep,
        colors: [color.withValues(alpha: 0.55), color],
      ).createShader(rect);
    canvas.drawArc(arcRect, -math.pi / 2, sweep, false, arcPaint);
  }

  @override
  bool shouldRepaint(_RingPainter old) =>
      old.value != value || old.color != color || old.track != track;
}
