import 'package:cached_network_image/cached_network_image.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';
import 'package:url_launcher/url_launcher.dart';
import '../../theme/icons.dart';

import '../../api/models.dart';
import '../../auth/auth_controller.dart';
import '../../theme/app_theme.dart';
import '../../theme/tokens.dart';
import '../../widgets/brand_button.dart';
import '../../widgets/money.dart';
import '../../widgets/spinner.dart';
import '../../widgets/status_badge.dart';
import '../cart.dart';
import 'events_providers.dart';
import 'waiting_room_screen.dart';

/// Event detail: hero image, info, description, and a native bottom-sheet
/// tier picker (the mobile counterpart of the web's sticky order summary).
class EventDetailScreen extends ConsumerWidget {
  const EventDetailScreen({super.key, required this.idOrSlug});
  final String idOrSlug;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.colors;
    final detail = ref.watch(eventDetailProvider(idOrSlug));

    return Scaffold(
      body: detail.when(
        loading: () => const Spinner(),
        error: (e, _) => ErrorRetry(
          message: 'Could not load this event.\n$e',
          onRetry: () => ref.invalidate(eventDetailProvider(idOrSlug)),
        ),
        data: (pair) {
          final (event, tiers) = pair;
          final dateStr = event.startsAt == null
              ? 'Date TBA'
              : DateFormat(
                  'EEEE, d MMMM yyyy • h:mm a',
                ).format(event.startsAt!);

          return CustomScrollView(
            slivers: [
              SliverAppBar(
                expandedHeight: 260,
                pinned: true,
                flexibleSpace: FlexibleSpaceBar(
                  background: Stack(
                    fit: StackFit.expand,
                    children: [
                      if (event.imageUrl != null)
                        CachedNetworkImage(
                          imageUrl: event.imageUrl!,
                          fit: BoxFit.cover,
                        )
                      else
                        const DecoratedBox(
                          decoration: BoxDecoration(gradient: T.gradientBrand),
                        ),
                      // Bottom scrim so the title/app bar stays legible.
                      DecoratedBox(
                        decoration: BoxDecoration(
                          gradient: LinearGradient(
                            begin: Alignment.topCenter,
                            end: Alignment.bottomCenter,
                            colors: [
                              Colors.transparent,
                              c.bg.withValues(alpha: 0.85),
                            ],
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
              SliverToBoxAdapter(
                child: Padding(
                  padding: const EdgeInsets.fromLTRB(16, 16, 16, 120),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      if (event.hasEnded)
                        const Padding(
                          padding: EdgeInsets.only(bottom: 10),
                          child: StatusBadge(
                            'This event has ended',
                            variant: BadgeVariant.neutral,
                          ),
                        ),
                      Text(
                        event.name,
                        style: TextStyle(
                          color: c.textPrimary,
                          fontSize: 26,
                          fontWeight: FontWeight.w800,
                          height: 1.2,
                        ),
                      ),
                      const SizedBox(height: 14),
                      _InfoRow(icon: AppIcons.calendarDays, text: dateStr),
                      const SizedBox(height: 8),
                      _InfoRow(
                        icon: AppIcons.mapPin,
                        text: [
                          event.venueName,
                          event.city,
                        ].where((s) => s.isNotEmpty).join(', '),
                      ),
                      if (event.hasLivestream) ...[
                        const SizedBox(height: 14),
                        _LivestreamCard(url: event.livestreamUrl),
                      ],
                      if ((event.description ?? '').isNotEmpty) ...[
                        const SizedBox(height: 20),
                        Text(
                          'About this event',
                          style: TextStyle(
                            color: c.textPrimary,
                            fontSize: 17,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                        const SizedBox(height: 8),
                        Text(
                          event.description!,
                          style: TextStyle(color: c.textSecondary, height: 1.6),
                        ),
                      ],
                      const SizedBox(height: 24),
                      Text(
                        'Tickets',
                        style: TextStyle(
                          color: c.textPrimary,
                          fontSize: 17,
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                      const SizedBox(height: 10),
                      if (tiers.isEmpty)
                        Text(
                          'Tickets are not on sale yet.',
                          style: TextStyle(color: c.textSecondary),
                        )
                      else
                        ...tiers.map((t) => _TierRow(tier: t)),
                    ],
                  ),
                ),
              ),
            ],
          );
        },
      ),
      bottomNavigationBar: detail.maybeWhen(
        data: (pair) {
          final (event, tiers) = pair;
          if (event.hasEnded || tiers.isEmpty) return null;
          return SafeArea(
            child: Padding(
              padding: const EdgeInsets.fromLTRB(16, 8, 16, 12),
              child: BrandButton(
                label: 'Get Tickets',
                icon: AppIcons.ticket,
                onPressed: () => _handleGetTickets(context, ref, event, tiers),
              ),
            ),
          );
        },
        orElse: () => null,
      ),
    );
  }

  /// Checks the waiting room before letting the buyer pick tiers. Most events
  /// don't have it enabled, so this is a single fast status call in the
  /// common case; only events an admin has actually gated show the queue UI.
  Future<void> _handleGetTickets(
    BuildContext context,
    WidgetRef ref,
    Event event,
    List<TicketTier> tiers,
  ) async {
    try {
      final api = ref.read(apiProvider);
      final status = await api.queueStatus(event.id);
      if (status.enabled && !status.admitted) {
        if (!context.mounted) return;
        final admitted = await Navigator.of(context).push<bool>(
          MaterialPageRoute(
            builder: (_) =>
                WaitingRoomScreen(eventId: event.id, eventName: event.name),
          ),
        );
        if (admitted != true) return; // buyer backed out before admission
      } else if (status.admitted) {
        // Not gated, or already admitted from an earlier visit — capture the
        // entry token either way so checkout can attach it (harmless no-op
        // when the event isn't actually gated).
        api.setQueueToken(event.id, status.token);
      }
    } catch (_) {
      // Waiting-room status check failed (e.g. transient network error) —
      // fail open to the tier sheet rather than blocking checkout entirely;
      // the backend's own checkout guard is the authoritative gate.
    }
    if (!context.mounted) return;
    _openTierSheet(context, ref, event, tiers);
  }

  void _openTierSheet(
    BuildContext context,
    WidgetRef ref,
    Event event,
    List<TicketTier> tiers,
  ) {
    showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (_) => _TierSheet(
        event: event,
        tiers: tiers,
        onContinue: (selection) {
          ref.read(cartProvider.notifier).set(event, selection);
          final authed = ref.read(authProvider).isAuthenticated;
          // The sheet pops itself; navigate from the screen's router context.
          if (authed) {
            context.push('/checkout');
          } else {
            context.push('/login?redirect=/checkout');
          }
        },
      ),
    );
  }
}

class _LivestreamCard extends StatelessWidget {
  const _LivestreamCard({required this.url});
  final String? url;

  Future<void> _open(BuildContext context) async {
    final u = url;
    if (u == null || u.isEmpty) return;
    final uri = Uri.tryParse(u);
    if (uri == null ||
        !await launchUrl(uri, mode: LaunchMode.externalApplication)) {
      if (context.mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('Could not open the livestream link.')),
        );
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final hasUrl = url != null && url!.isNotEmpty;
    return InkWell(
      borderRadius: BorderRadius.circular(T.radiusLg),
      onTap: hasUrl ? () => _open(context) : null,
      child: Container(
        padding: const EdgeInsets.all(14),
        decoration: BoxDecoration(
          color: c.error.withValues(alpha: 0.10),
          borderRadius: BorderRadius.circular(T.radiusLg),
          border: Border.all(color: c.error.withValues(alpha: 0.35)),
        ),
        child: Row(
          children: [
            Dot(c.error, size: 8),
            const SizedBox(width: 10),
            Expanded(
              child: Text(
                hasUrl ? 'Watch livestream' : 'Livestream available',
                style: TextStyle(
                  color: c.textPrimary,
                  fontWeight: FontWeight.w700,
                ),
              ),
            ),
            if (hasUrl) Icon(AppIcons.radio, size: 16, color: c.error),
          ],
        ),
      ),
    );
  }
}

class _InfoRow extends StatelessWidget {
  const _InfoRow({required this.icon, required this.text});
  final IconData icon;
  final String text;
  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Icon(icon, size: 16, color: c.brand),
        const SizedBox(width: 10),
        Expanded(
          child: Text(text, style: TextStyle(color: c.textSecondary)),
        ),
      ],
    );
  }
}

class _TierRow extends StatelessWidget {
  const _TierRow({required this.tier});
  final TicketTier tier;
  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    return Container(
      margin: const EdgeInsets.only(bottom: 10),
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: BorderRadius.circular(T.radiusLg),
        border: Border.all(color: c.border),
      ),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  tier.name,
                  style: TextStyle(
                    color: c.textPrimary,
                    fontWeight: FontWeight.w700,
                  ),
                ),
                if ((tier.description ?? '').isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.only(top: 2),
                    child: Text(
                      tier.description!,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(color: c.textTertiary, fontSize: 12.5),
                    ),
                  ),
              ],
            ),
          ),
          const SizedBox(width: 12),
          if (tier.soldOut)
            const StatusBadge('Sold out', variant: BadgeVariant.error)
          else
            Text(
              tier.isFree ? 'Free' : formatMoney(tier.price),
              style: TextStyle(
                color: c.brand,
                fontWeight: FontWeight.w800,
                fontSize: 16,
              ),
            ),
        ],
      ),
    );
  }
}

