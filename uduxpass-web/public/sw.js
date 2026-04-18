/// <reference lib="webworker" />
/**
 * uduXPass Service Worker — Next.js version
 * Ported from uduxpass-scanner-app/src/service-worker.ts
 * Provides: offline caching, cache-first for assets, network-first for API, background sync
 */

declare const self: ServiceWorkerGlobalScope;

const CACHE_NAME = "uduxpass-v1";
const RUNTIME_CACHE = "uduxpass-runtime-v1";

const STATIC_ASSETS = ["/", "/manifest.json", "/offline.html"];

self.addEventListener("install", (event: ExtendableEvent) => {
  event.waitUntil(
    caches.open(CACHE_NAME)
      .then(cache => cache.addAll(STATIC_ASSETS))
      .then(() => self.skipWaiting())
      .catch(console.error)
  );
});

self.addEventListener("activate", (event: ExtendableEvent) => {
  event.waitUntil(
    caches.keys().then(keys =>
      Promise.all(
        keys.filter(k => k !== CACHE_NAME && k !== RUNTIME_CACHE).map(k => caches.delete(k))
      )
    ).then(() => self.clients.claim())
  );
});

self.addEventListener("fetch", (event: FetchEvent) => {
  const { request } = event;
  const url = new URL(request.url);

  if (request.method !== "GET" || !url.protocol.startsWith("http")) return;

  // API: network-first, cache fallback
  if (url.pathname.startsWith("/api/v1/") || url.pathname.startsWith("/v1/")) {
    event.respondWith(
      fetch(request)
        .then(response => {
          if (response.ok) {
            caches.open(RUNTIME_CACHE).then(c => c.put(request, response.clone()));
          }
          return response;
        })
        .catch(() =>
          caches.match(request).then(cached =>
            cached || new Response(
              JSON.stringify({ success: false, error: "Offline — no cached data", offline: true }),
              { status: 503, headers: { "Content-Type": "application/json" } }
            )
          )
        )
    );
    return;
  }

  // Static: cache-first, network fallback
  event.respondWith(
    caches.match(request).then(cached => {
      if (cached) return cached;
      return fetch(request).then(response => {
        if (response.ok) {
          caches.open(RUNTIME_CACHE).then(c => c.put(request, response.clone()));
        }
        return response;
      }).catch(() => {
        if (request.mode === "navigate") {
          return caches.match("/offline.html").then(r => r || new Response("Offline", { status: 503 }));
        }
        throw new Error("Fetch failed");
      });
    })
  );
});

// Background sync
self.addEventListener("sync", (event: Event) => {
  const syncEvent = event as ExtendableEvent & { tag: string };
  if (syncEvent.tag === "sync-validations") {
    syncEvent.waitUntil(
      Promise.resolve().then(() => console.log("[SW] Background sync triggered"))
    );
  }
});

// Message handler
self.addEventListener("message", (event: ExtendableMessageEvent) => {
  const data = event.data as { type: string; urls?: string[] };
  if (data?.type === "SKIP_WAITING") self.skipWaiting();
  if (data?.type === "CACHE_URLS" && data.urls?.length) {
    event.waitUntil(caches.open(RUNTIME_CACHE).then(c => c.addAll(data.urls!)));
  }
});

export {};
