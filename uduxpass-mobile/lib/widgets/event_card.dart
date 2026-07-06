import 'package:cached_network_image/cached_network_image.dart';
import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import '../api/models.dart';
import '../theme/app_theme.dart';
import '../theme/icons.dart';
import '../theme/tokens.dart';
import 'money.dart';
import 'status_badge.dart';

/// Event card mirroring the web's `ux-ec`: image on top, category pill,
/// name + date/venue rows, price in brand orange, availability dot.
class EventCard extends StatelessWidget {
  const EventCard({
    super.key,
    required this.event,
    required this.onTap,
    this.categoryName,
  });

  final Event event;
  final VoidCallback onTap;
  final String? categoryName;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final dateStr = event.startsAt == null
        ? 'Date TBA'
        : DateFormat('EEE, d MMM yyyy • h:mm a').format(event.startsAt!);

    return Material(
      color: Colors.transparent,
      child: InkWell(
        borderRadius: BorderRadius.circular(T.radiusXl),
        onTap: onTap,
        child: Container(
          decoration: BoxDecoration(
            color: c.surface,
            borderRadius: BorderRadius.circular(T.radiusXl),
            border: Border.all(color: c.border),
            boxShadow: T.shadowSm,
          ),
          clipBehavior: Clip.antiAlias,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              // ── Image + overlays ─────────────────────────────────────
              Stack(
                children: [
                  AspectRatio(
                    aspectRatio: 16 / 9,
                    child: event.imageUrl == null
                        ? Container(
                            decoration:
                                const BoxDecoration(gradient: T.gradientBrand),
                            child: const Center(
                              child: Icon(AppIcons.ticket,
                                  color: Colors.white54, size: 40),
                            ),
                          )
                        : CachedNetworkImage(
                            imageUrl: event.imageUrl!,
                            fit: BoxFit.cover,
                            placeholder: (_, _) =>
                                Container(color: c.surfaceElevated),
                            errorWidget: (_, _, _) => Container(
                              color: c.surfaceElevated,
                              child: Icon(AppIcons.imageOff,
                                  color: c.textTertiary),
                            ),
                          ),
                  ),
                  if (categoryName != null && categoryName!.isNotEmpty)
                    Positioned(
                      top: 10,
                      left: 10,
                      child: Container(
                        padding: const EdgeInsets.symmetric(
                            horizontal: 10, vertical: 4),
                        decoration: BoxDecoration(
                          gradient: T.gradientBrand,
                          borderRadius: BorderRadius.circular(999),
                        ),
                        child: Text(
                          categoryName!,
                          style: const TextStyle(
                            color: Colors.white,
                            fontSize: 11,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                      ),
                    ),
                  if (event.hasLivestream)
                    Positioned(
                      top: 10,
                      right: 10,
                      child: Container(
                        padding: const EdgeInsets.symmetric(
                            horizontal: 8, vertical: 4),
                        decoration: BoxDecoration(
                          color: Colors.black.withValues(alpha: 0.6),
                          borderRadius: BorderRadius.circular(999),
                        ),
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Dot(c.error, size: 6),
                            const SizedBox(width: 5),
                            // Spells out that this event *offers* a livestream
                            // option (in addition to in-person tickets) —
                            // "LIVE" alone reads as "happening right now".
                            const Text('Livestream available',
                                style: TextStyle(
                                    color: Colors.white,
                                    fontSize: 10,
                                    fontWeight: FontWeight.w800)),
                          ],
                        ),
                      ),
                    ),
                ],
              ),
              // ── Body ────────────────────────────────────────────────
              Padding(
                padding: const EdgeInsets.all(14),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      event.name,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: c.textPrimary,
                        fontSize: 16,
                        fontWeight: FontWeight.w700,
                        height: 1.25,
                      ),
                    ),
                    const SizedBox(height: 8),
                    _MetaRow(icon: AppIcons.calendarDays, text: dateStr),
                    const SizedBox(height: 4),
                    _MetaRow(
                      icon: AppIcons.mapPin,
                      text: [event.venueName, event.city]
                          .where((s) => s.isNotEmpty)
                          .join(', '),
                    ),
                    const SizedBox(height: 10),
                    Row(
                      children: [
                        if (event.hasEnded)
                          const StatusBadge('Completed',
                              variant: BadgeVariant.neutral)
                        else if (event.minPrice != null &&
                            event.minPrice! > 0)
                          Text(
                            'From ${formatMoney(event.minPrice!)}',
                            style: TextStyle(
                              color: c.brand,
                              fontWeight: FontWeight.w800,
                              fontSize: 15,
                            ),
                          )
                        else
                          Text(
                            'Free / See tickets',
                            style: TextStyle(
                              color: c.accent,
                              fontWeight: FontWeight.w700,
                              fontSize: 13.5,
                            ),
                          ),
                        const Spacer(),
                        if (!event.hasEnded) ...[
                          Dot(c.success, size: 7),
                          const SizedBox(width: 5),
                          Text('On sale',
                              style: TextStyle(
                                  color: c.textSecondary, fontSize: 12)),
                        ],
                      ],
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// Wide horizontal-scroll card for the Discover screen's "Featured" carousel.
/// Same visual language as [EventCard] (image + overlay badges) but a fixed
/// width and a slimmer footer, since it sits in a horizontal ListView rather
/// than a full-bleed vertical list.
class FeaturedEventCard extends StatelessWidget {
  const FeaturedEventCard({
    super.key,
    required this.event,
    required this.onTap,
    this.categoryName,
  });

  final Event event;
  final VoidCallback onTap;
  final String? categoryName;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final dateStr = event.startsAt == null
        ? 'Date TBA'
        : DateFormat('EEE, d MMM • h:mm a').format(event.startsAt!);

    return SizedBox(
      width: 240,
      child: Material(
        color: Colors.transparent,
        child: InkWell(
          borderRadius: BorderRadius.circular(T.radiusXl),
          onTap: onTap,
          child: Container(
            decoration: BoxDecoration(
              color: c.surface,
              borderRadius: BorderRadius.circular(T.radiusXl),
              border: Border.all(color: c.border),
              boxShadow: T.shadowSm,
            ),
            clipBehavior: Clip.antiAlias,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Stack(
                  children: [
                    AspectRatio(
                      aspectRatio: 16 / 10,
                      child: event.imageUrl == null
                          ? Container(
                              decoration: const BoxDecoration(
                                  gradient: T.gradientBrand),
                              child: const Center(
                                child: Icon(AppIcons.ticket,
                                    color: Colors.white54, size: 32),
                              ),
                            )
                          : CachedNetworkImage(
                              imageUrl: event.imageUrl!,
                              fit: BoxFit.cover,
                              placeholder: (_, _) =>
                                  Container(color: c.surfaceElevated),
                              errorWidget: (_, _, _) => Container(
                                color: c.surfaceElevated,
                                child: Icon(AppIcons.imageOff,
                                    color: c.textTertiary),
                              ),
                            ),
                    ),
                    if (categoryName != null && categoryName!.isNotEmpty)
                      Positioned(
                        top: 8,
                        left: 8,
                        child: Container(
                          padding: const EdgeInsets.symmetric(
                              horizontal: 9, vertical: 3),
                          decoration: BoxDecoration(
                            gradient: T.gradientBrand,
                            borderRadius: BorderRadius.circular(999),
                          ),
                          child: Text(
                            categoryName!,
                            style: const TextStyle(
                              color: Colors.white,
                              fontSize: 10.5,
                              fontWeight: FontWeight.w700,
                            ),
                          ),
                        ),
                      ),
                    if (event.hasLivestream)
                      Positioned(
                        top: 8,
                        right: 8,
                        child: Container(
                          padding: const EdgeInsets.symmetric(
                              horizontal: 7, vertical: 3),
                          decoration: BoxDecoration(
                            color: Colors.black.withValues(alpha: 0.6),
                            borderRadius: BorderRadius.circular(999),
                          ),
                          child: Row(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              Dot(c.error, size: 5),
                              const SizedBox(width: 4),
                              const Text('Livestream',
                                  style: TextStyle(
                                      color: Colors.white,
                                      fontSize: 9.5,
                                      fontWeight: FontWeight.w800)),
                            ],
                          ),
                        ),
                      ),
                  ],
                ),
                Padding(
                  padding: const EdgeInsets.fromLTRB(12, 10, 12, 12),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        event.name,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          color: c.textPrimary,
                          fontSize: 14,
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                      const SizedBox(height: 6),
                      _MetaRow(icon: AppIcons.calendarDays, text: dateStr),
                      const SizedBox(height: 8),
                      Row(
                        children: [
                          if (event.minPrice != null && event.minPrice! > 0)
                            Text(
                              formatMoney(event.minPrice!),
                              style: TextStyle(
                                color: c.brand,
                                fontWeight: FontWeight.w800,
                                fontSize: 14,
                              ),
                            )
                          else
                            Text(
                              'Free / See tickets',
                              style: TextStyle(
                                color: c.accent,
                                fontWeight: FontWeight.w700,
                                fontSize: 12,
                              ),
                            ),
                          const Spacer(),
                          if (!event.hasEnded) ...[
                            Dot(c.success, size: 6),
                            const SizedBox(width: 4),
                            Text('On sale',
                                style: TextStyle(
                                    color: c.textSecondary, fontSize: 11)),
                          ],
                        ],
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// Compact horizontal list row for the Discover screen's "All Events"
/// section — a small thumbnail beside the event info, denser than the
/// full-bleed [EventCard]/[FeaturedEventCard] treatment. Deliberately shows
/// no "X seats left"/"selling fast" urgency copy: the listing payload has no
/// per-tier remaining-count data (quota/sold live on TicketTier, populated
/// only on the detail endpoint), so any such claim here would be fabricated.
class EventListTile extends StatelessWidget {
  const EventListTile({
    super.key,
    required this.event,
    required this.onTap,
    this.categoryName,
  });

  final Event event;
  final VoidCallback onTap;
  final String? categoryName;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final dateStr = event.startsAt == null
        ? 'Date TBA'
        : DateFormat('d MMM • h:mm a').format(event.startsAt!);

    return Material(
      color: Colors.transparent,
      child: InkWell(
        borderRadius: BorderRadius.circular(T.radiusLg),
        onTap: onTap,
        child: Container(
          decoration: BoxDecoration(
            color: c.surface,
            borderRadius: BorderRadius.circular(T.radiusLg),
            border: Border.all(color: c.border),
          ),
          padding: const EdgeInsets.all(10),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              ClipRRect(
                borderRadius: BorderRadius.circular(T.radiusMd),
                child: SizedBox(
                  width: 88,
                  height: 88,
                  child: event.imageUrl == null
                      ? Container(
                          decoration:
                              const BoxDecoration(gradient: T.gradientBrand),
                          child: const Center(
                            child: Icon(AppIcons.ticket,
                                color: Colors.white54, size: 24),
                          ),
                        )
                      : CachedNetworkImage(
                          imageUrl: event.imageUrl!,
                          fit: BoxFit.cover,
                          placeholder: (_, _) =>
                              Container(color: c.surfaceElevated),
                          errorWidget: (_, _, _) => Container(
                            color: c.surfaceElevated,
                            child: Icon(AppIcons.imageOff,
                                color: c.textTertiary, size: 18),
                          ),
                        ),
                ),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    if (categoryName != null && categoryName!.isNotEmpty)
                      Container(
                        margin: const EdgeInsets.only(bottom: 4),
                        padding: const EdgeInsets.symmetric(
                            horizontal: 8, vertical: 2),
                        decoration: BoxDecoration(
                          color: c.brand.withValues(alpha: 0.14),
                          borderRadius: BorderRadius.circular(999),
                        ),
                        child: Text(
                          categoryName!,
                          style: TextStyle(
                            color: c.brand,
                            fontSize: 10,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                      ),
                    Text(
                      event.name,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: c.textPrimary,
                        fontSize: 13.5,
                        fontWeight: FontWeight.w700,
                        height: 1.25,
                      ),
                    ),
                    const SizedBox(height: 4),
                    _MetaRow(icon: AppIcons.calendarDays, text: dateStr),
                    if (event.hasLivestream) ...[
                      const SizedBox(height: 2),
                      Text('Livestream available',
                          style: TextStyle(
                              color: c.textTertiary,
                              fontSize: 10.5,
                              fontWeight: FontWeight.w600)),
                    ],
                    const SizedBox(height: 6),
                    Row(
                      children: [
                        if (event.hasEnded)
                          const StatusBadge('Completed',
                              variant: BadgeVariant.neutral)
                        else if (event.minPrice != null &&
                            event.minPrice! > 0)
                          Text(
                            'From ${formatMoney(event.minPrice!)}',
                            style: TextStyle(
                              color: c.brand,
                              fontWeight: FontWeight.w800,
                              fontSize: 13.5,
                            ),
                          )
                        else
                          Text(
                            'Free / See tickets',
                            style: TextStyle(
                              color: c.accent,
                              fontWeight: FontWeight.w700,
                              fontSize: 12,
                            ),
                          ),
                        const Spacer(),
                        if (!event.hasEnded) ...[
                          Dot(c.success, size: 6),
                          const SizedBox(width: 4),
                          Text('On sale',
                              style: TextStyle(
                                  color: c.textSecondary, fontSize: 11)),
                        ],
                      ],
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _MetaRow extends StatelessWidget {
  const _MetaRow({required this.icon, required this.text});
  final IconData icon;
  final String text;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    return Row(
      children: [
        Icon(icon, size: 13, color: c.textTertiary),
        const SizedBox(width: 6),
        Expanded(
          child: Text(
            text,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(color: c.textSecondary, fontSize: 12.5),
          ),
        ),
      ],
    );
  }
}
