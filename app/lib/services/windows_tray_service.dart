import 'dart:io';
import 'package:tray_manager/tray_manager.dart';
import 'package:window_manager/window_manager.dart';

import 'desktop_platform.dart';

/// Manages the desktop system tray menu (Windows / Linux / macOS, wave
/// 2.0.0) and graceful window close cleanup so elevated TUN processes
/// never stay orphaned when the user exits MLZ VPN.
///
/// Uses tray_manager 0.9's native API (the 0.2.x `trayManager` singleton
/// is gone). On Linux the tray is a StatusNotifierItem and needs a panel
/// that hosts it (KDE, Ubuntu's AppIndicator; vanilla GNOME needs the
/// extension) — without one, init degrades silently and the window keeps
/// working normally, but close-to-tray is disabled so the user is never
/// left with a hidden window and no way back.
class DesktopTrayService {
  final Future<void> Function() onToggleConnect;
  final Future<void> Function() onAppExitCleanup;

  TrayIcon? _trayIcon;
  Menu? _menu;
  bool _trayReady = false;

  DesktopTrayService({
    required this.onToggleConnect,
    required this.onAppExitCleanup,
  });

  Future<void> init() async {
    if (!isDesktopPlatform(currentDesktopPlatform())) return;
    try {
      final trayIcon = TrayIcon.create();
      if (trayIcon == null) return;
      _trayIcon = trayIcon;

      final exeDir = File(Platform.resolvedExecutable).parent.path;
      for (final rel in trayIconCandidates(currentDesktopPlatform())) {
        final iconFile = File('$exeDir/$rel');
        if (iconFile.existsSync()) {
          trayIcon.icon = Image.fromFile(iconFile.path);
          break;
        }
      }
      trayIcon.setTooltip('MLZ VPN');
      trayIcon.addListener((event) {
        if (event is TrayIconClickedEvent ||
            event is TrayIconDoubleClickedEvent) {
          _showWindow();
        }
      });

      final menu = Menu.create();
      if (menu != null) {
        _menu = menu;
        menu.addItem(_item('باز کردن MLZ VPN', _showWindow));
        menu.addItem(_item('اتصال / قطع سریع', () => onToggleConnect()));
        menu.addSeparator();
        menu.addItem(_item('خروج کامل', _shutdownAndExit));
        trayIcon.setContextMenu(menu);
        // Right-click opens the menu; on Linux the panel needs an
        // automatic trigger to display the exported menu at all.
        trayIcon.setContextMenuTrigger(ContextMenuTrigger.rightClicked);
      }
      _trayReady = trayIcon.setVisible(true);

      if (_trayReady) {
        // Close-to-tray: cancel the close request and hide instead;
        // full exit stays in the tray menu.
        WindowManager.instance.getCurrent()?.addListener((event) {
          if (event is WindowCloseRequestedEvent) {
            event.request.cancel();
            WindowManager.instance.getCurrent()?.hide();
          }
        });
      }
    } catch (_) {
      // Headless tests or environments without a tray host skip silently;
      // the window close button then keeps its normal behaviour.
      _trayReady = false;
    }
  }

  MenuItem? _item(String label, void Function() onClick) {
    final item = MenuItem.createWithLabelAndType(label, MenuItemType.normal);
    item?.addListener((event) {
      if (event is MenuItemClickedEvent) onClick();
    });
    return item;
  }

  void _showWindow() {
    final window = WindowManager.instance.getCurrent();
    window?.show();
    window?.focus();
  }

  Future<void> _shutdownAndExit() async {
    try {
      await onAppExitCleanup();
    } finally {
      _trayIcon?.setVisible(false);
      _trayIcon?.dispose();
      _menu?.dispose();
      WindowManager.instance.getCurrent()?.close();
      exit(0);
    }
  }
}

/// Historical name kept for existing callers/tests.
typedef WindowsTrayService = DesktopTrayService;
