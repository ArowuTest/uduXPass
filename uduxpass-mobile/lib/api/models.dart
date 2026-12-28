/// Typed models for the uduXPass buyer API.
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
  final int quota;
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
    this.enableMomo = true,
    this.enablePaystack = true,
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
  final DateTime? endsAt;
  final String? imageUrl;
  final double? minPrice;
  final String? categoryId;
  final String? status;
  final bool hasLivestream;
  final String? livestreamUrl;

  /// Authoritative event-level payment switches from the backend. The mobile
  /// client uses these to avoid presenting a payment option the server will
  /// reject. The server remains the final enforcement point.
  final bool enableMomo;
  final bool enablePaystack;
  final bool momoDiscountEnabled;
  final double momoDiscountPercent;
  final List<TicketTier> tiers;

  bool get hasEnded => endsAt != null && endsAt!.isBefore(DateTime.now());
  bool get hasPaymentMethod => enableMomo || enablePaystack;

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
      venueName: _str(j['venue'] ?? j['venue_name']).isNotEmpty
          ? _str(j['venue'] ?? j['venue_name'])
          : 'Venue TBA',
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
      // Missing switches are treated as enabled for compatibility with older
      // API payloads; an explicit false is always respected.
      enableMomo: j['enable_momo'] != false,
      enablePaystack: j['enable_paystack'] != false,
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

/// An explicit attendee declaration, never inferred from ticket quantity.
class TicketBeneficiary {
  const TicketBeneficiary.self() : email = null;
  const TicketBeneficiary.other(String value) : email = value;
  final String? email;

  Map<String, dynamic> toJson() {
    final value = email?.trim();
    if (email == null) return {'self': true};
    if (value == null || value.length > 254 ||
        !RegExp(r'^[^\s@]+@[^\s@]+\.[^\s@]+$').hasMatch(value)) {
      throw ArgumentError('Enter a valid verified attendee email.');
    }
    return {'email': value.toLowerCase()};
  }
}

class OrderLine {
  const OrderLine({required this.tierId, required this.quantity,
    required this.beneficiaries});
  final String tierId;
  final int quantity;
  final List<TicketBeneficiary> beneficiaries;
  Map<String, dynamic> toJson() {
    if (quantity < 1 || beneficiaries.length != quantity) {
      throw ArgumentError('Choose one attendee for every ticket.');
    }
    return {'ticket_tier_id': tierId, 'quantity': quantity,
      'beneficiaries': beneficiaries.map((b) => b.toJson()).toList()};
  }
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
    this.doorsOpen,
    this.venueCountry,
    this.venueLabel,
    this.paymentMethod,
    this.paidAt,
    this.ticketCount,
    this.issuedQuantity,
    this.paymentRecovery = const [],
  });

  final List<PaymentRecovery> paymentRecovery;
  final String id;
  final String code;
  final String status;
  final double totalAmount;
  final String currency;
  final DateTime? expiresAt;
  final String? eventId;
  final String? eventName;
  final DateTime? eventDate;
  final DateTime? doorsOpen;
  final String? venueCountry;
  final String? venueLabel;
  final String? paymentMethod;
  final DateTime? paidAt;
  // ticketCount belongs to this wallet. issuedQuantity covers the entire
  // purchase and is absent until every order line has been fulfilled.
  final int? ticketCount;
  final int? issuedQuantity;

  bool get receiptConfirmed =>
      (status == 'paid' || status == 'confirmed') &&
      issuedQuantity != null &&
      !paymentRecovery.any((p) => p.resolutionRequired || p.overdue);

  static int? _issuedQuantity(Map<String, dynamic> json, int? visible) {
    final summary = json['issuance'];
    final lines = json['order_lines'];
    if (summary is! Map || summary['complete'] != true ||
        lines is! List || lines.isEmpty || visible == null) {
      return null;
    }
    var expected = 0;
    for (final line in lines) {
      if (line is! Map) return null;
      final quantity = line['quantity'];
      if (quantity is! int || quantity < 1) return null;
      expected += quantity;
    }
    return summary['quantity'] == expected && visible <= expected
        ? expected
        : null;
  }

  bool get isCancellable => status == 'pending';

  factory Order.fromJson(Map<String, dynamic> j) {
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
      doorsOpen: _date(j['doors_open'] ?? core['doors_open']),
      venueCountry: (j['venue_country'] ?? core['venue_country']) as String?,
      eventDate: _date(j['event_date'] ?? core['event_event_date']),
      venueLabel: venue,
      paymentMethod: (j['payment_method'] ?? core['payment_method']) as String?,
      paidAt: _date(j['paid_at'] ?? core['paid_at']),
      ticketCount: ticketCount,
      issuedQuantity: _issuedQuantity(j, ticketCount),
      paymentRecovery: (j['payment_recovery'] as List<dynamic>? ?? const [])
          .map((p) => PaymentRecovery.fromJson(p as Map<String, dynamic>))
          .toList(),
    );
  }
}

