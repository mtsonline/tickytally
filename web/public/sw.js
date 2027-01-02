// Service Worker: App-Dateien offline bereithalten und Updates selbst übernehmen.
// Strategie wie im Notenscanner: zuerst aus dem Netz (immer aktuell), offline aus dem Speicher.
// Die API (/api/) und Kalender-Abos (/cal/) werden nie zwischengespeichert. VERSION und SCRIPTS setzt tools/release.mjs.
const VERSION = 'tickytally-v0.11.7';
const SCRIPTS = ['js/admin-login.js', 'js/admin-people.js', 'js/admin-settings.js', 'js/admin.js', 'js/api.js',
  'js/app.js', 'js/audit.js', 'js/charts.js', 'js/checklist.js', 'js/chrome.js', 'js/dates.js', 'js/dom.js',
  'js/entries.js', 'js/fill.js', 'js/forms.js', 'js/groups.js', 'js/help.js', 'js/home.js', 'js/i18n.js',
  'js/list-actions.js', 'js/list-form.js', 'js/list-roles.js', 'js/list.js', 'js/lists.js', 'js/login.js',
  'js/notify.js', 'js/page.js', 'js/passkey.js', 'js/points.js', 'js/poll.js', 'js/profile.js', 'js/questions.js',
  'js/review.js', 'js/state.js'];
const SHELL = ['app.css', 'manifest.webmanifest', ...SCRIPTS,
  'i18n/de.json', 'i18n/en.json', 'icons/icon.svg', 'icons/logo.svg', 'icons/icon-180.png', 'icons/icon-192.png', 'icons/icon-512.png'];

const PAGE = './';
const KEPT = new Set([PAGE, ...SHELL].map(u => new URL(u, self.registration.scope).pathname));

// Alles oder nichts: Fehlt eine Datei oder gehört sie schon zu einer anderen Version, schlägt die Installation fehl. Dann
// bleibt die bisherige Version samt ihrem Speicher, und der Browser versucht es bei der nächsten Suche nach Updates wieder.
async function load(u) {
  const r = await fetch(new Request(u, { cache: 'reload' }));
  if (!r.ok) throw new Error(`${u}: ${r.status}`);
  return r;
}

async function install() {
  const files = await Promise.all(SHELL.map(async u => [u, await load(u)]));
  // die Seite zuletzt: Trägt sie noch diese Nummer, kam dazwischen keine neue Version auf den Server
  const page = await load(PAGE);
  if (!(await page.clone().text()).includes(`name="app-version" content="${VERSION.slice('tickytally-v'.length)}"`)) throw new Error('another version');
  const cache = await caches.open(VERSION);
  await Promise.all([[PAGE, page], ...files].map(([u, r]) => cache.put(u, r)));
  await self.skipWaiting();
}

self.addEventListener('install', e => e.waitUntil(install()));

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
      // die Dateien der App bleiben, wie sie installiert sind: offline passt so immer alles zusammen
      if (res.ok && !KEPT.has(url.pathname)) cache.put(e.request, res.clone());
      return res;
    } catch {
      return (await cache.match(e.request, { ignoreSearch: true })) || (e.request.mode === 'navigate' ? cache.match(PAGE) : Response.error());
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
