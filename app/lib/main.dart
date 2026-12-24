import 'dart:async';
import 'dart:io';
import 'package:cupertino_ui/cupertino_ui.dart';
import 'package:flutter_localizations/flutter_localizations.dart'
    show GlobalWidgetsLocalizations;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:window_manager/window_manager.dart';

import 'screens/main_shell.dart';
import 'services/auto_connect.dart';
import 'services/windows_tray_service.dart';
import 'state/vpn_controller.dart';
import 'theme/mlz_theme.dart';

Future<void> main(List<String> args) async {
  WidgetsFlutterBinding.ensureInitialized();
  final container = ProviderContainer();

  if (Platform.isWindows || Platform.isLinux || Platform.isMacOS) {
    // window_manager 0.7 native API (wave 2.0.0): same Aurora desktop
    // window on Windows, Linux and macOS.
    try {
      final window = WindowManager.instance.getCurrent();
      if (window != null) {
        window.title = 'MLZ VPN';
        window.minimumSize = const Size(760, 560).toNative();
        window.setSize(const Size(920, 640).toNative(), false);
        window.center();
        window.show();
        window.focus();
      }
    } catch (_) {
      // Headless/CI desktop: the Flutter window still opens with defaults.
    }

    final tray = DesktopTrayService(
      onToggleConnect: () =>
          container.read(vpnControllerProvider.notifier).toggleConnection(),
      onAppExitCleanup: () async {
        container.dispose();
      },
    );
    await tray.init();
  }

  // Launched from the desktop startup entry (Windows Run / XDG autostart / LaunchAgent): connect by itself only when
  // the user enabled auto-connect on boot (checked in the controller).
  if (launchedFromAutostart(args)) {
    unawaited(
        container.read(vpnControllerProvider.notifier).handleAutostartLaunch());
  }

  runApp(
    UncontrolledProviderScope(
      container: container,
      child: const MlzVpnApp(),
    ),
  );
}

class MlzVpnApp extends ConsumerStatefulWidget {
  const MlzVpnApp({super.key});

  @override
  ConsumerState<MlzVpnApp> createState() => _MlzVpnAppState();
}

class _MlzVpnAppState extends ConsumerState<MlzVpnApp>
    with WidgetsBindingObserver {
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    // Wave 2.5.0: on resume, reconcile with the engine's real state.
    // While the app was backgrounded the service may have connected,
    // failed (persisted error), or been killed; the UI must not keep
    // showing the stale pre-background state.
    if (state == AppLifecycleState.resumed && Platform.isAndroid) {
      ref.read(vpnControllerProvider.notifier).syncStatusFromEngine();
    }
  }

  @override
  Widget build(BuildContext context) {
    final themeMode =
        ref.watch(vpnControllerProvider.select((s) => s.themeMode));
    final language = ref.watch(vpnControllerProvider.select((s) => s.language));
    final liteMode = ref.watch(vpnControllerProvider.select((s) => s.liteMode));

    return MaterialApp(
      title: 'MLZ VPN',
      debugShowCheckedModeBanner: false,
      // Wave 1.3.0: fa/en/bal; competitor-gap wave adds ar/tr/ru/ur.
      // Balochi has no framework delegate, so system widgets stay
      // fa-IR while app strings/direction follow the chosen language.
      locale: language.frameworkLocale,
      supportedLocales: const [
        Locale('fa', 'IR'),
        Locale('en', 'US'),
        Locale('ar'),
        Locale('tr'),
        Locale('ru'),
        Locale('ur'),
      ],
      localizationsDelegates: const [
        GlobalMaterialLocalizations.delegate,
        GlobalWidgetsLocalizations.delegate,
        GlobalCupertinoLocalizations.delegate,
      ],
      themeMode: themeMode,
      theme: MlzTheme.light(),
      darkTheme: MlzTheme.dark(),
      builder: (context, child) {
        // Wave 2.4.0 lite mode: disableAnimations also switches the
        // Aurora backdrop and glass blur to their cheap forms.
        final media = MediaQuery.of(context);
        return MediaQuery(
          data: media.copyWith(
              disableAnimations: liteMode || media.disableAnimations),
          child: Directionality(
            textDirection: language.direction,
            child: child ?? const SizedBox.shrink(),
          ),
        );
      },
      home: const MainShell(),
    );
  }
}
