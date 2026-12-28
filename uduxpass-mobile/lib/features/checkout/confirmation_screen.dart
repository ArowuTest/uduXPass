import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:qr_flutter/qr_flutter.dart';
import 'package:share_plus/share_plus.dart';
import '../../theme/icons.dart';

import '../../api/event_time.dart';
import '../../api/models.dart';
import '../../auth/auth_controller.dart';
import '../../theme/app_theme.dart';
import '../../theme/tokens.dart';
import '../../widgets/brand_button.dart';
import '../../widgets/spinner.dart';
import '../../widgets/status_badge.dart';

/// Confirm issuance separately from the signed-in buyer's wallet.
class ConfirmationScreen extends ConsumerStatefulWidget {
  const ConfirmationScreen({super.key, required this.orderId});
  final String orderId;

  @override
  ConsumerState<ConfirmationScreen> createState() =>
      _ConfirmationScreenState();
}

class _ConfirmationScreenState extends ConsumerState<ConfirmationScreen> {
  List<Ticket> _tickets = const [];
  bool _loading = true;
  Order? _receipt;
  int _request = 0;

  @override
  void initState() {
    super.initState();
    Future.microtask(_load);
  }

  @override
  void didUpdateWidget(covariant ConfirmationScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.orderId != widget.orderId) {
      _request++;
      _loading = true;
      _receipt = null;
      _tickets = const [];
      Future.microtask(_load);
    }
  }

  Future<void> _load() async {
    if (!mounted) return;
    final request = ++_request;
    final id = widget.orderId;
    if (!_loading) setState(() => _loading = true);
    try {
      if (id.isEmpty) return;
      final api = ref.read(apiProvider);
      final receipt = await api.order(id);
      if (!mounted || request != _request || receipt.id != id ||
          !receipt.receiptConfirmed) {
        return;
      }
      final tickets = receipt.ticketCount == 0
          ? const <Ticket>[]
          : await api.orderTickets(id);
      if (!mounted || request != _request ||
          tickets.length != receipt.ticketCount ||
          tickets.any((t) => t.status != 'active' && t.status != 'redeemed')) {
        return;
      }
      _receipt = receipt;
      _tickets = tickets;
    } catch (_) {
      // A failed lookup never establishes payment or issuance.
    } finally {
      if (mounted && request == _request) setState(() => _loading = false);
    }
  }

  // Mirrors ticket_detail_screen.dart's _share.
  Future<void> _share(Ticket t) async {
    await SharePlus.instance.share(ShareParams(
      subject: t.eventName ?? 'My uduXPass ticket',
      text: 'Serial: ${t.serial}',
    ));
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final ticketCount = _tickets.length;
    final receipt = _receipt;
    final confirmed = receipt != null;
    final others = (_receipt?.issuedQuantity ?? 0) - ticketCount;
    final active = _tickets.where((ticket) => ticket.status == 'active');
    final title = _loading
        ? 'Checking your booking'
        : confirmed
            ? 'Booking confirmed'
            : 'Confirmation unavailable';
    final message = _loading
        ? 'Checking payment and ticket issuance.'
        : !confirmed
            ? 'Check your orders or contact support before trying again. Do not pay again.'
            : others > 0
                ? "$others ${others == 1 ? 'ticket is' : 'tickets are'} assigned to other attendees. Each attendee can sign in and open My Tickets for their QR code."
                : 'Your tickets are available in My Tickets.';
    return Scaffold(
      body: SafeArea(
        child: SingleChildScrollView(
          padding: const EdgeInsets.all(24),
          child: Column(
            children: [
              const SizedBox(height: 12),
              Container(
                width: 88,
                height: 88,
                decoration: const BoxDecoration(
                  gradient: T.gradientBrand,
                  shape: BoxShape.circle,
                  boxShadow: T.shadowBrand,
                ),
                child: Icon(confirmed ? AppIcons.check : AppIcons.ticket,
                    color: Colors.white, size: 44),
              ),
              const SizedBox(height: 20),
              Text(title,
                  style: TextStyle(
                      color: c.textPrimary,
                      fontSize: 26,
                      fontWeight: FontWeight.w800)),
              const SizedBox(height: 6),
              Text(
                message,
                textAlign: TextAlign.center,
                style: TextStyle(color: c.textSecondary, height: 1.4),
              ),
              if (receipt != null && (active.isEmpty || active.first.eventDate == null) && receipt.eventDate != null)
                Text(eventTime(receipt.eventDate!, receipt.venueCountry)),
              if (receipt != null && receipt.doorsOpen != null)
                Text('Doors open ${eventTime(receipt.doorsOpen!, receipt.venueCountry)}'),
              const SizedBox(height: 24),
              if (_loading)
                const Padding(
                  padding: EdgeInsets.only(top: 12),
                  child: Spinner(size: 24),
                )
              else if (!confirmed) ...[
                BrandButton(
                  label: 'Retry confirmation',
                  onPressed: _load,
                ),
              ] else if (active.isNotEmpty) ...[
                _TicketPreviewCard(ticket: active.first),
                if (ticketCount > 1) ...[
                  const SizedBox(height: 10),
                  Text('+${ticketCount - 1} more in My Tickets',
                      style: TextStyle(color: c.textTertiary, fontSize: 12.5)),
                ],
                const SizedBox(height: 20),
                Row(
                  children: [
                    Expanded(
                      child: BrandButton(
                        label: 'Share Ticket',
                        variant: BrandButtonVariant.outline,
                        onPressed: () => _share(active.first),
                      ),
                    ),
                    const SizedBox(width: 10),
                    Expanded(
                      child: BrandButton(
                        label: 'View My Tickets',
                        icon: AppIcons.ticket,
                        onPressed: () => context.go('/tickets'),
                      ),
                    ),
                  ],
                ),
              ] else if (ticketCount > 0) ...[
                BrandButton(
                  label: 'View my tickets',
                  icon: AppIcons.ticket,
                  onPressed: () => context.go('/tickets'),
                ),
              ],
              const SizedBox(height: 10),
              BrandButton(
                label: 'Browse more events',
                variant: BrandButtonVariant.outline,
                onPressed: () => context.go('/'),
              ),
              const SizedBox(height: 12),
            ],
          ),
        ),
      ),
    );
  }
}

