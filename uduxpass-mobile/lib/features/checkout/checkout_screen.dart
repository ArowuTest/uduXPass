import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import '../../theme/icons.dart';

import '../../api/api_client.dart';
import '../../api/models.dart';
import '../../auth/auth_controller.dart';
import '../../theme/app_theme.dart';
import '../../theme/tokens.dart';
import '../../widgets/app_card.dart';
import '../../widgets/brand_button.dart';
import '../../widgets/money.dart';
import '../../widgets/spinner.dart';
import '../cart.dart';

/// Review & Pay. Two entry points:
///  - Normal checkout: creates a new order from the pending cart (the
///    inventory hold starts at order creation — same as web).
///  - Resume: [resumeOrderId] set (from the Orders tab's "Pay now" on an
///    already-pending order) — fetches that existing order instead of
///    creating a new one, so a buyer can finish paying for an order they
///    started earlier without double-holding inventory.
/// Either way, this then shows the hold countdown and initiates Paystack/MoMo.
class CheckoutScreen extends ConsumerStatefulWidget {
  const CheckoutScreen({super.key, this.resumeOrderId});
  final String? resumeOrderId;

  @override
  ConsumerState<CheckoutScreen> createState() => _CheckoutScreenState();
}

class _CheckoutScreenState extends ConsumerState<CheckoutScreen> {
  Order? _order;
  String? _error;
  bool _initiating = false;
  String _method = 'paystack';
  final _momoPhoneCtrl = TextEditingController();

  // Live MoMo-discount eligibility, mirroring the web checkout: advisory
  // only — the backend re-verifies and applies the discount authoritatively
  // at payment-initiate time regardless of what this shows.
  double _momoDiscountPercent = 0;
  bool _checkingMomoEligibility = false;
  Timer? _eligibilityDebounce;

  Timer? _tick;
  Duration _remaining = Duration.zero;

  @override
  void initState() {
    super.initState();
    Future.microtask(
        widget.resumeOrderId != null ? _resumeOrder : _createOrder);
  }

  Future<void> _resumeOrder() async {
    try {
      final api = ref.read(apiProvider);
      final order = await api.order(widget.resumeOrderId!);
      if (!mounted) return;
      if (order.status != 'pending') {
        setState(() => _error = order.status == 'paid' || order.status == 'confirmed'
            ? 'This order is already paid.'
            : 'This order can no longer be paid for (${order.status}).');
        return;
      }
      setState(() => _order = order);
      _startCountdown(order);
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } catch (e) {
      if (mounted) setState(() => _error = e.toString());
    }
  }

  @override
  void dispose() {
    _tick?.cancel();
    _eligibilityDebounce?.cancel();
    _momoPhoneCtrl.dispose();
    super.dispose();
  }

  void _onMomoPhoneChanged(String value) {
    _eligibilityDebounce?.cancel();
    setState(() => _momoDiscountPercent = 0);
    final event = ref.read(cartProvider).event;
    if (event == null || !event.momoDiscountEnabled) return;
    final digits = value.replaceAll(RegExp(r'\D'), '');
    if (digits.length < 10) return;
    setState(() => _checkingMomoEligibility = true);
    _eligibilityDebounce = Timer(const Duration(milliseconds: 500), () async {
      try {
        final api = ref.read(apiProvider);
        final (eligible, percent) =
            await api.checkMomoEligibility(event.id, value.trim());
        if (!mounted) return;
        setState(() => _momoDiscountPercent = eligible ? percent : 0);
      } catch (_) {
        if (mounted) setState(() => _momoDiscountPercent = 0);
      } finally {
        if (mounted) setState(() => _checkingMomoEligibility = false);
      }
    });
  }

