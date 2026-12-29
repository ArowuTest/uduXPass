import 'dart:async';
import 'dart:convert';
import 'dart:math';

import 'package:dio/dio.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import '../config.dart';
import 'models.dart';

/// Error surfaced to the UI: the backend's human-readable `error` string plus
/// its optional machine `code` (e.g. QUEUE_REQUIRED).
class ApiException implements Exception {
  ApiException(this.message, {this.code, this.statusCode});
  final String message;
  final String? code;
  final int? statusCode;
  bool get priceChanged => statusCode == 409 && code == 'PRICE_CHANGED';
  @override
  String toString() => message;
}

/// HTTP client for the uduXPass backend.
///
/// Owns the token lifecycle, mirroring the web app's security posture:
///  - access token lives in memory only (15-min TTL);
///  - refresh token lives in platform secure storage (Keystore/Keychain);
///  - a 401 triggers ONE single-flight refresh (`POST /v1/auth/refresh` with
///    the token in the JSON body — supported by the backend) and a retry;
///  - refresh failure clears the session and notifies [onSessionExpired].
class ApiClient {
  ApiClient({FlutterSecureStorage? storage, HttpClientAdapter? adapter})
      : _storage = storage ?? const FlutterSecureStorage() {
    _dio = Dio(BaseOptions(
      baseUrl: AppConfig.apiBaseUrl,
      connectTimeout: const Duration(seconds: 20),
      receiveTimeout: const Duration(seconds: 30),
      headers: {'Accept': 'application/json'},
      // We translate error bodies ourselves; don't throw on non-2xx here.
      validateStatus: (s) => s != null && s < 500,
    ));
    if (adapter != null) _dio.httpClientAdapter = adapter;
    _dio.interceptors.add(InterceptorsWrapper(onRequest: (options, handler) {
      final expected = options.extra['reservationSessionGeneration'];
      if (expected != null && expected != _sessionGeneration) {
        handler.reject(DioException(requestOptions: options,
            error: 'Session changed before reservation submission'));
        return;
      }
      final t = _accessToken;
      if (t != null && t.isNotEmpty) {
        options.headers['Authorization'] = 'Bearer $t';
      }
      handler.next(options);
    }));
  }

  static const _kRefreshKey = 'uduxpass_refresh_token';

  late final Dio _dio;
  final FlutterSecureStorage _storage;

  String? _accessToken;
  int _sessionGeneration = 0;
  bool _reservationBusy = false;
  Completer<bool>? _refreshing; // single-flight refresh guard

  /// Set by the auth layer; called when a refresh attempt fails and the user
  /// must sign in again.
  void Function()? onSessionExpired;

  bool get hasAccessToken => _accessToken != null && _accessToken!.isNotEmpty;

  // ── Session plumbing ──────────────────────────────────────────────────

  Future<void> storeSession(AuthSession s) async {
    _sessionGeneration++;
    _queueTokens.clear();
    _accessToken = s.accessToken;
    if (s.refreshToken.isNotEmpty) {
      await _storage.write(key: _kRefreshKey, value: s.refreshToken);
    }
  }

  Future<void> clearSession() async {
    _sessionGeneration++;
    _queueTokens.clear();
    _accessToken = null;
    await _storage.delete(key: _kRefreshKey);
  }

