// Service worker: offline app shell, the share sheet target and push
// notifications. Personal data (/api/) is never cached here.
const VERSION = 'brain-0.3.1';
const SHELL = ['/', '/app.css', '/app.js', '/api.js', '/dom.js', '/md.js', '/views.js', '/views2.js',
  '/manifest.webmanifest', '/icon-192.png', '/icon-512.png', '/apple-touch-icon.png'];

self.addEventListener('install', (e) => {
  e.waitUntil(caches.open(VERSION).then((c) => c.addAll(SHELL)).then(() => self.skipWaiting()));
});

self.addEventListener('activate', (e) => {
  e.waitUntil((async () => {
    for (const k of await caches.keys()) if (k !== VERSION && k !== 'share') await caches.delete(k);
    await self.clients.claim();
  })());
});

self.addEventListener('fetch', (e) => {
  const url = new URL(e.request.url);
  if (url.origin !== location.origin) return;
  if (e.request.method === 'POST' && url.pathname === '/share') {
    e.respondWith(receiveShare(e.request));
    return;
  }
  if (e.request.method !== 'GET' || url.pathname.startsWith('/api/') || url.pathname === '/ca.crt') return;
  // Network first, so a server upgrade shows up at once; the cache keeps
  // the app opening when the VPN is down.
  e.respondWith((async () => {
    try {
      const res = await fetch(e.request);
      const nav = e.request.mode === 'navigate';
      if (res.ok && (nav || SHELL.includes(url.pathname))) {
        const c = await caches.open(VERSION);
        await c.put(nav ? '/' : url.pathname, res.clone());
      }
      return res;
    } catch {
      return (await caches.match(e.request.mode === 'navigate' ? '/' : url.pathname)) || (await caches.match('/'));
    }
  })());
});

// The share sheet POSTs here; keep the shared items until the app picks
// them up at #/capture?shared=1.
async function receiveShare(request) {
  const form = await request.formData();
  const cache = await caches.open('share');
  const meta = { title: form.get('title') || '', text: form.get('text') || '', url: form.get('url') || '', files: [] };
  let i = 0;
  for (const f of form.getAll('files')) {
    if (!(f instanceof File)) continue;
    const key = `/shared/${i++}`;
    await cache.put(key, new Response(f, { headers: { 'Content-Type': f.type, 'X-Name': encodeURIComponent(f.name) } }));
    meta.files.push(key);
  }
  await cache.put('/shared/meta', new Response(JSON.stringify(meta), { headers: { 'Content-Type': 'application/json' } }));
  return Response.redirect('/#/capture?shared=1', 303);
}

self.addEventListener('push', (e) => {
  let m = { title: 'Second Brain', body: '' };
  try { m = e.data.json(); } catch { if (e.data) m.body = e.data.text(); }
  e.waitUntil(self.registration.showNotification(m.title || 'Second Brain', {
    body: m.body || '', icon: '/icon-192.png', badge: '/icon-192.png', tag: m.path || 'brain',
    data: { path: m.path || '' },
  }));
});

self.addEventListener('notificationclick', (e) => {
  e.notification.close();
  const path = e.notification.data && e.notification.data.path;
  const target = path ? '/#/note/' + encodeURIComponent(path) : '/#/today';
  e.waitUntil((async () => {
    const wins = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
    for (const w of wins) {
      if ('focus' in w) { await w.focus(); w.navigate ? w.navigate(target) : w.postMessage({ open: target }); return; }
    }
    await self.clients.openWindow(target);
  })());
});
