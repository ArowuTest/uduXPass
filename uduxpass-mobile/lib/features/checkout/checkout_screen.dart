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
import '../../config.dart';
import '../cart.dart';
import '../events/events_providers.dart';

/// Review & Pay. The event's enable_paystack / enable_momo switches are
/// authoritative for what the mobile app presents. The backend rechecks them
/// during payment initiation, so the client is usability defence, not the only
/// enforcement boundary.
class CheckoutScreen extends ConsumerStatefulWidget {
  const CheckoutScreen({super.key, this.resumeOrderId, this.recover = false});
  final bool recover;
  final String? resumeOrderId;

  @override
  ConsumerState<CheckoutScreen> createState() => _CheckoutScreenState();
}

class _CheckoutScreenState extends ConsumerState<CheckoutScreen> {
  Order? _order;
  Event? _event;
  String? _error;
  bool _initiating = false;
  bool _creating = false;
  bool _reservationUncertain = false;
  bool _pricesChanged = false;
  int _eligibilityGeneration = 0;
  bool _attendeesConfirmed = false;
  bool _allMine = true;
  final Map<String, TextEditingController> _attendeeEmails = {};
  final Set<String> _otherAttendees = {};
  String _method = 'paystack';
  final _momoPhoneCtrl = TextEditingController();

  double _momoDiscountPercent = 0;
  bool _checkingMomoEligibility = false;
  Timer? _eligibilityDebounce;

  Timer? _tick;
  Duration _remaining = Duration.zero;

  @override
  void initState() {
    super.initState();
    final cartEvent = ref.read(cartProvider).event;
    if (cartEvent != null) {
      _event = cartEvent;
      _selectAvailableMethod(cartEvent);
    }
    // A new reservation must follow an explicit attendee declaration.
    if (widget.resumeOrderId != null) Future.microtask(_resumeOrder);
  }

  void _selectAvailableMethod(Event event) {
    if (event.enablePaystack) {
      _method = 'paystack';
    } else if (event.enableMomo) {
      _method = 'momo';
    } else {
      _method = '';
    }
  }

