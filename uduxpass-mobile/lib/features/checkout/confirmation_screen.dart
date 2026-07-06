import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';
import 'package:qr_flutter/qr_flutter.dart';
import 'package:share_plus/share_plus.dart';
import '../../theme/icons.dart';

import '../../api/models.dart';
import '../../auth/auth_controller.dart';
import '../../theme/app_theme.dart';
import '../../theme/tokens.dart';
import '../../widgets/brand_button.dart';
import '../../widgets/spinner.dart';
import '../../widgets/status_badge.dart';

/// "You're going!" — post-payment success. Loads the order's tickets so the
/// buyer sees a real ticket preview (with QR) immediately, not just a text
/// message.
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

  @override
  void initState() {
    super.initState();
    Future.microtask(_load);
  }

  Future<void> _load() async {
    try {
      final api = ref.read(apiProvider);
      final tickets = await api.orderTickets(widget.orderId);
      if (mounted) setState(() => _tickets = tickets);
    } catch (_) {
      // Tickets may still be generating; an empty list is handled below.
    } finally {
      if (mounted) setState(() => _loading = false);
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
                child: const Icon(AppIcons.check,
                    color: Colors.white, size: 44),
              ),
              const SizedBox(height: 20),
              Text("You're going! 🎉",
                  style: TextStyle(
                      color: c.textPrimary,
                      fontSize: 26,
                      fontWeight: FontWeight.w800)),
              const SizedBox(height: 6),
              Text(
                _loading
                    ? 'Confirming your booking…'
                    : (ticketCount > 0
                        ? 'Booking confirmed · Check your email for receipt'
                        : 'Payment confirmed. Your tickets will appear in My Tickets shortly.'),
                textAlign: TextAlign.center,
                style: TextStyle(color: c.textSecondary, height: 1.4),
              ),
              const SizedBox(height: 24),
              if (_loading)
                const Padding(
                  padding: EdgeInsets.only(top: 12),
                  child: Spinner(size: 24),
                )
              else if (ticketCount > 0) ...[
                _TicketPreviewCard(ticket: _tickets.first),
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
                        onPressed: () => _share(_tickets.first),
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
              ] else ...[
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
                    DateFormat('d MMM yyyy • h:mm a').format(ticket.eventDate!),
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
