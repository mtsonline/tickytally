// The app view as on a phone, and what every dialog has in common: keyboard, double click, no connection, forced colours.
import { createServer } from 'node:http';
import { test, expect } from '@playwright/test';
import { loginAgain, checkA11y, noOverflow, menu, track, writeRequests, adminArea } from './helpers.js';

const admin = 'admin@example.com';
test.beforeEach(({ context }) => { track(context); });
test.afterAll(() => writeRequests());

const appView = (page) => page.addInitScript(() => localStorage.setItem('tt-view', 'app'));

/** Tab through the page: what has the focus shows it and is not behind the bars at the top and bottom (WCAG 2.4.7, 2.4.11). */
async function walk(page, name) {
  const steps = await page.evaluate(() => document.querySelectorAll('a[href], button, input, select, textarea, summary, [tabindex="0"]').length);
  for (let i = 0; i < Math.min(steps, 60); i++) {
    await page.keyboard.press('Tab');
    const bad = await page.evaluate(() => {
      const e = document.activeElement;
      if (!e || e === document.body) return null;
      const style = getComputedStyle(e), b = e.getBoundingClientRect();
      if (style.outlineStyle === 'none' || !parseFloat(style.outlineWidth)) return `focus not shown: ${e.outerHTML.slice(0, 120)}`;
      if (e.closest('.topbar, .tabbar, .formbar, .skip-link') || b.height > innerHeight / 2) return null;
      const form = document.querySelector('.formbar')?.getBoundingClientRect();
      const top = Math.max(document.querySelector('.topbar').getBoundingClientRect().bottom, form && form.top < innerHeight / 3 ? form.bottom : 0);
      const bottom = document.querySelector('.tabbar').getBoundingClientRect().top;
      // a text box of several lines: the browser brings the line with the cursor into view, not always the whole box
      const end = e.tagName === 'TEXTAREA' ? Math.min(b.bottom, b.top + 44) : b.bottom;
      return b.top < top - 1 || end > bottom + 1 ? `covered (${Math.round(b.top)} to ${Math.round(b.bottom)}, free ${Math.round(top)} to ${Math.round(bottom)}): ${e.outerHTML.slice(0, 120)}` : null;
    });
    expect(bad, name).toBeNull();
  }
}

test('app view on 320 px: the bars never cover what has the focus', async ({ page }) => {
  test.setTimeout(150_000);
  await appView(page);
  await loginAgain(page, admin);
  await page.setViewportSize({ width: 320, height: 640 });
  await expect(page.getByRole('navigation', { name: 'Bereiche' })).toBeVisible();
  for (const at of ['', 'lists', 'groups', 'profile', 'admin', 'admin/users', 'admin/login', 'admin/directory', 'admin/audit', 'audit', 'help', 'about', 'new/signup', 'new/checklist', 'new/dates', 'new/survey']) {
    await page.goto(`/#/${at}`);
    // not toBeFocused(): Tab may have left the page for the browser
    await expect.poll(() => page.evaluate(() => document.activeElement.tagName), at).toBe('H1');
    await page.waitForLoadState('networkidle');
    await noOverflow(page, at);
    await walk(page, `#/${at}`);
    await page.evaluate(() => { document.activeElement.blur(); scrollTo(0, 0); }); // the skip link covers the menu while it has the focus
    await checkA11y(page, `${at || 'start'} in the app view`);
  }
});

