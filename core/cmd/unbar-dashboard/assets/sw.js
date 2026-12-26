// Unbar Dashboard dashboard service worker.
// App-shell only: HTML/CSS/fonts/icons. API calls are NEVER cached,
// so status, servers and settings are always live.
const CACHE = 'unbar-dashboard-v1.0.0';
const SHELL = ['/', '/manifest.webmanifest', '/icons/icon-192.png', '/icons/icon-512.png', '/icons/icon-180.png', '/assets/logo-light.png', '/assets/logo-dark.png', '/assets/fonts/Vazirmatn-Regular.woff2', '/assets/fonts/Vazirmatn-Bold.woff2', '/assets/fonts/Inter-Regular.woff2', '/assets/fonts/Inter-Bold.woff2'];
self.addEventListener('install', e => {
  e.waitUntil(caches.open(CACHE).then(c => c.addAll(SHELL)).then(() => self.skipWaiting()));
});
self.addEventListener('activate', e => {
  e.waitUntil(caches.keys()
    .then(keys => Promise.all(keys.filter(k => k !== CACHE).map(k => caches.delete(k))))
    .then(() => self.clients.claim()));
});
self.addEventListener('fetch', e => {
  const url = new URL(e.request.url);
  if (e.request.method !== 'GET' || url.pathname.startsWith('/api/')) return; // live data, never cache
  e.respondWith(
    fetch(e.request)
      .then(res => { const copy = res.clone(); caches.open(CACHE).then(c => c.put(e.request, copy)); return res; })
      .catch(() => caches.match(e.request))
  );
});
