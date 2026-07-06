import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../api/models.dart';
import '../../auth/auth_controller.dart';

/// Filter state for the events tab.
class EventsFilter {
  const EventsFilter({this.search = '', this.city = '', this.completed = false});
  final String search;
  final String city;
  final bool completed;

  EventsFilter copyWith({String? search, String? city, bool? completed}) =>
      EventsFilter(
        search: search ?? this.search,
        city: city ?? this.city,
        completed: completed ?? this.completed,
      );

  @override
  bool operator ==(Object other) =>
      other is EventsFilter &&
      other.search == search &&
      other.city == city &&
      other.completed == completed;
  @override
  int get hashCode => Object.hash(search, city, completed);
}

class EventsFilterController extends Notifier<EventsFilter> {
  @override
  EventsFilter build() => const EventsFilter();
  void setSearch(String s) => state = state.copyWith(search: s);
  void setCity(String c) => state = state.copyWith(city: c);
  void setCompleted(bool v) => state = state.copyWith(completed: v);
}

final eventsFilterProvider =
    NotifierProvider<EventsFilterController, EventsFilter>(
        EventsFilterController.new);

/// Live (or completed) events for the current filter.
final eventsProvider = FutureProvider.autoDispose<List<Event>>((ref) async {
  final api = ref.watch(apiProvider);
  final f = ref.watch(eventsFilterProvider);
  return api.events(search: f.search, city: f.city, completed: f.completed);
});

/// id → category name, for card pills.
final categoriesProvider =
    FutureProvider.autoDispose<Map<String, String>>((ref) async {
  final api = ref.watch(apiProvider);
  final cats = await api.categories();
  return {for (final c in cats) c.id: c.name};
});

/// Event detail (by id or slug) + its tiers, fetched together.
final eventDetailProvider = FutureProvider.autoDispose
    .family<(Event, List<TicketTier>), String>((ref, idOrSlug) async {
  final api = ref.watch(apiProvider);
  final event = await api.event(idOrSlug);
  var tiers = event.tiers;
  if (tiers.isEmpty) {
    tiers = await api.tiers(event.id);
  }
  tiers = tiers.where((t) => t.isActive).toList();
  return (event, tiers);
});
