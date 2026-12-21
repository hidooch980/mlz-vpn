import 'package:flutter_test/flutter_test.dart';
import 'package:mlz_vpn/l10n/app_strings.dart';
import 'package:mlz_vpn/models/vpn_models.dart';
import 'package:mlz_vpn/services/desktop_platform.dart';

/// Wave 2.0.0: desktop platform helpers + dedicated-server labels.
void main() {
  group('desktop platform', () {
    test('engine executable name per OS', () {
      expect(engineExecutableName(DesktopPlatform.windows), 'mlz-engine.exe');
      expect(engineExecutableName(DesktopPlatform.linux), 'mlz-engine');
      expect(engineExecutableName(DesktopPlatform.macos), 'mlz-engine');
    });

    test('connection method titles keep the Windows Persian text', () {
      expect(desktopConnectionMethodTitleFA(DesktopPlatform.windows),
          'روش اتصال در ویندوز');
      expect(desktopConnectionMethodTitleFA(DesktopPlatform.linux),
          'روش اتصال در لینوکس');
      expect(tunElevationHintFA(DesktopPlatform.windows), 'TUN (ادمین)');
      expect(tunElevationHintFA(DesktopPlatform.linux), 'TUN (pkexec)');
    });

    test('linux TUN fails closed without pkexec', () {
      expect(
        linuxTunCommand(
            enginePath: '/opt/mlz/mlz-engine',
            engineArgs: const ['--mode=tun'],
            pkexecAvailable: false),
        isNull,
      );
      expect(
        linuxTunCommand(
            enginePath: '/opt/mlz/mlz-engine',
            engineArgs: const ['--mode=tun', '--ipc-port=47890'],
            pkexecAvailable: true),
        ['pkexec', '/opt/mlz/mlz-engine', '--mode=tun', '--ipc-port=47890'],
      );
    });

    test('macOS TUN script quotes paths with spaces', () {
      final script = macosTunScript(
        enginePath: '/Applications/MLZ VPN.app/Contents/MacOS/mlz-engine',
        engineArgs: const ['--mode=tun'],
      );
      expect(script, contains('with administrator privileges'));
      expect(script,
          contains("'/Applications/MLZ VPN.app/Contents/MacOS/mlz-engine'"));
    });

    test('autostart entries carry the --autostart flag', () {
      final desktop = linuxAutostartDesktopEntry('/opt/mlz/mlz_vpn');
      expect(desktop, contains('[Desktop Entry]'));
      expect(desktop, contains('Exec="/opt/mlz/mlz_vpn" --autostart'));
      final plist = macosAutostartPlist('/Applications/mlz_vpn.app/mlz_vpn');
      expect(plist, contains('com.mlzvpn.app.autostart'));
      expect(plist, contains('<string>--autostart</string>'));
      // XML escaping: a path with & must not break the plist.
      expect(macosAutostartPlist('/a&b/mlz_vpn'), contains('/a&amp;b/'));
    });
  });

  group('dedicated MLZ servers', () {
    test('country summary parses dedicated counts and labels them', () {
      final row = CountryChoice.fromSummary({
        'code': 'DE',
        'name_fa': 'آلمان',
        'flag': '🇩🇪',
        'server_count': 5,
        'healthy_count': 4,
        'dedicated_count': 2,
        'dedicated_healthy_count': 1,
      });
      expect(row.dedicatedCount, 2);
      expect(row.dedicatedHealthyCount, 1);
      expect(row.detailFA, contains('اختصاصی MLZ'));
      expect(row.healthDetailFA(), contains('اختصاصی MLZ: 1 از 2 سالم'));
    });

    test('no dedicated servers means no dedicated label (honest zero)', () {
      final row = CountryChoice.fromSummary({
        'code': 'DE',
        'name_fa': 'آلمان',
        'flag': '🇩🇪',
        'server_count': 3,
        'healthy_count': 3,
      });
      expect(row.dedicatedCount, 0);
      expect(row.detailFA, isNot(contains('اختصاصی')));
      expect(row.healthDetailFA(), isNot(contains('اختصاصی')));
    });

    test('dedicated label exists in fa/en', () {
      expect(
          const AppStrings(AppLanguage.fa).dedicatedLabel, 'سرور اختصاصی MLZ');
      expect(const AppStrings(AppLanguage.en).dedicatedLabel,
          'MLZ dedicated server');
    });
  });
}
