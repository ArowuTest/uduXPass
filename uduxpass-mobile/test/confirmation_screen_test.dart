import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:uduxpass_mobile/api/api_client.dart';
import 'package:uduxpass_mobile/api/models.dart';
import 'package:uduxpass_mobile/auth/auth_controller.dart';
import 'package:uduxpass_mobile/features/checkout/confirmation_screen.dart';

class _ReceiptApi extends Fake implements ApiClient {
  bool fails = false;
  bool complete = true;
  bool unresolved = false;
  bool pending = false;
  bool personal = false;
  int walletCalls = 0;

  @override
  Future<Order> order(String id) async {
    if (fails) throw Exception('offline');
    return Order.fromJson({
      'order': {'id': id, 'status': pending ? 'pending' : 'paid'},
      'venue_country': 'NG',
      'event_date': '2030-06-01T23:30:00Z',
      'doors_open': '2030-06-01T21:30:00Z',
      'issuance': {'quantity': 2, 'complete': complete},
      'order_lines': [
        {'quantity': 2},
      ],
      'tickets': [
        if (personal) {'id': 'self'},
      ],
      'payment_recovery': [
        if (unresolved) {'resolution_required': true},
      ],
    });
  }

  @override
  Future<List<Ticket>> orderTickets(String orderId) async {
    walletCalls++;
    if (fails) throw Exception('offline');
    return [
      if (personal)
        const Ticket(
          id: 'self',
          serial: 'MY-1',
          status: 'active',
          qrCodeData: 'test-qr',
        ),
    ];
  }
}

Future<void> _openReceipt(WidgetTester tester, _ReceiptApi api) async {
  await tester.pumpWidget(
    ProviderScope(
      overrides: [apiProvider.overrideWithValue(api)],
      child: const MaterialApp(
        home: ConfirmationScreen(
          orderId: '7a4f4b57-ea89-4f78-a739-8d233894a701',
        ),
      ),
    ),
  );
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('all tickets are with attendees, no personal wallet lookup', (
    tester,
  ) async {
    final api = _ReceiptApi();
    await _openReceipt(tester, api);
    expect(find.text('Booking confirmed'), findsOneWidget);
    expect(find.textContaining('assigned to other attendees'), findsOneWidget);
    expect(find.text('2 Jun 2030, 00:30 WAT'), findsOneWidget);
    expect(find.text('Doors open 1 Jun 2030, 22:30 WAT'), findsOneWidget);
    expect(find.text('Share Ticket'), findsNothing);
    expect(api.walletCalls, 0);
  });
  testWidgets('mixed purchase shows only the personal ticket', (tester) async {
    final api = _ReceiptApi()..personal = true;
    await _openReceipt(tester, api);
    expect(find.text('MY-1'), findsOneWidget);
    expect(find.textContaining('assigned to other attendees'), findsOneWidget);
    expect(find.text('2 Jun 2030, 00:30 WAT'), findsOneWidget);
    expect(find.text('Doors open 1 Jun 2030, 22:30 WAT'), findsOneWidget);
    expect(api.walletCalls, 1);
  });
  testWidgets('a failed lookup can retry without a new payment', (
    tester,
  ) async {
    final api = _ReceiptApi()..fails = true;
    await _openReceipt(tester, api);
    expect(find.text('Booking confirmed'), findsNothing);
    expect(find.textContaining('Payment confirmed'), findsNothing);
    api.fails = false;
    await tester.tap(find.text('Retry confirmation'));
    await tester.pumpAndSettle();
    expect(find.text('Booking confirmed'), findsOneWidget);
  });
  for (final reason in ['pending', 'unresolved', 'partial']) {
    testWidgets('no confirmation or ticket preview for $reason orders', (
      tester,
    ) async {
      final api = _ReceiptApi()
        ..personal = true
        ..pending = reason == 'pending'
        ..unresolved = reason == 'unresolved'
        ..complete = reason != 'partial';
      await _openReceipt(tester, api);
      expect(find.text('Retry confirmation'), findsOneWidget);
      expect(find.text('MY-1'), findsNothing);
      expect(api.walletCalls, 0);
    });
  }
}
