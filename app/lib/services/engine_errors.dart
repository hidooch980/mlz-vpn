import 'dart:async';
import 'dart:convert';
import 'dart:io';

/// A failure reported by (or while reaching) the Go engine.
///
/// [messageFA] is always user-facing Persian text; [code] is the engine's
/// stable error code (see engine/pkg/ipc/api.go) or a client-side one such as
/// [EngineApiException.codeUnreachable].
class EngineApiException implements Exception {
  static const codeUnreachable = 'engine_unreachable';
  static const codeTimeout = 'timeout';
  static const codeAborted = 'aborted';
  static const codeBadResponse = 'bad_response';
  static const codeNotInitialized = 'not_initialized';

  final String code;
  final String messageFA;
  final String? detail;
  final int? statusCode;

  /// Engine status snapshot attached to some failures (for example /v1/connect).
  final Map<String, dynamic>? status;

  const EngineApiException({
    required this.code,
    required this.messageFA,
    this.detail,
    this.statusCode,
    this.status,
  });

  bool get isAborted => code == codeAborted;

  /// True when retrying the same request may succeed.
  bool get isTransient =>
      code == codeUnreachable || code == codeTimeout || code == 'unavailable';

  @override
  String toString() => messageFA;

  static const _fallbackFA = {
    codeUnreachable:
        'ارتباط با هستهٔ برنامه برقرار نشد؛ برنامه را ببندید و دوباره باز کنید.',
    codeTimeout: 'هسته در زمان مورد انتظار پاسخ نداد؛ دوباره تلاش کنید.',
    codeAborted: 'اتصال لغو شد.',
    codeBadResponse: 'پاسخ نامعتبر از هسته دریافت شد؛ دوباره تلاش کنید.',
    codeNotInitialized:
        'هسته هنوز راه‌اندازی نشده است؛ ابتدا اتصال را برقرار کنید.',
    'unauthorized':
        'نشست برنامه با هسته منقضی شده است؛ برنامه را دوباره باز کنید.',
    'connect_in_progress':
        'اتصال دیگری در حال انجام است؛ صبر کنید تا تمام شود یا آن را قطع کنید.',
    'connect_timeout':
        'زمان اتصال به پایان رسید؛ سرور سالمی در مهلت مقرر پیدا نشد. دوباره تلاش کنید.',
  };

  static bool _isPersian(String s) => RegExp(r'[\u0600-\u06FF]').hasMatch(s);

  /// Builds an exception from an engine error body of the shape
  /// `{"error": "...", "code": "...", "message_fa": "..."}`. Older engines
  /// sent only `error`, sometimes already in Persian.
  factory EngineApiException.fromBody(Map<String, dynamic> body,
      {int? statusCode}) {
    final error = body['error'];
    final detail = error is String ? error.trim() : error?.toString();
    var code = (body['code'] as String?)?.trim() ?? '';
    if (code.isEmpty) {
      code = statusCode == 409 ? codeAborted : 'engine_error';
    }
    var fa = (body['message_fa'] as String?)?.trim() ?? '';
    final status = body['status'];
    final statusMap = status is Map<String, dynamic> ? status : null;
    if (fa.isEmpty) {
      final snapFa = (statusMap?['error_message_fa'] as String?)?.trim() ?? '';
      if (snapFa.isNotEmpty) {
        fa = snapFa;
      } else if (detail != null && _isPersian(detail)) {
        fa = detail;
      } else {
        fa = _fallbackFA[code] ?? 'عملیات هسته ناموفق بود؛ دوباره تلاش کنید.';
      }
    }
    return EngineApiException(
      code: code,
      messageFA: fa,
      detail: detail,
      statusCode: statusCode,
      status: statusMap,
    );
  }

  factory EngineApiException.of(String code, {String? detail}) =>
      EngineApiException(
        code: code,
        messageFA: _fallbackFA[code] ?? 'عملیات هسته ناموفق بود.',
        detail: detail,
      );

  /// Maps transport-level failures (socket, timeout, malformed JSON) to a
  /// Persian [EngineApiException]; anything else is returned unchanged.
  static Object wrap(Object error) {
    if (error is EngineApiException) return error;
    if (error is TimeoutException) {
      return EngineApiException.of(codeTimeout, detail: error.toString());
    }
    if (error is SocketException || error is HttpException) {
      return EngineApiException.of(codeUnreachable, detail: error.toString());
    }
    if (error is FormatException) {
      return EngineApiException.of(codeBadResponse, detail: error.message);
    }
    return error;
  }
}

/// Decodes an engine reply tolerantly: an empty body is `{}`, a non-object or
/// non-JSON body becomes `{"error": <text>}` so callers never crash on it.
Map<String, dynamic> decodeEngineJson(String text) {
  final trimmed = text.trim();
  if (trimmed.isEmpty) return <String, dynamic>{};
  try {
    final decoded = jsonDecode(trimmed);
    if (decoded is Map<String, dynamic>) return decoded;
    return {
      'error':
          'unexpected reply: ${trimmed.length > 120 ? trimmed.substring(0, 120) : trimmed}'
    };
  } on FormatException {
    return {
      'error': trimmed.length > 200 ? trimmed.substring(0, 200) : trimmed
    };
  }
}
