import 'package:intl/intl.dart';

bool _nigeria(String? country) =>
    const {'ng', 'nga', 'nigeria'}.contains(country?.trim().toLowerCase());

DateTime _venueClock(DateTime instant, String? country) {
  final utc = instant.toUtc();
  return _nigeria(country) ? utc.add(const Duration(hours: 1)) : utc;
}

/// Use the event's venue policy even when the buyer is travelling.
String eventTime(DateTime instant, String? country) {
  final clock = _venueClock(instant, country);
  final label = DateFormat('d MMM yyyy, HH:mm', 'en_US').format(clock);
  return _nigeria(country) ? '$label WAT' : '$label UTC';
}

int eventDaysAway(DateTime instant, DateTime now, String? country) {
  DateTime day(DateTime value) {
    final clock = _venueClock(value, country);
    return DateTime.utc(clock.year, clock.month, clock.day);
  }

  return day(instant).difference(day(now)).inDays;
}
