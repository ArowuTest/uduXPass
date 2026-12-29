/// <reference lib="webworker" />

declare const self: ServiceWorkerGlobalScope;
declare const __SW_BUILD_ID__: string;
// Injected by Vite after it has assigned the content-hashed asset names.
declare const __SCANNER_FILES__: string[];

const prefix = 'uduxpass-scanner-';
const cacheName = prefix + __SW_BUILD_ID__;
const shell = ['/index.html', '/manifest.json', '/icon-192.png', '/icon-512.png', ...__SCANNER_FILES__];
const routes = new Set(['/', '/login', '/dashboard', '/create-session', '/history',
  '/conflicts', '/scan', '/validation-success', '/validation-error', '/404']);

self.addEventListener('install', event => {
  event.waitUntil((async () => {
    // A deployment may still be rolling out. Never replace a working scanner
    // with an incomplete shell or a SPA fallback returned for a missing chunk.
    const files = await Promise.all(shell.map(async file => {
      const response = await fetch(file, { cache: 'reload', redirect: 'error', credentials: 'omit' });
      const type = response.headers.get('content-type') ?? '';
      if (!response.ok || (file.endsWith('.js') && !/javascript/i.test(type)) ||
          (file.endsWith('.css') && !/text\/css/i.test(type)) ||
          (file !== '/index.html' && /text\/html/i.test(type))) {
        throw new Error('Invalid scanner asset ' + file);
      }
      if (file === '/index.html') {
        const html = await response.clone().text();
        const refs = [...html.matchAll(/(?:src|href)=["'](\/assets\/[^"']+)["']/g)];
        if (!refs.length || refs.some(match => !shell.includes(match[1]))) {
          throw new Error('Scanner HTML and assets are from different builds');
        }
      }
      return { file, response };
    }));
    const cache = await caches.open(cacheName);
    await Promise.all(files.map(({ file, response }) => cache.put(file, response)));
    await self.skipWaiting();
  })());
});

self.addEventListener('activate', event => {
  event.waitUntil((async () => {
    const names = await caches.keys();
    await Promise.all(names.filter(name => name.startsWith(prefix) && name !== cacheName)
      .map(name => caches.delete(name)));
    await self.clients.claim();
  })());
});

// Only serve the public shell. API traffic, other origins and unknown paths
// stay on the network. Offline admission uses the signed lease in IndexedDB.
self.addEventListener('fetch', event => {
  const request = event.request;
  const url = new URL(request.url);
  if (request.method !== 'GET' || url.origin !== self.location.origin ||
      request.headers.has('authorization')) return;
  const file = request.mode === 'navigate' && routes.has(url.pathname)
    ? '/index.html' : url.pathname;
  if (!shell.includes(file)) return;
  event.respondWith((async () => {
    const cache = await caches.open(cacheName);
    return await cache.match(file) ?? fetch(request);
  })());
});

export {};
