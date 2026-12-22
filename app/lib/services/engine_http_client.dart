import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'engine_errors.dart';

/// Token-authenticated JSON client for the engine's loopback IPC API.
///
/// Every request has an overall deadline (the old client only bounded the TCP
/// connect, so a stuck engine froze the UI forever), idempotent GETs are
/// retried once on transient failures, and every failure surfaces as an
/// [EngineApiException] with Persian text.
class EngineHttpClient {
  final int port;
  final String token;
  final HttpClient _client;

  EngineHttpClient({required this.port, required this.token})
      : _client = HttpClient()
          ..connectionTimeout = const Duration(seconds: 3)
          ..idleTimeout = const Duration(seconds: 15);

  /// Per-route deadlines; they stay slightly above the engine's own route
  /// timeouts so the engine's precise error wins the race.
  static const Map<String, Duration> routeTimeouts = {
    '/v1/health': Duration(seconds: 6),
    '/v1/status': Duration(seconds: 6),
    '/v1/connect': Duration(minutes: 3, seconds: 10),
    '/v1/disconnect': Duration(seconds: 35),
    '/v1/test-ip': Duration(seconds: 35),
    '/v1/diagnostics': Duration(minutes: 2, seconds: 10),
    // Wave 2.2.0: the tunnel speed test may take ~40 s end to end.
    '/v1/speedtest': Duration(seconds: 90),
    // Wave 2.4.0 anonymous mode / leak check / kill-switch self-test.
    '/v1/anonymous': Duration(seconds: 20),
    '/v1/leak-check': Duration(seconds: 60),
    '/v1/killswitch/selftest': Duration(seconds: 45),
    '/v1/diagnostics/heal': Duration(minutes: 3, seconds: 10),
    '/v1/download-update': Duration(minutes: 5),
    '/v1/shutdown': Duration(seconds: 5),
  };

  static const Duration defaultTimeout = Duration(seconds: 65);

  Future<Map<String, dynamic>> request(String method, String path,
      {Map<String, dynamic>? body, Duration? timeout}) async {
    final deadline = timeout ?? routeTimeouts[path] ?? defaultTimeout;
    final attempts = method == 'GET' ? 2 : 1;
    Object? lastError;
    for (var i = 0; i < attempts; i++) {
      try {
        return await _once(method, path, body).timeout(deadline);
      } catch (e) {
        final wrapped = EngineApiException.wrap(e);
        lastError = wrapped;
        final retry = wrapped is EngineApiException &&
            wrapped.isTransient &&
            i + 1 < attempts;
        if (!retry) break;
        await Future<void>.delayed(const Duration(milliseconds: 250));
      }
    }
    throw lastError!;
  }

  Future<Map<String, dynamic>> _once(
      String method, String path, Map<String, dynamic>? body) async {
    final uri = Uri.http('127.0.0.1:$port', path);
    final req = await _client.openUrl(method, uri);
    req.headers.set(HttpHeaders.authorizationHeader, 'Bearer $token');
    req.headers.set(HttpHeaders.acceptHeader, 'application/json');
    if (body != null) {
      final bytes = utf8.encode(jsonEncode(body));
      req.headers.contentType = ContentType.json;
      req.contentLength = bytes.length;
      req.add(bytes);
    }
    final resp = await req.close();
    final text = await utf8.decodeStream(resp);
    final decoded = decodeEngineJson(text);
    if (resp.statusCode >= 400) {
      throw EngineApiException.fromBody(decoded, statusCode: resp.statusCode);
    }
    if (decoded.length == 1 &&
        decoded['error'] is String &&
        !text.trimLeft().startsWith('{')) {
      throw EngineApiException.of(EngineApiException.codeBadResponse,
          detail: decoded['error'] as String);
    }
    return decoded;
  }

  void close() => _client.close(force: true);
}
