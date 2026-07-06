/// Typed models for the uduXPass buyer API.
///
/// Parsing is deliberately tolerant — the same key fallbacks the web client
/// uses in normalizeEvent() (uduxpass-web/src/app/events/page.tsx): e.g.
/// `starts_at ?? event_date`, `event_image_url ?? banner_url`,
/// `tiers ?? ticket_tiers` — so both listing and detail payload shapes parse.
library;

DateTime? _date(dynamic v) {
  if (v == null) return null;
  if (v is String && v.isNotEmpty) return DateTime.tryParse(v)?.toLocal();
  return null;
}

double _num(dynamic v) {
  if (v is num) return v.toDouble();
  if (v is String) return double.tryParse(v) ?? 0;
  return 0;
}

int _int(dynamic v) {
  if (v is int) return v;
  if (v is num) return v.toInt();
  if (v is String) return int.tryParse(v) ?? 0;
  return 0;
}

String _str(dynamic v) => v is String ? v : (v?.toString() ?? '');

class Category {
  const Category({required this.id, required this.name, this.color});
  final String id;
  final String name;
  final String? color;

  factory Category.fromJson(Map<String, dynamic> j) => Category(
        id: _str(j['id']),
        name: _str(j['name']),
        color: j['color'] as String?,
      );
}

class TicketTier {
  const TicketTier({
    required this.id,
    required this.name,
    required this.price,
    required this.quota,
    required this.sold,
    required this.minPerOrder,
    required this.maxPerOrder,
    required this.isActive,
    this.description,
    this.seatingType,
  });

  final String id;
  final String name;
  final double price;
  final int quota; // 0 = unlimited
  final int sold;
  final int minPerOrder;
  final int maxPerOrder;
  final bool isActive;
  final String? description;
  final String? seatingType;

  bool get isFree => price <= 0;
  bool get soldOut => quota > 0 && sold >= quota;
  int get remaining => quota > 0 ? (quota - sold).clamp(0, quota) : 1 << 30;

  factory TicketTier.fromJson(Map<String, dynamic> j) => TicketTier(
        id: _str(j['id']),
        name: _str(j['name']),
        price: _num(j['price']),
        quota: _int(j['quota'] ?? j['quantity']),
        sold: _int(j['sold']),
        minPerOrder: _int(j['min_per_order'] ?? j['min_purchase']).clamp(1, 100),
        maxPerOrder: _int(j['max_per_order'] ?? j['max_purchase']),
        isActive: j['is_active'] != false,
        description: j['description'] as String?,
        seatingType: j['seating_type'] as String?,
      );
}

class Event {
  const Event({
    required this.id,
    required this.name,
    required this.slug,
    required this.venueName,
    required this.city,
    this.description,
    this.startsAt,
    this.endsAt,
    this.imageUrl,
    this.minPrice,
    this.categoryId,
    this.status,
    this.hasLivestream = false,
    this.livestreamUrl,
    this.tiers = const [],
  });

  final String id;
  final String name;
  final String slug;
  final String venueName;
  final String city;
  final String? description;
  final DateTime? startsAt;

  /// Resolved end (`ends_at` from the API — falls back to event_end_date /
  /// event_date). Drives the "event has ended → view-only" gate, mirroring web.
  final DateTime? endsAt;
  final String? imageUrl;
  final double? minPrice;
  final String? categoryId;
  final String? status;
  final bool hasLivestream;
  final String? livestreamUrl;
  final List<TicketTier> tiers;

  bool get hasEnded =>
      endsAt != null && endsAt!.isBefore(DateTime.now());

  factory Event.fromJson(Map<String, dynamic> j) {
    final rawTiers = (j['tiers'] ?? j['ticket_tiers']) as List<dynamic>?;
    final image = _str(j['event_image_url']).isNotEmpty
        ? _str(j['event_image_url'])
        : (_str(j['banner_url']).isNotEmpty
            ? _str(j['banner_url'])
            : _str(j['thumbnail_url']));
    return Event(
      id: _str(j['id']),
      name: _str(j['name']),
      slug: _str(j['slug']).isNotEmpty ? _str(j['slug']) : _str(j['id']),
      venueName:
          _str(j['venue'] ?? j['venue_name']).isNotEmpty ? _str(j['venue'] ?? j['venue_name']) : 'Venue TBA',
      city: _str(j['city'] ?? j['venue_city']),
      description: j['description'] as String?,
      startsAt: _date(j['starts_at'] ?? j['event_date'] ?? j['start_time']),
      endsAt: _date(j['ends_at'] ?? j['event_end_date'] ?? j['event_date']),
      imageUrl: image.isEmpty ? null : image,
      minPrice: j['min_price'] == null && j['minPrice'] == null
          ? null
          : _num(j['min_price'] ?? j['minPrice']),
      categoryId: j['category_id'] as String?,
      status: j['status'] as String?,
      hasLivestream: j['has_livestream'] == true,
      livestreamUrl: j['livestream_url'] as String?,
      tiers: rawTiers == null
          ? const []
          : rawTiers
              .whereType<Map<String, dynamic>>()
              .map(TicketTier.fromJson)
              .toList(),
    );
  }
}

class UserProfile {
  const UserProfile({
    required this.id,
    this.email,
    this.phone,
    this.firstName,
    this.lastName,
  });

