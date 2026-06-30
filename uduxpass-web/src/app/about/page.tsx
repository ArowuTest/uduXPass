import type { Metadata } from "next";
import InfoPage from "@/components/layout/InfoPage";

export const metadata: Metadata = { title: "About" };

export default function AboutPage() {
  return (
    <InfoPage
      title="About uduXPass"
      intro="Africa's premier event ticketing platform — built mobile-first for the way the continent buys and attends live events."
    >
      <p>
        uduXPass makes it simple to discover concerts, festivals, comedy nights and live shows
        across Africa, and to buy tickets in seconds. Every ticket is delivered instantly as a
        secure, fraud-proof QR code that scans once at the gate.
      </p>
      <h2>What we do</h2>
      <ul>
        <li>Instant QR ticket delivery the moment payment is confirmed.</li>
        <li>Flexible payments — MTN MoMo, airtime billing, Paystack, and major cards.</li>
        <li>Organiser-defined tiers: GA, VIP, VVIP and table packages.</li>
        <li>Livestream access for select events via uduXConcerts.</li>
      </ul>
      <h2>Our mission</h2>
      <p>
        To give fans a trustworthy, fast way to access the events they love — and give organisers
        the tools to sell out with confidence and zero overselling.
      </p>
      <p>
        Questions or partnership enquiries? Reach us at{" "}
        <a href="mailto:support@uduxpass.com">support@uduxpass.com</a>.
      </p>
    </InfoPage>
  );
}
