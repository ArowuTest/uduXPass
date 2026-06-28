import type { Metadata } from "next";
import InfoPage from "@/components/layout/InfoPage";

export const metadata: Metadata = { title: "Terms of Service" };

export default function TermsPage() {
  return (
    <InfoPage
      title="Terms of Service"
      intro="The terms that govern your use of uduXPass."
      updated="June 2026"
    >
      <p>
        By creating an account or buying a ticket on uduXPass, you agree to these terms. Please read
        them carefully. For any questions, contact{" "}
        <a href="mailto:support@uduxpass.com">support@uduxpass.com</a>.
      </p>
      <h2>1. Tickets &amp; entry</h2>
      <p>
        A ticket is a revocable licence to attend the specified event. Each ticket carries a unique
        QR code that is valid for a single entry. Reproducing, reselling above face value, or sharing
        a ticket may result in it being voided without refund.
      </p>
      <h2>2. Purchases &amp; payment</h2>
      <p>
        All prices are shown inclusive of any applicable booking fee before you confirm payment.
        Orders are only confirmed once payment is verified. We reserve the right to cancel orders
        suspected of fraud.
      </p>
      <h2>3. Cancellations &amp; changes</h2>
      <p>
        Events may be rescheduled or cancelled by the organiser. Where an event is cancelled,
        refunds are handled per our <a href="/refunds">Refund Policy</a>.
      </p>
      <h2>4. Acceptable use</h2>
      <p>
        You agree not to misuse the platform, attempt to bypass security, or interfere with other
        users. Accounts found in breach may be suspended.
      </p>
      <h2>5. Liability</h2>
      <p>
        uduXPass is a ticketing platform and is not the organiser of the events listed. The organiser
        is responsible for the event itself. To the extent permitted by law, our liability is limited
        to the value of the affected ticket(s).
      </p>
      <h2>6. Changes to these terms</h2>
      <p>
        We may update these terms from time to time. Continued use of the platform after changes take
        effect constitutes acceptance of the revised terms.
      </p>
    </InfoPage>
  );
}
