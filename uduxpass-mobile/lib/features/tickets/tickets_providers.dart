import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../api/models.dart';
import '../../auth/auth_controller.dart';

/// The signed-in buyer's tickets (list view — QR token stripped by the API).
final myTicketsProvider = FutureProvider.autoDispose<List<Ticket>>((ref) async {
  // Rebuild whenever auth changes so logout clears the list.
  ref.watch(authProvider);
  final api = ref.watch(apiProvider);
  return api.myTickets();
});

/// A single ticket including its qr_code_data JWT (detail endpoint).
final ticketProvider =
    FutureProvider.autoDispose.family<Ticket, String>((ref, id) async {
  final api = ref.watch(apiProvider);
  return api.ticket(id);
});

/// The signed-in buyer's orders.
final myOrdersProvider = FutureProvider.autoDispose<List<Order>>((ref) async {
  ref.watch(authProvider);
  final api = ref.watch(apiProvider);
  return api.myOrders();
});
