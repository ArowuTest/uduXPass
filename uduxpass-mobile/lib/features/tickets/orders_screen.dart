import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';

import '../../api/api_client.dart';
import '../../api/models.dart';
import '../../auth/auth_controller.dart';
import '../../theme/app_theme.dart';
import '../../theme/icons.dart';
import '../../theme/tokens.dart';
import '../../widgets/money.dart';
import '../../widgets/spinner.dart';
import '../../widgets/status_badge.dart';
import 'tickets_providers.dart';

/// Order history list. Buyers can cancel a still-pending (unpaid) order from
/// here; paid/expired/cancelled orders are display-only.
class OrdersScreen extends ConsumerWidget {
  const OrdersScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.colors;
    final auth = ref.watch(authProvider);

    if (!auth.isAuthenticated) {
      return Center(
        child: Padding(
          padding: const EdgeInsets.all(28),
          child: Text('Sign in to see your order history.',
              textAlign: TextAlign.center,
              style: TextStyle(color: c.textSecondary)),
        ),
      );
    }

    final orders = ref.watch(myOrdersProvider);
    return RefreshIndicator(
      color: c.brand,
      onRefresh: () => ref.refresh(myOrdersProvider.future),
      child: orders.when(
        loading: () => const Spinner(),
        error: (e, _) => ErrorRetry(
            message: 'Could not load your orders.\n$e',
            onRetry: () => ref.invalidate(myOrdersProvider)),
        data: (items) {
          if (items.isEmpty) {
            return ListView(
              children: [
                const SizedBox(height: 100),
                Center(
                  child: Text('No orders yet',
                      style: TextStyle(color: c.textSecondary)),
                ),
              ],
            );
          }
          return ListView.separated(
            padding: const EdgeInsets.all(16),
            itemCount: items.length,
            separatorBuilder: (_, _) => const SizedBox(height: 12),
            itemBuilder: (context, i) => _OrderRow(order: items[i]),
          );
        },
      ),
    );
  }
}

class _OrderRow extends ConsumerStatefulWidget {
  const _OrderRow({required this.order});
  final Order order;

  @override
  ConsumerState<_OrderRow> createState() => _OrderRowState();
}

class _OrderRowState extends ConsumerState<_OrderRow> {
  bool _cancelling = false;
  bool _checking = false;

  Future<void> _checkPayment() async {
    if (_checking) return;
    setState(() => _checking = true);
    try {
      final api = ref.read(apiProvider);
      final order = await api.order(widget.order.id);
      for (final payment in order.paymentRecovery) {
        if (payment.status == 'pending' && !payment.resolutionRequired) {
          await api.verifyPayment(payment.id);
        }
      }
      final current = await api.order(widget.order.id);
      if (!mounted) return;
      ref.invalidate(myOrdersProvider);
      final message = current.paymentRecovery.any((p) => p.resolutionRequired || p.overdue)
          ? 'Payment requires investigation. Contact support with your order reference. Do not pay again.'
          : current.paymentRecovery.isNotEmpty
              ? 'Payment is still being verified. Do not pay again.'
              : 'Order status: ${current.status}';
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(message)));
    } on ApiException catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(e.message)));
      }
    } finally {
      if (mounted) setState(() => _checking = false);
    }
  }

  (String, BadgeVariant) _statusStyle(String status) => switch (status) {
        'paid' || 'confirmed' => ('Paid', BadgeVariant.success),
        'pending' => ('Pending payment', BadgeVariant.warning),
        'expired' => ('Expired', BadgeVariant.neutral),
        'cancelled' => ('Cancelled', BadgeVariant.error),
        'refunded' => ('Refunded', BadgeVariant.info),
        _ => (status, BadgeVariant.neutral),
      };

  Future<void> _cancel() async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Cancel this order?'),
        content: const Text('Your held tickets will be released.'),
        actions: [
          TextButton(
              onPressed: () => Navigator.of(ctx).pop(false),
              child: const Text('Keep order')),
          TextButton(
              onPressed: () => Navigator.of(ctx).pop(true),
              child: const Text('Cancel order')),
        ],
      ),
    );
    if (confirmed != true) return;
    setState(() => _cancelling = true);
    try {
      final api = ref.read(apiProvider);
      await api.cancelOrder(widget.order.id);
      ref.invalidate(myOrdersProvider);
    } on ApiException catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text(e.message)));
      }
    } finally {
      if (mounted) setState(() => _cancelling = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final o = widget.order;
    final (label, variant) = _statusStyle(o.status);

    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: BorderRadius.circular(T.radiusXl),
        border: Border.all(color: c.border),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(o.eventName ?? 'Order ${o.code}',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                        color: c.textPrimary,
                        fontWeight: FontWeight.w700,
                        fontSize: 15)),
              ),
              StatusBadge(label, variant: variant),
            ],
          ),
          const SizedBox(height: 6),
          Text(
            [
              o.code,
              if (o.eventDate != null) DateFormat('d MMM yyyy').format(o.eventDate!),
              if (o.ticketCount != null) '${o.ticketCount} ticket(s)',
            ].join(' • '),
            style: TextStyle(color: c.textSecondary, fontSize: 12.5),
          ),
          if (o.status == 'pending' || o.status == 'expired' || o.status == 'cancelled')
            TextButton(
              onPressed: _checking ? null : _checkPayment,
              child: Text(_checking ? 'Checking payment...' : 'Check payment status'),
            ),
          const SizedBox(height: 10),
          Row(
            children: [
              Text(formatMoney(o.totalAmount),
                  style: TextStyle(
                      color: c.brand,
                      fontWeight: FontWeight.w800,
                      fontSize: 16)),
              const Spacer(),
              if (o.status == 'pending') ...[
                TextButton(
                  onPressed: _cancelling ? null : _cancel,
                  child: Text(_cancelling ? 'Cancelling…' : 'Cancel',
                      style: TextStyle(color: c.error, fontSize: 13)),
                ),
                TextButton(
                  onPressed: () =>
                      context.push('/checkout?resumeOrderId=${o.id}'),
                  child: Text('Pay now',
                      style: TextStyle(color: c.brand, fontSize: 13)),
                ),
              ] else if (o.status == 'paid' || o.status == 'confirmed')
                TextButton(
                  onPressed: () => context.go('/tickets'),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Icon(AppIcons.ticket, size: 14, color: c.brand),
                      const SizedBox(width: 4),
                      Text('View tickets',
                          style: TextStyle(color: c.brand, fontSize: 13)),
                    ],
                  ),
                ),
            ],
          ),
        ],
      ),
    );
  }
}
