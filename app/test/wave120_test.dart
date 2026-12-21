import 'package:flutter_test/flutter_test.dart';
import 'package:mlz_vpn/models/vpn_models.dart';
import 'package:mlz_vpn/state/vpn_controller.dart';

void main() {
  group('wave 1.2.0 protocol profiles', () {
    test('four ready profiles exist with stable wire values', () {
      final byWire = {for (final m in EngineModeOption.values) m.wireValue: m};
      expect(byWire['profile_speed']?.titleFA, 'پروفایل سرعت');
      expect(byWire['profile_gaming']?.titleFA, 'پروفایل بازی');
      expect(byWire['profile_antifilter']?.titleFA, 'پروفایل ضدفیلتر شدید');
      expect(byWire['profile_emergency']?.titleFA, 'پروفایل اضطراری');
      for (final wire in [
        'profile_speed',
        'profile_gaming',
        'profile_antifilter',
        'profile_emergency',
      ]) {
        expect(byWire[wire]?.group, EngineModeGroup.profiles);
        expect(byWire[wire]?.supportedOnAndroid, isTrue,
            reason: 'profiles run on the sing-box dataplane');
      }
    });

    test('picker groups profiles right after recommended', () {
      final groups = EngineModeOption.grouped().map((e) => e.key).toList();
      expect(groups.first, EngineModeGroup.recommended);
      expect(groups[1], EngineModeGroup.profiles);
      final profileModes = EngineModeOption.grouped()
          .firstWhere((e) => e.key == EngineModeGroup.profiles)
          .value;
      // Wave 1.3.0 added streaming + banking to the same group.
      expect(profileModes.length, 6);
    });

    test('adapter-ready modes are labelled honestly', () {
      final modern = EngineModeOption.values
          .firstWhere((m) => m.wireValue == 'sidecar_modern');
      expect(modern.subtitleFA, contains('نیازمند سرور/باینری'));
      final emergency = EngineModeOption.values
          .firstWhere((m) => m.wireValue == 'sidecar_emergency');
      expect(emergency.subtitleFA, contains('WebTunnel'));
    });

    test('protocol status snapshot parsing is honest', () {
      expect(
        protocolStatusFromSnapshot({
          'protocol_status_fa':
              'ByeDPI در این بسته نیست (نیازمند باینری ciadpi)؛ اتصال بدون آن برقرار می‌شود.',
        }),
        contains('نیازمند باینری'),
      );
      expect(
        protocolStatusFromSnapshot(
            {'multipath': true, 'secondary_node_name': 'NL-B'}),
        contains('چندمسیره'),
      );
      expect(protocolStatusFromSnapshot({'state': 'connected'}), isNull);
    });
  });
}
