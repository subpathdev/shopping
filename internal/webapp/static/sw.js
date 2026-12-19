// The service worker keeps the app itself available without signal. The list
// is not cached here: app.js keeps its own copy and queue. __BUILD__ is
// replaced by a hash of the files when the service serves this file, so a new
// version gets a new cache.
const CACHE = 'shopping-__BUILD__';
const SHELL = ['/', '/app.js', '/state.js', '/texts.js', '/account.js', '/categories.js', '/sheets.js', '/style.css', '/manifest.webmanifest',
  '/icons/icon.svg', '/icons/icon-192.png', '/icons/icon-512.png', '/icons/icon-maskable-512.png'];

self.addEventListener('install', (event) => {
  event.waitUntil(caches.open(CACHE).then((c) => c.addAll(SHELL)).then(() => self.skipWaiting()));
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()));
});

// Files of the app: from the cache at once, refreshed in the background.
self.addEventListener('fetch', (event) => {
  const req = event.request;
  const url = new URL(req.url);
  if (req.method !== 'GET' || url.origin !== self.location.origin || url.pathname.startsWith('/api/') || url.pathname.startsWith('/auth/') || url.pathname === '/healthz') {
    return;
  }
  event.respondWith((async () => {
    const cache = await caches.open(CACHE);
    const hit = await cache.match(req.mode === 'navigate' ? '/' : req, { ignoreSearch: true });
    const fresh = fetch(req).then((res) => {
      if (res.ok && !req.headers.has('range')) cache.put(req.mode === 'navigate' ? '/' : req, res.clone());
      return res;
    }).catch(() => hit || Response.error());
    // The refresh must finish even if the page has what it needs already.
    event.waitUntil(fresh.catch(() => undefined));
    return hit || fresh;
  })());
});
