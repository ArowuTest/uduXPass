// uduXPass Scanner — Service Worker
// Strategy:
//   1. App shell (scanner routes + API client) → Cache First
//   2. API /scanner/* routes → Network First with offline fallback
//   3. Offline scan queue → IndexedDB → sync on reconnect via Background Sync
//
// IMPORTANT: This file must live at /public/sw.js to be served from origin root.

const CACHE_VERSION = "v1";
const STATIC_CACHE  = `uduxpass-static-${CACHE_VERSION}`;
const API_CACHE     = `uduxpass-api-${CACHE_VERSION}`;
const OFFLINE_DB    = "uduxpass-offline";

// App shell assets to pre-cache on install
const PRECACHE_URLS = [
  "/scanner/login",
  "/scanner/scan",
  "/scanner/dashboard",
  "/offline.html",
];

// ── Install ────────────────────────────────────────────────────────────────
self.addEventListener("install", (event) => {
  event.waitUntil(
    caches.open(STATIC_CACHE).then((cache) => {
      return cache.addAll(PRECACHE_URLS).catch((err) => {
        // Don't block install if pre-cache fails (network may be unavailable)
        console.warn("[SW] Pre-cache failed:", err);
      });
    }).then(() => self.skipWaiting())
  );
});

// ── Activate ───────────────────────────────────────────────────────────────
self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys().then((keys) =>
      Promise.all(
        keys
          .filter((k) => k !== STATIC_CACHE && k !== API_CACHE)
          .map((k) => caches.delete(k))
      )
    ).then(() => self.clients.claim())
  );
});

// ── Fetch ──────────────────────────────────────────────────────────────────
self.addEventListener("fetch", (event) => {
  const url = new URL(event.request.url);

  // 1. Scanner API calls → Network First, cache fallback for GETs
  if (url.pathname.startsWith("/api/v1/scanner")) {
    if (event.request.method === "GET") {
      event.respondWith(networkFirstWithCache(event.request, API_CACHE));
    } else {
      // POST /validate → try network, on failure enqueue offline
      event.respondWith(networkOrOfflineQueue(event.request));
    }
    return;
  }

  // 2. Scanner app shell → Cache First, fallback to network
  if (url.pathname.startsWith("/scanner")) {
    event.respondWith(cacheFirstWithNetwork(event.request, STATIC_CACHE));
    return;
  }

  // 3. Everything else → default browser behaviour
});

// ── Background Sync ────────────────────────────────────────────────────────
// Fires when connectivity is restored. Drains the offline scan queue.
self.addEventListener("sync", (event) => {
  if (event.tag === "sync-scans") {
    event.waitUntil(drainOfflineQueue());
  }
});

// ── Strategies ─────────────────────────────────────────────────────────────

async function networkFirstWithCache(request, cacheName) {
  try {
    const response = await fetch(request.clone());
    if (response.ok) {
      const cache = await caches.open(cacheName);
      cache.put(request, response.clone());
    }
    return response;
  } catch {
    const cached = await caches.match(request);
    return cached ?? offlineFallback();
  }
}

async function cacheFirstWithNetwork(request, cacheName) {
  const cached = await caches.match(request);
  if (cached) return cached;
  try {
    const response = await fetch(request.clone());
    if (response.ok) {
      const cache = await caches.open(cacheName);
      cache.put(request, response.clone());
    }
    return response;
  } catch {
    return offlineFallback();
  }
}

// For POST /scanner/validate — try network, on fail queue for later
async function networkOrOfflineQueue(request) {
  try {
    return await fetch(request.clone());
  } catch {
    // Store the request body for background sync
    const body = await request.json().catch(() => ({}));
    await enqueueOfflineScan({ url: request.url, body, timestamp: Date.now() });
    // Register background sync
    try {
      await self.registration.sync.register("sync-scans");
    } catch { /* Background Sync API not available */ }
    // Return synthetic "queued" response so UI knows to show pending state
    return new Response(
      JSON.stringify({ success: false, status: "queued", message: "Scan queued — will sync when online" }),
      { status: 202, headers: { "Content-Type": "application/json" } }
    );
  }
}

function offlineFallback() {
  return caches.match("/offline.html").then(
    (r) => r ?? new Response("Offline", { status: 503 })
  );
}

// ── IndexedDB offline queue ────────────────────────────────────────────────

function openOfflineDB() {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(OFFLINE_DB, 1);
    req.onupgradeneeded = (e) => {
      const db = e.target.result;
      if (!db.objectStoreNames.contains("scan_queue")) {
        db.createObjectStore("scan_queue", { autoIncrement: true });
      }
    };
    req.onsuccess  = () => resolve(req.result);
    req.onerror    = () => reject(req.error);
  });
}

async function enqueueOfflineScan(item) {
  const db = await openOfflineDB();
  return new Promise((resolve, reject) => {
    const tx    = db.transaction("scan_queue", "readwrite");
    const store = tx.objectStore("scan_queue");
    const req   = store.add(item);
    req.onsuccess = () => resolve(req.result);
    req.onerror   = () => reject(req.error);
  });
}

async function drainOfflineQueue() {
  const db = await openOfflineDB();
  const items = await getAllQueueItems(db);
  const token = await getScannerToken();

  for (const { key, value } of items) {
    try {
      const res = await fetch(value.url, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          ...(token ? { Authorization: `Bearer ${token}` } : {}),
        },
        body: JSON.stringify(value.body),
      });
      if (res.ok || res.status === 409) {
        // 409 = already validated (duplicate from retry) — safe to remove
        await removeQueueItem(db, key);
      }
    } catch {
      // Still offline — leave in queue
    }
  }
}

function getAllQueueItems(db) {
  return new Promise((resolve, reject) => {
    const tx    = db.transaction("scan_queue", "readonly");
    const store = tx.objectStore("scan_queue");
    const items = [];
    const cursor = store.openCursor();
    cursor.onsuccess = (e) => {
      const c = e.target.result;
      if (c) { items.push({ key: c.key, value: c.value }); c.continue(); }
      else resolve(items);
    };
    cursor.onerror = () => reject(cursor.error);
  });
}

function removeQueueItem(db, key) {
  return new Promise((resolve, reject) => {
    const tx  = db.transaction("scan_queue", "readwrite");
    const req = tx.objectStore("scan_queue").delete(key);
    req.onsuccess = () => resolve();
    req.onerror   = () => reject(req.error);
  });
}

// Retrieve scanner token from clients (postMessage round-trip)
async function getScannerToken() {
  const clients = await self.clients.matchAll({ type: "window" });
  if (!clients.length) return null;
  return new Promise((resolve) => {
    const channel = new MessageChannel();
    channel.port1.onmessage = (e) => resolve(e.data?.token ?? null);
    clients[0].postMessage({ type: "GET_SCANNER_TOKEN" }, [channel.port2]);
    setTimeout(() => resolve(null), 500); // timeout fallback
  });
}

// Listen for messages from the app (token delivery for background sync)
self.addEventListener("message", (event) => {
  if (event.data?.type === "SKIP_WAITING") {
    self.skipWaiting();
  }
  if (event.data?.type === "QUEUE_COUNT_REQUEST") {
    openOfflineDB().then((db) => getAllQueueItems(db)).then((items) => {
      event.source?.postMessage({ type: "QUEUE_COUNT", count: items.length });
    });
  }
});
