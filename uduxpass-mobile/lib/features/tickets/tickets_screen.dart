import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';
import '../../theme/icons.dart';

import '../../api/models.dart';
import '../../auth/auth_controller.dart';
import '../../theme/app_theme.dart';
import '../../theme/tokens.dart';
import '../../widgets/brand_button.dart';
import '../../widgets/money.dart';
import '../../widgets/spinner.dart';
import '../../widgets/stat_card.dart';
import '../../widgets/status_badge.dart';
import 'orders_screen.dart';
import 'tickets_providers.dart';

/// "My Tickets" tab: a Tickets/Orders split (mirroring the web dashboard),
/// with a shared sign-in prompt when logged out.
class TicketsScreen extends ConsumerWidget {
  const TicketsScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.colors;
    final auth = ref.watch(authProvider);

    if (!auth.isAuthenticated) {
      return Scaffold(
        appBar: AppBar(title: const Text('My Tickets')),
        body: Center(
          child: Padding(
            padding: const EdgeInsets.all(28),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Icon(AppIcons.ticket, size: 46, color: c.textTertiary),
                const SizedBox(height: 14),
                Text('Sign in to see your tickets',
                    style: TextStyle(
                        color: c.textPrimary,
                        fontSize: 17,
                        fontWeight: FontWeight.w700)),
                const SizedBox(height: 6),
                Text('Your purchased tickets and QR codes live here.',
                    textAlign: TextAlign.center,
                    style: TextStyle(color: c.textSecondary)),
                const SizedBox(height: 20),
                BrandButton(
                    label: 'Sign in',
                    expand: false,
                    onPressed: () =>
                        context.push('/login?redirect=/tickets')),
              ],
            ),
          ),
        ),
      );
    }

    return DefaultTabController(
      length: 2,
      child: Scaffold(
        appBar: AppBar(
          title: const Text('My Tickets'),
          actions: [
            TextButton(onPressed: () => context.push('/checkout?recover=1'),
                child: const Text('Recover order')),
          ],
          bottom: TabBar(
            labelColor: c.brand,
            unselectedLabelColor: c.textSecondary,
            indicatorColor: c.brand,
            tabs: const [Tab(text: 'Tickets'), Tab(text: 'Orders')],
          ),
        ),
        body: const TabBarView(
          children: [_TicketsTab(), OrdersScreen()],
        ),
      ),
    );
  }
}

class _TicketsTab extends ConsumerWidget {
  const _TicketsTab();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.colors;
    final tickets = ref.watch(myTicketsProvider);
    return RefreshIndicator(
      color: c.brand,
      onRefresh: () => ref.refresh(myTicketsProvider.future),
      child: tickets.when(
        loading: () => const Spinner(),
        error: (e, _) => ErrorRetry(
            message: 'Could not load your tickets.\n$e',
            onRetry: () => ref.invalidate(myTicketsProvider)),
        data: (items) {
          if (items.isEmpty) {
            return ListView(
              children: [
                const SizedBox(height: 120),
                Icon(AppIcons.ticket, size: 46, color: c.textTertiary),
                const SizedBox(height: 12),
                Center(
                  child: Text('No tickets yet',
                      style: TextStyle(
                          color: c.textPrimary,
                          fontSize: 17,
                          fontWeight: FontWeight.w700)),
                ),
                const SizedBox(height: 6),
                Center(
                  child: Text('Find an event and grab your first ticket.',
                      style: TextStyle(color: c.textSecondary)),
                ),
                const SizedBox(height: 18),
                Center(
                  child: BrandButton(
                      label: 'Browse events',
                      expand: false,
                      onPressed: () => context.go('/')),
                ),
              ],
            );
          }

          final now = DateTime.now();
          final attended = items
              .where((t) => t.eventDate != null && t.eventDate!.isBefore(now))
              .length;
          final upcomingTickets = items
              .where((t) => t.eventDate != null && !t.eventDate!.isBefore(now))
              .toList()
            ..sort((a, b) => a.eventDate!.compareTo(b.eventDate!));
          final totalSpent =
              items.fold<double>(0, (sum, t) => sum + (t.price ?? 0));
          final nextTicket =
              upcomingTickets.isNotEmpty ? upcomingTickets.first : null;

          return ListView(
            padding: const EdgeInsets.fromLTRB(16, 16, 16, 24),
            children: [
              _GreetingHeader(user: ref.watch(authProvider).user),
              const SizedBox(height: 16),
              Row(
                children: [
                  StatCard(value: '$attended', label: 'Attended'),
                  const SizedBox(width: 10),
                  StatCard(
                      value: '${upcomingTickets.length}', label: 'Upcoming'),
                  const SizedBox(width: 10),
                  StatCard(
                      value: formatMoney(totalSpent),
                      label: 'Total Spent',
                      accent: true),
                ],
              ),
              if (nextTicket != null) ...[
                const SizedBox(height: 20),
                _SectionLabel('NEXT EVENT'),
                const SizedBox(height: 10),
                _NextEventCard(ticket: nextTicket),
              ],
              const SizedBox(height: 20),
              _SectionLabel('YOUR TICKETS'),
              const SizedBox(height: 10),
              for (final t in items) ...[
                _TicketRow(ticket: t),
                if (t != items.last) const SizedBox(height: 12),
              ],
            ],
          );
        },
      ),
    );
  }
}

class _GreetingHeader extends StatelessWidget {
  const _GreetingHeader({required this.user});
  final UserProfile? user;

