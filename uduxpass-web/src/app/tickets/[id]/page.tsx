"use client";

import { eventTime } from "@/lib/eventTime";
import { useEffect, useRef, useState } from "react";
import { useParams } from "next/navigation";
import { useRouter } from "next/navigation";
import { motion } from "framer-motion";
import { ArrowLeft, Download, Share2, AlertTriangle, CheckCircle2 } from "lucide-react";
import { Button, Badge, Spinner } from "@/components/ui";
import { formatCurrency, formatDate } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { ticketsApi } from "@/api";
import { toast } from "sonner";
import QRCode from "react-qr-code";

interface TicketDetail {
  id: string; serial_number: string; qr_token?: string; qr_code_data?: string;
  status: "active" | "redeemed" | "cancelled" | "void";
  tier_name: string; price: number;
  event_name: string; event_date: string; doors_open?: string | null; venue_country?: string | null; event_venue: string;
  seat_label?: string;
  holder_name?: string; redeemed_at?: string;
}

// Keys must match the backend ticket status enum exactly (active|redeemed|voided).
// A refunded order voids its tickets, so "voided" is a real state buyers will see.
const statusMap = {
  active:   { label: "Valid", variant: "success" as const },
  redeemed: { label: "Redeemed", variant: "default" as const },
  voided:   { label: "Voided", variant: "error" as const },
};

