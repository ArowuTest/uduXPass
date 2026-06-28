import type { Metadata } from "next";
import InfoPage from "@/components/layout/InfoPage";

export const metadata: Metadata = { title: "Contact Us" };

export default function ContactPage() {
  return (
    <InfoPage
      title="Contact Us"
      intro="We're here to help with bookings, tickets, payments and anything else."
    >
      <h2>Support</h2>
      <p>
        Email <a href="mailto:support@uduxpass.com">support@uduxpass.com</a> and our team will get
        back to you. Please include your order reference if your message is about a purchase.
      </p>
      <h2>For organisers</h2>
      <p>
        Want to sell tickets to your event on uduXPass? Write to{" "}
        <a href="mailto:partners@uduxpass.com">partners@uduxpass.com</a>.
      </p>
      <h2>Follow us</h2>
      <ul>
        <li><a href="https://instagram.com/uduxpass" target="_blank" rel="noopener noreferrer">Instagram</a></li>
        <li><a href="https://twitter.com/uduxpass" target="_blank" rel="noopener noreferrer">X (Twitter)</a></li>
        <li><a href="https://youtube.com/uduxpass" target="_blank" rel="noopener noreferrer">YouTube</a></li>
      </ul>
    </InfoPage>
  );
}
