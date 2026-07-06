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
import 'filter_sheet.dart';

/// Home tab: search + category filter, a "Featured" carousel (default browse
/// state only) above a denser "All Events" list, and pull-to-refresh. City
/// and Live/Completed filters live in a sheet behind the app bar's filter
/// icon (see filter_sheet.dart) — kept off this screen's permanently-visible
/// area, matching the brand-handoff mobile mockup.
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

  void _openFilterSheet() {
    showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (_) => const FilterSheet(),
    );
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
    final filtersActive = filter.city.isNotEmpty || filter.completed;
    // The Featured carousel is a curated highlight of the default browse
    // list — it doesn't make sense layered on top of an active search or
    // category filter, so it only shows in the unfiltered default state.
    final showFeatured = filter.search.isEmpty && filter.categoryId.isEmpty;

    return Scaffold(
      appBar: AppBar(
        title: const BrandWordmark(),
        actions: [
          Stack(
            children: [
              IconButton(
                icon: const Icon(AppIcons.filter),
                onPressed: _openFilterSheet,
                tooltip: 'Filters',
              ),
              if (filtersActive)
                Positioned(
                  top: 10,
                  right: 10,
                  child: Dot(c.brand, size: 8),
                ),
            ],
          ),
          const SizedBox(width: 4),
        ],
      ),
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
                    if (presentCategoryIds.isNotEmpty) ...[
                      const SizedBox(height: 12),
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

                final featured = showFeatured ? items.take(6).toList() : const [];

                return SliverList(
                  delegate: SliverChildListDelegate([
                    if (showFeatured && featured.isNotEmpty) ...[
                      Padding(
                        padding:
                            const EdgeInsets.fromLTRB(16, 14, 16, 10),
                        child: Text('🔥 Featured',
                            style: TextStyle(
                                color: c.textPrimary,
                                fontSize: 16,
                                fontWeight: FontWeight.w700)),
                      ),
                      SizedBox(
                        height: 232,
                        child: ListView.separated(
                          scrollDirection: Axis.horizontal,
                          padding: const EdgeInsets.symmetric(horizontal: 16),
                          itemCount: featured.length,
                          separatorBuilder: (_, _) =>
                              const SizedBox(width: 12),
                          itemBuilder: (context, i) {
                            final ev = featured[i];
                            return FeaturedEventCard(
                              event: ev,
                              categoryName: ev.categoryId == null
                                  ? null
                                  : categories[ev.categoryId],
                              onTap: () => context.push('/event/${ev.slug}'),
                            );
                          },
                        ),
                      ),
                      const SizedBox(height: 8),
                    ],
                    Padding(
                      padding: const EdgeInsets.fromLTRB(16, 14, 16, 10),
                      child: Row(
                        mainAxisAlignment: MainAxisAlignment.spaceBetween,
                        children: [
                          Text(showFeatured ? 'All Events' : 'Results',
                              style: TextStyle(
                                  color: c.textPrimary,
                                  fontSize: 16,
                                  fontWeight: FontWeight.w700)),
                          Text(
                            '${items.length} event${items.length == 1 ? '' : 's'}',
                            style: TextStyle(
                                color: c.textTertiary, fontSize: 12.5),
                          ),
                        ],
                      ),
                    ),
                    Padding(
                      padding: const EdgeInsets.fromLTRB(16, 0, 16, 24),
                      child: Column(
                        children: [
                          for (final ev in items) ...[
                            EventListTile(
                              event: ev,
                              categoryName: ev.categoryId == null
                                  ? null
                                  : categories[ev.categoryId],
                              onTap: () => context.push('/event/${ev.slug}'),
                            ),
                            if (ev != items.last) const SizedBox(height: 10),
                          ],
                        ],
                      ),
                    ),
                  ]),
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
