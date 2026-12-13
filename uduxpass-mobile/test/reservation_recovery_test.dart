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

  @override
  Future<ResponseBody> fetch(RequestOptions options,
      Stream<Uint8List>? requestStream, Future<void>? cancelFuture) async {
    requests.add(options);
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

  test('lost acknowledgement survives client recreation and reuses exact request', () async {
    FlutterSecureStorage.setMockInitialValues({});
    final first = ReservationAdapter();
    final api = ApiClient(adapter: first);
    await expectLater(api.createOrder('event-1', lines, userId: 'buyer-1'),
        throwsA(isA<ApiException>()));
    expect(first.requests, hasLength(1));
    final second = ReservationAdapter()..loseResponse = false;
    final restarted = ApiClient(adapter: second);
    await expectLater(restarted.createOrder('event-1', lines, userId: 'buyer-1'),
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
