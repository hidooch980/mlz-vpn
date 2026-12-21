import 'package:local_auth/local_auth.dart';
import 'package:material_ui/material_ui.dart';

import '../theme/mlz_theme.dart';

/// Optional biometric / device-credential gate shown before the shell when
/// the app lock is enabled.
class BiometricLockGate extends StatelessWidget {
  final VoidCallback onUnlocked;

  const BiometricLockGate({super.key, required this.onUnlocked});

  Future<void> _authenticate(BuildContext context) async {
    final auth = LocalAuthentication();
    try {
      final ok = await auth.authenticate(
        localizedReason: 'برای ورود به MLZ VPN احراز هویت کنید',
        options:
            const AuthenticationOptions(biometricOnly: false, stickyAuth: true),
      );
      if (ok) {
        onUnlocked();
      }
    } catch (_) {
      onUnlocked();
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
                              color: c.brandPrimary.withValues(alpha: 0.40)),
                          boxShadow: [
                            BoxShadow(
                              color: c.brandPrimary.withValues(alpha: 0.28),
                              blurRadius: 28,
                              offset: const Offset(0, 8),
                            ),
                          ],
                        ),
                        child: Icon(Icons.fingerprint_rounded,
                            size: 46, color: c.brandPrimary),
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
                            color: c.textMuted, fontSize: 12.5, height: 1.7),
                      ),
                      const SizedBox(height: 22),
                      SizedBox(
                        width: double.infinity,
                        child: FilledButton.icon(
                          onPressed: () => _authenticate(context),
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
