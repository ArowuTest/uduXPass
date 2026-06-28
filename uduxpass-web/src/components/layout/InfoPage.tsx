import Navbar from "@/components/layout/Navbar";
import Footer from "@/components/layout/Footer";

/**
 * Shared layout for static content / policy pages (About, Contact, Help, legal).
 * Keeps the public chrome (navbar + footer) consistent and renders a readable
 * prose column on the light theme.
 */
export default function InfoPage({
  title,
  intro,
  updated,
  children,
}: {
  title: string;
  intro?: string;
  updated?: string;
  children: React.ReactNode;
}) {
  return (
    <main className="min-h-screen bg-[var(--color-bg-primary)]">
      <Navbar />
      <div className="pt-16">
        {/* Header band */}
        <div className="relative overflow-hidden border-b border-[var(--color-border-secondary)]">
          <div className="absolute inset-0 bg-hero-gradient opacity-60 pointer-events-none" aria-hidden />
          <div className="relative max-w-3xl mx-auto px-4 sm:px-6 py-14">
            <h1 className="text-4xl sm:text-5xl font-black tracking-tight">{title}</h1>
            {intro && (
              <p className="mt-4 text-lg text-[var(--color-text-secondary)] leading-relaxed">{intro}</p>
            )}
            {updated && (
              <p className="mt-3 text-xs text-[var(--color-text-tertiary)]">Last updated: {updated}</p>
            )}
          </div>
        </div>

        {/* Body */}
        <div className="max-w-3xl mx-auto px-4 sm:px-6 py-12">
          <div className="space-y-6 text-[var(--color-text-secondary)] leading-relaxed [&_h2]:text-xl [&_h2]:font-bold [&_h2]:text-[var(--color-text-primary)] [&_h2]:mt-8 [&_h2]:mb-2 [&_a]:text-[var(--color-brand-700)] [&_a]:font-medium hover:[&_a]:underline [&_strong]:text-[var(--color-text-primary)] [&_ul]:list-disc [&_ul]:pl-5 [&_ul]:space-y-1.5">
            {children}
          </div>
        </div>
      </div>
      <Footer />
    </main>
  );
}