  bool _methodAllowed(Event? event, String method) {
    if (event == null) return false;
    if (method == 'paystack') return event.enablePaystack;
    if (method == 'momo') return event.enableMomo;
    return false;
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
      if (order.eventId == null || order.eventId!.isEmpty) {
        setState(() => _error =
            'Unable to verify which payment methods are enabled for this order.');
        return;
      }

      // A resumed order has no cart event in memory. Fetch the event before
      // showing payment controls so disabled methods never reappear on resume.
      final event = await api.event(order.eventId!);
      if (!mounted) return;
      setState(() {
        _order = order;
        _event = event;
        _selectAvailableMethod(event);
        if (!event.hasPaymentMethod) {
          _error = 'Payments are not currently enabled for this event.';
        }
      });
      _startCountdown(order);
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } catch (_) {
      if (mounted) {
        setState(() => _error =
            'Unable to verify the payment options for this order. Please retry.');
      }
    }
  }

  @override
  void dispose() {
    _tick?.cancel();
    _eligibilityDebounce?.cancel();
    _momoPhoneCtrl.dispose();
    for (final controller in _attendeeEmails.values) {
      controller.dispose();
    }
    super.dispose();
  }

  void _onMomoPhoneChanged(String value) {
    _eligibilityDebounce?.cancel();
    final generation = ++_eligibilityGeneration;
    setState(() {
      _momoDiscountPercent = 0;
      _checkingMomoEligibility = false;
    });
    final event = _event ?? ref.read(cartProvider).event;
    if (event == null || !event.enableMomo || !event.momoDiscountEnabled) return;
    final digits = value.replaceAll(RegExp(r'\D'), '');
    if (digits.length < 10) return;
    setState(() => _checkingMomoEligibility = true);
    _eligibilityDebounce = Timer(const Duration(milliseconds: 500), () async {
      try {
        final api = ref.read(apiProvider);
        final (eligible, percent) =
            await api.checkMomoEligibility(event.id, value.trim());
        if (!mounted || generation != _eligibilityGeneration) return;
        setState(() => _momoDiscountPercent = eligible ? percent : 0);
      } catch (_) {
        if (mounted && generation == _eligibilityGeneration) {
          setState(() => _momoDiscountPercent = 0);
        }
      } finally {
        if (mounted && generation == _eligibilityGeneration) {
          setState(() => _checkingMomoEligibility = false);
        }
      }
    });
  }

  Future<void> _createOrder() async {
    if (_creating || _pricesChanged || _reservationUncertain || _order != null || !_attendeesConfirmed) return;
    final auth = ref.read(authProvider);
    if (auth.user == null ||
        !(auth.user!.emailVerified || auth.user!.phoneVerified)) {
      setState(() => _error = 'Verify your account before reserving tickets.');
      return;
    }
    final cart = ref.read(cartProvider);
    if (cart.isEmpty) {
      if (mounted) context.go('/');
      return;
    }
    final event = cart.event!;
    _event = event;
    _selectAvailableMethod(event);
    if (!event.hasPaymentMethod) {
      if (mounted) {
        setState(() =>
            _error = 'Payments are not currently enabled for this event.');
      }
      return;
    }

    setState(() { _creating = true; _error = null; });
    try {
      final lines = [
        for (final l in cart.lines)
          OrderLine(tierId: l.tier.id, quantity: l.quantity,
            beneficiaries: [
              for (var i = 0; i < l.quantity; i++)
                if (!_allMine && _otherAttendees.contains('${l.tier.id}:$i'))
                  TicketBeneficiary.other(_attendeeEmails['${l.tier.id}:$i']?.text ?? '')
                else
                  const TicketBeneficiary.self(),
            ]),
      ];
      // Validate all declarations before issuing a network request.
      for (final line in lines) { line.toJson(); }
      final api = ref.read(apiProvider);
      final order = await api.createOrder(event.id, lines,
          userId: auth.user!.id,
          unitPricesMinor: {
            for (final line in cart.lines)
              line.tier.id: (line.tier.price * 100).round(),
          });
      if (!mounted) return;
      setState(() => _order = order);
      _startCountdown(order);
    } on ApiException catch (e) {
      if (!mounted) return;
      if (e.priceChanged) {
        setState(() {
          _pricesChanged = true;
          _attendeesConfirmed = false;
          _error = 'Ticket prices changed. Review the event and choose tickets again.';
        });
        return;
      }
      if (e.code == "RESERVATION_RECOVERY_REQUIRED" || e.statusCode == null || e.statusCode! >= 500 || (e.statusCode == 409 && e.message != "Insufficient inventory")) {
        setState(() {
          _reservationUncertain = true;
          _error = 'Recover the original reservation before creating another. No new reservation key will be generated.';
        });
        return;
      }
      setState(() => _error = e.code == 'QUEUE_REQUIRED'
          ? 'This event is using a waiting room — please join the queue on the event page first.'
          : e.message);
    } on ArgumentError catch (_) {
      if (mounted) setState(() => _error = 'Enter a valid verified email for each other attendee.');
    } catch (_) {
      if (mounted) {
        setState(() {
          _reservationUncertain = true;
          _error = 'We could not confirm your reservation. Recover the original request before making another.';
        });
      }
    } finally {
      if (mounted) setState(() => _creating = false);
    }
  }

  Future<void> _recoverReservation() async {
    final user = ref.read(authProvider).user;
    if (user == null || _creating) return;
    setState(() { _creating = true; _error = null; });
    try {
      final api = ref.read(apiProvider);
      final order = await api.recoverReservation(user.id);
      if (!mounted || ref.read(authProvider).user?.id != user.id) return;
      if (order.status != 'pending') {
        setState(() => _error = 'Original order recovered. See My Tickets > Orders.');
        return;
      }
      context.pushReplacement(Uri(path: '/checkout',
          queryParameters: {'resumeOrderId': order.id}).toString());
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } catch (_) {
      if (mounted) setState(() => _error = 'Recovery is unavailable. Your original request is retained.');
    } finally {
      if (mounted) setState(() => _creating = false);
    }
  }

  void _startCountdown(Order order) {
    final expires = order.expiresAt;
    if (expires == null) return;
    _tick?.cancel();
    final initial = expires.difference(DateTime.now());
    if (mounted) {
      setState(() => _remaining =
          initial.isNegative ? Duration.zero : initial);
    }
    _tick = Timer.periodic(const Duration(seconds: 1), (_) {
      final left = expires.difference(DateTime.now());
      if (!mounted) return;
      setState(() => _remaining = left.isNegative ? Duration.zero : left);
      if (left <= Duration.zero) _tick?.cancel();
    });
  }

  bool get _expired =>
      _order?.expiresAt != null && !_order!.expiresAt!.isAfter(DateTime.now());

  // The MoMo discount only applies to the MoMo payment path (the backend applies
  // it only there). Gate on _method so selecting "Card (Paystack)" after entering
  // a MoMo number doesn't show a discounted total the buyer won't actually get.
  double get _momoDiscountAmount => _order == null || _momoDiscountPercent <= 0 || _method != 'momo'
      ? 0
      : ((_order!.totalAmount * 100).round() - _amountMinor) / 100;

  int get _amountMinor => _order == null ? 0 :
      (_order!.totalAmount * (100 - (_method == 'momo' ? _momoDiscountPercent : 0))).round();

  double get _displayTotal => _amountMinor / 100;

  bool get _discountPending => _method == 'momo' && _checkingMomoEligibility;

  Future<void> _pay() async {
    final order = _order;
    final event = _event;
    if (order == null || _initiating || _expired || _discountPending) return;
    final amountMinor = _amountMinor;
    if (_method == 'paystack' && ref.read(authProvider).user?.emailVerified != true) {
      setState(() => _error = 'Add and verify your email in Profile before paying by card, or choose MTN MoMo if available.');
      return;
    }
    if (!_methodAllowed(event, _method)) {
      setState(() => _error =
          'That payment method is not enabled for this event.');
      return;
    }
    if (_method == 'momo' && _momoPhoneCtrl.text.trim().isEmpty) {
      setState(() => _error = 'Enter the MoMo phone number to continue.');
      return;
    }

    setState(() {
      _initiating = true;
      _error = null;
    });
    try {
      final api = ref.read(apiProvider);
      final current = await api.order(order.id);
      if (!mounted) return;
      if (current.paymentRecovery.isNotEmpty) {
        setState(() => _error = 'An earlier payment is unresolved. Check its status in My Tickets > Orders. Do not pay again.');
        return;
      }
      if (current.id != order.id || current.status != 'pending' ||
          current.eventId != order.eventId || current.currency != AppConfig.currencyCode ||
          order.currency != current.currency || current.totalAmount != order.totalAmount ||
          amountMinor <= 0 || _expired) {
        setState(() => _error = 'Order details changed. Review this order in My Tickets before paying.');
        return;
      }
      final init = await api.initiatePayment(
        amountMinor: amountMinor,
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
      if (mounted) {
        if (e.code == 'payment_offer_changed' && _method == 'momo') {
          _onMomoPhoneChanged(_momoPhoneCtrl.text);
        }
        setState(() => _error = e.code == 'payment_in_progress' || e.statusCode == null || e.statusCode! >= 500
            ? 'Payment could not be confirmed. Check My Tickets > Orders before paying again.'
            : e.message);
      }
    } catch (_) {
      if (mounted) {
        setState(() => _error = 'Payment could not be confirmed. Check My Tickets > Orders before paying again.');
      }
    } finally {
      if (mounted) setState(() => _initiating = false);
    }
  }

  Widget _attendeeField(CartLine line, int index) {
    final key = '${line.tier.id}:$index';
    final other = _otherAttendees.contains(key);
    return Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
      SwitchListTile(
        title: Text('${line.tier.name} - ticket ${index + 1}'),
        subtitle: Text(other ? 'Another verified attendee' : 'My account'),
        value: other,
        onChanged: _creating ? null : (value) => setState(() {
          if (value) { _otherAttendees.add(key); } else { _otherAttendees.remove(key); }
          _attendeesConfirmed = false;
        }),
      ),
      if (other) TextField(
        key: ValueKey(key),
        controller: _attendeeEmails.putIfAbsent(key, TextEditingController.new),
        enabled: !_creating,
        keyboardType: TextInputType.emailAddress,
        decoration: const InputDecoration(labelText: 'Verified attendee email'),
        onChanged: (_) => setState(() => _attendeesConfirmed = false),
      ),
    ]);
  }

  String _fmt(Duration d) =>
      '${d.inMinutes.remainder(60).toString().padLeft(2, '0')}:${d.inSeconds.remainder(60).toString().padLeft(2, '0')}';

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final cart = ref.watch(cartProvider);
    final auth = ref.watch(authProvider);
    final event = _event ?? cart.event;
    final paystackEnabled = event?.enablePaystack == true;
    final momoEnabled = event?.enableMomo == true;
    final hasPaymentMethod = paystackEnabled || momoEnabled;

    if (!auth.isAuthenticated && !auth.initializing) {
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

    if (auth.initializing) {
      return Scaffold(appBar: AppBar(title: const Text('Checkout')), body: const Spinner());
    }
    if (_order == null && (widget.recover || _reservationUncertain)) {
      return Scaffold(
        appBar: AppBar(title: const Text('Recover reservation')),
        body: ListView(padding: const EdgeInsets.all(16), children: [
          const Text('Retry the exact original reservation request. If it already succeeded, the existing order will be returned. No new reservation key is generated.'),
          if (_error != null) Text(_error!, style: TextStyle(color: c.error)),
          const SizedBox(height: 16),
          BrandButton(label: 'Recover original reservation', loading: _creating,
              onPressed: _creating ? null : _recoverReservation),
          TextButton(onPressed: _creating ? null : () => context.go('/tickets'),
              child: const Text('View my orders')),
        ]),
      );
    }
    if (_order == null && widget.resumeOrderId == null) {
      return Scaffold(
        appBar: AppBar(title: const Text('Choose attendees')),
        body: ListView(padding: const EdgeInsets.all(16), children: [
          Text(event?.name ?? 'Your tickets', style: const TextStyle(fontSize: 20, fontWeight: FontWeight.bold)),
          const SizedBox(height: 12),
          const Text('Every ticket must belong to a verified uduXPass account. Choose who will attend before reserving.'),
          if (cart.isEmpty) const Text('Your cart is empty. Return to the event to choose tickets.'),
          if (!cart.isEmpty) ...[
            for (final line in cart.lines)
              Text('${line.quantity} x ${line.tier.name} at ${formatMoney(line.tier.price)} each'),
            Text('Subtotal before fees: ${formatMoney(cart.subtotal)}'),
            SwitchListTile(
              title: Text('All ${cart.totalTickets} ticket(s) belong to my account'),
              value: _allMine,
              onChanged: _creating ? null : (value) => setState(() {
                _allMine = value; _attendeesConfirmed = false;
              }),
            ),
            if (!_allMine)
              for (final line in cart.lines)
                for (var i = 0; i < line.quantity; i++)
                  _attendeeField(line, i),
            CheckboxListTile(
              title: const Text('I confirm these are the intended ticket recipients.'),
              value: _attendeesConfirmed,
              onChanged: _creating ? null : (value) => setState(() => _attendeesConfirmed = value == true),
            ),
            if (_error != null) Text(_error!, style: TextStyle(color: c.error)),
            const SizedBox(height: 12),
            if (_pricesChanged)
              BrandButton(label: 'Review current prices', onPressed: () {
                final id = cart.event!.id;
                ref.invalidate(eventDetailProvider(id));
                ref.read(cartProvider.notifier).clear();
                context.go('/event/$id');
              })
            else
              BrandButton(label: 'Reserve tickets', loading: _creating,
                  onPressed: _creating || !_attendeesConfirmed ? null : _createOrder),
          ],
        ]),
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
                                    color: _expired ? c.error : c.warning,
                                    fontWeight: FontWeight.w600,
                                    fontSize: 13.5),
                              ),
                            ),
                          ],
                        ),
                      ),

                    AppCard(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                              event?.name ?? _order!.eventName ?? 'Your order',
                              style: TextStyle(
                                  color: c.textPrimary,
                                  fontWeight: FontWeight.w800,
                                  fontSize: 16)),
                          const SizedBox(height: 12),
                          if (widget.resumeOrderId == null && cart.lines.isNotEmpty)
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

                    Text('Pay with',
                        style: TextStyle(
                            color: c.textPrimary,
                            fontWeight: FontWeight.w700,
                            fontSize: 15)),
                    const SizedBox(height: 10),
                    if (!hasPaymentMethod)
                      Container(
                        padding: const EdgeInsets.all(14),
                        decoration: BoxDecoration(
                          color: c.warning.withValues(alpha: 0.12),
                          borderRadius: BorderRadius.circular(T.radiusLg),
                          border: Border.all(
                              color: c.warning.withValues(alpha: 0.4)),
                        ),
                        child: Text(
                          'Payments are not currently enabled for this event.',
                          style: TextStyle(
                              color: c.warning, fontWeight: FontWeight.w600),
                        ),
                      ),
                    if (paystackEnabled)
                      _MethodTile(
                        icon: AppIcons.creditCard,
                        title: 'Card (Paystack)',
                        subtitle: 'Visa, Mastercard, Verve — secure checkout',
                        selected: _method == 'paystack',
                        onTap: () { if (!_initiating) setState(() => _method = 'paystack'); },
                      ),
                    if (paystackEnabled && momoEnabled)
                      const SizedBox(height: 8),
                    if (momoEnabled)
                      _MethodTile(
                        icon: AppIcons.smartphone,
                        title: 'MTN MoMo',
                        subtitle: 'Approve the prompt on your phone',
                        selected: _method == 'momo',
                        onTap: () { if (!_initiating) setState(() => _method = 'momo'); },
                      ),
                    if (_method == 'paystack' && auth.user?.emailVerified != true) ...[
                      const SizedBox(height: 8),
                      const Text('Card payment requires a verified email. Add or verify your email in Profile, then return to this order.'),
                      TextButton(onPressed: () => context.push('/profile'), child: const Text('Open Profile')),
                    ],
                    if (_method == 'momo' && momoEnabled) ...[
                      const SizedBox(height: 10),
                      TextField(
                        controller: _momoPhoneCtrl,
                        enabled: !_initiating,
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
                          style: TextStyle(color: c.error, fontSize: 13)),
                    ],
                    const SizedBox(height: 20),
                    BrandButton(
                      label: 'Pay ${formatMoney(_displayTotal)}',
                      icon: AppIcons.lock,
                      loading: _initiating,
                      onPressed: _expired || _initiating || _discountPending || !hasPaymentMethod
                          ? null
                          : _pay,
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
