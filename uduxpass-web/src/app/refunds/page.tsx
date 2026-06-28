import type { Metadata } from "next";
import InfoPage from "@/components/layout/InfoPage";

export const metadata: Metadata = { title: "Refund Policy" };

export default function RefundsPage() {
  return (
    <InfoPage
      title="Refund Policy"
      intro="When and how refunds are issued for uduXPass tickets."
      updated="June 2026"
    >
      <h2>Cancelled events</h2>
      <p>
        If an event is cancelled by the organiser, you are entitled to a refund of the ticket price.
        Refunds are issued to the original payment method. Booking fees may be non-refundable except
        where required by law.
      </p>
      <h2>Rescheduled events</h2>
      <p>
        If an event is rescheduled, your ticket remains valid for the new date. If you cannot attend
        the new date, contact support before the event to discuss options.
      </p>
      <h2>Change of mind</h2>
      <p>
        Because tickets grant access to a specific event, all sales are final unless the event is
        cancelled or otherwise stated by the organiser.
      </p>
      <h2>How to request a refund</h2>
      <p>
        Email <a href="mailto:support@uduxpass.com">support@uduxpass.com</a> with your order reference.
        Approved refunds are typically processed within 5–10 business days, depending on your payment
        provider.
      </p>
    </InfoPage>
  );
}
