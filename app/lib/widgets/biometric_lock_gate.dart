import 'package:local_auth/local_auth.dart';
import 'package:material_ui/material_ui.dart';

import '../theme/mlz_theme.dart';

/// Optional biometric / device-credential gate shown before the shell when
/// the app lock is enabled.
class BiometricLockGate extends StatefulWidget {
  final VoidCallback onUnlocked;

  const BiometricLockGate({super.key, required this.onUnlocked});

  @override
  State<BiometricLockGate> createState() => _BiometricLockGateState();
}

class _BiometricLockGateState extends State<BiometricLockGate> {
  bool _busy = false;
  String? _error;

  Future<void> _authenticate() async {
    if (_busy) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    final auth = LocalAuthentication();
    try {
      final ok = await auth.authenticate(
        localizedReason: 'برای ورود به MLZ VPN احراز هویت کنید',
        biometricOnly: false,
        persistAcrossBackgrounding: true,
      );
      // Fail closed (wave 2.8.0): only a successful authentication
      // unlocks; errors keep the gate closed with a Persian message.
      if (ok) {
        widget.onUnlocked();
      } else if (mounted) {
        setState(() => _error = 'احراز هویت انجام نشد؛ دوباره تلاش کنید');
      }
    } catch (_) {
      if (mounted) {
        setState(
          () => _error = 'احراز هویت ممکن نشد؛ قفل دستگاه را بررسی کنید',
        );
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.mlz;
    return Scaffold(
      backgroundColor: c.canvas,
      body: AuroraBackground(
        child: SafeArea(
          child: Center(
            child: SingleChildScrollView(
              padding: const EdgeInsets.all(24),
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 400),
                child: SpatialGlassCard(
                  padding: const EdgeInsets.fromLTRB(26, 30, 26, 26),
                  borderRadius: 32,
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      const BrandMark(size: 52),
                      if (_error != null) ...[
                        const SizedBox(height: 14),
                        Text(
                          _error!,
                          textAlign: TextAlign.center,
                          style: TextStyle(
                            color: c.error,
                            fontSize: 12.5,
                            height: 1.7,
                          ),
                        ),
                      ],
                      const SizedBox(height: 22),
                      Container(
                        width: 92,
                        height: 92,
                        decoration: BoxDecoration(
                          shape: BoxShape.circle,
                          gradient: LinearGradient(
                            begin: Alignment.topRight,
                            end: Alignment.bottomLeft,
                            colors: [
                              c.auroraTeal.withValues(alpha: 0.30),
                              c.brandPrimary.withValues(alpha: 0.18),
                              c.auroraViolet.withValues(alpha: 0.26),
                            ],
                          ),
                          border: Border.all(
                            color: c.brandPrimary.withValues(alpha: 0.40),
                          ),
                          boxShadow: [
                            BoxShadow(
                              color: c.brandPrimary.withValues(alpha: 0.28),
                              blurRadius: 28,
                              offset: const Offset(0, 8),
                            ),
                          ],
                        ),
                        child: Icon(
                          Icons.fingerprint_rounded,
                          size: 46,
                          color: c.brandPrimary,
                        ),
                      ),
                      const SizedBox(height: 20),
                      Text(
                        'MLZ VPN قفل شده است',
                        textAlign: TextAlign.center,
                        style: TextStyle(
                          color: c.textPrimary,
                          fontSize: 19,
                          fontWeight: FontWeight.w900,
                        ),
                      ),
                      const SizedBox(height: 7),
                      Text(
                        'برای مشاهده و مدیریت اتصال اثرانگشت یا رمز را تایید کنید',
                        textAlign: TextAlign.center,
                        style: TextStyle(
                          color: c.textMuted,
                          fontSize: 12.5,
                          height: 1.7,
                        ),
                      ),
                      if (_error != null) ...[
                        const SizedBox(height: 14),
                        Text(
                          _error!,
                          textAlign: TextAlign.center,
                          style: TextStyle(
                            color: c.error,
                            fontSize: 12.5,
                            height: 1.7,
                          ),
                        ),
                      ],
                      const SizedBox(height: 22),
                      SizedBox(
                        width: double.infinity,
                        child: FilledButton.icon(
                          onPressed: _busy ? null : _authenticate,
                          icon: const Icon(Icons.lock_open_rounded, size: 18),
                          label: const Text('باز کردن قفل'),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}