export default function TicketViewPage() {
  const router = useRouter();
  const params = useParams<{ id: string }>();
  const [ticket, setTicket] = useState<TicketDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(false);
  const printRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    ticketsApi.getById(params.id)
      .then(res => setTicket(res.data.data))
      .catch(() => setError(true))
      .finally(() => setLoading(false));
  }, [params.id]);

  const handleShare = async () => {
    if (!ticket) return;
    try {
      if (navigator.share) await navigator.share({ title: ticket.event_name, text: `Serial: ${ticket.serial_number}` });
      else { await navigator.clipboard.writeText(ticket.serial_number); toast.success("Serial copied!"); }
    } catch { toast.error("Share failed"); }
  };

  /** FE-007: Print-to-PDF — triggers browser native print dialog which lets user Save as PDF */
  const handlePrintPDF = () => {
    window.print();
  };

  if (loading) return <div className="min-h-screen flex items-center justify-center"><Spinner className="w-10 h-10" /></div>;
  if (error || !ticket) return (
    <div className="min-h-screen flex flex-col items-center justify-center gap-4 text-center px-4">
      <p className="text-[var(--color-text-muted)]">Ticket not found or could not be loaded.</p>
      <Button variant="outline" onClick={() => router.back()}>Go Back</Button>
    </div>
  );

  // Fallback guards against any unexpected/new status value so the page never
  // crashes on `status.variant` (previously white-screened on "voided").
  const qr = ticket.qr_code_data?.trim() || ticket.qr_token?.trim();
  const status = statusMap[ticket.status as keyof typeof statusMap] ?? { label: ticket.status || "Unknown", variant: "default" as const };

  return (
    <>
      {/* FE-007: Print-only styles. Uses the visibility pattern (not display:none) so
          ONLY the ticket card prints, regardless of how deeply it's nested under the
          app's layout wrappers — the whole page no longer ends up in the PDF. */}
      <style>{`
        @media print {
          body * { visibility: hidden !important; }
          #ticket-printable, #ticket-printable * { visibility: visible !important; }
          #ticket-printable {
            position: absolute !important;
            left: 0; top: 0; width: 100%;
            -webkit-print-color-adjust: exact; print-color-adjust: exact;
          }
          @page { margin: 12mm; }
        }
      `}</style>

      <div className="min-h-screen pb-12" id="ticket-print-root">
        {/* Header — hidden in print */}
        <div className="sticky top-0 z-30 bg-[var(--color-background)]/95 backdrop-blur-sm border-b border-[var(--color-border)] px-4 py-3 print:hidden">
          <div className="max-w-sm mx-auto flex items-center gap-3">
            <button onClick={() => router.back()} className="p-1.5 text-[var(--color-text-muted)] hover:text-[var(--color-text)]">
              <ArrowLeft className="w-5 h-5" />
            </button>
            <span className="font-semibold text-sm">Your Ticket</span>
          </div>
        </div>

        <motion.div variants={staggerContainer} initial="hidden" animate="visible" className="max-w-sm mx-auto px-4 py-6">
          <motion.div variants={staggerItem} ref={printRef} id="ticket-printable">
            {/* Ticket card */}
            <div className="bg-[var(--color-surface-1)] border border-[var(--color-border)] rounded-t-3xl p-6 relative overflow-hidden">
              <div className="absolute inset-0 bg-gradient-to-br from-[var(--color-primary)]/15 via-transparent to-transparent pointer-events-none" />
              <div className="relative flex items-start justify-between gap-3 mb-4">
                <div>
                  <div className="flex items-center gap-2 mb-1 flex-wrap">
                    <div className="text-xs font-semibold text-[var(--color-primary)] uppercase tracking-widest">{ticket.tier_name}</div>
                    {ticket.price === 0 && (
                      <span className="text-[10px] font-bold px-2 py-0.5 rounded-full bg-[var(--color-success-bg)] text-[var(--color-success-fg)] uppercase tracking-wide">
                        🎟️ Free Ticket
                      </span>
                    )}
                  </div>
                  <h1 className="text-lg font-black leading-tight">{ticket.event_name}</h1>
                </div>
                <Badge variant={status.variant} className="shrink-0">{status.label}</Badge>
              </div>
              <div className="grid grid-cols-2 gap-3 text-sm relative">
                <div><div className="text-xs text-[var(--color-text-muted)] mb-0.5">Event starts</div><div className="font-medium text-xs">{eventTime(ticket.venue_country, ticket.event_date)}</div></div>
                {ticket.doors_open && <div><div className="text-xs text-[var(--color-text-muted)] mb-0.5">Doors open</div><div className="font-medium text-xs">{eventTime(ticket.venue_country, ticket.doors_open)}</div></div>}
                <div><div className="text-xs text-[var(--color-text-muted)] mb-0.5">Venue</div><div className="font-medium text-xs">{ticket.event_venue}</div></div>
                {ticket.seat_label && <div className="col-span-2"><div className="text-xs text-[var(--color-text-muted)] mb-0.5">Seat</div><div className="font-bold text-sm text-[var(--color-primary)]">{ticket.seat_label}</div></div>}
                {ticket.holder_name && <div className="col-span-2"><div className="text-xs text-[var(--color-text-muted)] mb-0.5">Holder</div><div className="font-medium text-xs">{ticket.holder_name}</div></div>}
              </div>
            </div>

            {/* Tear line */}
            <div className="relative flex items-center">
              <div className="absolute -left-3 w-6 h-6 rounded-full bg-[var(--color-background)]" />
              <div className="flex-1 border-t-2 border-dashed border-[var(--color-border)] mx-3" />
              <div className="absolute -right-3 w-6 h-6 rounded-full bg-[var(--color-background)]" />
            </div>

            {/* QR Code section */}
            <div className="bg-[var(--color-surface-1)] border border-[var(--color-border)] rounded-b-3xl border-t-0 p-6">
              {ticket.status === "active" && qr ? (
                <div className="flex flex-col items-center">
                  <div className="bg-white p-4 rounded-2xl mb-4" data-testid="ticket-qr" data-qr-token={qr}>
                    <QRCode value={qr} size={180} level="H" fgColor="#09090b" />
                  </div>
                  <p className="text-xs text-[var(--color-text-muted)] text-center mb-1">Show at the gate — scans once</p>
                  <p className="font-mono text-xs text-[var(--color-primary)] font-semibold">{ticket.serial_number}</p>
                </div>
              ) : (
                <div className="flex flex-col items-center py-6">
                  <CheckCircle2 className="w-16 h-16 text-[var(--color-text-muted)]/30 mb-3" />
                  <p className="text-sm text-[var(--color-text-muted)] text-center">
                    {ticket.status === "active" ? "QR unavailable. Reload your ticket or contact support." : ticket.status === "redeemed" ? `Redeemed${ticket.redeemed_at ? ` on ${formatDate(ticket.redeemed_at)}` : ""}` : "Ticket no longer valid"}
                  </p>
                </div>
              )}
              <div className="flex justify-between items-center mt-4 pt-4 border-t border-[var(--color-border)] text-sm">
                <span className="text-[var(--color-text-muted)]">Value</span>
                <span className="font-bold">{ticket.price === 0 ? "Free" : formatCurrency(ticket.price)}</span>
              </div>
            </div>
          </motion.div>

          <motion.div variants={staggerItem} className="grid grid-cols-2 gap-3 mt-5 print:hidden">
            <Button variant="outline" onClick={handleShare}><Share2 className="w-4 h-4 mr-2" />Share</Button>
            <Button variant="outline" onClick={handlePrintPDF}><Download className="w-4 h-4 mr-2" />Save PDF</Button>
          </motion.div>

          {ticket.status === "active" && qr && (
            <motion.div variants={staggerItem} className="mt-4 flex items-start gap-2 text-xs text-[var(--color-text-muted)] bg-[var(--color-surface-2)] rounded-xl p-3 border border-[var(--color-border)] print:hidden">
              <AlertTriangle className="w-4 h-4 flex-shrink-0 text-amber-400" />
              Keep this QR private. Each ticket can only be scanned once.
            </motion.div>
          )}
        </motion.div>
      </div>
    </>
  );
}
