import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../api/models.dart';

/// One tier selection inside the pending cart.
class CartLine {
  const CartLine({required this.tier, required this.quantity});
  final TicketTier tier;
  final int quantity;
  double get subtotal => tier.price * quantity;
}

/// The pending ticket selection: event + chosen tier quantities. Held in
/// memory so a logged-out buyer's picks survive the login redirect (mirrors
/// the web's "cart survives login" behavior — the mobile equivalent is that
/// this provider outlives the auth flow).
class Cart {
  const Cart({this.event, this.lines = const []});
  final Event? event;
  final List<CartLine> lines;

  bool get isEmpty => event == null || lines.isEmpty;
  int get totalTickets => lines.fold(0, (a, l) => a + l.quantity);
  double get subtotal => lines.fold(0, (a, l) => a + l.subtotal);
}

class CartController extends Notifier<Cart> {
  @override
  Cart build() => const Cart();

  void set(Event event, Map<TicketTier, int> selection) {
    state = Cart(
      event: event,
      lines: [
        for (final e in selection.entries)
          if (e.value > 0) CartLine(tier: e.key, quantity: e.value),
      ],
    );
  }

  void clear() => state = const Cart();
}

final cartProvider = NotifierProvider<CartController, Cart>(CartController.new);
