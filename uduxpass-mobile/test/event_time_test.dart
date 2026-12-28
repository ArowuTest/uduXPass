import 'package:flutter_test/flutter_test.dart';
import 'package:uduxpass_mobile/api/event_time.dart';
import 'package:uduxpass_mobile/api/models.dart';

void main() {
  test('day labels change at venue midnight, not after 24 hours', () {
    final now = DateTime.utc(2030, 6, 1, 22, 30);
    final start = now.add(const Duration(hours: 1));
    expect(eventDaysAway(start, now, 'Nigeria'), 1);
    expect(eventDaysAway(start, now, null), 0);
  });

  test('receipt and attendee agree across midnight in Lagos', () {
    final data = <String, dynamic>{
      'event_date': '2030-06-01T23:30:00Z',
      'doors_open': '2030-06-01T21:30:00Z',
      'venue_country': ' NGA ',
    };
    final order = Order.fromJson(data);
    final ticket = Ticket.fromJson(data);
    expect(eventTime(order.eventDate!, order.venueCountry), '2 Jun 2030, 00:30 WAT');
    expect(eventTime(ticket.doorsOpen!, ticket.venueCountry), '1 Jun 2030, 22:30 WAT');
    expect(ticket.doorsOpen, order.doorsOpen);
    expect(ticket.eventDate, order.eventDate);
  });

  test('no access time is invented and fallback is UTC', () {
    final ticket = Ticket.fromJson({'event_date': '2030-06-02T01:30:00+02:00'});
    expect(ticket.doorsOpen, isNull);
    expect(eventTime(ticket.eventDate!, ticket.venueCountry), '1 Jun 2030, 23:30 UTC');
  });
}