  /// Attempts to mint a fresh access token from the stored refresh token.
  /// Returns true when a new access token is in place.
  Future<bool> refreshSession() async {
    // Single-flight: concurrent 401s share one refresh call.
    final inFlight = _refreshing;
    if (inFlight != null) return inFlight.future;
    final completer = Completer<bool>();
    _refreshing = completer;
    try {
      final refresh = await _storage.read(key: _kRefreshKey);
      if (refresh == null || refresh.isEmpty) {
        completer.complete(false);
        return false;
      }
      final res = await _dio.post('/v1/auth/refresh',
          data: {'refresh_token': refresh},
          options: Options(headers: {'Authorization': null}));
      if (res.statusCode == 200) {
        final data = _envelope(res);
        final access = data['access_token'] as String?;
        final newRefresh = data['refresh_token'] as String?;
        if (access != null && access.isNotEmpty) {
          _accessToken = access;
          if (newRefresh != null && newRefresh.isNotEmpty) {
            await _storage.write(key: _kRefreshKey, value: newRefresh);
          }
          completer.complete(true);
          return true;
        }
      }
      await clearSession();
      onSessionExpired?.call();
      completer.complete(false);
      return false;
    } catch (_) {
      // Network failure during refresh: don't wipe the stored refresh token —
      // the next attempt may succeed. Just report failure for this request.
      completer.complete(false);
      return false;
    } finally {
      _refreshing = null;
    }
  }

  // ── Request core ──────────────────────────────────────────────────────

  /// Unwraps the backend envelope: `{success, data}` on success. On error the
  /// body is `{error, code?}` — translated into an [ApiException].
  Map<String, dynamic> _envelope(Response res) {
    final body = res.data;
    if (body is Map<String, dynamic>) {
      if (res.statusCode != null && res.statusCode! >= 400) {
        // Most handlers use {"error": "..."}; a few (e.g. order-cancel
        // ownership/status checks) use {"message": "..."} instead — read
        // both, matching the web client's errMsg fallback.
        throw ApiException(
          (body['error'] as String?) ??
              (body['message'] as String?) ??
              'Request failed (${res.statusCode})',
          code: body['code'] as String?,
          statusCode: res.statusCode,
        );
      }
      final data = body['data'];
      if (data is Map<String, dynamic>) return data;
      if (data is List) return {'_list': data};
      return body; // some endpoints respond flat
    }
    if (res.statusCode != null && res.statusCode! >= 400) {
      throw ApiException('Request failed (${res.statusCode})',
          statusCode: res.statusCode);
    }
    return const {};
  }

  Future<Map<String, dynamic>> _request(
    String method,
    String path, {
    Map<String, dynamic>? query,
    Object? body,
    Map<String, dynamic>? headers,
    bool auth = true,
    bool retried = false,
    int? expectedSessionGeneration,
  }) async {
    if (expectedSessionGeneration != null &&
        expectedSessionGeneration != _sessionGeneration) {
      throw ApiException('Your session changed. Sign in again to recover your reservation.');
    }
    Response res;
    try {
      res = await _dio.request(
        path,
        queryParameters: query,
        data: body,
        options: Options(method: method, headers: headers,
            extra: {'reservationSessionGeneration': ?expectedSessionGeneration}),
      );
    } on DioException catch (e) {
      throw ApiException(
        e.type == DioExceptionType.connectionTimeout ||
                e.type == DioExceptionType.receiveTimeout
            ? 'Connection timed out — check your network and try again.'
            : 'Network error — check your connection and try again.',
      );
    }

    if (expectedSessionGeneration != null &&
        expectedSessionGeneration != _sessionGeneration) {
      throw ApiException('Your session changed. Sign in again to recover your reservation.');
    }
    if (res.statusCode == 401 && auth && !retried) {
      final ok = await refreshSession();
      if (ok) {
        return _request(method, path,
            query: query, body: body, headers: headers, auth: auth, retried: true,
            expectedSessionGeneration: expectedSessionGeneration);
      }
    }
    return _envelope(res);
  }

  // ── Waiting room entry token ─────────────────────────────────────────
  // Kept per-event in memory (mirrors the web's sessionStorage) and attached
  // as X-Queue-Token on order creation so the backend's checkout gate accepts
  // a buyer who was admitted through the queue.
  final Map<String, String> _queueTokens = {};

  void setQueueToken(String eventId, String? token) {
    if (token != null && token.isNotEmpty) _queueTokens[eventId] = token;
  }

