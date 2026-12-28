import 'dart:convert';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:uduxpass_mobile/api/api_client.dart';
import 'package:uduxpass_mobile/api/models.dart';

class ReservationAdapter implements HttpClientAdapter {
  final List<RequestOptions> requests = [];
  bool loseResponse = true;
  String? conflict;

  @override
  Future<ResponseBody> fetch(RequestOptions options,
      Stream<Uint8List>? requestStream, Future<void>? cancelFuture) async {
    requests.add(options);
    if (conflict != null) {
      return ResponseBody.fromString(jsonEncode({'code': conflict, 'message': 'Conflict'}),
          409, headers: {Headers.contentTypeHeader: [Headers.jsonContentType]});
    }
    if (loseResponse) {
      throw DioException(requestOptions: options, type: DioExceptionType.receiveTimeout);
    }
    return ResponseBody.fromString(jsonEncode({
      'data': {'order': {'id': 'existing-order', 'event_id': 'event-1',
        'status': 'pending', 'total_amount': 1000}}
    }), 201, headers: {Headers.contentTypeHeader: [Headers.jsonContentType]});
  }

  @override
  void close({bool force = false}) {}
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  const lines = [OrderLine(tierId: 'tier-1', quantity: 1,
      beneficiaries: [TicketBeneficiary.self()])];

  const prices = {'tier-1': 100025};

  test('only a definitive price rejection allows fresh consent and a new key', () async {
    FlutterSecureStorage.setMockInitialValues({});
    final adapter = ReservationAdapter()..conflict = 'PRICE_CHANGED';
    final api = ApiClient(adapter: adapter);
    Future<Order> submit(int minor) => api.createOrder('event-1', lines,
        userId: 'buyer-1', unitPricesMinor: {'tier-1': minor});
    await expectLater(submit(100025),
        throwsA(isA<ApiException>().having((e) => e.priceChanged, 'changed', true)));
    adapter.conflict = 'UNKNOWN';
    await expectLater(submit(120050), throwsA(isA<ApiException>()));
    await expectLater(submit(120050),
        throwsA(isA<ApiException>().having((e) => e.code, 'code', 'RESERVATION_RECOVERY_REQUIRED')));
    expect(adapter.requests, hasLength(2));
    expect(adapter.requests.last.headers['Idempotency-Key'],
        isNot(adapter.requests.first.headers['Idempotency-Key']));
    expect(adapter.requests.last.data['expected_prices'], {
      'currency': 'NGN', 'unit_prices_minor': {'tier-1': 120050},
    });
  });

  test('wallet initiation binds the displayed amount in kobo', () async {
    FlutterSecureStorage.setMockInitialValues({});
    final adapter = ReservationAdapter()..conflict = 'payment_offer_changed';
    final api = ApiClient(adapter: adapter);
    await expectLater(api.initiatePayment(orderId: 'order', method: 'momo',
        phone: '2348098765432', amountMinor: 109397), throwsA(isA<ApiException>()));
    expect(adapter.requests.single.data['expected_payment'],
        {'currency': 'NGN', 'amount_minor': 109397});
  });

  test('lost acknowledgement survives client recreation and reuses exact request', () async {
    FlutterSecureStorage.setMockInitialValues({});
    final first = ReservationAdapter();
    final api = ApiClient(adapter: first);
    await expectLater(api.createOrder('event-1', lines, userId: 'buyer-1', unitPricesMinor: prices),
        throwsA(isA<ApiException>()));
    expect(first.requests, hasLength(1));
    final second = ReservationAdapter()..loseResponse = false;
    final restarted = ApiClient(adapter: second);
    await expectLater(restarted.createOrder('event-1', lines, userId: 'buyer-1', unitPricesMinor: prices),
        throwsA(isA<ApiException>().having((e) => e.code, 'code', 'RESERVATION_RECOVERY_REQUIRED')));
    expect(second.requests, isEmpty);
    await expectLater(restarted.recoverReservation('buyer-2'), throwsA(isA<ApiException>()));
    expect(second.requests, isEmpty);
    final recovered = await restarted.recoverReservation('buyer-1');
    expect(recovered.id, 'existing-order');
    expect(second.requests.single.headers['Idempotency-Key'],
        first.requests.single.headers['Idempotency-Key']);
    expect(second.requests.single.data, first.requests.single.data);
    await expectLater(restarted.recoverReservation('buyer-1'), throwsA(isA<ApiException>()));
    expect(second.requests, hasLength(1));
  });
}
