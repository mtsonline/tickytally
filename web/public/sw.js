// Service Worker: App-Dateien offline bereithalten und Updates selbst übernehmen.
// Strategie wie im Notenscanner: zuerst aus dem Netz (immer aktuell), offline aus dem Speicher.
// Die API (/api/) und Kalender-Abos (/cal/) werden nie zwischengespeichert. VERSION und SCRIPTS setzt tools/release.mjs.
const VERSION = 'tickytally-v0.11.3';
const SCRIPTS = ['js/admin-login.js', 'js/admin-people.js', 'js/admin-settings.js', 'js/admin.js', 'js/api.js',
  'js/app.js', 'js/audit.js', 'js/charts.js', 'js/checklist.js', 'js/chrome.js', 'js/dates.js', 'js/dom.js',
  'js/entries.js', 'js/fill.js', 'js/forms.js', 'js/groups.js', 'js/help.js', 'js/home.js', 'js/i18n.js',
  'js/list-actions.js', 'js/list-form.js', 'js/list-roles.js', 'js/list.js', 'js/lists.js', 'js/login.js',
  'js/notify.js', 'js/page.js', 'js/passkey.js', 'js/points.js', 'js/poll.js', 'js/profile.js', 'js/questions.js',
  'js/review.js', 'js/state.js'];
const SHELL = ['./', 'index.html', 'app.css', 'manifest.webmanifest', ...SCRIPTS,
  'i18n/de.json', 'i18n/en.json', 'icons/icon.svg', 'icons/logo.svg', 'icons/icon-180.png', 'icons/icon-192.png', 'icons/icon-512.png'];

self.addEventListener('install', e => {
  e.waitUntil(caches.open(VERSION)
    .then(c => Promise.all(SHELL.map(u => fetch(new Request(u, { cache: 'reload' })).then(r => r.ok && c.put(u, r)).catch(() => {}))))
    .then(() => self.skipWaiting()));
});

self.addEventListener('activate', e => {
  e.waitUntil(caches.keys().then(keys => Promise.all(keys.filter(k => k !== VERSION).map(k => caches.delete(k)))).then(() => self.clients.claim()));
});

self.addEventListener('fetch', e => {
  const url = new URL(e.request.url);
  if (e.request.method !== 'GET' || url.origin !== location.origin || url.pathname.startsWith('/api/') || url.pathname.startsWith('/cal/')) return;
  e.respondWith((async () => {
    const cache = await caches.open(VERSION);
    try {
      const res = await fetch(new Request(e.request, { cache: 'no-cache' }));
      if (res.ok) cache.put(e.request, res.clone());
      return res;
    } catch {
      return (await cache.match(e.request, { ignoreSearch: true })) || (e.request.mode === 'navigate' ? cache.match('index.html') : Response.error());
    }
  })());
});

// Mitteilungen (Web Push): Titel, Text und Link kommen verschlüsselt vom Server.
self.addEventListener('push', e => {
  let m = {};
  try { m = e.data ? e.data.json() : {}; } catch { /* ignore */ }
  e.waitUntil(self.registration.showNotification(m.title || 'Tickytally', {
    body: m.body || '', icon: 'icons/icon-192.png', badge: 'icons/icon-192.png', data: { url: m.url || './' },
  }));
});

// Tippen auf die Mitteilung: die App (oder ein offenes Fenster) zeigt den Link; nur eigene Adressen.
self.addEventListener('notificationclick', e => {
  e.notification.close();
  let url = new URL('./', self.registration.scope).href;
  try { const u = new URL(e.notification.data.url, self.registration.scope); if (u.origin === location.origin) url = u.href; } catch { /* ignore */ }
  e.waitUntil((async () => {
    const all = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
    for (const c of all) {
      if (new URL(c.url).origin !== location.origin) continue;
      // an open app shows the page itself (navigate() is not reliable in every browser)
      await c.focus().catch(() => {});
      c.postMessage({ type: 'open', url });
      return;
    }
    return self.clients.openWindow(url);
  })());
});