/// Bottom-sheet tier picker with quantity steppers and a running total.
class _TierSheet extends StatefulWidget {
  const _TierSheet({
    required this.event,
    required this.tiers,
    required this.onContinue,
  });
  final Event event;
  final List<TicketTier> tiers;
  final void Function(Map<TicketTier, int> selection) onContinue;

  @override
  State<_TierSheet> createState() => _TierSheetState();
}

class _TierSheetState extends State<_TierSheet> {
  final Map<TicketTier, int> _qty = {};

  int get _total => _qty.values.fold(0, (a, b) => a + b);
  double get _subtotal =>
      _qty.entries.fold(0, (a, e) => a + e.key.price * e.value);

  void _bump(TicketTier t, int delta) {
    setState(() {
      final cap = _capFor(t);
      final min = t.minPerOrder > 0 ? t.minPerOrder : 1;
      var next = ((_qty[t] ?? 0) + delta).clamp(0, cap);
      // Enforce the tier minimum so the backend never rejects a sub-minimum order:
      // the first increment jumps to the minimum; stepping below it clears the row.
      if (next > 0 && next < min) {
        next = delta > 0 ? (min <= cap ? min : 0) : 0;
      }
      if (next == 0) {
        _qty.remove(t);
      } else {
        _qty[t] = next;
      }
    });
  }