test('dialogs: Enter saves, an error is said, a double click saves once', async ({ page }) => {
  await loginAgain(page, admin);
  await menu(page, 'Gruppen');
  const add = page.getByRole('button', { name: 'Gruppe anlegen' }), dlg = page.getByRole('dialog');
  await add.click();
  await dlg.getByRole('button', { name: 'Speichern' }).click(); // without a name
  await expect(dlg.getByRole('alert')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(add).toBeFocused();
  await add.click();
  await dlg.getByLabel('Name', { exact: false }).first().fill('Mit Enter');
  await page.keyboard.press('Enter');
  await expect(dlg).toBeHidden();
  await expect(page.locator('main').getByText('Mit Enter').first()).toBeVisible();

  await menu(page, 'Neue Checkliste');
  await page.getByLabel('Titel').fill('Doppelklick');
  await page.getByRole('button', { name: 'Speichern' }).first().click();
  await expect(page.getByRole('heading', { level: 1, name: 'Doppelklick' })).toBeVisible();
  // a slow connection: the second click comes while the first one is still on its way
  let sent = 0;
  await page.route('**/api/v1/lists/*/items', async (route) => {
    if (route.request().method() === 'POST') { sent++; await new Promise(r => setTimeout(r, 400)); }
    await route.continue();
  });
  await page.getByRole('button', { name: 'Punkt hinzufügen' }).click();
  await dlg.getByLabel('Punkt').fill('Einmal');
  // date and time as tall as every other field
  expect((await dlg.getByLabel('Fällig am').boundingBox()).height).toBeGreaterThanOrEqual(44);
  await dlg.getByRole('button', { name: 'Speichern' }).dblclick();
  await expect(dlg).toBeHidden();
  await expect(page.getByRole('checkbox', { name: 'Einmal' })).toHaveCount(1);
  expect(sent).toBe(1);
});

test('without a connection the app opens, says so and goes on by itself', async ({ page, context }) => {
  await loginAgain(page, admin);
  await page.evaluate(() => navigator.serviceWorker.ready);
  await page.reload();
  await page.waitForFunction(() => !!navigator.serviceWorker.controller);
  await context.setOffline(true);
  await expect(page.locator('#offline')).toContainText('Keine Verbindung');
  await page.reload();
  await expect(page.getByRole('heading', { level: 1, name: 'Fehler' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Erneut versuchen' })).toBeVisible();
  await expect(page).toHaveTitle('Fehler – Tickytally');
  await checkA11y(page, 'start without a connection');
  await page.getByRole('button', { name: 'Menü' }).click();
  await expect(page.getByRole('dialog', { name: 'Tickytally' }).getByRole('link', { name: 'Anleitung' })).toBeVisible();
  await page.keyboard.press('Escape');
  await context.setOffline(false); // the browser says so with an event of its own
  await expect(page.getByRole('heading', { level: 1, name: 'Übersicht' })).toBeVisible();
  await expect(page.locator('#offline')).toBeHidden();
});

test('a new version is taken over completely or not at all', async ({ browser }) => {
  // the app behind a small server that changes what a new version would change
  const app = 'http://localhost:8091', next = 'tickytally-v99.0.0';
  let sw = false, page99 = false, broken = '';
  const server = createServer(async (req, res) => {
    if (broken && req.url === broken) { res.writeHead(502).end(); return; }
    const r = await fetch(app + req.url);
    let body = Buffer.from(await r.arrayBuffer());
    if (sw && req.url === '/sw.js') body = Buffer.from(String(body).replace(/tickytally-v[\d.]+/, next));
    if (page99 && req.url === '/') body = Buffer.from(String(body).replace(/(name="app-version" content=")[\d.]+/, '$199.0.0'));
    res.writeHead(r.status, { 'content-type': r.headers.get('content-type') || '', 'cache-control': 'no-cache' }).end(body);
  });
  await new Promise(res => { server.listen(8093, 'localhost', res); });
  const context = await browser.newContext({ locale: 'de-AT' });
  try {
    const page = await context.newPage();
    await page.goto('http://localhost:8093/');
    await page.evaluate(() => navigator.serviceWorker.ready);
    await page.reload();
    await page.waitForFunction(() => !!navigator.serviceWorker.controller);
    const before = await page.evaluate(() => caches.keys());
    expect(before).toHaveLength(1);
    // looks for a new version and waits until it is installed or refused
    const look = () => page.evaluate(async () => {
      const reg = await navigator.serviceWorker.getRegistration();
      let found = 0;
      reg.addEventListener('updatefound', () => { found++; });
      await reg.update().catch(() => {});
      for (let i = 0; i < 100 && (!found || reg.installing); i++) await new Promise(res => { setTimeout(res, 50); });
      return { found, keys: await caches.keys() };
    });
    const opensOffline = async () => {
      await context.setOffline(true);
      await page.reload();
      await expect(page.getByRole('heading', { level: 1, name: 'Fehler' })).toBeVisible();
      await page.goto('http://localhost:8093/index.html');
      await expect(page.getByRole('heading', { level: 1, name: 'Fehler' })).toBeVisible();
      await context.setOffline(false);
      await expect(page.getByLabel('E-Mail-Adresse')).toBeVisible(); // it goes on by itself
    };
    await opensOffline();
    sw = true; broken = '/js/forms.js'; // one file does not arrive
    expect(await look()).toEqual({ found: 1, keys: before });
    broken = '';
    await opensOffline();
    // all arrive, but the page is still the one of the version before
    expect(await look()).toEqual({ found: 1, keys: before });
    await opensOffline();
    page99 = true; // now it is complete: the page loads again by itself
    await page.evaluate(() => navigator.serviceWorker.getRegistration().then(reg => { reg.update(); }));
    await expect.poll(() => page.evaluate(() => caches.keys()).catch(() => null)).toEqual([next]);
    await expect(page.getByRole('heading', { level: 2, name: 'Tickytally aktualisiert' }).or(page.getByLabel('E-Mail-Adresse')).first()).toBeVisible();
  } finally { await context.close(); server.close(); server.closeAllConnections(); }
});

test('administration: saves run one after the other, and nothing typed is replaced', async ({ page }) => {
  await loginAgain(page, admin);
  await adminArea(page, 'Aufbewahrung');
  const dlg = page.getByRole('dialog'), mailDays = page.getByLabel('Empfänger und Betreff gesendeter Mails (Tage)');
  let goOn;
  // leaving with "save" while an older save is on its way: one after the other, the newer one counts
  const puts = [];
  goOn = null;
  await page.route('**/api/v1/retention', async (r) => {
    if (r.request().method() === 'PUT') { puts.push(r.request().postDataJSON().mail_days); if (puts.length === 1) await new Promise(res => { goOn = res; }); }
    await r.continue();
  });
  await mailDays.fill('94');
  await page.locator('form').filter({ has: mailDays }).getByRole('button', { name: 'Speichern' }).click();
  await expect.poll(() => !!goOn).toBe(true);
  await mailDays.fill('95');
  await page.getByRole('link', { name: 'Zurück zur Verwaltung' }).click();
  await dlg.getByRole('button', { name: 'Speichern' }).click();
  await page.evaluate(() => new Promise(res => { setTimeout(res, 300); }));
  expect(puts).toEqual([94]);
  goOn();
  await expect(page.getByRole('heading', { level: 1, name: 'Verwaltung' })).toBeVisible();
  expect(puts).toEqual([94, 95]);
  // without anything typed meanwhile the save that waits has nothing left to do
  await adminArea(page, 'Aufbewahrung');
  await expect(mailDays).toHaveValue('95');
  puts.length = 0; goOn = null;
  await mailDays.fill('93');
  await page.locator('form').filter({ has: mailDays }).getByRole('button', { name: 'Speichern' }).click();
  await expect.poll(() => !!goOn).toBe(true);
  await page.getByRole('link', { name: 'Zurück zur Verwaltung' }).click();
  await dlg.getByRole('button', { name: 'Speichern' }).click();
  goOn();
  await expect(page.getByRole('heading', { level: 1, name: 'Verwaltung' })).toBeVisible();
  expect(puts).toEqual([93]);
  await page.unroute('**/api/v1/retention');
  // left while it was loading and opened again: the older answer does not replace what was typed meanwhile
  let late, loads = 0;
  await page.route('**/api/v1/retention', async (r) => { if (++loads === 1) await new Promise(res => { late = res; }); await r.continue(); });
  await page.evaluate(() => { location.hash = '#/admin/retention'; });
  await expect.poll(() => !!late).toBe(true);
  await page.evaluate(() => { location.hash = '#/admin/trash'; });
  await expect(page.getByRole('heading', { level: 1, name: 'Papierkorb' })).toBeVisible();
  await page.evaluate(() => { location.hash = '#/admin/retention'; });
  await mailDays.fill('77');
  const lateAnswer = page.waitForResponse(r => r.url().endsWith('/api/v1/retention'));
  late();
  await (await lateAnswer).finished();
  await page.evaluate(() => new Promise(res => { setTimeout(res, 100); }));
  await expect(mailDays).toHaveValue('77');
  await page.unroute('**/api/v1/retention');
  await page.getByRole('link', { name: 'Zurück zur Verwaltung' }).click();
  await dlg.getByRole('button', { name: 'Verwerfen' }).click();
  await adminArea(page, 'Aufbewahrung');
  // typed in the page still shown while the next one loads: it stays, and the person is asked
  late = null;
  await page.route('**/api/v1/trash', async (r) => { await new Promise(res => { late = res; }); await r.continue(); }, { times: 1 });
  await page.evaluate(() => { location.hash = '#/admin/trash'; });
  await expect.poll(() => !!late).toBe(true);
  await mailDays.fill('78');
  late();
  await dlg.getByRole('button', { name: 'Weiter bearbeiten' }).click();
  await expect(mailDays).toHaveValue('78');
  await expect(page).toHaveURL(/#\/admin\/retention$/);
  await page.getByRole('link', { name: 'Zurück zur Verwaltung' }).click();
  await dlg.getByRole('button', { name: 'Verwerfen' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Verwaltung' })).toBeVisible();
});

test('a page that arrives late replaces neither the newer one nor what was typed there', async ({ page }) => {
  await loginAgain(page, admin);
  await page.goto('/#/admin');
  await expect(page.getByRole('heading', { level: 1, name: 'Verwaltung' })).toBeVisible();
  const late = async () => { // the list form waits for its groups
    let goOn = null;
    await page.route('**/api/v1/groups', async (r) => { await new Promise(res => { goOn = res; }); await r.continue(); }, { times: 1 });
    await page.evaluate(() => { location.hash = '#/new/checklist'; });
    await expect.poll(() => !!goOn).toBe(true);
    return async () => {
      const done = page.waitForResponse(r => r.url().endsWith('/api/v1/groups'));
      goOn();
      await (await done).finished();
      await page.evaluate(() => new Promise(res => { setTimeout(res, 300); }));
    };
  };
  const mailDays = page.getByLabel('Empfänger und Betreff gesendeter Mails (Tage)');
  let arrive = await late();
  await page.evaluate(() => { location.hash = '#/admin/retention'; });
  await mailDays.fill('66');
  await arrive();
  await expect(mailDays).toHaveValue('66');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page).toHaveURL(/#\/admin\/retention$/);
  await menu(page, 'Anleitung');
  await page.getByRole('dialog', { name: 'Änderungen speichern?' }).getByRole('button', { name: 'Verwerfen' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Anleitung' })).toBeVisible();
  arrive = await late();
  await page.evaluate(() => { location.hash = '#/help'; });
  await arrive();
  await expect(page.getByRole('heading', { level: 1, name: 'Anleitung' })).toBeVisible();
  await expect(page.getByLabel('Titel')).toHaveCount(0);
});

test('a new list is created once, with all that was typed while it was saved', async ({ page }) => {
  await loginAgain(page, admin);
  await page.goto('/#/new/checklist');
  await page.getByLabel('Titel').fill('Doppelt');
  let goOn, created = 0;
  await page.route('**/api/v1/lists', async (r) => { if (r.request().method() === 'POST') { created++; await new Promise(res => { goOn = res; }); } await r.continue(); });
  await page.getByRole('button', { name: 'Speichern' }).first().click();
  await expect.poll(() => !!goOn).toBe(true);
  await page.getByLabel('Titel').fill('Nur einmal');
  await menu(page, 'Profil');
  await page.getByRole('dialog', { name: 'Änderungen speichern?' }).getByRole('button', { name: 'Speichern' }).click();
  await page.evaluate(() => new Promise(res => { setTimeout(res, 200); }));
  goOn();
  await expect(page.getByRole('heading', { level: 1, name: 'Profil' })).toBeVisible();
  expect(created).toBe(1);
  const titles = await page.evaluate(async () => (await (await fetch('api/v1/lists')).json()).map(l => l.title));
  expect(titles.filter(x => x === 'Nur einmal')).toHaveLength(1);
  expect(titles).not.toContain('Doppelt');
});

test('forced colours: bars and dialogs are not transparent', async ({ page }) => {
  await appView(page);
  await page.emulateMedia({ forcedColors: 'active' });
  await loginAgain(page, admin);
  await expect(page.getByRole('navigation', { name: 'Bereiche' })).toBeVisible();
  await page.getByRole('button', { name: 'Menü' }).click();
  for (const el of ['.topbar', '.tabbar', '#menu']) expect(await page.locator(el).evaluate(e => getComputedStyle(e).backgroundColor), el).toMatch(/^rgb\(/);
});

test('many lists: pages of 50 and a search over all of them', async ({ page }) => {
  await loginAgain(page, admin);
  const api = (method, path, body) => page.evaluate(async ([m, p, b]) => {
    const r = await fetch(`/api/v1${p}`, { method: m, headers: { 'X-Requested-With': 'tickytally', 'Content-Type': 'application/json' }, body: b && JSON.stringify(b) });
    if (!r.ok) throw new Error(`${m} ${p}: ${r.status}`);
    return r.json();
  }, [method, path, body]);
  const ids = [];
  for (let n = 1; n <= 55; n++) ids.push((await api('POST', '/lists', { type: 'checklist', title: `Vorrat ${n}`, visibility: 'authenticated', columns: [], settings: {} })).id);
  await menu(page, 'Listen');
  const mine = page.locator('section').filter({ has: page.getByRole('heading', { name: /^Meine Listen/ }) });
  const more = mine.getByRole('button', { name: /^Mehr anzeigen \(50 von \d+\)/ });
  await expect(mine.getByRole('listitem')).toHaveCount(50);
  await expect(mine.getByRole('link', { name: 'Vorrat 1', exact: true })).toHaveCount(0); // the oldest: not on the page yet
  await noOverflow(page, 'lists with more');
  await checkA11y(page, 'lists with more');
  // the search finds it nevertheless, and says how many there are
  const search = page.getByLabel('Listen filtern');
  await search.fill('vorrat 1');
  await expect(mine.getByRole('listitem')).toHaveCount(11);
  await expect(mine.getByRole('link', { name: 'Vorrat 1', exact: true })).toBeVisible();
  await expect(page.locator('main').getByRole('status')).toHaveText('11 Treffer');
  await page.getByLabel('Status').selectOption('closed');
  await expect(mine.getByText('Keine Treffer.')).toBeVisible();
  await expect(search).toHaveValue('vorrat 1');
  await checkA11y(page, 'lists without a match');
  await page.getByLabel('Status').selectOption('');
  await search.fill('vorrat');
  await expect(mine.getByRole('button', { name: /^Mehr anzeigen \(50 von 55\)/ })).toBeVisible();
  await more.press('Enter');
  await expect(mine.getByRole('listitem')).toHaveCount(55);
  await expect(more).toHaveCount(0);
  await expect(mine.getByRole('listitem').nth(50).getByRole('link')).toBeFocused(); // the first new one
  await expect(page.locator('#live')).toContainText('55 von 55 Listen sichtbar');
  // the oldest list, not on the page yet, is changed and moves to the first page: it is still found at the end
  await search.fill('vorrat ');
  await search.fill('Vorrat');
  await expect(mine.getByRole('listitem')).toHaveCount(50);
  await api('PUT', `/lists/${ids[0]}`, { type: 'checklist', title: 'Vorrat 1', visibility: 'authenticated', columns: [], settings: {}, description: 'neu' });
  const anyMore = mine.getByRole('button', { name: /^Mehr anzeigen/ }), firstPage = /\/api\/v1\/lists\?.*page=1(&|$)/;
  await page.route(firstPage, r => r.fulfill({ status: 500, json: {} }), { times: 1 });
  await more.press('Enter');
  await expect(mine.getByRole('listitem')).toHaveCount(54);
  await expect(mine.getByRole('listitem').nth(50).getByRole('link')).toBeFocused(); // also when reading again failed
  await expect(anyMore).toHaveText(/54 von 55/);
  // one more list is made while the pages are read again: "more" stays until it is shown, too
  await page.route(firstPage, async (r) => {
    const answer = await r.fetch();
    ids.push((await api('POST', '/lists', { type: 'checklist', title: 'Vorrat 56', visibility: 'authenticated', columns: [], settings: {} })).id);
    await r.fulfill({ response: answer });
  }, { times: 1 });
  await anyMore.press('Enter');
  await expect(anyMore).toHaveText(/55 von 56/);
  await expect(mine.getByRole('link', { name: 'Vorrat 1', exact: true })).toHaveCount(1);
  await anyMore.press('Enter');
  await expect(mine.getByRole('listitem')).toHaveCount(56);
  await expect(mine.getByRole('link', { name: 'Vorrat 56', exact: true })).toBeFocused();
  await expect(anyMore).toHaveCount(0);
  // the error of a search that a newer one has replaced is not shown
  let failOld;
  await page.route(/\/api\/v1\/lists\?.*q=alt/, async (r) => { await new Promise(res => { const before = failOld; failOld = () => { before?.(); res(); }; }); await r.fulfill({ status: 500, json: {} }); });
  await search.fill('alt');
  await expect.poll(() => !!failOld).toBe(true);
  await search.fill('vorrat 1');
  await expect(mine.getByRole('listitem')).toHaveCount(11);
  failOld();
  await page.evaluate(() => new Promise(res => { setTimeout(res, 300); }));
  await expect(page.locator('main').getByRole('alert')).toHaveCount(0);
  await page.unroute(/\/api\/v1\/lists\?.*q=alt/);
  for (const id of ids) await api('DELETE', `/lists/${id}`);
});
