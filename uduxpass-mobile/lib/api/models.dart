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
    this.momoDiscountEnabled = false,
    this.momoDiscountPercent = 0,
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
  final bool momoDiscountEnabled;
  final double momoDiscountPercent;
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
      momoDiscountEnabled: j['momo_discount_enabled'] == true,
      momoDiscountPercent: j['momo_discount_percent'] == null
          ? 0
          : _num(j['momo_discount_percent']),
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
    this.emailVerified = false,
    this.phoneVerified = false,
  });

  final String id;
  final String? email;
  final String? phone;
  final String? firstName;
  final String? lastName;
  final bool emailVerified;
  final bool phoneVerified;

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
        emailVerified: j['email_verified'] == true,
        phoneVerified: j['phone_verified'] == true,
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
    this.eventName,
    this.eventDate,
    this.venueLabel,
    this.paymentMethod,
    this.paidAt,
    this.ticketCount,
  });

  final String id;
  final String code;
  final String status;
  final double totalAmount;
  final String currency;
  final DateTime? expiresAt;
  final String? eventId;

  /// Display-only enrichment. GET /v1/orders/:id returns these at the top
  /// level (event_name/event_date/event_venue); GET /v1/orders (list) returns
  /// them on the raw Order entity as event_title/event_event_date/venue_name+
  /// venue_city — both shapes are handled below.
  final String? eventName;
  final DateTime? eventDate;
  final String? venueLabel;
  final String? paymentMethod;
  final DateTime? paidAt;
  final int? ticketCount;

  bool get isCancellable => status == 'pending';

  factory Order.fromJson(Map<String, dynamic> j) {
    // GET /v1/orders/:id nests the canonical order fields under "order" and
    // puts display fields (event_name, etc.) at the top level; GET /v1/orders
    // (list) and POST /v1/orders return the entity directly (optionally under
    // "order"). Merge so either shape parses correctly.
    final core = (j['order'] is Map<String, dynamic>)
        ? j['order'] as Map<String, dynamic>
        : j;

    String? venue;
    final flatVenue = j['event_venue'] as String?;
    if (flatVenue != null && flatVenue.isNotEmpty) {
      venue = flatVenue;
    } else {
      final parts = [core['venue_name'], core['venue_city']]
          .whereType<String>()
          .where((s) => s.isNotEmpty);
      venue = parts.isEmpty ? null : parts.join(', ');
    }

    final ticketsRaw = j['tickets'];
    final ticketCount = ticketsRaw is List ? ticketsRaw.length : null;

    return Order(
      id: _str(core['id']),
      code: _str(core['code'] ?? core['order_code']),
      status: _str(core['status']),
      totalAmount: _num(core['total_amount'] ?? core['totalAmount']),
      currency:
          _str(core['currency']).isNotEmpty ? _str(core['currency']) : 'NGN',
      expiresAt: _date(core['expires_at']),
      eventId: (core['event_id'] ?? core['eventId']) as String?,
      eventName: (j['event_name'] ?? core['event_title']) as String?,
      eventDate: _date(j['event_date'] ?? core['event_event_date']),
      venueLabel: venue,
      paymentMethod: (j['payment_method'] ?? core['payment_method']) as String?,
      paidAt: _date(j['paid_at'] ?? core['paid_at']),
      ticketCount: ticketCount,
    );
  }
}

/// Waiting-room admission status, mirrors backend waitingroom.Status.
class QueueStatus {
  const QueueStatus({
    required this.enabled,
    required this.admitted,
    required this.position,
    required this.ahead,
    required this.total,
    required this.etaSeconds,
    this.token,
  });

  final bool enabled;
  final bool admitted;
  final int position;
  final int ahead;
  final int total;
  final int etaSeconds;
  final String? token;

  factory QueueStatus.fromJson(Map<String, dynamic> j) => QueueStatus(
        enabled: j['enabled'] == true,
        admitted: j['admitted'] == true,
        position: _int(j['position']),
        ahead: _int(j['ahead']),
        total: _int(j['total']),
        etaSeconds: _int(j['eta_seconds']),
        token: j['token'] as String?,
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
    this.price,
    this.holderName,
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
  final double? price; // only present on the detail endpoint
  final String? holderName; // only present on the detail endpoint (comp tickets)

  bool get isFree => price != null && price == 0;

  factory Ticket.fromJson(Map<String, dynamic> j) {
    final event = j['event'] as Map<String, dynamic>?;
    final tier = j['ticket_tier'] as Map<String, dynamic>?;

    // The list endpoint (GET /user/tickets) reports venue_name + venue_city
    // separately; the single-ticket detail endpoint (GET /user/tickets/:id)
    // combines them into one "event_venue" string instead.
    String? venue;
    final combined = j['event_venue'] as String?;
    if (combined != null && combined.isNotEmpty) {
      venue = combined;
    } else {
      final parts = [j['venue_name'], j['venue_city']]
          .whereType<String>()
          .where((s) => s.isNotEmpty);
      venue = parts.isEmpty
          ? (event?['venue_name'] as String?)
          : parts.join(', ');
    }

    return Ticket(
      id: _str(j['id']),
      serial: _str(j['serial_number'] ?? j['serial'] ?? j['code']),
      status: _str(j['status']).isNotEmpty ? _str(j['status']) : 'active',
      qrCodeData: (j['qr_code_data'] ?? j['qr_code']) as String?,
      eventName: (j['event_name'] ?? event?['name']) as String?,
      tierName: (j['tier_name'] ?? j['ticket_tier_name'] ?? tier?['name']) as String?,
      eventDate: _date(j['event_date'] ?? event?['event_date']),
      venueName: venue,
      seatLabel: (j['seat_label'] ?? j['seat']) as String?,
      price: j['price'] == null ? null : _num(j['price']),
      holderName: (j['holder_name'] as String?)?.trim().isNotEmpty == true
          ? (j['holder_name'] as String).trim()
          : null,
    );
  }
}