  static String _initials(String name) {
    final parts = name.trim().split(RegExp(r'\s+'));
    if (parts.isEmpty || parts.first.isEmpty) return 'U';
    if (parts.length == 1) return parts.first[0].toUpperCase();
    return (parts.first[0] + parts.last[0]).toUpperCase();
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final name = user?.displayName ?? 'there';
    return Row(
      children: [
        Container(
          width: 44,
          height: 44,
          decoration: const BoxDecoration(
              gradient: T.gradientBrand, shape: BoxShape.circle),
          child: Center(
            child: Text(
              _initials(name),
              style: const TextStyle(
                  color: Colors.white, fontSize: 15, fontWeight: FontWeight.w800),
            ),
          ),
        ),
        const SizedBox(width: 12),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text('Welcome back',
                  style: TextStyle(color: c.textTertiary, fontSize: 12)),
              Text(name,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                      color: c.textPrimary,
                      fontSize: 16,
                      fontWeight: FontWeight.w700)),
            ],
          ),
        ),
      ],
    );
  }
}

class _SectionLabel extends StatelessWidget {
  const _SectionLabel(this.label);
  final String label;
  @override
  Widget build(BuildContext context) => Text(
        label,
        style: TextStyle(
            color: context.colors.textTertiary,
            fontSize: 11,
            fontWeight: FontWeight.w700,
            letterSpacing: 1.2),
      );
}

/// Highlight card for the soonest-upcoming ticket. Deliberately has a single
/// "View Ticket" action — the mockup's "Get Directions" would need venue
/// coordinates the Ticket model doesn't carry, so it's omitted rather than
/// wired to nothing.
class _NextEventCard extends StatelessWidget {
  const _NextEventCard({required this.ticket});
  final Ticket ticket;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final days = ticket.eventDate!.difference(DateTime.now()).inDays;
    final daysLabel = days <= 0
        ? 'Today'
        : days == 1
            ? 'Tomorrow'
            : '$days days away';
    return Container(
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: BorderRadius.circular(T.radiusXl),
        border: Border.all(color: c.border),
        boxShadow: T.shadowSm,
      ),
      padding: const EdgeInsets.all(16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
            decoration: BoxDecoration(
              color: c.brand.withValues(alpha: 0.14),
              borderRadius: BorderRadius.circular(999),
              border: Border.all(color: c.brand.withValues(alpha: 0.4)),
            ),
            child: Text(daysLabel,
                style: TextStyle(
                    color: c.brand, fontSize: 11, fontWeight: FontWeight.w700)),
          ),
          const SizedBox(height: 10),
          Text(ticket.eventName ?? 'Your event',
              style: TextStyle(
                  color: c.textPrimary,
                  fontSize: 17,
                  fontWeight: FontWeight.w800)),
          const SizedBox(height: 8),
          Row(
            children: [
              Icon(AppIcons.calendarDays, size: 14, color: c.textTertiary),
              const SizedBox(width: 6),
              Text(
                  DateFormat('EEE, d MMM yyyy • h:mm a')
                      .format(ticket.eventDate!),
                  style: TextStyle(color: c.textSecondary, fontSize: 12.5)),
            ],
          ),
          if (ticket.venueName != null) ...[
            const SizedBox(height: 4),
            Row(
              children: [
                Icon(AppIcons.mapPin, size: 14, color: c.textTertiary),
                const SizedBox(width: 6),
                Expanded(
                  child: Text(ticket.venueName!,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(color: c.textSecondary, fontSize: 12.5)),
                ),
              ],
            ),
          ],
          const SizedBox(height: 14),
          BrandButton(
            label: 'View Ticket',
            icon: AppIcons.qrCode,
            onPressed: () => context.push('/ticket/${ticket.id}'),
          ),
        ],
      ),
    );
  }
}

class _TicketRow extends StatelessWidget {
  const _TicketRow({required this.ticket});
  final Ticket ticket;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final (label, variant) = switch (ticket.status) {
      'redeemed' => ('Used', BadgeVariant.neutral),
      'cancelled' => ('Cancelled', BadgeVariant.error),
      _ => ('Valid', BadgeVariant.success),
    };
    return InkWell(
      borderRadius: BorderRadius.circular(T.radiusXl),
      onTap: () => context.push('/ticket/${ticket.id}'),
      child: Container(
        padding: const EdgeInsets.all(16),
        decoration: BoxDecoration(
          color: c.surface,
          borderRadius: BorderRadius.circular(T.radiusXl),
          border: Border.all(color: c.border),
          boxShadow: T.shadowSm,
        ),
        child: Row(
          children: [
            Container(
              width: 46,
              height: 46,
              decoration: BoxDecoration(
                gradient: T.gradientBrand,
                borderRadius: BorderRadius.circular(T.radiusMd),
              ),
              child: const Icon(AppIcons.qrCode, color: Colors.white),
            ),
            const SizedBox(width: 14),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(ticket.eventName ?? 'Event ticket',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                          color: c.textPrimary,
                          fontWeight: FontWeight.w700,
                          fontSize: 15)),
                  const SizedBox(height: 3),
                  Text(
                    [
                      ticket.tierName,
                      if (ticket.eventDate != null)
                        DateFormat('d MMM yyyy').format(ticket.eventDate!),
                    ].whereType<String>().join(' • '),
                    style:
                        TextStyle(color: c.textSecondary, fontSize: 12.5),
                  ),
                  const SizedBox(height: 6),
                  Text(ticket.serial,
                      style: TextStyle(
                          color: c.textTertiary,
                          fontSize: 11,
                          fontFeatures: const [])),
                ],
              ),
            ),
            const SizedBox(width: 10),
            StatusBadge(label, variant: variant),
          ],
        ),
      ),
    );
  }
}