  Future<void> _createOrder() async {
    final cart = ref.read(cartProvider);
    if (cart.isEmpty) {
      if (mounted) context.go('/');
      return;
    }
    try {
      final api = ref.read(apiProvider);
      final order = await api.createOrder(
        cart.event!.id,
        [
          for (final l in cart.lines)
            OrderLine(tierId: l.tier.id, quantity: l.quantity)
        ],
      );
      if (!mounted) return;
      setState(() => _order = order);
      _startCountdown(order);
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() => _error = e.code == 'QUEUE_REQUIRED'
          ? 'This event is using a waiting room — please join the queue on the event page first.'
          : e.message);
    } catch (e) {
      if (mounted) setState(() => _error = e.toString());
    }
  }

  void _startCountdown(Order order) {
    final expires = order.expiresAt;
    if (expires == null) return;
    _tick?.cancel();
    _tick = Timer.periodic(const Duration(seconds: 1), (_) {
      final left = expires.difference(DateTime.now());
      if (!mounted) return;
      setState(() => _remaining = left.isNegative ? Duration.zero : left);
      if (left.isNegative) _tick?.cancel();
    });
  }

  bool get _expired =>
      _order?.expiresAt != null && _remaining == Duration.zero && _tick != null && !_tick!.isActive;

  double get _momoDiscountAmount => _order == null || _momoDiscountPercent <= 0
      ? 0
      : _order!.totalAmount * (_momoDiscountPercent / 100);

  double get _displayTotal =>
      _order == null ? 0 : _order!.totalAmount - _momoDiscountAmount;

  Future<void> _pay() async {
    final order = _order;
    if (order == null || _initiating) return;
    setState(() {
      _initiating = true;
      _error = null;
    });
    try {
      final api = ref.read(apiProvider);
      final init = await api.initiatePayment(
        orderId: order.id,
        method: _method,
        phone: _method == 'momo' ? _momoPhoneCtrl.text.trim() : null,
      );
      if (!mounted) return;
      ref.read(cartProvider.notifier).clear();
      final qp = <String, String>{
        'paymentId': init.id.isNotEmpty ? init.id : init.reference,
        'orderId': order.id,
        'method': _method,
        if (init.paymentUrl != null) 'url': init.paymentUrl!,
      };
      context.pushReplacement(
          Uri(path: '/pay', queryParameters: qp).toString());
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } catch (e) {
      if (mounted) setState(() => _error = e.toString());
    } finally {
      if (mounted) setState(() => _initiating = false);
    }
  }

  String _fmt(Duration d) =>
      '${d.inMinutes.remainder(60).toString().padLeft(2, '0')}:${d.inSeconds.remainder(60).toString().padLeft(2, '0')}';

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final cart = ref.watch(cartProvider);
    final auth = ref.watch(authProvider);

    if (!auth.isAuthenticated && !auth.initializing) {
      // Safety net: checkout requires login.
      return Scaffold(
        appBar: AppBar(title: const Text('Checkout')),
        body: Center(
          child: Padding(
            padding: const EdgeInsets.all(24),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Text('Please sign in to complete your order.',
                    style: TextStyle(color: c.textSecondary)),
                const SizedBox(height: 16),
                BrandButton(
                    label: 'Sign in',
                    expand: false,
                    onPressed: () =>
                        context.push('/login?redirect=/checkout')),
              ],
            ),
          ),
        ),
      );
    }

    return Scaffold(
      appBar: AppBar(title: const Text('Review & Pay')),
      body: _error != null && _order == null
          ? ErrorRetry(message: _error!, onRetry: () {
              setState(() => _error = null);
              widget.resumeOrderId != null ? _resumeOrder() : _createOrder();
            })
          : _order == null
              ? const Spinner()
              : ListView(
                  padding: const EdgeInsets.all(16),
                  children: [
                    // ── Hold countdown ─────────────────────────────
                    if (_order!.expiresAt != null)
                      Container(
                        margin: const EdgeInsets.only(bottom: 14),
                        padding: const EdgeInsets.all(12),
                        decoration: BoxDecoration(
                          color: (_expired ? c.error : c.warning)
                              .withValues(alpha: 0.12),
                          borderRadius: BorderRadius.circular(T.radiusLg),
                          border: Border.all(
                              color: (_expired ? c.error : c.warning)
                                  .withValues(alpha: 0.4)),
                        ),
                        child: Row(
                          children: [
                            Icon(AppIcons.clock,
                                size: 16,
                                color: _expired ? c.error : c.warning),
                            const SizedBox(width: 8),
                            Expanded(
                              child: Text(
                                _expired
                                    ? 'Your ticket hold has expired — go back and reselect.'
                                    : 'Tickets held for ${_fmt(_remaining)}',
                                style: TextStyle(
                                    color:
                                        _expired ? c.error : c.warning,
                                    fontWeight: FontWeight.w600,
                                    fontSize: 13.5),
                              ),
                            ),
                          ],
                        ),
                      ),

                    // ── Order summary ──────────────────────────────
                    AppCard(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                              cart.event?.name ??
                                  _order!.eventName ??
                                  'Your order',
                              style: TextStyle(
                                  color: c.textPrimary,
                                  fontWeight: FontWeight.w800,
                                  fontSize: 16)),
                          const SizedBox(height: 12),
                          if (cart.lines.isNotEmpty)
                            ...cart.lines.map(
                              (l) => Padding(
                                padding: const EdgeInsets.only(bottom: 8),
                                child: Row(
                                  children: [
                                    Expanded(
                                      child: Text(
                                          '${l.quantity} × ${l.tier.name}',
                                          style: TextStyle(
                                              color: c.textSecondary)),
                                    ),
                                    Text(formatMoney(l.subtotal),
                                        style: TextStyle(
                                            color: c.textPrimary,
                                            fontWeight: FontWeight.w600)),
                                  ],
                                ),
                              ),
                            )
                          else
                            Padding(
                              padding: const EdgeInsets.only(bottom: 8),
                              child: Text(
                                _order!.ticketCount != null
                                    ? '${_order!.ticketCount} ticket(s)'
                                    : 'Resuming your pending order',
                                style: TextStyle(color: c.textSecondary),
                              ),
                            ),
                          Divider(color: c.border, height: 20),
                          if (_momoDiscountAmount > 0)
                            Padding(
                              padding: const EdgeInsets.only(bottom: 6),
                              child: Row(
                                children: [
                                  Expanded(
                                    child: Text(
                                        'MoMo discount (${_momoDiscountPercent.toStringAsFixed(_momoDiscountPercent % 1 == 0 ? 0 : 1)}%)',
                                        style: TextStyle(
                                            color: c.success,
                                            fontSize: 13,
                                            fontWeight: FontWeight.w600)),
                                  ),
                                  Text('−${formatMoney(_momoDiscountAmount)}',
                                      style: TextStyle(
                                          color: c.success,
                                          fontWeight: FontWeight.w600)),
                                ],
                              ),
                            ),
                          Row(
                            children: [
                              Expanded(
                                child: Text('Total (incl. booking fee)',
                                    style: TextStyle(
                                        color: c.textSecondary,
                                        fontSize: 13)),
                              ),
                              Text(formatMoney(_displayTotal),
                                  style: TextStyle(
                                      color: c.brand,
                                      fontWeight: FontWeight.w800,
                                      fontSize: 18)),
                            ],
                          ),
                          Padding(
                            padding: const EdgeInsets.only(top: 4),
                            child: Text('Order ${_order!.code}',
                                style: TextStyle(
                                    color: c.textTertiary,
                                    fontSize: 11.5)),
                          ),
                        ],
                      ),
                    ),
                    const SizedBox(height: 16),

                    // ── Payment method ─────────────────────────────
                    Text('Pay with',
                        style: TextStyle(
                            color: c.textPrimary,
                            fontWeight: FontWeight.w700,
                            fontSize: 15)),
                    const SizedBox(height: 10),
                    _MethodTile(
                      icon: AppIcons.creditCard,
                      title: 'Card (Paystack)',
                      subtitle: 'Visa, Mastercard, Verve — secure checkout',
                      selected: _method == 'paystack',
                      onTap: () => setState(() => _method = 'paystack'),
                    ),
                    const SizedBox(height: 8),
                    _MethodTile(
                      icon: AppIcons.smartphone,
                      title: 'MTN MoMo',
                      subtitle: 'Approve the prompt on your phone',
                      selected: _method == 'momo',
                      onTap: () => setState(() => _method = 'momo'),
                    ),
                    if (_method == 'momo') ...[
                      const SizedBox(height: 10),
                      TextField(
                        controller: _momoPhoneCtrl,
                        keyboardType: TextInputType.phone,
                        onChanged: _onMomoPhoneChanged,
                        decoration: const InputDecoration(
                          hintText: 'MoMo phone number',
                          prefixIcon: Icon(AppIcons.phone, size: 18),
                        ),
                      ),
                      if (_checkingMomoEligibility) ...[
                        const SizedBox(height: 8),
                        Text('Checking for a MoMo discount…',
                            style: TextStyle(
                                color: c.textTertiary, fontSize: 12)),
                      ] else if (_momoDiscountPercent > 0) ...[
                        const SizedBox(height: 8),
                        Text(
                            '🎉 ${_momoDiscountPercent.toStringAsFixed(_momoDiscountPercent % 1 == 0 ? 0 : 1)}% MoMo discount applied',
                            style: TextStyle(
                                color: c.success,
                                fontSize: 12,
                                fontWeight: FontWeight.w600)),
                      ],
                    ],
                    if (_error != null) ...[
                      const SizedBox(height: 14),
                      Text(_error!,
                          style:
                              TextStyle(color: c.error, fontSize: 13)),
                    ],
                    const SizedBox(height: 20),
                    BrandButton(
                      label:
                          'Pay ${formatMoney(_displayTotal)}',
                      icon: AppIcons.lock,
                      loading: _initiating,
                      onPressed: _expired || _initiating ? null : _pay,
                    ),
                    const SizedBox(height: 10),
                    Center(
                      child: Text(
                        'Payments are processed securely. You have 10 minutes\nto complete payment after checkout.',
                        textAlign: TextAlign.center,
                        style: TextStyle(
                            color: c.textTertiary, fontSize: 11.5),
                      ),
                    ),
                  ],
                ),
    );
  }
}

class _MethodTile extends StatelessWidget {
  const _MethodTile({
    required this.icon,
    required this.title,
    required this.subtitle,
    required this.selected,
    required this.onTap,
  });
  final IconData icon;
  final String title;
  final String subtitle;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    return InkWell(
      borderRadius: BorderRadius.circular(T.radiusLg),
      onTap: onTap,
      child: Container(
        padding: const EdgeInsets.all(14),
        decoration: BoxDecoration(
          color: c.surface,
          borderRadius: BorderRadius.circular(T.radiusLg),
          border: Border.all(
              color: selected ? c.brand : c.border,
              width: selected ? 1.5 : 1),
        ),
        child: Row(
          children: [
            Icon(icon, size: 20, color: selected ? c.brand : c.textSecondary),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(title,
                      style: TextStyle(
                          color: c.textPrimary,
                          fontWeight: FontWeight.w700)),
                  Text(subtitle,
                      style: TextStyle(
                          color: c.textTertiary, fontSize: 12)),
                ],
              ),
            ),
            Icon(
              selected
                  ? Icons.radio_button_checked
                  : Icons.radio_button_off,
              color: selected ? c.brand : c.textTertiary,
              size: 20,
            ),
          ],
        ),
      ),
    );
  }
}
