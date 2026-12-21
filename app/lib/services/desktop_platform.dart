import 'dart:io';

/// Wave 2.0.0 desktop platform helpers (Windows / Linux / macOS).
///
/// Pure builders live here so they are unit-tested on any host; the side
/// effects (spawning the engine, writing autostart entries) stay in the
/// bridge and tray service. Nothing here claims a platform was exercised
/// on real hardware: macOS in particular is build-verified in CI only.
enum DesktopPlatform { windows, linux, macos, other }

DesktopPlatform currentDesktopPlatform() {
  if (Platform.isWindows) return DesktopPlatform.windows;
  if (Platform.isLinux) return DesktopPlatform.linux;
  if (Platform.isMacOS) return DesktopPlatform.macos;
  return DesktopPlatform.other;
}

bool isDesktopPlatform(DesktopPlatform p) => p != DesktopPlatform.other;

/// Engine binary name bundled next to the app executable.
String engineExecutableName(DesktopPlatform p) =>
    p == DesktopPlatform.windows ? 'mlz-engine.exe' : 'mlz-engine';

/// Persian label for the connection-method section per desktop OS.
String desktopConnectionMethodTitleFA(DesktopPlatform p) => switch (p) {
      DesktopPlatform.windows => 'روش اتصال در ویندوز',
      DesktopPlatform.linux => 'روش اتصال در لینوکس',
      DesktopPlatform.macos => 'روش اتصال در macOS',
      DesktopPlatform.other => 'روش اتصال',
    };

/// TUN needs administrator rights on every desktop OS. The elevation
/// mechanism differs; proxy mode never elevates.
String tunElevationHintFA(DesktopPlatform p) => switch (p) {
      DesktopPlatform.windows => 'TUN (ادمین)',
      DesktopPlatform.linux => 'TUN (pkexec)',
      DesktopPlatform.macos => 'TUN (ادمین)',
      DesktopPlatform.other => 'TUN',
    };

String _shellQuote(String value) => "'${value.replaceAll("'", "'\\''")}'";

/// Linux TUN elevation: pkexec shows the polkit password dialog and runs
/// the engine as root. Returns null when pkexec is unavailable so the
/// caller can fail closed with an honest message instead of silently
/// running unprivileged (which would not capture traffic).
List<String>? linuxTunCommand({
  required String enginePath,
  required List<String> engineArgs,
  required bool pkexecAvailable,
}) {
  if (!pkexecAvailable) return null;
  return ['pkexec', enginePath, ...engineArgs];
}

/// macOS TUN elevation via osascript's administrator prompt. The engine
/// command is shell-quoted; the IPC token travels in the argument list
/// exactly as on Windows (loopback-only, short-lived process).
String macosTunScript({
  required String enginePath,
  required List<String> engineArgs,
}) {
  final cmd = [enginePath, ...engineArgs].map(_shellQuote).join(' ');
  final escaped = cmd.replaceAll('\\', '\\\\').replaceAll('"', '\\"');
  return 'do shell script "$escaped" with administrator privileges';
}

/// XDG autostart entry for Linux (~/.config/autostart/mlz-vpn.desktop).
String linuxAutostartDesktopEntry(String exePath) => '''
[Desktop Entry]
Type=Application
Name=MLZ VPN
Comment=MLZ VPN auto-connect on sign-in
Exec="$exePath" --autostart
Terminal=false
X-GNOME-Autostart-enabled=true
''';

String _xmlEscape(String value) => value
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;');

/// LaunchAgent plist for macOS
/// (~/Library/LaunchAgents/com.mlzvpn.app.autostart.plist).
String macosAutostartPlist(String exePath) => '''
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>com.mlzvpn.app.autostart</string>
	<key>ProgramArguments</key>
	<array>
		<string>${_xmlEscape(exePath)}</string>
		<string>--autostart</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
</dict>
</plist>
''';

/// Candidate tray icon paths relative to the app executable directory.
/// Windows keeps the bundled .ico; Linux/macOS use the PNG asset that
/// Flutter bundles under data/flutter_assets (Linux) or the app bundle
/// Resources (macOS). The tray service uses the first that exists and
/// degrades silently when none does (headless CI).
List<String> trayIconCandidates(DesktopPlatform p) => switch (p) {
      DesktopPlatform.windows => const [
          'data/flutter_assets/assets/icon/logo_shield.png',
        ],
      DesktopPlatform.linux => const [
          'data/flutter_assets/assets/icon/logo_shield.png',
        ],
      DesktopPlatform.macos => const [
          '../Frameworks/App.framework/Resources/flutter_assets/assets/icon/logo_shield.png',
          'data/flutter_assets/assets/icon/logo_shield.png',
        ],
      DesktopPlatform.other => const [],
    };