  final String id;
  final String? email;
  final String? phone;
  final String? firstName;
  final String? lastName;

  String get displayName {
    final n = [firstName, lastName].whereType<String>().where((s) => s.isNotEmpty).join(' ');
    if (n.isNotEmpty) return n;
    return email ?? phone ?? 'Guest';
  }

  factory UserProfile.fromJson(Map<String, dynamic> j) => UserProfile(
        id: _str(j['id']),
        email: j['email'] as String?,
        phone: j['phone'] as String?,
        firstName: (j['first_name'] ?? j['firstName']) as String?,
        lastName: (j['last_name'] ?? j['lastName']) as String?,
      );
}

class AuthSession {
  const AuthSession({
    required this.accessToken,
    required this.refreshToken,
    required this.user,
  });
  final String accessToken;
  final String refreshToken;
  final UserProfile user;

  factory AuthSession.fromJson(Map<String, dynamic> j) => AuthSession(
        accessToken: _str(j['access_token']),
        refreshToken: _str(j['refresh_token']),
        user: UserProfile.fromJson(
            (j['user'] as Map<String, dynamic>?) ?? const {}),
      );
}

class OrderLine {
  const OrderLine({required this.tierId, required this.quantity});
  final String tierId;
  final int quantity;
  Map<String, dynamic> toJson() =>
      {'ticket_tier_id': tierId, 'quantity': quantity};
}

class Order {
  const Order({
    required this.id,
    required this.code,
    required this.status,
    required this.totalAmount,
    required this.currency,
    this.expiresAt,
    this.eventId,
  });

  final String id;
  final String code;
  final String status;
  final double totalAmount;
  final String currency;
  final DateTime? expiresAt;
  final String? eventId;

  factory Order.fromJson(Map<String, dynamic> j) => Order(
        id: _str(j['id']),
        code: _str(j['code'] ?? j['order_code']),
        status: _str(j['status']),
        totalAmount: _num(j['total_amount'] ?? j['totalAmount']),
        currency: _str(j['currency']).isNotEmpty ? _str(j['currency']) : 'NGN',
        expiresAt: _date(j['expires_at']),
        eventId: (j['event_id'] ?? j['eventId']) as String?,
      );
}

class PaymentInit {
  const PaymentInit({
    required this.id,
    required this.reference,
    required this.status,
    this.paymentUrl,
    this.message,
  });
  final String id;
  final String reference;
  final String status;

  /// Paystack authorization URL — open in a webview/browser tab. Null for MoMo
  /// (the buyer approves the prompt on their phone instead).
  final String? paymentUrl;
  final String? message;

  factory PaymentInit.fromJson(Map<String, dynamic> j) => PaymentInit(
        id: _str(j['id'] ?? j['payment_id']),
        reference: _str(j['reference']),
        status: _str(j['status']),
        paymentUrl: (j['payment_url'] ?? j['authorization_url']) as String?,
        message: j['message'] as String?,
      );
}

class PaymentVerify {
  const PaymentVerify({
    required this.status,
    required this.orderStatus,
    this.orderId,
    this.ticketsGenerated = false,
  });
  final String status; // completed | pending | failed | cancelled
  final String orderStatus; // paid | pending | ...
  final String? orderId;
  final bool ticketsGenerated;

  bool get isPaid =>
      status == 'completed' || orderStatus == 'paid' || orderStatus == 'confirmed';
  bool get isTerminalFailure => status == 'failed' || status == 'cancelled';

  factory PaymentVerify.fromJson(Map<String, dynamic> j) => PaymentVerify(
        status: _str(j['status']),
        orderStatus: _str(j['order_status'] ?? j['orderStatus']),
        orderId: (j['order_id'] ?? j['orderId']) as String?,
        ticketsGenerated: j['tickets_generated'] == true,
      );
}

class Ticket {
  const Ticket({
    required this.id,
    required this.serial,
    required this.status,
    this.qrCodeData,
    this.eventName,
    this.tierName,
    this.eventDate,
    this.venueName,
    this.seatLabel,
  });

  final String id;
  final String serial;
  final String status; // active | redeemed | cancelled
  final String? qrCodeData; // signed JWT; only present on the detail endpoint
  final String? eventName;
  final String? tierName;
  final DateTime? eventDate;
  final String? venueName;
  final String? seatLabel;

  factory Ticket.fromJson(Map<String, dynamic> j) {
    final event = j['event'] as Map<String, dynamic>?;
    final tier = j['ticket_tier'] as Map<String, dynamic>?;
    return Ticket(
      id: _str(j['id']),
      serial: _str(j['serial_number'] ?? j['serial'] ?? j['code']),
      status: _str(j['status']).isNotEmpty ? _str(j['status']) : 'active',
      qrCodeData: (j['qr_code_data'] ?? j['qr_code']) as String?,
      eventName: (j['event_name'] ?? event?['name']) as String?,
      tierName: (j['tier_name'] ?? j['ticket_tier_name'] ?? tier?['name']) as String?,
      eventDate: _date(j['event_date'] ?? event?['event_date']),
      venueName: (j['venue_name'] ?? event?['venue_name']) as String?,
      seatLabel: (j['seat_label'] ?? j['seat']) as String?,
    );
  }
}
