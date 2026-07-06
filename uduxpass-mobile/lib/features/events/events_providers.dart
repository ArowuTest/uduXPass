import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../api/models.dart';
import '../../auth/auth_controller.dart';

/// Filter state for the events tab.
class EventsFilter {
  const EventsFilter(
      {this.search = '', this.city = '', this.completed = false, this.categoryId = ''});
  final String search;
  final String city;
  final bool completed;
  // Categories aren't a backend query param — like the web, we fetch the
  // (search + city + completed)-filtered batch, then filter by category
  // client-side over that batch.
  final String categoryId;

  EventsFilter copyWith(
          {String? search, String? city, bool? completed, String? categoryId}) =>
      EventsFilter(
        search: search ?? this.search,
        city: city ?? this.city,
        completed: completed ?? this.completed,
        categoryId: categoryId ?? this.categoryId,
      );

  @override
  bool operator ==(Object other) =>
      other is EventsFilter &&
      other.search == search &&
      other.city == city &&
      other.completed == completed &&
      other.categoryId == categoryId;
  @override
  int get hashCode => Object.hash(search, city, completed, categoryId);
}

class EventsFilterController extends Notifier<EventsFilter> {
  @override
  EventsFilter build() => const EventsFilter();
  void setSearch(String s) => state = state.copyWith(search: s);
  void setCity(String c) => state = state.copyWith(city: c);
  void setCompleted(bool v) => state = state.copyWith(completed: v);
  void setCategory(String id) => state = state.copyWith(categoryId: id);
}

final eventsFilterProvider =
    NotifierProvider<EventsFilterController, EventsFilter>(
        EventsFilterController.new);

/// Events for the current search/city/completed filter, BEFORE the category
/// filter is applied — exposed so the category chip row can show only
/// categories actually present in this batch (matching the web's
/// presentCatIds behavior), even while a category is selected.
final rawEventsProvider = FutureProvider.autoDispose<List<Event>>((ref) async {
  final api = ref.watch(apiProvider);
  final f = ref.watch(eventsFilterProvider);
  return api.events(search: f.search, city: f.city, completed: f.completed);
});

final eventsProvider = FutureProvider.autoDispose<List<Event>>((ref) async {
  final events = await ref.watch(rawEventsProvider.future);
  final categoryId = ref.watch(eventsFilterProvider).categoryId;
  if (categoryId.isEmpty) return events;
  return events.where((e) => e.categoryId == categoryId).toList();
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