/// Ticket preview shown right after purchase: name/meta header, a dashed
/// "tear-off" divider, and the same scannable QR card used on the full
/// ticket-detail screen — no event image (Ticket carries no image URL, and
/// fetching the event separately just for a hero image isn't worth an extra
/// round-trip on a one-time confirmation screen).
class _TicketPreviewCard extends StatelessWidget {
  const _TicketPreviewCard({required this.ticket});
  final Ticket ticket;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final qrData = ticket.qrCodeData;
    return Container(
      width: double.infinity,
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: BorderRadius.circular(T.radius2xl),
        border: Border.all(color: c.border),
        boxShadow: T.shadowMd,
      ),
      clipBehavior: Clip.antiAlias,
      child: Padding(
        padding: const EdgeInsets.all(18),
        child: Column(
          children: [
            Align(
              alignment: Alignment.centerLeft,
              child: Text(ticket.eventName ?? 'Your ticket',
                  style: TextStyle(
                      color: c.textPrimary,
                      fontSize: 17,
                      fontWeight: FontWeight.w800)),
            ),
            const SizedBox(height: 6),
            Align(
              alignment: Alignment.centerLeft,
              child: Text(
                [
                  ticket.tierName,
                  if (ticket.eventDate != null)
                    eventTime(ticket.eventDate!, ticket.venueCountry),
                ].whereType<String>().join(' • '),
                style: TextStyle(color: c.textSecondary, fontSize: 12.5),
              ),
            ),
            const SizedBox(height: 18),
            _DashedDivider(color: c.border),
            const SizedBox(height: 18),
            Container(
              padding: const EdgeInsets.all(14),
              decoration: BoxDecoration(
                color: Colors.white,
                borderRadius: BorderRadius.circular(T.radiusLg),
              ),
              child: Column(
                children: [
                  if (qrData != null && qrData.isNotEmpty)
                    QrImageView(
                      data: qrData,
                      version: QrVersions.auto,
                      size: 150,
                      gapless: false,
                      eyeStyle: const QrEyeStyle(
                          eyeShape: QrEyeShape.square, color: Colors.black),
                      dataModuleStyle: const QrDataModuleStyle(
                          dataModuleShape: QrDataModuleShape.square,
                          color: Colors.black),
                    )
                  else
                    const SizedBox(
                      width: 150,
                      height: 150,
                      child: Center(
                        child: Text('QR generating…',
                            style: TextStyle(color: Colors.black54)),
                      ),
                    ),
                  const SizedBox(height: 8),
                  Text(ticket.serial,
                      style: const TextStyle(
                          color: Colors.black87,
                          fontSize: 11,
                          fontWeight: FontWeight.w700,
                          letterSpacing: 1.5)),
                ],
              ),
            ),
            const SizedBox(height: 16),
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                if (ticket.tierName != null)
                  StatusBadge(ticket.tierName!, variant: BadgeVariant.accent)
                else
                  const SizedBox.shrink(),
                if (ticket.holderName != null)
                  Text(ticket.holderName!,
                      style: TextStyle(
                          color: c.textSecondary,
                          fontSize: 12.5,
                          fontWeight: FontWeight.w600)),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

class _DashedDivider extends StatelessWidget {
  const _DashedDivider({required this.color});
  final Color color;

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      height: 2,
      child: LayoutBuilder(
        builder: (context, constraints) {
          const dashWidth = 6.0;
          const dashGap = 5.0;
          final count =
              (constraints.maxWidth / (dashWidth + dashGap)).floor();
          return Row(
            children: List.generate(
              count,
              (_) => Padding(
                padding: const EdgeInsets.only(right: dashGap),
                child: Container(width: dashWidth, height: 2, color: color),
              ),
            ),
          );
        },
      ),
    );
  }
}
