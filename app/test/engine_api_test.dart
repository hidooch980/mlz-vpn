import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:mlz_vpn/services/engine_errors.dart';
import 'package:mlz_vpn/services/engine_http_client.dart';

void main() {
  late HttpServer server;
  late EngineHttpClient client;
  late Future<void> Function(HttpRequest) handler;
  var hits = 0;

  setUp(() async {
    hits = 0;
    server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    server.listen((req) async {
      hits++;
      await handler(req);
    });
    client = EngineHttpClient(port: server.port, token: 't0k');
  });

  tearDown(() async {
    client.close();
    await server.close(force: true);
  });

  Future<void> reply(HttpRequest req, int status, String body,
      {String type = 'application/json; charset=utf-8'}) async {
    req.response.statusCode = status;
    req.response.headers.set('content-type', type);
    req.response.write(body);
    await req.response.close();
  }

  test('sends the bearer token and decodes JSON', () async {
    handler = (req) => reply(
        req, 200, jsonEncode({'auth': req.headers.value('authorization')}));
    final res = await client.request('GET', '/v1/status');
    expect(res['auth'], 'Bearer t0k');
  });

  test('structured engine errors keep their Persian message and code',
      () async {
    handler = (req) => reply(
        req,
        502,
        jsonEncode({
          'error': 'no candidate nodes',
          'code': 'upstream_failed',
          'message_fa': 'هیچ سروری پیدا نشد',
          'status': {'state': 'error'}
        }));
    await expectLater(
      client.request('POST', '/v1/connect', body: {}),
      throwsA(isA<EngineApiException>()
          .having((e) => e.code, 'code', 'upstream_failed')
          .having((e) => e.messageFA, 'messageFA', 'هیچ سروری پیدا نشد')
          .having((e) => e.status?['state'], 'status', 'error')),
    );
  });

  // Regression: a plain-text error body made jsonDecode throw a
  // FormatException, so the user saw "FormatException: Unexpected character".
  test('plain-text errors become a Persian EngineApiException', () async {
    handler = (req) => reply(req, 401, 'unauthorized\n', type: 'text/plain');
    await expectLater(
      client.request('POST', '/v1/disconnect'),
      throwsA(isA<EngineApiException>()
          .having((e) => e.statusCode, 'status', 401)
          .having((e) => e.messageFA, 'fa', contains('هسته'))),
    );
  });

  test('a 409 from connect is an abort, not a failure', () async {
    handler =
        (req) => reply(req, 409, jsonEncode({'error': 'connect aborted'}));
    await expectLater(
      client.request('POST', '/v1/connect', body: {}),
      throwsA(isA<EngineApiException>()
          .having((e) => e.isAborted, 'aborted', true)),
    );
  });

  // Regression: only the TCP connect was bounded, so a hung engine froze the
  // UI forever.
  test('requests have an overall deadline', () async {
    handler = (req) async {
      await Future<void>.delayed(const Duration(seconds: 2));
      await reply(req, 200, '{}');
    };
    await expectLater(
      client.request('POST', '/v1/test-ip',
          timeout: const Duration(milliseconds: 200)),
      throwsA(isA<EngineApiException>()
          .having((e) => e.code, 'code', EngineApiException.codeTimeout)),
    );
  });

  test('a stopped engine reports engine_unreachable in Persian', () async {
    final port = server.port;
    await server.close(force: true);
    final dead = EngineHttpClient(port: port, token: 'x');
    addTearDown(dead.close);
    await expectLater(
      dead.request('GET', '/v1/status'),
      throwsA(isA<EngineApiException>()
          .having((e) => e.code, 'code', EngineApiException.codeUnreachable)
          .having((e) => e.messageFA, 'fa', isNotEmpty)),
    );
    // Rebind so tearDown can close something.
    server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
  });

  test('idempotent GETs are retried once on a transient failure', () async {
    handler = (req) => hits == 1
        ? reply(req, 503, jsonEncode({'error': 'busy', 'code': 'unavailable'}))
        : reply(req, 200, jsonEncode({'state': 'connected'}));
    final res = await client.request('GET', '/v1/status');
    expect(res['state'], 'connected');
    expect(hits, 2);
  });

  test('POSTs are never retried', () async {
    handler = (req) =>
        reply(req, 503, jsonEncode({'error': 'busy', 'code': 'unavailable'}));
    await expectLater(client.request('POST', '/v1/connect', body: {}),
        throwsA(isA<EngineApiException>()));
    expect(hits, 1);
  });

  test('decodeEngineJson never throws', () {
    expect(decodeEngineJson(''), isEmpty);
    expect(decodeEngineJson('[1,2]')['error'], isNotNull);
    expect(decodeEngineJson('<html>')['error'], '<html>');
    expect(decodeEngineJson('{"a":1}')['a'], 1);
  });

  test('old engines that send only a Persian error string still work', () {
    final e = EngineApiException.fromBody({'error': 'سرور پاسخ نداد'});
    expect(e.messageFA, 'سرور پاسخ نداد');
    final en = EngineApiException.fromBody({'error': 'engine not initialized'});
    expect(en.messageFA, isNot(contains('engine')));
  });
}
