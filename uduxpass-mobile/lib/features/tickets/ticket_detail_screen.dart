import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:printing/printing.dart';
import 'package:share_plus/share_plus.dart';
import '../../theme/icons.dart';
import 'package:qr_flutter/qr_flutter.dart';

import '../../api/event_time.dart';
import '../../api/models.dart';
import '../../theme/app_theme.dart';
import '../../theme/tokens.dart';
import '../../widgets/brand_button.dart';
import '../../widgets/spinner.dart';
import '../../widgets/status_badge.dart';
import 'ticket_pdf.dart';
import 'tickets_providers.dart';

/// Full-screen ticket with the scannable QR. The QR encodes the same signed
/// JWT (`qr_code_data`) the web ticket uses, so the scanner PWA validates it
/// identically. Screen brightness is boosted while shown for easier scanning.
class TicketDetailScreen extends ConsumerStatefulWidget {
  const TicketDetailScreen({super.key, required this.ticketId});
  final String ticketId;

  @override
  ConsumerState<TicketDetailScreen> createState() =>
      _TicketDetailScreenState();
}

class _TicketDetailScreenState extends ConsumerState<TicketDetailScreen> {
  bool _savingPdf = false;

  // Mirrors the web ticket page's handleShare: title = event name, text =
  // serial number (web falls back to clipboard-copy when the Web Share API
  // isn't available; share_plus's native sheet always has a share surface,
  // so no clipboard fallback is needed here).
  Future<void> _share(Ticket t) async {
    await SharePlus.instance.share(ShareParams(
      subject: t.eventName ?? 'My uduXPass ticket',
      text: 'Serial: ${t.serial}',
    ));
  }

  // Web's "Save PDF" is just `window.print()` (the browser's print-to-PDF
  // dialog scoped to the ticket card). Mobile has no equivalent, so this
  // generates a real PDF client-side and hands it to the OS share sheet —
  // same end result (a saved ticket file), no server round-trip needed.
  Future<void> _savePdf(Ticket t) async {
    setState(() => _savingPdf = true);
    try {
      final bytes = await buildTicketPdf(t);
      await Printing.sharePdf(
          bytes: bytes, filename: 'uduxpass-ticket-${t.serial}.pdf');
    } catch (_) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('Could not generate the PDF. Please try again.')),
        );
      }
    } finally {
      if (mounted) setState(() => _savingPdf = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final ticket = ref.watch(ticketProvider(widget.ticketId));

    return Scaffold(
      appBar: AppBar(title: const Text('Your ticket')),
      body: ticket.when(
        loading: () => const Spinner(),
        error: (e, _) => ErrorRetry(
            message: 'Could not load this ticket.\n$e',
            onRetry: () => ref.invalidate(ticketProvider(widget.ticketId))),
        data: (t) => _TicketBody(
          ticket: t,
          savingPdf: _savingPdf,
          onShare: () => _share(t),
          onSavePdf: () => _savePdf(t),
        ),
      ),
    );
  }
}

class _TicketBody extends StatelessWidget {
  const _TicketBody({
    required this.ticket,
    required this.savingPdf,
    required this.onShare,
    required this.onSavePdf,
  });
  final Ticket ticket;
  final bool savingPdf;
  final VoidCallback onShare;
  final VoidCallback onSavePdf;

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final qrData = ticket.qrCodeData;
    final valid = ticket.status == 'active' || ticket.status == 'valid';

