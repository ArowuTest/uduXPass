import type { Metadata } from "next";
import InfoPage from "@/components/layout/InfoPage";

export const metadata: Metadata = { title: "Help Center" };

export default function HelpPage() {
  return (
    <InfoPage
      title="Help Center"
      intro="Quick answers to the most common questions. Still stuck? Email support@uduxpass.com."
    >
      <h2>Where is my ticket?</h2>
      <p>
        Your QR ticket is emailed to you the moment payment is confirmed, and is always available
        in your account under <a href="/dashboard">My Tickets</a>. If you don&apos;t see it, check
        your spam folder, then contact support.
      </p>
      <h2>What payment methods can I use?</h2>
      <p>MTN MoMo, airtime billing, Paystack, and major debit/credit cards.</p>
      <h2>My payment was deducted but I didn&apos;t get a ticket</h2>
      <p>
        Payments are verified automatically. If a charge succeeded but no ticket arrived within a
        few minutes, email <a href="mailto:support@uduxpass.com">support@uduxpass.com</a> with your
        payment reference and we&apos;ll resolve it.
      </p>
      <h2>Can I get a refund?</h2>
      <p>See our <a href="/refunds">Refund Policy</a> for details.</p>
      <h2>How does entry work?</h2>
      <p>
        Present the QR code on your ticket at the gate. Each code is unique and scans once — don&apos;t
        share screenshots of your ticket with anyone.
      </p>
    </InfoPage>
  );
}
