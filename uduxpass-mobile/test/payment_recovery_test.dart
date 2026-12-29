import 'package:flutter_test/flutter_test.dart';
import 'package:uduxpass_mobile/api/models.dart';

void main() {
  test('unresolved captured funds are not retryable terminal failure', () {
    final v = PaymentVerify.fromJson({
      'status': 'failed', 'order_status': 'pending',
      'resolution_required': true,
    });
    expect(v.resolutionRequired, isTrue);
    expect(v.isTerminalFailure, isFalse);
    expect(v.isPaid, isFalse);
  });

  test('buyer order recovery is parsed from the outer response', () {
    final order = Order.fromJson({
      'order': {'id': 'order', 'status': 'expired', 'currency': 'NGN'},
      'payment_recovery': [
        {'payment_id': 'payment', 'status': 'pending', 'overdue': true},
      ],
    });
    expect(order.paymentRecovery.single.id, 'payment');
    expect(order.paymentRecovery.single.overdue, isTrue);
    expect(order.paymentRecovery.single.resolutionRequired, isFalse);
  });
}
