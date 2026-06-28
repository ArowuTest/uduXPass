import type { Metadata } from "next";
import InfoPage from "@/components/layout/InfoPage";

export const metadata: Metadata = { title: "Privacy Policy" };

export default function PrivacyPage() {
  return (
    <InfoPage
      title="Privacy Policy"
      intro="How we collect, use and protect your personal information."
      updated="June 2026"
    >
      <p>
        This policy explains what data uduXPass collects and how we use it. Questions can be sent to{" "}
        <a href="mailto:support@uduxpass.com">support@uduxpass.com</a>.
      </p>
      <h2>Information we collect</h2>
      <ul>
        <li>Account details you provide — name, email and/or phone number.</li>
        <li>Order and ticket information needed to fulfil your purchase.</li>
        <li>Payment confirmations from our payment partners (we do not store full card details).</li>
        <li>Basic technical data such as device and usage information to keep the service secure.</li>
      </ul>
      <h2>How we use it</h2>
      <ul>
        <li>To process orders and deliver your tickets.</li>
        <li>To verify entry at events and prevent fraud.</li>
        <li>To provide support and send essential service messages.</li>
      </ul>
      <h2>Sharing</h2>
      <p>
        We share data only as needed to deliver the service — for example with payment processors and
        the organiser of an event you purchase from. We do not sell your personal data.
      </p>
      <h2>Your rights</h2>
      <p>
        You may request access to, correction of, or deletion of your personal data by contacting
        support. We retain data only as long as necessary for the purposes above or as required by law.
      </p>
      <h2>Security</h2>
      <p>
        Tickets are cryptographically signed and payment data is handled by PCI-compliant partners. We
        apply industry-standard safeguards to protect your information.
      </p>
    </InfoPage>
  );
}
