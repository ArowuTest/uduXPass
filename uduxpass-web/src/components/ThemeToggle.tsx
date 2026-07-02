"use client";

import { useEffect, useState } from "react";
import { Sun, Moon } from "lucide-react";

type Theme = "dark" | "light";

/**
 * Dark/light theme switch. The actual theme is applied before paint by the
 * inline script in the root layout; this button just flips the <html data-theme>
 * attribute and persists the choice. Starts from whatever that script set so it
 * stays in sync with no hydration flash.
 *
 * `withLabel` shows a short text next to the icon (e.g. "Light") so the control
 * is unambiguous — the icon + label describe the mode the button switches TO.
 */
export default function ThemeToggle({
  className = "",
  withLabel = false,
}: {
  className?: string;
  withLabel?: boolean;
}) {
  const [theme, setTheme] = useState<Theme>("dark");
  const [mounted, setMounted] = useState(false);

  useEffect(() => {
    // Sync from the DOM attribute the no-flash layout script already set. This is a
    // legitimate "read external state after mount" sync (can't run on the server).
    const current = (document.documentElement.getAttribute("data-theme") as Theme) ?? "dark";
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setTheme(current);
    setMounted(true);
  }, []);

  const toggle = () => {
    const next: Theme = theme === "dark" ? "light" : "dark";

    // Suppress ALL transitions for the instant of the switch. Without this, every
    // element with `transition-colors` cross-fades its background/text over ~200ms,
    // which on slower devices looks like dark bleeding through the light theme
    // mid-switch. Killing transitions makes the flip atomic, then we restore them.
    const kill = document.createElement("style");
    kill.appendChild(
      document.createTextNode("*,*::before,*::after{transition:none !important;}"),
    );
    document.head.appendChild(kill);

    document.documentElement.setAttribute("data-theme", next);
    try {
      localStorage.setItem("uxpass-theme", next);
    } catch {
      /* private mode — theme still applies for this session */
    }

    // Force a reflow so the no-transition styles apply to the new theme, then
    // remove the override on the next frame to re-enable normal transitions.
    window.getComputedStyle(document.body).getPropertyValue("background-color");
    requestAnimationFrame(() => {
      requestAnimationFrame(() => {
        if (kill.parentNode) kill.parentNode.removeChild(kill);
      });
    });

    setTheme(next);
  };

  const isDark = theme === "dark";
  // Icon + label describe the target mode (what you get when you click).
  const targetLabel = isDark ? "Light" : "Dark";
  const Icon = mounted && !isDark ? Moon : Sun;

  if (withLabel) {
    return (
      <button
        onClick={toggle}
        aria-label={`Switch to ${targetLabel.toLowerCase()} theme`}
        title={`Switch to ${targetLabel.toLowerCase()} mode`}
        className={`inline-flex items-center gap-2 px-3 py-2 rounded-lg text-sm font-medium text-[var(--color-text-secondary)] hover:text-[var(--color-text-primary)] hover:bg-[var(--color-bg-secondary)] transition-colors ${className}`}
      >
        <Icon className="w-[18px] h-[18px]" />
        <span>{targetLabel}</span>
      </button>
    );
  }

  return (
    <button
      onClick={toggle}
      aria-label={`Switch to ${targetLabel.toLowerCase()} theme`}
      title={`Switch to ${targetLabel.toLowerCase()} mode`}
      className={`w-9 h-9 rounded-lg flex items-center justify-center text-[var(--color-text-secondary)] hover:text-[var(--color-text-primary)] hover:bg-[var(--color-bg-secondary)] transition-colors ${className}`}
    >
      <Icon className="w-[18px] h-[18px]" />
    </button>
  );
}