class PaymentRecovery {
  const PaymentRecovery({required this.id, required this.status,
    required this.resolutionRequired, required this.overdue});
  final String id;
  final String status;
  final bool resolutionRequired;
  final bool overdue;

  factory PaymentRecovery.fromJson(Map<String, dynamic> j) => PaymentRecovery(
    id: _str(j['payment_id']),
    status: _str(j['status']),
    resolutionRequired: j['resolution_required'] == true,
    overdue: j['overdue'] == true,
  );
}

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
  final String? paymentUrl;
  final String? message;

  factory PaymentInit.fromJson(Map<String, dynamic> j) => PaymentInit(
        id: _str(j['id'] ?? j['payment_id']),
        reference: _str(j['payment_reference'] ?? j['reference']),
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
    this.resolutionRequired = false,
  });
  final bool resolutionRequired;
  final String status;
  final String orderStatus;
  final String? orderId;
  final bool ticketsGenerated;

  bool get isPaid =>
      !resolutionRequired &&
      status == 'completed' &&
      (orderStatus == 'paid' || orderStatus == 'confirmed');
  bool get isTerminalFailure =>
      !resolutionRequired &&
      orderStatus == 'pending' &&
      (status == 'failed' || status == 'cancelled');

  factory PaymentVerify.fromJson(Map<String, dynamic> j) => PaymentVerify(
        status: _str(j['status']),
        orderStatus: _str(j['order_status'] ?? j['orderStatus']),
        orderId: (j['order_id'] ?? j['orderId']) as String?,
        ticketsGenerated: j['tickets_generated'] == true,
        resolutionRequired: j['resolution_required'] == true,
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
    this.doorsOpen,
    this.venueCountry,
    this.venueName,
    this.seatLabel,
    this.price,
    this.holderName,
  });

  final String id;
  final String serial;
  final String status;
  final String? qrCodeData;
  final String? eventName;
  final String? tierName;
  final DateTime? eventDate;
  final DateTime? doorsOpen;
  final String? venueCountry;
  final String? venueName;
  final String? seatLabel;
  final double? price;
  final String? holderName;

  bool get isFree => price != null && price == 0;

  factory Ticket.fromJson(Map<String, dynamic> j) {
    final event = j['event'] as Map<String, dynamic>?;
    final tier = j['ticket_tier'] as Map<String, dynamic>?;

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
      doorsOpen: _date(j['doors_open'] ?? event?['doors_open']),
      venueCountry: (j['venue_country'] ?? event?['venue_country']) as String?,
      eventDate: _date(j['event_date'] ?? event?['event_date']),
      venueName: venue,
      seatLabel: (j['seat_label'] ?? j['seat']) as String?,
      price: (j['price'] ?? j['tier_price']) == null ? null : _num(j['price'] ?? j['tier_price']),
      holderName: (j['holder_name'] as String?)?.trim().isNotEmpty == true
          ? (j['holder_name'] as String).trim()
          : null,
    );
  }
}