    return SingleChildScrollView(
      padding: const EdgeInsets.all(20),
      child: Column(
        children: [
          // ── QR card ────────────────────────────────────────────────
          Container(
            padding: const EdgeInsets.all(24),
            decoration: BoxDecoration(
              color: Colors.white,
              borderRadius: BorderRadius.circular(T.radius2xl),
              boxShadow: T.shadowLg,
            ),
            child: Column(
              children: [
                if (qrData != null && qrData.isNotEmpty)
                  QrImageView(
                    data: qrData,
                    version: QrVersions.auto,
                    size: 240,
                    gapless: false,
                    // Force dark-on-white so any camera reads it reliably.
                    eyeStyle: const QrEyeStyle(
                        eyeShape: QrEyeShape.square, color: Colors.black),
                    dataModuleStyle: const QrDataModuleStyle(
                        dataModuleShape: QrDataModuleShape.square,
                        color: Colors.black),
                  )
                else
                  SizedBox(
                    height: 240,
                    child: Center(
                      child: Text(
                        valid
                            ? 'QR unavailable — pull to refresh from My Tickets.'
                            : 'This ticket is ${ticket.status}.',
                        textAlign: TextAlign.center,
                        style: const TextStyle(color: Colors.black54),
                      ),
                    ),
                  ),
                const SizedBox(height: 14),
                Text(ticket.serial,
                    style: const TextStyle(
                        color: Colors.black87,
                        fontWeight: FontWeight.w700,
                        letterSpacing: 1)),
              ],
            ),
          ),
          const SizedBox(height: 20),
          Row(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              StatusBadge(
                valid ? 'Valid' : (ticket.status == 'redeemed' ? 'Used' : 'Cancelled'),
                variant: valid
                    ? BadgeVariant.success
                    : (ticket.status == 'redeemed'
                        ? BadgeVariant.neutral
                        : BadgeVariant.error),
              ),
              if (ticket.isFree) ...[
                const SizedBox(width: 8),
                StatusBadge('🎟️ Free Ticket', variant: BadgeVariant.success),
              ],
            ],
          ),
          const SizedBox(height: 20),

          // ── Details ────────────────────────────────────────────────
          Container(
            width: double.infinity,
            padding: const EdgeInsets.all(16),
            decoration: BoxDecoration(
              color: c.surface,
              borderRadius: BorderRadius.circular(T.radiusXl),
              border: Border.all(color: c.border),
            ),
            child: Column(
              children: [
                if (ticket.eventName != null)
                  _row(context, AppIcons.ticket, 'Event', ticket.eventName!),
                if (ticket.tierName != null)
                  _row(context, AppIcons.tag, 'Type', ticket.tierName!),
                if (ticket.seatLabel != null)
                  _row(context, AppIcons.armchair, 'Seat', ticket.seatLabel!),
                if (ticket.eventDate != null)
                  _row(context, AppIcons.calendarDays, 'Event starts',
                      eventTime(ticket.eventDate!, ticket.venueCountry)),
                if (ticket.doorsOpen != null)
                  _row(context, AppIcons.calendarDays, 'Doors open',
                      eventTime(ticket.doorsOpen!, ticket.venueCountry)),
                if (ticket.venueName != null)
                  _row(context, AppIcons.mapPin, 'Venue', ticket.venueName!),
                if (ticket.holderName != null)
                  _row(context, AppIcons.user, 'Holder', ticket.holderName!),
              ],
            ),
          ),
          const SizedBox(height: 20),
          Row(
            children: [
              Expanded(
                child: BrandButton(
                  label: 'Share',
                  icon: Icons.share_outlined,
                  variant: BrandButtonVariant.outline,
                  onPressed: onShare,
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: BrandButton(
                  label: 'Save PDF',
                  icon: Icons.download_outlined,
                  variant: BrandButtonVariant.outline,
                  loading: savingPdf,
                  onPressed: onSavePdf,
                ),
              ),
            ],
          ),
          const SizedBox(height: 16),
          Row(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              Icon(AppIcons.shieldCheck, size: 14, color: c.success),
              const SizedBox(width: 6),
              Text('Secured with a signed QR code',
                  style: TextStyle(color: c.textTertiary, fontSize: 12)),
            ],
          ),
        ],
      ),
    );
  }

  Widget _row(BuildContext context, IconData icon, String label, String value) {
    final c = context.colors;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 7),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(icon, size: 16, color: c.textTertiary),
          const SizedBox(width: 10),
          SizedBox(
            width: 54,
            child: Text(label,
                style: TextStyle(color: c.textTertiary, fontSize: 12.5)),
          ),
          Expanded(
            child: Text(value,
                style: TextStyle(
                    color: c.textPrimary,
                    fontSize: 13.5,
                    fontWeight: FontWeight.w600)),
          ),
        ],
      ),
    );
  }
}
