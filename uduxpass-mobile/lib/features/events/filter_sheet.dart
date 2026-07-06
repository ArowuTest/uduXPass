import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../theme/app_theme.dart';
import '../../theme/tokens.dart';
import '../../widgets/brand_button.dart';
import 'events_providers.dart';

// Matches uduxpass-web's events page CITIES list — a fixed set of the cities
// uduXPass currently operates in, not a dynamic backend-derived list.
const kFilterCities = ['All', 'Lagos', 'Abuja', 'Port Harcourt', 'Kano', 'Ibadan', 'Accra'];

/// City + Live/Completed filters, relocated off the main Discover screen into
/// a sheet (see plan: the mockup keeps only category pills always visible).
/// Category selection stays inline on the screen — unaffected by this sheet.
class FilterSheet extends ConsumerStatefulWidget {
  const FilterSheet({super.key});

  @override
  ConsumerState<FilterSheet> createState() => _FilterSheetState();
}

class _FilterSheetState extends ConsumerState<FilterSheet> {
  late String _city;
  late bool _completed;

  @override
  void initState() {
    super.initState();
    final f = ref.read(eventsFilterProvider);
    _city = f.city;
    _completed = f.completed;
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    return SafeArea(
      top: false,
      child: Container(
        padding: const EdgeInsets.fromLTRB(20, 12, 20, 20),
        decoration: BoxDecoration(
          color: c.overlay,
          borderRadius:
              const BorderRadius.vertical(top: Radius.circular(T.radius2xl)),
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Center(
              child: Container(
                width: 36,
                height: 4,
                margin: const EdgeInsets.only(bottom: 18),
                decoration: BoxDecoration(
                  color: c.border,
                  borderRadius: BorderRadius.circular(999),
                ),
              ),
            ),
            Text('Filters',
                style: TextStyle(
                    color: c.textPrimary,
                    fontSize: 18,
                    fontWeight: FontWeight.w800)),
            const SizedBox(height: 20),
            Text('Status',
                style: TextStyle(
                    color: c.textTertiary,
                    fontSize: 11.5,
                    fontWeight: FontWeight.w700,
                    letterSpacing: 0.5)),
            const SizedBox(height: 10),
            Row(
              children: [
                _Chip(
                  label: 'Live & On Sale',
                  selected: !_completed,
                  onTap: () => setState(() => _completed = false),
                ),
                const SizedBox(width: 8),
                _Chip(
                  label: 'Completed',
                  selected: _completed,
                  onTap: () => setState(() => _completed = true),
                ),
              ],
            ),
            const SizedBox(height: 20),
            Text('City',
                style: TextStyle(
                    color: c.textTertiary,
                    fontSize: 11.5,
                    fontWeight: FontWeight.w700,
                    letterSpacing: 0.5)),
            const SizedBox(height: 10),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                for (final city in kFilterCities)
                  _Chip(
                    label: city,
                    selected: (city == 'All' && _city.isEmpty) || _city == city,
                    onTap: () =>
                        setState(() => _city = city == 'All' ? '' : city),
                  ),
              ],
            ),
            const SizedBox(height: 24),
            BrandButton(
              label: 'Apply',
              onPressed: () {
                final notifier = ref.read(eventsFilterProvider.notifier);
                notifier.setCity(_city);
                notifier.setCompleted(_completed);
                Navigator.of(context).pop();
              },
            ),
          ],
        ),
      ),
    );
  }
}

class _Chip extends StatelessWidget {
  const _Chip({required this.label, required this.selected, required this.onTap});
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
