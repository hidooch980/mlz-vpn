/// Pure logic for wave 1.1.0 auto-connect, kept platform-free so it is unit
/// tested on any host. The platform effects (Windows Run registry key,
/// Android BootReceiver) live in the bridges / Kotlin.
library;

/// Command-line flag the Windows startup entry launches the app with, so a
/// manual launch never auto-connects by surprise.
const String kAutostartFlag = '--autostart';

bool launchedFromAutostart(List<String> args) => args.contains(kAutostartFlag);

/// The HKCU Run value for auto-connect on sign-in. The executable path is
/// always quoted (install paths contain spaces).
String windowsRunCommand(String exePath) => '"$exePath" $kAutostartFlag';

/// Registry location of the per-user startup entry.
const String kWindowsRunKey =
    r'HKCU\Software\Microsoft\Windows\CurrentVersion\Run';
const String kWindowsRunValueName = 'MLZVPN';

/// Whether this launch should connect by itself: only when the user enabled
/// auto-connect on boot (default off) and this launch came from the startup
/// entry. Android boot does not go through here; the BootReceiver applies
/// the same rule natively.
bool shouldAutoConnectOnLaunch({
  required bool settingEnabled,
  required bool fromAutostart,
  required bool alreadyConnectedOrConnecting,
}) {
  return settingEnabled && fromAutostart && !alreadyConnectedOrConnecting;
}
