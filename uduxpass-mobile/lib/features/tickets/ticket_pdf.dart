import 'dart:typed_data';

import 'package:pdf/pdf.dart';
import 'package:pdf/widgets.dart' as pw;
import 'package:printing/printing.dart' show PdfGoogleFonts;

import '../../api/event_time.dart';
import '../../api/models.dart';
import '../../widgets/money.dart';

const _brand = PdfColor.fromInt(0xFFFF5A1F);
const _accent = PdfColor.fromInt(0xFFF5A623);
const _ink = PdfColor.fromInt(0xFF0A0A0F);
const _inkMuted = PdfColor.fromInt(0xFF6E6E7E);
const _border = PdfColor.fromInt(0xFFE5E5EA);

/// Builds a one-page PDF of [ticket] — mirrors the web ticket page's printed
/// card (uduxpass-web/src/app/tickets/[id]/page.tsx): header, event/tier
/// meta, a real scannable QR (same signed qr_code_data the on-screen
/// QrImageView uses, so a scanner reads either identically), serial, and a
/// value/status footer. Unlike the web version — which just triggers the
/// browser's print-to-PDF dialog — this generates an actual PDF file, handed
/// to the OS share sheet by the caller via `Printing.sharePdf`.
Future<Uint8List> buildTicketPdf(Ticket ticket) async {
  // The default base-14 PDF fonts (Helvetica) have no Unicode support, which
  // silently drops glyphs like "•" and "₦" (the currency symbol shown on
  // every ticket). Noto Sans covers both, so it's loaded as the doc's base
  // font rather than leaving those characters to render as blanks/tofu.
  final regularFont = await PdfGoogleFonts.notoSansRegular();
  final boldFont = await PdfGoogleFonts.notoSansBold();
  final doc = pw.Document(
    theme: pw.ThemeData.withFont(base: regularFont, bold: boldFont),
  );
  final valid = ticket.status == 'active' || ticket.status == 'valid';
  final statusLabel = valid
      ? 'Valid'
      : (ticket.status == 'redeemed' ? 'Used' : 'Cancelled');

  doc.addPage(
    pw.Page(
      pageFormat: PdfPageFormat.a5,
      margin: const pw.EdgeInsets.all(28),
      build: (context) {
        return pw.Column(
          crossAxisAlignment: pw.CrossAxisAlignment.start,
          children: [
            pw.Row(
              children: [
                pw.Text('udu',
                    style: pw.TextStyle(
                        fontSize: 18,
                        fontWeight: pw.FontWeight.bold,
                        color: _ink)),
                pw.Text('X',
                    style: pw.TextStyle(
                        fontSize: 18,
                        fontWeight: pw.FontWeight.bold,
                        color: _brand)),
                pw.Text('Pass',
                    style: pw.TextStyle(
                        fontSize: 18,
                        fontWeight: pw.FontWeight.bold,
                        color: _ink)),
              ],
            ),
            pw.SizedBox(height: 18),
            if (ticket.tierName != null)
              pw.Text(ticket.tierName!.toUpperCase(),
                  style: pw.TextStyle(
                      fontSize: 10,
                      fontWeight: pw.FontWeight.bold,
                      color: _brand,
                      letterSpacing: 1.2)),
            pw.SizedBox(height: 4),
            pw.Text(ticket.eventName ?? 'Your ticket',
                style: pw.TextStyle(
                    fontSize: 20, fontWeight: pw.FontWeight.bold, color: _ink)),
            pw.SizedBox(height: 14),
            pw.Row(
              crossAxisAlignment: pw.CrossAxisAlignment.start,
              children: [
                pw.Expanded(
                  child: _metaCell(
                      'Event starts',
                      ticket.eventDate == null
                          ? 'TBA'
                          : eventTime(ticket.eventDate!, ticket.venueCountry)),
                ),
                pw.Expanded(
                  child: _metaCell('Venue', ticket.venueName ?? '—'),
                ),
              ],
            ),
            if (ticket.doorsOpen != null) ...[
              pw.SizedBox(height: 6),
              _metaCell('Doors open', eventTime(ticket.doorsOpen!, ticket.venueCountry)),
            ],
            if (ticket.seatLabel != null) ...[
              pw.SizedBox(height: 10),
              _metaCell('Seat', ticket.seatLabel!),
            ],
            if (ticket.holderName != null) ...[
              pw.SizedBox(height: 10),
              _metaCell('Holder', ticket.holderName!),
            ],
            pw.SizedBox(height: ticket.doorsOpen == null ? 20 : 10),
            pw.Container(
              width: double.infinity,
              decoration: const pw.BoxDecoration(
                border: pw.Border(
                    top: pw.BorderSide(
                        color: _border,
                        width: 1.2,
                        style: pw.BorderStyle.dashed)),
              ),
            ),
            pw.SizedBox(height: ticket.doorsOpen == null ? 20 : 10),
            pw.Center(
              child: pw.Column(
                children: [
                  if (valid && ticket.qrCodeData != null)
                    pw.BarcodeWidget(
                      barcode: pw.Barcode.qrCode(),
                      data: ticket.qrCodeData!,
                      width: 150,
                      height: 150,
                    )
                  else
                    pw.Container(
                      width: 150,
                      height: 150,
                      alignment: pw.Alignment.center,
                      decoration: pw.BoxDecoration(
                          border: pw.Border.all(color: _border)),
                      child: pw.Text(
                        valid ? 'QR unavailable' : 'Not valid for entry',
                        textAlign: pw.TextAlign.center,
                        style: pw.TextStyle(fontSize: 10, color: _inkMuted),
                      ),
                    ),
                  pw.SizedBox(height: 10),
                  pw.Text(ticket.serial,
                      style: pw.TextStyle(
                          fontSize: 11,
                          fontWeight: pw.FontWeight.bold,
                          letterSpacing: 1.5)),
                ],
              ),
            ),
            pw.SizedBox(height: ticket.doorsOpen == null ? 20 : 10),
            pw.Row(
              mainAxisAlignment: pw.MainAxisAlignment.spaceBetween,
              children: [
                pw.Text('Value',
                    style: pw.TextStyle(fontSize: 11, color: _inkMuted)),
                pw.Text(
                    ticket.isFree
                        ? 'Free'
                        : (ticket.price != null
                            ? formatMoney(ticket.price!)
                            : '—'),
                    style: pw.TextStyle(
                        fontSize: 12, fontWeight: pw.FontWeight.bold)),
              ],
            ),
            pw.SizedBox(height: 4),
            pw.Row(
              mainAxisAlignment: pw.MainAxisAlignment.spaceBetween,
              children: [
                pw.Text('Status',
                    style: pw.TextStyle(fontSize: 11, color: _inkMuted)),
                pw.Text(statusLabel,
                    style: pw.TextStyle(
                        fontSize: 12,
                        fontWeight: pw.FontWeight.bold,
                        color: valid ? _accent : _inkMuted)),
              ],
            ),
          ],
        );
      },
    ),
  );

  return doc.save();
}

pw.Widget _metaCell(String label, String value) => pw.Column(
      crossAxisAlignment: pw.CrossAxisAlignment.start,
      children: [
        pw.Text(label, style: pw.TextStyle(fontSize: 9.5, color: _inkMuted)),
        pw.SizedBox(height: 2),
        pw.Text(value, style: const pw.TextStyle(fontSize: 11)),
      ],
    );
