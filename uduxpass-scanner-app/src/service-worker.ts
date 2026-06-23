/// <reference lib="webworker" />

/**
 * Service Worker for uduXPass Scanner PWA
 * Provides offline caching and background sync capabilities
 * 
 * Enterprise-grade TypeScript implementation with full type safety
 */

declare const self: ServiceWorkerGlobalScope;

// __SW_BUILD_ID__ is replaced at build time (vite define) with a per-deploy id, so the
// cache names change every release. This makes the SW file byte-different each deploy →
// the browser detects the update, the new worker activates, and old caches are purged.
// Without a changing id, an installed PWA would serve the first cached shell forever.
declare const __SW_BUILD_ID__: string;
const BUILD_ID = typeof __SW_BUILD_ID__ !== 'undefined' ? __SW_BUILD_ID__ : 'dev';
const CACHE_NAME = `uduxpass-scanner-${BUILD_ID}`;
const RUNTIME_CACHE = `uduxpass-scanner-runtime-${BUILD_ID}`;

// Assets to cache on install
const STATIC_ASSETS: string[] = [
  '/',
  '/index.html',
  '/manifest.json',
  '/icon-192.png',
  '/icon-512.png',
];

/**
 * Install event - cache static assets
 */
self.addEventListener('install', (event: ExtendableEvent) => {
  console.log('[Service Worker] Installing...');
  
  event.waitUntil(
    caches.open(CACHE_NAME)
      .then((cache: Cache) => {
        console.log('[Service Worker] Caching static assets');
        return cache.addAll(STATIC_ASSETS);
      })
      .then(() => {
        console.log('[Service Worker] Installed successfully');
        return self.skipWaiting(); // Activate immediately
      })
      .catch((error: Error) => {
        console.error('[Service Worker] Installation failed:', error);
      })
  );
});

/**
 * Activate event - clean up old caches
 */
self.addEventListener('activate', (event: ExtendableEvent) => {
  console.log('[Service Worker] Activating...');
  
  event.waitUntil(
    caches.keys()
      .then((cacheNames: string[]) => {
        return Promise.all(
          cacheNames
            .filter((cacheName: string) => {
              // Delete old caches
              return cacheName !== CACHE_NAME && cacheName !== RUNTIME_CACHE;
            })
            .map((cacheName: string) => {
              console.log('[Service Worker] Deleting old cache:', cacheName);
              return caches.delete(cacheName);
            })
        );
      })
      .then(() => {
        console.log('[Service Worker] Activated successfully');
        return self.clients.claim(); // Take control immediately
      })
  );
});

/**
 * Fetch event - serve from cache, fallback to network
 */
self.addEventListener('fetch', (event: FetchEvent) => {
  const { request } = event;
  const url = new URL(request.url);

  // Skip non-GET requests
  if (request.method !== 'GET') {
    return;
  }

  // Skip non-http(s) requests
  if (!url.protocol.startsWith('http')) {
    return;
  }

  // API requests - network-only, never cached.
  // Authed API responses must not be stored in the Cache API (stale data + leakage risk);
  // the app's genuine offline capability comes from IndexedDB (the event manifest + queue),
  // not from cached HTTP responses. Let these requests hit the network and surface their
  // own errors, which the app handles (and falls back to offline validation for).
  if (url.pathname.startsWith('/v1/')) {
    return;
  }

  // Static assets - Cache first, network fallback
  event.respondWith(
    caches.match(request)
      .then((cachedResponse: Response | undefined) => {
        if (cachedResponse) {
          console.log('[Service Worker] Serving from cache:', url.pathname);
          return cachedResponse;
        }

        // Not in cache, fetch from network
        return fetch(request)
          .then((response: Response) => {
            // Clone response before caching
            const responseClone = response.clone();
            
            // Cache successful responses
            if (response.ok) {
              caches.open(RUNTIME_CACHE).then((cache: Cache) => {
                cache.put(request, responseClone);
              });
            }
            
            return response;
          })
          .catch((error: Error) => {
            console.error('[Service Worker] Fetch failed:', error);
            
            // Return offline page for navigation requests
            if (request.mode === 'navigate') {
              return caches.match('/index.html').then((response: Response | undefined) => {
                return response || new Response('Offline', { status: 503 });
              });
            }
            
            throw error;
          });
      })
  );
});

// NOTE: Offline-validation sync is handled in the app (src/lib/offlineSync.ts), NOT here.
// A service worker cannot read the scanner's sessionStorage auth token, so it cannot make
// authenticated calls to the batch endpoint. The app drains the IndexedDB queue on
// reconnect, on app load, and on a timer while scanning. (The previous SW `sync` handler
// was a non-functional stub and has been removed to avoid implying it does anything.)

/**
 * Message handler - for communication with main app
 */
interface ServiceWorkerMessage {
  type: string;
  urls?: string[];
}

self.addEventListener('message', (event: ExtendableMessageEvent) => {
  const data = event.data as ServiceWorkerMessage;
  console.log('[Service Worker] Message received:', data);
  
  if (data && data.type === 'SKIP_WAITING') {
    self.skipWaiting();
  }
  
  if (data && data.type === 'CACHE_URLS') {
    const urls = data.urls || [];
    event.waitUntil(
      caches.open(RUNTIME_CACHE)
        .then((cache: Cache) => cache.addAll(urls))
        .then(() => {
          console.log('[Service Worker] Cached additional URLs');
        })
    );
  }
});

export {};
