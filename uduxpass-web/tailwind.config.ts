import type { Config } from "tailwindcss";

const config: Config = {
  darkMode: "class",
  content: [
    "./src/pages/**/*.{js,ts,jsx,tsx,mdx}",
    "./src/components/**/*.{js,ts,jsx,tsx,mdx}",
    "./src/app/**/*.{js,ts,jsx,tsx,mdx}",
  ],
  theme: {
    extend: {
      colors: {
        /* Brand */
        brand: {
          25:  "oklch(0.98 0.03 85)",
          50:  "oklch(0.96 0.06 85)",
          100: "oklch(0.93 0.09 80)",
          200: "oklch(0.88 0.13 78)",
          300: "oklch(0.82 0.17 75)",
          400: "oklch(0.76 0.20 72)",
          500: "oklch(0.72 0.22 68)",
          600: "oklch(0.66 0.22 65)",
          700: "oklch(0.58 0.20 62)",
          800: "oklch(0.48 0.16 60)",
          900: "oklch(0.38 0.12 58)",
          950: "oklch(0.26 0.08 55)",
        },
        /* Semantic surface */
        "bg-primary":   "var(--color-bg-primary)",
        "bg-secondary": "var(--color-bg-secondary)",
        "bg-tertiary":  "var(--color-bg-tertiary)",
        "bg-overlay":   "var(--color-bg-overlay)",
        /* Semantic text */
        "text-pri":  "var(--color-text-primary)",
        "text-sec":  "var(--color-text-secondary)",
        "text-ter":  "var(--color-text-tertiary)",
        /* Border */
        "border-pri": "var(--color-border-primary)",
        "border-sec": "var(--color-border-secondary)",
        /* Status */
        success: "var(--color-success-fg)",
        warning: "var(--color-warning-fg)",
        error:   "var(--color-error-fg)",
        info:    "var(--color-info-fg)",
      },
      borderRadius: {
        sm:  "var(--radius-sm)",
        md:  "var(--radius-md)",
        lg:  "var(--radius-lg)",
        xl:  "var(--radius-xl)",
        "2xl": "var(--radius-2xl)",
      },
      boxShadow: {
        xs:    "var(--shadow-xs)",
        sm:    "var(--shadow-sm)",
        md:    "var(--shadow-md)",
        lg:    "var(--shadow-lg)",
        xl:    "var(--shadow-xl)",
        brand: "var(--shadow-brand)",
      },
      fontFamily: {
        sans:  ["var(--font-inter)", "ui-sans-serif", "system-ui", "sans-serif"],
        mono:  ["ui-monospace", "SFMono-Regular", "Menlo", "monospace"],
      },
      fontSize: {
        "display-2xl": ["4.5rem",  { lineHeight: "1.1",  letterSpacing: "-0.03em", fontWeight: "800" }],
        "display-xl":  ["3.75rem", { lineHeight: "1.1",  letterSpacing: "-0.025em", fontWeight: "800" }],
        "display-lg":  ["3rem",    { lineHeight: "1.15", letterSpacing: "-0.02em", fontWeight: "700" }],
        "display-md":  ["2.25rem", { lineHeight: "1.2",  letterSpacing: "-0.015em", fontWeight: "700" }],
        "display-sm":  ["1.875rem",{ lineHeight: "1.25", letterSpacing: "-0.01em", fontWeight: "600" }],
      },
      animation: {
        "fade-in":     "fadeIn 0.3s ease-out",
        "slide-up":    "slideUp 0.4s cubic-bezier(0.22, 1, 0.36, 1)",
        "scale-in":    "scaleIn 0.25s cubic-bezier(0.22, 1, 0.36, 1)",
        "spin-slow":   "spin 3s linear infinite",
        "pulse-brand": "pulseBrand 2s ease-in-out infinite",
      },
      keyframes: {
        fadeIn:     { from: { opacity: "0" }, to: { opacity: "1" } },
        slideUp:    { from: { opacity: "0", transform: "translateY(20px)" }, to: { opacity: "1", transform: "translateY(0)" } },
        scaleIn:    { from: { opacity: "0", transform: "scale(0.92)" }, to: { opacity: "1", transform: "scale(1)" } },
        pulseBrand: { "0%,100%": { boxShadow: "0 0 0 0 oklch(0.72 0.22 68 / 0.4)" }, "50%": { boxShadow: "0 0 0 12px oklch(0.72 0.22 68 / 0)" } },
      },
      backgroundImage: {
        "brand-gradient":  "linear-gradient(135deg, oklch(0.76 0.20 72), oklch(0.58 0.20 62))",
        "hero-gradient":   "radial-gradient(ellipse 80% 60% at 50% -10%, oklch(0.66 0.22 65 / 0.20), transparent)",
        "card-gradient":   "linear-gradient(135deg, oklch(0.13 0.016 260), oklch(0.10 0.014 260))",
        "noise":           "url('/noise.svg')",
      },
      transitionTimingFunction: {
        "ios-ease": "cubic-bezier(0.22, 1, 0.36, 1)",
        "ios-out":  "cubic-bezier(0, 0, 0.2, 1)",
      },
    },
  },
  plugins: [],
};

export default config;
