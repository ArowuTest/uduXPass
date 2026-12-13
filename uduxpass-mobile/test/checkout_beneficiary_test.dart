import 'package:flutter_test/flutter_test.dart';
import 'package:uduxpass_mobile/api/models.dart';

void main() {
  test('serializes every ticket recipient explicitly', () {
    const line = OrderLine(tierId: 'tier', quantity: 2, beneficiaries: [
      TicketBeneficiary.self(),
      TicketBeneficiary.other(' Guest@Example.test '),
    ]);
    expect(line.toJson(), {
      'ticket_tier_id': 'tier', 'quantity': 2,
      'beneficiaries': [{'self': true}, {'email': 'guest@example.test'}],
    });
  });
  test('rejects missing recipient declarations', () {
    const line = OrderLine(tierId: 'tier', quantity: 2,
      beneficiaries: [TicketBeneficiary.self()]);
    expect(line.toJson, throwsArgumentError);
  });
  test('rejects empty or malformed other attendee email', () {
    for (final email in ['', 'not-an-email', 'x@y']) {
      expect(TicketBeneficiary.other(email).toJson, throwsArgumentError);
    }
  });
}
