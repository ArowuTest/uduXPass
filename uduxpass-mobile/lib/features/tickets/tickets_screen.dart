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
import '../../widgets/spinner.dart';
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
          return ListView.separated(
            padding: const EdgeInsets.all(16),
            itemCount: items.length,
            separatorBuilder: (_, _) => const SizedBox(height: 12),
            itemBuilder: (context, i) => _TicketRow(ticket: items[i]),
          );
        },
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