  List<dynamic> _asList(Map<String, dynamic> data, List<String> keys) {
    if (data['_list'] is List) return data['_list'] as List;
    for (final k in keys) {
      if (data[k] is List) return data[k] as List;
    }
    return const [];
  }

  // ── Auth ──────────────────────────────────────────────────────────────

  Future<AuthSession> loginEmail(String email, String password) async {
    final d = await _request('POST', '/v1/auth/email/login',
        body: {'email': email, 'password': password}, auth: false);
    final s = AuthSession.fromJson(d);
    await storeSession(s);
    return s;
  }

  Future<AuthSession> registerEmail({
    required String email,
    required String password,
    required String firstName,
    required String lastName,
  }) async {
    final d = await _request('POST', '/v1/auth/email/register',
        body: {
          'email': email,
          'password': password,
          'first_name': firstName,
          'last_name': lastName,
        },
        auth: false);
    final s = AuthSession.fromJson(d);
    await storeSession(s);
    return s;
  }

  /// Signs in with a Google ID token (from google_sign_in). Mirrors the web's
  /// authApi.google(credential) → POST /v1/auth/google.
  Future<AuthSession> loginGoogle(String idToken) async {
    final d = await _request('POST', '/v1/auth/google',
        body: {'credential': idToken}, auth: false);
    final s = AuthSession.fromJson(d);
    await storeSession(s);
    return s;
  }

  Future<void> phoneInitiate(String phone) async {
    await _request('POST', '/v1/auth/phone/initiate',
        body: {'phone': phone}, auth: false);
  }

  Future<AuthSession> phoneVerify(String phone, String otp) async {
    final d = await _request('POST', '/v1/auth/phone/verify',
        body: {'phone': phone, 'otp': otp}, auth: false);
    final s = AuthSession.fromJson(d);
    await storeSession(s);
    return s;
  }

  Future<void> logout() async {
    try {
      await _request('POST', '/v1/auth/logout');
    } catch (_) {
      // Best-effort server-side revoke; local clear is what matters.
    }
    await clearSession();
  }

  Future<UserProfile> profile() async =>
      UserProfile.fromJson(await _request('GET', '/v1/user/profile'));

  /// Name-only update — email/phone go through the OTP-verified flows above.
  /// The response echoes back a partial shape (no email_verified/phone_verified),
  /// so callers should follow up with [profile] (or [AuthController.reloadProfile])
  /// for the canonical, fully-populated profile.
  Future<void> updateProfile(
      {required String firstName, required String lastName}) async {
    await _request('PUT', '/v1/user/profile',
        body: {'first_name': firstName, 'last_name': lastName});
  }

  // ── Catalog ───────────────────────────────────────────────────────────

  Future<List<Event>> events({
    String? search,
    String? city,
    bool completed = false,
  }) async {
    final d = await _request('GET', '/v1/events',
        query: {
          'status': 'on_sale,published',
          'limit': 100,
          if (search != null && search.isNotEmpty) 'search': search,
          if (city != null && city.isNotEmpty && city != 'All') 'city': city,
          if (completed) 'when': 'completed',
        },
        auth: false);
    return _asList(d, ['events'])
        .whereType<Map<String, dynamic>>()
        .map(Event.fromJson)
        .toList();
  }

  Future<Event> event(String idOrSlug) async =>
      Event.fromJson(await _request('GET', '/v1/events/$idOrSlug', auth: false));

  Future<List<TicketTier>> tiers(String eventId) async {
    final d =
        await _request('GET', '/v1/events/$eventId/tiers', auth: false);
    return _asList(d, ['tiers', 'ticket_tiers'])
        .whereType<Map<String, dynamic>>()
        .map(TicketTier.fromJson)
        .toList();
  }

  Future<List<Category>> categories() async {
    final d = await _request('GET', '/v1/categories', auth: false);
    return _asList(d, ['categories'])
        .whereType<Map<String, dynamic>>()
        .map(Category.fromJson)
        .toList();
  }

