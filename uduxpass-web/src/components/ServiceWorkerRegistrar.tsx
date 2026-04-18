"use client";

import { useEffect } from "react";
import { usePathname } from "next/navigation";

/**
 * FE-017: Registers the service worker ONLY when the user is on a /scanner/* route.
 * This prevents the SW from intercepting requests for unrelated routes.
 * Also wires the SW message channel to deliver the scanner token for background sync.
 */
export default function ServiceWorkerRegistrar() {
  const pathname = usePathname();
  const isScanner = pathname?.startsWith("/scanner");

  useEffect(() => {
    if (!isScanner) return;
    if (typeof window === "undefined" || !("serviceWorker" in navigator)) return;

    navigator.serviceWorker
      .register("/sw.js", { scope: "/scanner/" })
      .then((reg) => {
        if (process.env.NODE_ENV === "development") {
          console.info("[SW] Registered for /scanner/. Scope:", reg.scope);
        }
        if (reg.waiting) reg.waiting.postMessage({ type: "SKIP_WAITING" });
      })
      .catch((err) => {
        // non-fatal — offline mode degrades gracefully
        if (process.env.NODE_ENV === "development") {
          console.warn("[SW] Registration failed:", err);
        }
      });

    // Deliver scanner token when SW requests it for background sync auth
    const handleMessage = (event: MessageEvent) => {
      if (event.data?.type === "GET_SCANNER_TOKEN") {
        // FE-002: token is in sessionStorage, not localStorage
        const token = sessionStorage.getItem("scanner_token") ?? null;
        event.ports[0]?.postMessage({ token });
      }
      if (event.data?.type === "QUEUE_COUNT") {
        window.dispatchEvent(
          new CustomEvent("scanner-offline-queue", { detail: { count: event.data.count } })
        );
      }
    };

    navigator.serviceWorker.addEventListener("message", handleMessage);
    return () => navigator.serviceWorker.removeEventListener("message", handleMessage);
  }, [isScanner]);

  return null;
}
