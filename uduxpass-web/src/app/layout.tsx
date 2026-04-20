import type { Metadata, Viewport } from "next";
import { Inter } from "next/font/google";
import { Toaster } from "sonner";
import "@/styles/globals.css";
import ServiceWorkerRegistrar from "@/components/ServiceWorkerRegistrar";

const inter = Inter({
  subsets: ["latin"],
  variable: "--font-inter",
  display: "swap",
});

export const metadata: Metadata = {
  title: { default: "uduXPass — Premium Concert Ticketing", template: "%s | uduXPass" },
  description: "Africa's premier event ticketing platform. Buy tickets to concerts, festivals, and live events. Secure QR delivery, pay with MoMo or card.",
  keywords: ["event tickets", "concert tickets", "Nigeria", "Africa", "uduXPass", "live events", "Lagos", "Abuja", "festival tickets"],
  metadataBase: new URL(process.env.NEXT_PUBLIC_APP_URL ?? "https://uduxpass.com"),
  openGraph: {
    type: "website",
    siteName: "uduXPass",
    images: [{ url: "/og-image.jpg", width: 1200, height: 630 }],
  },
  twitter: { card: "summary_large_image" },
  icons: { icon: "/favicon.ico", apple: "/apple-touch-icon.png" },
  manifest: "/manifest.json",
};

export const viewport: Viewport = {
  themeColor: [{ media: "(prefers-color-scheme: dark)", color: "#0a0a0f" }],
  width: "device-width",
  initialScale: 1,
  maximumScale: 5,
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" className="dark" suppressHydrationWarning>
      <body className={`${inter.variable} bg-[var(--color-bg-primary)] text-[var(--color-text-primary)] antialiased`}>
        <ServiceWorkerRegistrar />
        {children}
        <Toaster
          richColors
          position="top-right"
          toastOptions={{ duration: 4000 }}
        />
      </body>
    </html>
  );
}

