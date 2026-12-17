// Grove service worker: keeps the app shell available offline.
// Navigations and HTML are network-first, so a new deploy shows up right away.
// Hashed files under <base>assets/ are cache-first. Other same-origin GET
// files are network-first with a cached fallback. Cross-origin requests
// (Google sign-in, the sync API) and API or /healthz paths are never handled.
// Bump CACHE_VERSION when the caching rules change; old Grove caches are
// removed on activate.

const CACHE_VERSION = 'v1';
const CACHE_PREFIX = 'grove-shell-';
const CACHE_NAME = CACHE_PREFIX + CACHE_VERSION;

// The folder this worker is served from, e.g. /Personal_Projects_grove/
const BASE_PATH = new URL('./', self.location.href).pathname;
const INDEX_URL = BASE_PATH + 'index.html';

function isApiPath(pathname) {
  return (
    pathname === '/healthz' ||
    pathname.endsWith('/healthz') ||
    pathname.startsWith('/api/') ||
    pathname.includes('/api/')
  );
}

async function precacheShell() {
  const cache = await caches.open(CACHE_NAME);
  const indexUrl = new URL(INDEX_URL, self.location.href).href;
  const response = await fetch(indexUrl, { cache: 'reload' });
  if (!response.ok) return;
  await cache.put(indexUrl, response.clone());
  await cache.put(new URL(BASE_PATH, self.location.href).href, response.clone());
  // Cache the hashed scripts and stylesheets that the shell loads
  const html = await response.text();
  const refs = [...html.matchAll(/(?:src|href)="([^"]+)"/g)].map((m) => m[1]);
  const assets = refs
    .map((ref) => new URL(ref, indexUrl))
    .filter((url) => url.origin === self.location.origin && url.pathname.startsWith(BASE_PATH + 'assets/'));
  await Promise.all(
    assets.map(async (url) => {
      try {
        const res = await fetch(url.href, { cache: 'reload' });
        if (res.ok) await cache.put(url.href, res);
      } catch {
        // Filled in later by the runtime cache
      }
    })
  );
}

self.addEventListener('install', (event) => {
  event.waitUntil(precacheShell().then(() => self.skipWaiting()));
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) =>
        Promise.all(
          keys
            .filter((key) => key.startsWith(CACHE_PREFIX) && key !== CACHE_NAME)
            .map((key) => caches.delete(key))
        )
      )
      .then(() => self.clients.claim())
  );
});

async function putIfOk(request, response) {
  if (response && response.ok && response.type === 'basic') {
    const cache = await caches.open(CACHE_NAME);
    await cache.put(request, response.clone());
  }
  return response;
}

async function cachedShell() {
  const cache = await caches.open(CACHE_NAME);
  return (
    (await cache.match(INDEX_URL)) ||
    (await cache.match(BASE_PATH)) ||
    Response.error()
  );
}

// Network first: fresh deploy when online, cached app shell when offline
async function navigationHandler(request) {
  try {
    const response = await fetch(request);
    // GitHub Pages answers unknown routes with 404.html, a copy of index.html
    const isShellFallback =
      response.status === 404 && (response.headers.get('content-type') || '').includes('text/html');
    if (response.ok) await putIfOk(INDEX_URL, response);
    if (isShellFallback && !navigator.onLine) return cachedShell();
    return response;
  } catch {
    return cachedShell();
  }
}

async function cacheFirst(request) {
  const cache = await caches.open(CACHE_NAME);
  const cached = await cache.match(request);
  if (cached) return cached;
  const response = await fetch(request);
  return putIfOk(request, response);
}

async function networkFirst(request) {
  try {
    const response = await fetch(request);
    return await putIfOk(request, response);
  } catch {
    const cache = await caches.open(CACHE_NAME);
    const cached = await cache.match(request);
    return cached || Response.error();
  }
}

self.addEventListener('fetch', (event) => {
  const request = event.request;
  if (request.method !== 'GET') return;

  const url = new URL(request.url);
  // Leave cross-origin requests alone: Google sign-in, the sync API, anything else
  if (url.origin !== self.location.origin) return;
  // Only handle files inside this app's base path
  if (!url.pathname.startsWith(BASE_PATH)) return;
  if (isApiPath(url.pathname)) return;

  if (request.mode === 'navigate' || request.destination === 'document') {
    event.respondWith(navigationHandler(request));
    return;
  }
  if (url.pathname.startsWith(BASE_PATH + 'assets/')) {
    event.respondWith(cacheFirst(request));
    return;
  }
  event.respondWith(networkFirst(request));
});
