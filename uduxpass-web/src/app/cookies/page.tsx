import type { Metadata } from "next";
import InfoPage from "@/components/layout/InfoPage";

export const metadata: Metadata = { title: "Cookie Policy" };

export default function CookiesPage() {
  return (
    <InfoPage
      title="Cookie Policy"
      intro="How uduXPass uses cookies and similar technologies."
      updated="June 2026"
    >
      <p>
        uduXPass uses a small number of cookies and similar technologies to make the platform work
        and to keep it secure.
      </p>
      <h2>Essential cookies</h2>
      <p>
        Required for core functionality such as keeping you signed in and protecting your session and
        checkout. The platform cannot function correctly without these.
      </p>
      <h2>Analytics</h2>
      <p>
        We may use privacy-respecting analytics to understand how the platform is used so we can
        improve it. These do not identify you personally.
      </p>
      <h2>Managing cookies</h2>
      <p>
        You can control or delete cookies through your browser settings. Disabling essential cookies
        may prevent sign-in and checkout from working. Questions? Contact{" "}
        <a href="mailto:support@uduxpass.com">support@uduxpass.com</a>.
      </p>
    </InfoPage>
  );
}
