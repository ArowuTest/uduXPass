import Link from "next/link";
import { Ticket, Home, ArrowLeft } from "lucide-react";

export default function NotFound() {
  return (
    <div className="min-h-screen flex items-center justify-center px-4">
      <div className="text-center max-w-sm">
        <div className="text-[120px] font-black leading-none text-[var(--color-border)] mb-4 select-none">404</div>
        <h1 className="text-2xl font-black mb-2">Page Not Found</h1>
        <p className="text-[var(--color-text-muted)] mb-8">
          The page you&apos;re looking for doesn&apos;t exist or has been moved.
        </p>
        <div className="flex flex-col gap-3 items-center">
          <Link href="/"
            className="inline-flex items-center gap-2 h-11 px-6 bg-[var(--color-primary)] text-[var(--color-primary-fg)] rounded-xl font-semibold hover:opacity-90 transition-opacity">
            <Home className="w-4 h-4" /> Back to Home
          </Link>
        </div>
      </div>
    </div>
  );
}
