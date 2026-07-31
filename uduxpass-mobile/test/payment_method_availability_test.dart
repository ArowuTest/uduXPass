import 'package:flutter_test/flutter_test.dart';
import 'package:uduxpass_mobile/api/models.dart';

void main() {
  group('Event payment-method availability', () {
    test('respects explicit backend switches', () {
      final event = Event.fromJson({
        'id': 'event-1',
        'name': 'Test Event',
        'slug': 'test-event',
        'venue_name': 'Venue',
        'venue_city': 'Accra',
        'enable_paystack': false,
        'enable_momo': true,
      });

      expect(event.enablePaystack, isFalse);
      expect(event.enableMomo, isTrue);
      expect(event.hasPaymentMethod, isTrue);
    });

    test('detects an event with no enabled payment method', () {
      final event = Event.fromJson({
        'id': 'event-2',
        'name': 'Unavailable Event',
        'slug': 'unavailable-event',
        'venue_name': 'Venue',
        'venue_city': 'Lagos',
        'enable_paystack': false,
        'enable_momo': false,
      });

      expect(event.hasPaymentMethod, isFalse);
    });

    test('keeps backwards compatibility when switches are absent', () {
      final event = Event.fromJson({
        'id': 'event-3',
        'name': 'Legacy Payload',
        'slug': 'legacy-payload',
        'venue_name': 'Venue',
        'venue_city': 'Abuja',
      });

      expect(event.enablePaystack, isTrue);
      expect(event.enableMomo, isTrue);
    });
  });
}