  int _capFor(TicketTier t) {
    final byOrder = t.maxPerOrder > 0 ? t.maxPerOrder : 10;
    return byOrder < t.remaining ? byOrder : t.remaining;
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final sellable = widget.tiers.where((t) => !t.soldOut).toList();

    return Container(
      decoration: BoxDecoration(
        color: c.overlay,
        borderRadius: const BorderRadius.vertical(
          top: Radius.circular(T.radius2xl),
        ),
        border: Border.all(color: c.border),
      ),
      padding: EdgeInsets.only(
        left: 16,
        right: 16,
        top: 12,
        bottom: MediaQuery.of(context).viewInsets.bottom + 16,
      ),
      child: SafeArea(
        top: false,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Center(
              child: Container(
                width: 40,
                height: 4,
                margin: const EdgeInsets.only(bottom: 12),
                decoration: BoxDecoration(
                  color: c.border,
                  borderRadius: BorderRadius.circular(4),
                ),
              ),
            ),
            Text(
              'Select tickets',
              style: TextStyle(
                color: c.textPrimary,
                fontSize: 18,
                fontWeight: FontWeight.w800,
              ),
            ),
            const SizedBox(height: 12),
            if (sellable.isEmpty)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 24),
                child: Text(
                  'All tickets for this event are sold out.',
                  textAlign: TextAlign.center,
                  style: TextStyle(color: c.textSecondary),
                ),
              )
            else
              Flexible(
                child: ListView.separated(
                  shrinkWrap: true,
                  itemCount: sellable.length,
                  separatorBuilder: (_, _) => const SizedBox(height: 10),
                  itemBuilder: (context, i) {
                    final t = sellable[i];
                    final q = _qty[t] ?? 0;
                    return Container(
                      padding: const EdgeInsets.all(12),
                      decoration: BoxDecoration(
                        color: c.surface,
                        borderRadius: BorderRadius.circular(T.radiusLg),
                        border: Border.all(
                          color: q > 0 ? c.brand : c.border,
                          width: q > 0 ? 1.5 : 1,
                        ),
                      ),
                      child: Row(
                        children: [
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(
                                  t.name,
                                  style: TextStyle(
                                    color: c.textPrimary,
                                    fontWeight: FontWeight.w700,
                                  ),
                                ),
                                const SizedBox(height: 2),
                                Text(
                                  t.isFree ? 'Free' : formatMoney(t.price),
                                  style: TextStyle(
                                    color: c.brand,
                                    fontWeight: FontWeight.w700,
                                    fontSize: 13.5,
                                  ),
                                ),
                              ],
                            ),
                          ),
                          _Stepper(
                            value: q,
                            onMinus: q > 0 ? () => _bump(t, -1) : null,
                            onPlus: q < _capFor(t) ? () => _bump(t, 1) : null,
                          ),
                        ],
                      ),
                    );
                  },
                ),
              ),
            const SizedBox(height: 14),
            Row(
              children: [
                Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      '$_total ticket${_total == 1 ? '' : 's'}',
                      style: TextStyle(color: c.textSecondary, fontSize: 12.5),
                    ),
                    Text(
                      formatMoney(_subtotal),
                      style: TextStyle(
                        color: c.textPrimary,
                        fontSize: 18,
                        fontWeight: FontWeight.w800,
                      ),
                    ),
                  ],
                ),
                const SizedBox(width: 16),
                Expanded(
                  child: BrandButton(
                    label: 'Continue',
                    onPressed: _total == 0
                        ? null
                        : () {
                            final selection = Map<TicketTier, int>.from(_qty);
                            Navigator.of(context).pop();
                            widget.onContinue(selection);
                          },
                  ),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

class _Stepper extends StatelessWidget {
  const _Stepper({required this.value, this.onMinus, this.onPlus});
  final int value;
  final VoidCallback? onMinus;
  final VoidCallback? onPlus;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    Widget btn(IconData icon, VoidCallback? onTap) => InkWell(
      borderRadius: BorderRadius.circular(T.radiusMd),
      onTap: onTap,
      child: Container(
        width: 34,
        height: 34,
        decoration: BoxDecoration(
          color: onTap == null ? c.surface : c.surfaceElevated,
          borderRadius: BorderRadius.circular(T.radiusMd),
          border: Border.all(color: c.border),
        ),
        child: Icon(
          icon,
          size: 16,
          color: onTap == null ? c.textTertiary : c.textPrimary,
        ),
      ),
    );
    return Row(
      children: [
        btn(Icons.remove, onMinus),
        SizedBox(
          width: 36,
          child: Center(
            child: Text(
              '$value',
              style: TextStyle(
                color: c.textPrimary,
                fontWeight: FontWeight.w700,
              ),
            ),
          ),
        ),
        btn(Icons.add, onPlus),
      ],
    );
  }
}
