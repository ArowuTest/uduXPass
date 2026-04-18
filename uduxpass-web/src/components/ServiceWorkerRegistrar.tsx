"use client";

import { useEffect } from "react";

/**
 * Registers the service worker (sw.js) on scanner routes only.
 * Also wires up the SW message channel to deliver the scanner token
 * for background sync authentication.
 */
export default function ServiceWorkerRegistrar() {
  useEffect(() => {
    if (typeof window === "undefined" || !("serviceWorker" in navigator)) return;

    // Register the service worker
    navigator.serviceWorker
      .register("/sw.js", { scope: "/" })
      .then((reg) => {
        console.info("[SW] Registered. Scope:", reg.scope);
        // Notify waiting SW to take over immediately
        if (reg.waiting) {
          reg.waiting.postMessage({ type: "SKIP_WAITING" });
        }
      })
      .catch((err) => {
        console.warn("[SW] Registration failed:", err);
      });

    // When SW asks for scanner token (for background sync auth), deliver it
    navigator.serviceWorker.addEventListener("message", (event) => {
      if (event.data?.type === "GET_SCANNER_TOKEN") {
        const token = localStorage.getItem("scanner_token") ?? null;
        event.ports[0]?.postMessage({ token });
      }
    });

    // Listen for queue-count updates (badge indicator)
    navigator.serviceWorker.addEventListener("message", (event) => {
      if (event.data?.type === "QUEUE_COUNT") {
        // Dispatch custom event that scanner pages can listen to
        window.dispatchEvent(
          new CustomEvent("scanner-offline-queue", { detail: { count: event.data.count } })
        );
      }
    });
  }, []);

  return null; // renders nothing
}
