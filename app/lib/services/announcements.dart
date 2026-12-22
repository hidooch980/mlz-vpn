import 'dart:convert';
import 'dart:io';

import '../models/wave240.dart';

/// Public announcements file in the MLZ VPN repo. Read-only, no
/// account, no identifier sent beyond a plain HTTPS GET.
const String kAnnouncementsUrl =
    'https://raw.githubusercontent.com/hidooch980/mlz-vpn/main/announcements.json';

/// Fetches fresh announcements. Returns null on ANY failure (offline,
/// filtered, non-200, malformed body) so the caller keeps the bundled
/// list and labels it honestly instead of inventing news.
Future<List<Announcement>?> fetchRemoteAnnouncements({
  String url = kAnnouncementsUrl,
  Duration timeout = const Duration(seconds: 8),
}) async {
  final client = HttpClient()
    ..connectionTimeout = const Duration(seconds: 5)
    ..idleTimeout = const Duration(seconds: 5)
    ..userAgent = 'MLZ-VPN announcements';
  try {
    final request = await client.getUrl(Uri.parse(url)).timeout(timeout);
    request.headers.set(HttpHeaders.acceptHeader, 'application/json');
    final response = await request.close().timeout(timeout);
    if (response.statusCode != HttpStatus.ok) {
      await response.drain<void>().timeout(timeout);
      return null;
    }
    final bytes = <int>[];
    await for (final chunk in response.timeout(timeout)) {
      bytes.addAll(chunk);
      if (bytes.length > 65536) return null;
    }
    return parseAnnouncements(utf8.decode(bytes));
  } catch (_) {
    return null;
  } finally {
    client.close(force: true);
  }
}
