// Shared UI primitives for uduXPass Next.js frontend
// All components follow the dark-luxury design system defined in globals.css

"use client";

import * as React from "react";
import { cn } from "@/lib/utils";

// ─── Button ──────────────────────────────────────────────────────────────────

type ButtonVariant = "primary" | "accent" | "secondary" | "outline" | "ghost" | "destructive";
type ButtonSize = "sm" | "md" | "lg" | "icon";

interface ButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: ButtonSize;
  loading?: boolean;
}

export const Button = React.forwardRef<HTMLButtonElement, ButtonProps>(
  ({ className, variant = "primary", size = "md", loading, disabled, children, ...props }, ref) => {
    const base =
      "inline-flex items-center justify-center font-semibold rounded-xl transition-all duration-200 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-primary)] focus-visible:ring-offset-2 focus-visible:ring-offset-[var(--color-background)] disabled:pointer-events-none disabled:opacity-50 active:scale-[0.97]";

    const variants: Record<ButtonVariant, string> = {
      primary:
        "bg-[var(--color-primary)] text-[var(--color-primary-fg)] hover:opacity-90 shadow-lg shadow-[var(--color-primary)]/25",
      accent:
        "bg-[var(--color-accent-500)] text-[var(--color-accent-fg)] hover:bg-[var(--color-accent-600)] shadow-lg shadow-[var(--color-accent-500)]/30",
      secondary:
        "bg-[var(--color-surface-2)] text-[var(--color-text)] hover:bg-[var(--color-surface-3)] border border-[var(--color-border)]",
      outline:
        "border border-[var(--color-border)] text-[var(--color-text)] hover:border-[var(--color-primary)]/50 hover:text-[var(--color-primary)] bg-transparent",
      ghost:
        "text-[var(--color-text-muted)] hover:text-[var(--color-text)] hover:bg-[var(--color-surface-2)] bg-transparent",
      destructive:
        "bg-[var(--color-destructive)]/15 text-[var(--color-destructive)] border border-[var(--color-destructive)]/30 hover:bg-[var(--color-destructive)]/25",
    };

    const sizes: Record<ButtonSize, string> = {
      sm: "h-8 px-3 text-xs gap-1.5",
      md: "h-11 px-5 text-sm gap-2",
      lg: "h-13 px-7 text-base gap-2.5",
      icon: "h-9 w-9 p-0",
    };

    return (
      <button
        ref={ref}
        className={cn(base, variants[variant], sizes[size], className)}
        disabled={disabled || loading}
        {...props}
      >
        {loading ? (
          <>
            <span className="w-4 h-4 border-2 border-current/30 border-t-current rounded-full animate-spin" />
            <span className="ml-1">{children}</span>
          </>
        ) : children}
      </button>
    );
  }
);
Button.displayName = "Button";

// ─── Input ───────────────────────────────────────────────────────────────────

interface InputProps extends React.InputHTMLAttributes<HTMLInputElement> {
  error?: string;
  label?: string;
  hint?: string;
  leftIcon?: React.ReactNode;
  rightIcon?: React.ReactNode;
}

export const Input = React.forwardRef<HTMLInputElement, InputProps>(
  ({ className, error, label, hint, leftIcon, rightIcon, id, ...props }, ref) => {
    const inputId = id ?? label?.toLowerCase().replace(/\s+/g, "-");
    return (
      <div className="w-full space-y-1.5">
        {label && (
          <label htmlFor={inputId} className="block text-sm font-medium text-[var(--color-text)]">
            {label}
          </label>
        )}
        <div className="relative">
          {leftIcon && (
            <span className="absolute left-3 top-1/2 -translate-y-1/2 text-[var(--color-text-muted)]">
              {leftIcon}
            </span>
          )}
          <input
            ref={ref}
            id={inputId}
            className={cn(
              "w-full rounded-xl border bg-[var(--color-surface-2)] px-3 py-2.5 text-sm text-[var(--color-text)] placeholder:text-[var(--color-text-muted)] transition-colors",
              "border-[var(--color-border)] hover:border-[var(--color-border-strong)] focus:border-[var(--color-primary)] focus:outline-none focus:ring-1 focus:ring-[var(--color-primary)]/40",
              error && "border-[var(--color-destructive)] focus:ring-[var(--color-destructive)]/30",
              leftIcon && "pl-9",
              rightIcon && "pr-9",
              className
            )}
            {...props}
          />
          {rightIcon && (
            <span className="absolute right-3 top-1/2 -translate-y-1/2 text-[var(--color-text-muted)] cursor-pointer">
              {rightIcon}
            </span>
          )}
        </div>
        {error && <p className="text-xs text-[var(--color-destructive)]">{error}</p>}
        {hint && !error && <p className="text-xs text-[var(--color-text-muted)]">{hint}</p>}
      </div>
    );
  }
);
Input.displayName = "Input";

// ─── Card ────────────────────────────────────────────────────────────────────

interface CardProps extends React.HTMLAttributes<HTMLDivElement> {
  glow?: boolean;
  elevated?: boolean;
}