  // ── Orders & payments ─────────────────────────────────────────────────

  // Persist the exact request before network I/O. A process death or lost
  // response must never silently generate a new key for the same attempt.
  String _reservationStorageKey(String userId) => 'uduxpass_reservation_v1_$userId';

  Future<Order> createOrder(String eventId, List<OrderLine> lines,
      {required String userId, required Map<String, int> unitPricesMinor}) async {
    if (_reservationBusy) throw ApiException('A reservation is already being checked.');
    _reservationBusy = true;
    final generation = _sessionGeneration;
    final storageKey = _reservationStorageKey(userId);
    try {
      if (await _storage.read(key: storageKey) != null) {
        throw ApiException('Recover your previous reservation before creating another.',
            code: 'RESERVATION_RECOVERY_REQUIRED');
      }
      final random = Random.secure();
      final key = List.generate(32, (_) => random.nextInt(256).toRadixString(16).padLeft(2, '0')).join();
      final body = <String, dynamic>{
        'event_id': eventId,
        'expected_prices': {
          'currency': AppConfig.currencyCode,
          'unit_prices_minor': Map<String, int>.of(unitPricesMinor),
        },
        'order_lines': lines.map((l) => l.toJson()).toList(),
      };
      if (generation != _sessionGeneration) throw ApiException('Your session changed.');
      await _storage.write(key: storageKey, value: jsonEncode({'key': key, 'body': body}));
      try {
        return await _submitReservation(userId, key, body, generation);
      } on ApiException catch (e) {
        // A first attempt with a definitive validation/admission rejection
        // did not reserve inventory. Keep ambiguous outcomes for recovery.
        if (generation == _sessionGeneration &&
            (e.priceChanged || [400, 403, 422].contains(e.statusCode) ||
             (e.statusCode == 409 && e.message == "Insufficient inventory"))) {
          await _storage.delete(key: storageKey);
        }
        rethrow;
      }
    } finally {
      _reservationBusy = false;
    }
  }

  Future<Order> recoverReservation(String userId) async {
    if (_reservationBusy) throw ApiException('A reservation is already being checked.');
    _reservationBusy = true;
    final generation = _sessionGeneration;
    try {
      final raw = await _storage.read(key: _reservationStorageKey(userId));
      if (raw == null) throw ApiException('There is no unfinished reservation on this device.');
      final saved = jsonDecode(raw) as Map<String, dynamic>;
      final key = saved['key'] as String;
      final body = saved['body'] as Map<String, dynamic>;
      // Explicit user action only. Same original payload, same key.
      return await _submitReservation(userId, key, body, generation);
    } finally {
      _reservationBusy = false;
    }
  }

  Future<Order> _submitReservation(String userId, String key,
      Map<String, dynamic> body, int generation) async {
    final eventId = body['event_id'] as String;
    final queueToken = _queueTokens[eventId];
    final d = await _request('POST', '/v1/orders',
        body: body,
        headers: {
          'Idempotency-Key': key,
          'X-Queue-Token': ?queueToken,
        },
        expectedSessionGeneration: generation);
    final order = Order.fromJson(d['order'] is Map<String, dynamic>
        ? d['order'] as Map<String, dynamic>
        : d);
    if (order.id.isEmpty || order.eventId != eventId || order.status.isEmpty) {
      throw ApiException('Unable to verify the reservation response. Recover the original request.');
    }
    // The server owns the order now; it remains accessible in My Orders.
    await _storage.delete(key: _reservationStorageKey(userId));
    return order;
  }

  Future<Order> order(String id) async =>
      Order.fromJson(await _request('GET', '/v1/orders/$id'));

