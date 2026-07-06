import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import '../../theme/icons.dart';

import '../../theme/app_theme.dart';
import '../../theme/tokens.dart';
import '../../widgets/event_card.dart';
import '../../widgets/spinner.dart';
import '../../widgets/status_badge.dart';
import 'events_providers.dart';

// Matches uduxpass-web's events page CITIES list — a fixed set of the cities
// uduXPass currently operates in, not a dynamic backend-derived list.
const _kCities = ['All', 'Lagos', 'Abuja', 'Port Harcourt', 'Kano', 'Ibadan', 'Accra'];

/// Home tab: search + city filter + Live/Completed toggle + event feed with
/// pull-to-refresh.
class EventsScreen extends ConsumerStatefulWidget {
  const EventsScreen({super.key});

  @override
  ConsumerState<EventsScreen> createState() => _EventsScreenState();
}

class _EventsScreenState extends ConsumerState<EventsScreen> {
  final _searchCtrl = TextEditingController();
  Timer? _debounce;

  @override
  void dispose() {
    _debounce?.cancel();
    _searchCtrl.dispose();
    super.dispose();
  }

  void _onSearchChanged(String v) {
    _debounce?.cancel();
    _debounce = Timer(const Duration(milliseconds: 450), () {
      ref.read(eventsFilterProvider.notifier).setSearch(v.trim());
    });
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final filter = ref.watch(eventsFilterProvider);
    final events = ref.watch(eventsProvider);
    final categories = ref.watch(categoriesProvider).value ?? const {};
    // Only offer categories that actually have an event in the current
    // (search/city/completed)-filtered batch, matching the web's
    // presentCatIds behavior — an empty "Comedy" chip helps no one.
    final rawEvents = ref.watch(rawEventsProvider).value ?? const [];
    final presentCategoryIds = {
      for (final e in rawEvents)
        if (e.categoryId != null) e.categoryId!,
    };

    return Scaffold(
      appBar: AppBar(title: const BrandWordmark()),
      body: RefreshIndicator(
        color: c.brand,
        onRefresh: () => ref.refresh(eventsProvider.future),
        child: CustomScrollView(
          physics: const AlwaysScrollableScrollPhysics(),
          slivers: [
            SliverToBoxAdapter(
              child: Padding(
                padding: const EdgeInsets.fromLTRB(16, 8, 16, 4),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    TextField(
                      controller: _searchCtrl,
                      onChanged: _onSearchChanged,
                      textInputAction: TextInputAction.search,
                      decoration: const InputDecoration(
                        hintText: 'Search events, venues, cities…',
                        prefixIcon: Icon(AppIcons.search, size: 18),
                      ),
                    ),
                    const SizedBox(height: 12),
                    Row(
                      children: [
                        _ToggleChip(
                          label: 'Live & On Sale',
                          selected: !filter.completed,
                          onTap: () => ref
                              .read(eventsFilterProvider.notifier)
                              .setCompleted(false),
                        ),
                        const SizedBox(width: 8),
                        _ToggleChip(
                          label: 'Completed',
                          selected: filter.completed,
                          onTap: () => ref
                              .read(eventsFilterProvider.notifier)
                              .setCompleted(true),
                        ),
                      ],
                    ),
                    const SizedBox(height: 10),
                    SizedBox(
                      height: 34,
                      child: ListView.separated(
                        scrollDirection: Axis.horizontal,
                        itemCount: _kCities.length,
                        separatorBuilder: (_, _) => const SizedBox(width: 8),
                        itemBuilder: (context, i) {
                          final city = _kCities[i];
                          final active =
                              (filter.city.isEmpty && city == 'All') ||
                                  filter.city == city;
                          return _ToggleChip(
                            label: city,
                            selected: active,
                            onTap: () => ref
                                .read(eventsFilterProvider.notifier)
                                .setCity(city == 'All' ? '' : city),
                          );
                        },
                      ),
                    ),
                    if (presentCategoryIds.isNotEmpty) ...[
                      const SizedBox(height: 10),
                      SizedBox(
                        height: 34,
                        child: ListView.separated(
                          scrollDirection: Axis.horizontal,
                          itemCount: presentCategoryIds.length + 1,
                          separatorBuilder: (_, _) => const SizedBox(width: 8),
                          itemBuilder: (context, i) {
                            if (i == 0) {
                              return _ToggleChip(
                                label: 'All categories',
                                selected: filter.categoryId.isEmpty,
                                onTap: () => ref
                                    .read(eventsFilterProvider.notifier)
                                    .setCategory(''),
                              );
                            }
                            final id = presentCategoryIds.elementAt(i - 1);
                            return _ToggleChip(
                              label: categories[id] ?? 'Category',
                              selected: filter.categoryId == id,
                              onTap: () => ref
                                  .read(eventsFilterProvider.notifier)
                                  .setCategory(id),
                            );
                          },
                        ),
                      ),
                    ],
                  ],
                ),
              ),
            ),
            events.when(
              loading: () => const SliverFillRemaining(
                  hasScrollBody: false, child: Spinner()),
              error: (e, _) => SliverFillRemaining(
                hasScrollBody: false,
                child: ErrorRetry(
                  message: 'Could not load events.\n$e',
                  onRetry: () => ref.invalidate(eventsProvider),
                ),
              ),
              data: (items) {
                if (items.isEmpty) {
                  return SliverFillRemaining(
                    hasScrollBody: false,
                    child: Center(
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Icon(AppIcons.calendarX,
                              size: 44, color: c.textTertiary),
                          const SizedBox(height: 12),
                          Text(
                            filter.completed
                                ? 'No completed events yet.'
                                : 'No live events right now — check back soon!',
                            style: TextStyle(color: c.textSecondary),
                          ),
                        ],
                      ),
                    ),
                  );
                }
                return SliverPadding(
                  padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
                  sliver: SliverList.separated(
                    itemCount: items.length,
                    separatorBuilder: (_, _) => const SizedBox(height: 14),
                    itemBuilder: (context, i) {
                      final ev = items[i];
                      return EventCard(
                        event: ev,
                        categoryName: ev.categoryId == null
                            ? null
                            : categories[ev.categoryId],
                        onTap: () => context.push('/event/${ev.slug}'),
                      );
                    },
                  ),
                );
              },
            ),
          ],
        ),
      ),
    );
  }
}

class _ToggleChip extends StatelessWidget {
  const _ToggleChip(
      {required this.label, required this.selected, required this.onTap});
  final String label;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    return InkWell(
      borderRadius: BorderRadius.circular(999),
      onTap: onTap,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
        decoration: BoxDecoration(
          gradient: selected ? T.gradientBrand : null,
          color: selected ? null : c.surface,
          borderRadius: BorderRadius.circular(999),
          border: Border.all(color: selected ? Colors.transparent : c.border),
        ),
        child: Text(
          label,
          style: TextStyle(
            color: selected ? Colors.white : c.textSecondary,
            fontSize: 13,
            fontWeight: FontWeight.w600,
          ),
        ),
      ),
    );
  }
}