export function Card({ className, glow, elevated, children, ...props }: CardProps) {
  return (
    <div
      className={cn(
        "rounded-2xl border border-[var(--color-border)] p-6",
        elevated
          ? "bg-[image:var(--gradient-surface)] shadow-[var(--shadow-md)]"
          : "bg-[var(--color-surface-1)]",
        glow && "shadow-lg shadow-[var(--color-primary)]/10",
        className
      )}
      {...props}
    >
      {children}
    </div>
  );
}

// ─── Badge ───────────────────────────────────────────────────────────────────

type BadgeVariant = "default" | "success" | "warning" | "error" | "info" | "accent" | "glass";

interface BadgeProps extends React.HTMLAttributes<HTMLSpanElement> {
  variant?: BadgeVariant;
}

export function Badge({ className, variant = "default", children, ...props }: BadgeProps) {
  const variants: Record<BadgeVariant, string> = {
    default: "bg-[var(--color-surface-3)] text-[var(--color-text-muted)]",
    success: "bg-[var(--color-primary)]/15 text-[var(--color-primary)] border border-[var(--color-primary)]/25",
    warning: "bg-amber-500/15 text-amber-400 border border-amber-500/25",
    error: "bg-[var(--color-destructive)]/15 text-[var(--color-destructive)] border border-[var(--color-destructive)]/25",
    info: "bg-sky-500/15 text-sky-400 border border-sky-500/25",
    accent: "bg-[var(--color-accent-500)]/15 text-[var(--color-accent-300)] border border-[var(--color-accent-500)]/30",
    glass: "bg-black/45 text-white backdrop-blur-md border border-white/15",
  };
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-xs font-medium",
        variants[variant],
        className
      )}
      {...props}
    >
      {children}
    </span>
  );
}

// ─── Spinner ─────────────────────────────────────────────────────────────────

export function Spinner({ className }: { className?: string }) {
  return (
    <div
      className={cn(
        "w-6 h-6 rounded-full border-2 border-[var(--color-primary)]/30 border-t-[var(--color-primary)] animate-spin",
        className
      )}
    />
  );
}

// ─── ErrorMessage ────────────────────────────────────────────────────────────

export function ErrorMessage({ message }: { message: string }) {
  if (!message) return null;
  return (
    <div className="rounded-xl border border-[var(--color-destructive)]/25 bg-[var(--color-destructive)]/10 px-4 py-3 text-sm text-[var(--color-destructive)]">
      {message}
    </div>
  );
}

// ─── Divider ─────────────────────────────────────────────────────────────────

export function Divider({ label }: { label?: string }) {
  if (!label) return <hr className="border-[var(--color-border)]" />;
  return (
    <div className="flex items-center gap-3">
      <hr className="flex-1 border-[var(--color-border)]" />
      <span className="text-xs text-[var(--color-text-muted)]">{label}</span>
      <hr className="flex-1 border-[var(--color-border)]" />
    </div>
  );
}

// ─── OTPInput ────────────────────────────────────────────────────────────────

interface OTPInputProps {
  value: string;
  onChange: (val: string) => void;
  length?: number;
  disabled?: boolean;
}

export function OTPInput({ value, onChange, length = 6, disabled }: OTPInputProps) {
  const refs = React.useRef<(HTMLInputElement | null)[]>([]);

  const handleChange = (index: number, char: string) => {
    const digit = char.replace(/\D/g, "").slice(-1);
    const next = value.split("");
    next[index] = digit;
    const newVal = next.join("");
    onChange(newVal.padEnd(length, "").slice(0, length));
    if (digit && index < length - 1) refs.current[index + 1]?.focus();
  };

  const handleKeyDown = (index: number, e: React.KeyboardEvent) => {
    if (e.key === "Backspace" && !value[index] && index > 0) {
      refs.current[index - 1]?.focus();
    }
  };

  const handlePaste = (e: React.ClipboardEvent) => {
    const pasted = e.clipboardData.getData("text").replace(/\D/g, "").slice(0, length);
    onChange(pasted.padEnd(length, "").slice(0, length));
    refs.current[Math.min(pasted.length, length - 1)]?.focus();
    e.preventDefault();
  };

  return (
    <div className="flex gap-2 justify-center">
      {Array.from({ length }).map((_, i) => (
        <input
          key={i}
          ref={(el) => { refs.current[i] = el; }}
          type="text"
          inputMode="numeric"
          maxLength={1}
          value={value[i] ?? ""}
          onChange={(e) => handleChange(i, e.target.value)}
          onKeyDown={(e) => handleKeyDown(i, e)}
          onPaste={handlePaste}
          disabled={disabled}
          className={cn(
            "w-11 h-13 rounded-xl border text-center text-xl font-bold bg-[var(--color-surface-2)] text-[var(--color-text)] transition-colors",
            "border-[var(--color-border)] focus:border-[var(--color-primary)] focus:outline-none focus:ring-1 focus:ring-[var(--color-primary)]/40",
            value[i] && "border-[var(--color-primary)]/60"
          )}
        />
      ))}
    </div>
  );
}