  Future<PaymentInit> initiatePayment({
    required String orderId,
    required int amountMinor,
    required String method, // 'paystack' | 'momo'
    String? phone,
  }) async {
    final d = await _request('POST', '/v1/payments/initiate', body: {
      'order_id': orderId,
      'expected_payment': {'currency': AppConfig.currencyCode, 'amount_minor': amountMinor},
      'payment_method': method,
      if (phone != null && phone.isNotEmpty)
        'customer_info': {'phone': phone},
    });
    return PaymentInit.fromJson(d);
  }

  Future<PaymentVerify> verifyPayment(String idOrReference) async =>
      PaymentVerify.fromJson(
          await _request('GET', '/v1/payments/$idOrReference/verify'));

  /// Advisory only — the discount is re-verified and applied authoritatively
  /// server-side at payment-initiate time regardless of what this reports.
  Future<(bool eligible, double discountPercent)> checkMomoEligibility(
      String eventId, String phone) async {
    final d = await _request('POST', '/v1/payments/momo/eligibility', body: {
      'event_id': eventId,
      'phone': phone,
    });
    final percent = d['discount_percent'];
    final discountPercent = percent is num
        ? percent.toDouble()
        : double.tryParse('$percent') ?? 0.0;
    return (d['eligible'] == true, discountPercent);
  }

  /// Lists the buyer's orders (GET /v1/user/orders — envelope key "orders").
  /// Note: /v1/orders only has POST (create) and GET /:id — there is no bare
  /// list route there; the list lives under /v1/user/orders.
  Future<List<Order>> myOrders({int limit = 20, int offset = 0}) async {
    final d = await _request('GET', '/v1/user/orders',
        query: {'limit': limit, 'offset': offset});
    return _asList(d, ['orders'])
        .whereType<Map<String, dynamic>>()
        .map(Order.fromJson)
        .toList();
  }

  /// Cancels a pending (unpaid) order. [reason] is optional.
  Future<void> cancelOrder(String orderId, {String? reason}) async {
    await _request('POST', '/v1/orders/$orderId/cancel',
        body: {if (reason != null && reason.isNotEmpty) 'reason': reason});
  }

  // ── Waiting room ──────────────────────────────────────────────────────

  Future<QueueStatus> queueStatus(String eventId) async =>
      QueueStatus.fromJson(await _request('GET', '/v1/queue/$eventId/status'));

  Future<QueueStatus> joinQueue(String eventId) async =>
      QueueStatus.fromJson(await _request('POST', '/v1/queue/$eventId/join'));

  // ── Profile: OTP-verified email/phone change ─────────────────────────

  Future<void> requestEmailChange(String email) async {
    await _request('POST', '/v1/user/profile/email/request',
        body: {'email': email});
  }

  Future<void> confirmEmailChange(String email, String otp) async {
    await _request('POST', '/v1/user/profile/email/confirm',
        body: {'email': email, 'otp': otp});
  }

  Future<void> requestPhoneChange(String phone) async {
    await _request('POST', '/v1/user/profile/phone/request',
        body: {'phone': phone});
  }

  Future<void> confirmPhoneChange(String phone, String otp) async {
    await _request('POST', '/v1/user/profile/phone/confirm',
        body: {'phone': phone, 'otp': otp});
  }

  // ── Tickets ───────────────────────────────────────────────────────────

  // GET /v1/user/tickets and GET /v1/orders/:id/tickets both envelope their
  // list under "items" (data: {items: [...], total: N}), not "tickets".
  Future<List<Ticket>> myTickets() async {
    final d = await _request('GET', '/v1/user/tickets');
    return _asList(d, ['items'])
        .whereType<Map<String, dynamic>>()
        .map(Ticket.fromJson)
        .toList();
  }

  Future<Ticket> ticket(String id) async =>
      Ticket.fromJson(await _request('GET', '/v1/user/tickets/$id'));

  Future<List<Ticket>> orderTickets(String orderId) async {
    final d = await _request('GET', '/v1/orders/$orderId/tickets');
    return _asList(d, ['items'])
        .whereType<Map<String, dynamic>>()
        .map(Ticket.fromJson)
        .toList();
  }
}
