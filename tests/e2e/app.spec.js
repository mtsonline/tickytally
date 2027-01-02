import { test, expect } from '@playwright/test';
import { loginByMail, loginAgain, loginLink, mailLink, checkA11y, noOverflow, menu, moreSettings, track, newPage, writeRequests, adminArea } from './helpers.js';

test.describe.configure({ mode: 'serial' });

// API requests of the pages, for the coverage check of the interface (tools/uicoverage)
test.beforeEach(({ context }) => { track(context); });
test.afterAll(() => writeRequests());

// if a test fails: show what may block the page (open dialogs, inert content, animations, hit tests)
test.afterEach(async ({ page }, info) => {
  if (info.status === info.expectedStatus || page.isClosed()) return;
  const state = await page.evaluate(() => ({
    openDialogs: [...document.querySelectorAll('dialog[open]')].map(d => ({ id: d.id, cls: d.className, label: d.getAttribute('aria-labelledby'),
      display: getComputedStyle(d).display, modal: d.matches(':modal'), text: d.textContent.slice(0, 80) })),
    inert: [...document.querySelectorAll('[inert]')].map(e => e.tagName + '#' + e.id),
    animations: document.getAnimations().map(a => ({ target: a.effect?.target?.tagName, state: a.playState, time: a.currentTime })),
    pointerNone: [...document.querySelectorAll('body, body > *, main, main > *')].filter(e => getComputedStyle(e).pointerEvents === 'none').map(e => e.tagName + '.' + e.className),
    centerHit: document.elementsFromPoint(innerWidth / 2, innerHeight / 2).slice(0, 4).map(e => e.tagName + '.' + e.className),
    scroll: [scrollX, scrollY, innerWidth, innerHeight, document.documentElement.scrollWidth, document.documentElement.scrollHeight],
    main: (() => { const m = document.querySelector('main'), r = m.getBoundingClientRect(), cs = getComputedStyle(m); return [r.x, r.y, r.width, r.height, cs.transform, cs.visibility, cs.display, cs.contentVisibility]; })(),
    buttons: [...document.querySelectorAll('main button')].slice(-3).map(b => { const r = b.getBoundingClientRect(); return [b.textContent, r.x, r.y, r.width, r.height, document.elementsFromPoint(r.x + r.width / 2, r.y + r.height / 2).slice(0, 3).map(e => e.tagName + '.' + e.className)]; }),
    active: document.activeElement?.tagName + '.' + document.activeElement?.className,
    modal: [...document.querySelectorAll(':modal')].map(e => e.tagName + '#' + e.id),
    menu: (() => { const d = document.getElementById('menu'); return [d.open, d.matches(':modal'), getComputedStyle(d).display, d.getAnimations().length]; })(),
    interactivity: [getComputedStyle(document.querySelector('main')).interactivity, getComputedStyle(document.body).interactivity],
    topHit: document.elementsFromPoint(60, 30).slice(0, 3).map(e => e.tagName + '.' + e.className),
    mainParent: document.querySelector('main').parentElement?.tagName, mains: document.querySelectorAll('main').length,
    focusable: (() => { const b = document.querySelector('main button'); b?.focus(); return document.activeElement === b; })(),
    afterReset: (() => { const d = document.createElement('dialog'); document.body.append(d); d.showModal(); d.close(); d.remove();
      return document.elementsFromPoint(innerWidth / 2, innerHeight / 2).slice(0, 3).map(e => e.tagName + '.' + e.className); })(),
  })).catch(e => String(e));
  console.log('PAGE STATE AFTER FAILURE', JSON.stringify(state));
  if (!process.env.CI) await page.screenshot({ path: 'test-results/page-after-failure.png' });
});

test('login view is accessible, also in dark mode and English', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1, name: 'Anmelden' })).toBeVisible();
  const logo = page.locator('main img.login-logo');
  await expect(logo).toHaveAttribute('alt', 'Tickytally');
  await expect(logo).toHaveAttribute('src', /icons\/logo\.svg/);
  expect(await logo.evaluate(img => img.complete && img.naturalWidth > 0)).toBe(true);
  await checkA11y(page, 'login');
  await expect(page.locator('html')).not.toHaveClass(/fancy/); // the login page keeps its plain look
  await page.emulateMedia({ colorScheme: 'dark' });
  await checkA11y(page, 'login dark');
  await page.evaluate(() => localStorage.setItem('tt-lang', 'en'));
  await page.reload();
  await expect(page.getByRole('heading', { level: 1, name: 'Log in' })).toBeVisible();
  await checkA11y(page, 'login en');
});

test('a login link works once and only after the click on the page', async ({ page }) => {
  // the browser has not decided yet: the one offer to allow notifications appears
  await page.context().clearPermissions();
  // (headless browsers differ in their start value and some lack PushManager, so both are set here)
  await page.addInitScript(() => {
    Object.defineProperty(Notification, 'permission', { get: () => 'default' });
    if (!('PushManager' in window)) window.PushManager = function PushManager() {};
  });
  const t0 = Date.now();
  await page.goto('/');
  await page.getByLabel('E-Mail-Adresse').fill('admin@example.com');
  await page.getByRole('button', { name: 'Anmelde-Link senden' }).click();
  const token = await loginLink('admin@example.com', t0);
  await page.goto('/#/login/' + token);
  await checkA11y(page, 'confirm login');
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Übersicht' })).toBeVisible();
  // after a mail-link login a passkey is offered once per device
  const offer = page.getByRole('dialog', { name: 'Passkey für dieses Gerät speichern?' });
  await expect(offer).toBeVisible();
  await checkA11y(page, 'passkey offer');
  await offer.getByRole('button', { name: 'Nicht jetzt' }).click();
  await expect(offer).toBeHidden();
  // then, only once per account, notifications are offered
  const push = page.getByRole('dialog', { name: 'Mitteilungen erlauben?' });
  await expect(push).toBeVisible();
  await expect(push).toContainText('nur dieses eine Mal');
  await checkA11y(page, 'notification offer');
  await push.getByRole('button', { name: 'Nein, danke' }).click();
  await expect(push).toBeHidden();
  await page.reload();
  await expect(page.getByRole('heading', { level: 1, name: 'Übersicht' })).toBeVisible();
  await page.waitForTimeout(500);
  await expect(page.getByRole('dialog')).toHaveCount(0); // never asked again
  await menu(page, 'Abmelden', 'button');
  await expect(page.getByRole('heading', { level: 1, name: 'Anmelden' })).toBeVisible();
  await page.goto('/#/login/' + token);
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText('abgelaufen oder wurde schon verwendet');
});

test('guide in the menu is accessible', async ({ page }) => {
  await page.goto('/');
  // skip link: shown on keyboard focus, jumps to the content and stays on the page
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  const skip = page.getByRole('link', { name: 'Zum Inhalt springen' });
  await page.keyboard.press('Shift'); // keyboard use, so the focus is visible
  await skip.focus();
  await expect(skip).toBeInViewport();
  await skip.press('Enter');
  await expect(page.locator('main')).toBeFocused();
  await expect(page.getByRole('heading', { level: 1, name: 'Seite nicht gefunden' })).toHaveCount(0);
  await menu(page, 'Anleitung');
  await expect(page.getByRole('heading', { level: 1, name: 'Anleitung' })).toBeVisible();
  // accordion: one section open at a time, the text right below its heading
  const gBtn = page.getByRole('button', { name: 'Gruppen', exact: true });
  const aBtn = page.getByRole('button', { name: 'Anmelden', exact: true });
  await expect(gBtn).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByText(/Eigene Gruppen anlegen/)).toBeHidden();
  await checkA11y(page, 'guide');
  await gBtn.click();
  await expect(gBtn).toHaveAttribute('aria-expanded', 'true');
  await expect(gBtn).toBeFocused();
  await expect(page.getByText(/Eigene Gruppen anlegen/)).toBeVisible();
  await expect(page.getByRole('listitem').filter({ hasText: 'Eigene Gruppen anlegen' })).toBeVisible();
  await aBtn.press('Enter');
  await expect(aBtn).toHaveAttribute('aria-expanded', 'true');
  await expect(gBtn).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByText(/Eigene Gruppen anlegen/)).toBeHidden();
  await checkA11y(page, 'guide open');
  // list types: one sub-heading per type, the complex survey included
  const tBtn = page.getByRole('button', { name: 'Listentypen', exact: true });
  await tBtn.click();
  for (const name of ['Anmeldeliste', 'Checkliste', 'Terminfindung', 'Umfrage (einfach)', 'Umfrage (komplex)', 'Abstimmung', 'Fragebogen']) {
    await expect(page.getByRole('heading', { level: 3, name, exact: true })).toBeVisible();
  }
  await checkA11y(page, 'guide list types');
  await aBtn.click();
  await aBtn.click();
  await expect(aBtn).toHaveAttribute('aria-expanded', 'false');
  // about: versions; after an update the app says which version now runs
  await menu(page, 'Über');
  await expect(page.getByRole('heading', { level: 1, name: 'Über Tickytally' })).toBeVisible();
  await expect(page.getByText('Apache-2.0')).toBeVisible();
  await checkA11y(page, 'about');
  await page.evaluate(() => sessionStorage.setItem('tt-updated', '1'));
  await page.reload();
  const upd = page.getByRole('dialog', { name: 'Tickytally aktualisiert' });
  await expect(upd).toContainText(/wurde auf Version \d+\.\d+\.\d+ aktualisiert/);
  await expect(upd.getByRole('button', { name: 'OK' })).toBeFocused(); // a reaction is expected: the focus is there
  await checkA11y(page, 'updated dialog');
  await upd.getByRole('button', { name: 'OK' }).click();
  await expect(upd).toBeHidden();
  await expect(page.locator('main')).toBeFocused();
  // a new version loaded by hand (F5): the device still knows the older one, so the dialog comes too
  await page.reload();
  await expect(page.getByRole('heading', { level: 1, name: 'Über Tickytally' })).toBeVisible(); // started: the version is noted
  await expect(upd).toHaveCount(0); // same version again: nothing
  await page.evaluate(() => localStorage.setItem('tt-version', '1'));
  await page.reload();
  await expect(upd).toContainText(/wurde auf Version \d+\.\d+\.\d+ aktualisiert/);
  await upd.getByRole('button', { name: 'OK' }).click();
  await expect(upd).toBeHidden();
  // a tapped notification while the app is open shows its page; foreign addresses are ignored
  const sendOpen = (url) => page.evaluate((u) => navigator.serviceWorker.dispatchEvent(new MessageEvent('message', { data: { type: 'open', url: u } })), url);
  await sendOpen('https://evil.example.com/#/help');
  await expect(page.getByRole('heading', { level: 1, name: 'Über Tickytally' })).toBeVisible();
  await sendOpen(new URL('/#/help', page.url()).href);
  await expect(page.getByRole('heading', { level: 1, name: 'Anleitung' })).toBeVisible();
});

test('passkey: add, log out, log in with it', async ({ page, playwright }) => {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('WebAuthn.enable');
  await cdp.send('WebAuthn.addVirtualAuthenticator', { options: { protocol: 'ctap2', transport: 'internal', hasResidentKey: true, hasUserVerification: true, isUserVerified: true } });
  await loginByMail(page, 'admin@example.com');
  await menu(page, 'Profil');
  await expect(page.getByRole('heading', { level: 1, name: 'Profil' })).toBeVisible();
  // sections are folded; the heading button opens them and the state stays for the tab
  const section = async (name) => {
    const b = page.getByRole('button', { name, exact: true });
    if (await b.getAttribute('aria-expanded') !== 'true') await b.click();
    await expect(b).toHaveAttribute('aria-expanded', 'true');
  };
  const notifyBtn = page.getByRole('button', { name: 'Mitteilungen', exact: true });
  await expect(notifyBtn).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByLabel('Per Mail')).toBeHidden();
  await checkA11y(page, 'profile folded');
  await section('Mitteilungen');
  await expect(page.getByLabel('Per Mail')).toBeChecked();
  await expect(page.getByLabel('Als Mitteilung auf meinen Geräten')).toBeChecked();
  await expect(page.getByRole('heading', { level: 3, name: 'Dieses Gerät' })).toBeVisible(); // its state depends on the browser
  await checkA11y(page, 'profile');
  const saveNotify = async () => {
    const saved = page.waitForResponse(r => r.url().endsWith('/api/v1/me') && r.request().method() === 'PUT');
    await page.locator('form').filter({ has: page.getByLabel('Per Mail') }).getByRole('button', { name: 'Speichern' }).click();
    expect((await saved).ok()).toBe(true);
  };
  await page.getByLabel('Per Mail').uncheck();
  await saveNotify();
  await page.reload();
  await expect(page.getByLabel('Per Mail')).not.toBeChecked();
  await expect(notifyBtn).toHaveAttribute('aria-expanded', 'true'); // still open after the reload
  await page.getByLabel('Per Mail').check();
  await saveNotify();
  // calendar subscription link: shown once in a dialog, then the section says it is active
  await section('Kalender');
  await page.getByRole('button', { name: 'Kalender-Link erzeugen' }).click();
  const calDlg = page.getByRole('dialog', { name: 'Dein Kalender-Link' });
  await expect(calDlg.getByLabel('Kalender-Link')).toHaveValue(/\/cal\/cal_[\w-]+\.ics$/);
  await expect(calDlg.getByRole('link', { name: 'In Kalender-App abonnieren' })).toHaveAttribute('href', /^webcal:/);
  await checkA11y(page, 'calendar link dialog');
  await page.keyboard.press('Escape');
  await expect(page.getByText(/Dein Kalender-Link ist aktiv/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Neuen Link erzeugen' })).toBeVisible();
  // app view (per device): bar at the bottom, the rest in the menu, Cancel/Save on top of forms
  await expect(page.getByRole('navigation', { name: 'Bereiche' })).toBeHidden();
  await section('Ansicht');
  await page.getByLabel('Immer App-Ansicht').check();
  const tabbar = page.getByRole('navigation', { name: 'Bereiche' });
  await expect(tabbar.getByRole('link')).toHaveText(['⌂Übersicht', '☰Listen', '👥Gruppen', '👤Profil']);
  await expect(tabbar.getByRole('link', { name: 'Profil' })).toHaveAttribute('aria-current', 'page');
  await checkA11y(page, 'app view');
  await tabbar.getByRole('link', { name: 'Listen' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Listen' })).toBeVisible();
  await page.getByRole('button', { name: 'Neue Liste' }).click();
  await page.getByRole('link', { name: 'Neue Checkliste' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Neue Checkliste' })).toBeVisible();
  const top = page.locator('.formbar');
  await expect(top.getByRole('button', { name: 'Speichern' })).toBeVisible();
  await checkA11y(page, 'app view form');
  await top.getByRole('link', { name: 'Abbrechen' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Listen' })).toBeVisible();
  await page.getByRole('button', { name: 'Menü' }).click();
  await expect(page.locator('#nav').getByRole('link', { name: 'Verwaltung' })).toBeVisible();
  await expect(page.locator('#nav').getByRole('link', { name: 'Profil' })).toBeHidden();
  await page.keyboard.press('Escape');
  await tabbar.getByRole('link', { name: 'Profil' }).click();
  await page.getByLabel('Automatisch').check();
  await expect(tabbar).toBeHidden();
  // time zone: times in forms and texts follow the chosen zone, also across a change to summer time
  await section('Deine Angaben');
  const zoneSel = page.getByLabel('Zeitzone');
  await expect(zoneSel).toHaveValue('');
  const saveData = async () => {
    const saved = page.waitForResponse(r => r.url().endsWith('/api/v1/me') && r.request().method() === 'PUT');
    await page.locator('form').filter({ has: zoneSel }).getByRole('button', { name: 'Speichern' }).click();
    expect((await saved).ok()).toBe(true);
  };
  await zoneSel.selectOption('America/New_York');
  await saveData();
  await expect(page.getByLabel('Zeitzone')).toHaveValue('America/New_York');
  await checkA11y(page, 'profile time zone');
  const conv = await page.evaluate(async () => {
    const m = await import(document.querySelector('script[type=module]').src.replace(/app\.js.*$/, 'i18n.js'));
    m.setZone('America/New_York');
    return [m.fromZoneInput('2027-01-15T07:00'), m.fromZoneInput('2027-03-14T12:00'), m.toZoneInput('2027-07-01T12:00:00Z'), m.fromZoneInput('')];
  });
  expect(conv).toEqual(['2027-01-15T12:00:00.000Z', '2027-03-14T16:00:00.000Z', '2027-07-01T08:00', null]);
  await zoneSel.selectOption('');
  await saveData();
  await expect(page.getByLabel('Zeitzone')).toHaveValue('');
  await section('Meine Daten');
  const dl = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Meine Daten herunterladen' }).click();
  const data = JSON.parse(await (await (await dl).createReadStream()).toArray().then(c => Buffer.concat(c).toString('utf8')));
  expect(data.account.email).toBe('admin@example.com');
  // API key: limited in time (a year unless changed) and to reading
  await section('API-Schlüssel');
  await expect(page.getByText('Du hast noch keine API-Schlüssel.')).toBeVisible();
  const until = page.getByLabel('Gültig bis einschließlich');
  await expect(until).toHaveValue(/^\d{4}-\d{2}-\d{2}$/);
  await page.getByLabel('Name des Schlüssels').fill('Anzeige');
  await until.fill('2020-01-01');
  await page.getByRole('button', { name: 'Schlüssel erzeugen' }).click();
  await expect(page.getByText('Bitte ein Ablaufdatum in der Zukunft angeben')).toBeVisible();
  // a year with five digits must not become "no end"
  await until.evaluate(el => { el.value = '12026-05-01'; });
  await page.getByRole('button', { name: 'Schlüssel erzeugen' }).click();
  await page.evaluate(() => new Promise(res => { setTimeout(res, 300); }));
  await expect(page.getByRole('dialog', { name: 'Schlüssel erzeugt' })).toHaveCount(0);
  await expect(page.getByText('Bitte ein gültiges Datum bis 30.12.9999 angeben')).toBeVisible();
  // the last day of the calendar: a message, not silence
  await until.fill('9999-12-30');
  await page.getByLabel('Name des Schlüssels').fill('');
  await page.getByRole('button', { name: 'Schlüssel erzeugen' }).click();
  await expect(page.getByText('Bitte ein gültiges Datum bis 30.12.9999 angeben')).toBeHidden(); // now only the name is missing
  await until.fill('9999-12-31');
  await page.getByRole('button', { name: 'Schlüssel erzeugen' }).click();
  await expect(page.getByText('Bitte ein gültiges Datum bis 30.12.9999 angeben')).toBeVisible();
  await page.getByLabel('Name des Schlüssels').fill('Anzeige');
  // the end of a day also where the clock change skips midnight
  expect(await page.evaluate(async () => {
    const m = await import('/js/i18n.js?test');
    return [['America/Santiago', '2027-09-04'], ['America/Santiago', '2027-09-03'], ['Europe/Vienna', '2027-03-27'], ['Europe/Vienna', '2027-10-31']]
      .map(([z, d]) => { m.setZone(z); return m.dayStart(d, true); });
  })).toEqual(['2027-09-05T04:00:00.000Z', '2027-09-04T04:00:00.000Z', '2027-03-27T23:00:00.000Z', '2027-10-31T23:00:00.000Z']);
  await until.fill(new Date(Date.now() + 10 * 864e5).toISOString().slice(0, 10));
  await page.getByLabel('Nur lesen').check();
  await checkA11y(page, 'new API key');
  await page.getByLabel('Name des Schlüssels').press('Enter');
  const keyDlg = page.getByRole('dialog', { name: 'Schlüssel erzeugt' });
  const token = await keyDlg.getByLabel('Schlüssel', { exact: true }).inputValue();
  const asTool = await playwright.request.newContext({ extraHTTPHeaders: { Authorization: `Bearer ${token}` } });
  expect((await asTool.get('/api/v1/lists')).status()).toBe(200);
  expect((await asTool.post('/api/v1/my-groups', { data: { name: 'x' } })).status()).toBe(403);
  await asTool.dispose();
  await page.keyboard.press('Escape'); // the list is drawn anew, however the dialog closes
  const keyRow = page.getByRole('listitem').filter({ hasText: 'Anzeige' });
  await expect(keyRow).toContainText(/Nur lesen, gültig bis .*, zuletzt benutzt am/);
  await checkA11y(page, 'API keys');
  await keyRow.getByRole('button', { name: 'Löschen Anzeige' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Löschen' }).click();
  await expect(page.getByText('Du hast noch keine API-Schlüssel.')).toBeVisible();
  await section('Konto löschen');
  await page.getByRole('button', { name: 'Konto endgültig löschen' }).click();
  const delDlg = page.getByRole('dialog', { name: 'Konto löschen' });
  await checkA11y(page, 'delete account dialog');
  await delDlg.getByLabel(/Deine E-Mail-Adresse/).fill('jemand@example.com');
  await delDlg.getByRole('button', { name: 'Konto endgültig löschen' }).click();
  await expect(delDlg.getByText('stimmt nicht mit deinem Konto überein')).toBeVisible();
  await delDlg.getByRole('button', { name: 'Abbrechen' }).click();
  await expect(delDlg).toBeHidden();
  await section('Passkeys');
  await page.getByLabel('Name für den Passkey').fill('Testgerät');
  await page.getByRole('button', { name: 'Passkey anlegen' }).click();
  await expect(page.getByText(/^Testgerät – angelegt am/)).toBeVisible();
  await menu(page, 'Abmelden', 'button');
  await expect(page.getByRole('heading', { level: 1, name: 'Anmelden' })).toBeVisible();
  await page.getByRole('button', { name: 'Mit Passkey anmelden' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Übersicht' })).toBeVisible();
});

test('admin creates a group and a user', async ({ page, browser }) => {
  await loginByMail(page, 'admin@example.com');
  // main menu: closed side drawer, keyboard operable
  const menuBtn = page.getByRole('button', { name: 'Menü', exact: true });
  await expect(menuBtn).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByRole('link', { name: 'Verwaltung' })).toBeHidden();
  await page.keyboard.press('Control+m');
  await expect(page.getByRole('dialog', { name: 'Tickytally' })).toBeVisible();
  await expect(menuBtn).toHaveAttribute('aria-expanded', 'true');
  await expect(page.getByRole('link', { name: 'Übersicht' })).toBeFocused();
  // "Neue Liste" opens the list types in alphabetical order
  const newList = page.getByRole('navigation', { name: 'Hauptmenü' }).getByRole('button', { name: 'Neue Liste' });
  await expect(newList).toHaveAttribute('aria-expanded', 'false');
  await expect(page.getByRole('link', { name: 'Neue Anmeldeliste' })).toBeHidden();
  await newList.click();
  await expect(newList).toHaveAttribute('aria-expanded', 'true');
  await expect(page.locator('#nav-new a')).toHaveText(['Abstimmung', 'Anmeldeliste', 'Checkliste', 'Fragebogen', 'Terminfindung', 'Umfrage (einfach)', 'Umfrage (komplex)']);
  await expect(page.getByRole('link', { name: 'Neue Anmeldeliste' })).toBeVisible();
  await checkA11y(page, 'menu');
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog', { name: 'Tickytally' })).toBeHidden();
  await expect(menuBtn).toBeFocused();
  await menu(page, 'Verwaltung');
  await expect(page.getByRole('heading', { level: 1, name: 'Verwaltung' })).toBeVisible();
  // one page per area; the overview leads to all of them and the menu still shows where you are
  const areas = page.locator('main .cards a');
  await expect(areas).toHaveText(['Benutzer', 'Gruppen', 'Rollen', 'Anmeldung', 'Angemeldet bleiben', 'Verzeichnis (LDAP)', 'Aussehen', 'Mailvorlagen', 'Mitteilungen', 'Papierkorb', 'Aufbewahrung', 'Protokoll']);
  await checkA11y(page, 'admin overview');
  await adminArea(page, 'Gruppen');
  await expect(page.locator('#nav a[href="#/admin"]')).toHaveAttribute('aria-current', 'true');
  await page.getByRole('link', { name: 'Zurück zur Verwaltung' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Verwaltung' })).toBeVisible();
  await page.goto('/#/admin/gibtesnicht');
  await expect(page.getByRole('heading', { level: 1, name: 'Seite nicht gefunden' })).toBeVisible();
  await adminArea(page, 'Gruppen');
  await page.getByRole('button', { name: 'Gruppe anlegen' }).click();
  const dlg = page.getByRole('dialog');
  await dlg.getByLabel('Name der Gruppe').fill('Chor');
  await checkA11y(page, 'group dialog');
  await dlg.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('row', { name: /Chor/ })).toBeVisible();
  await adminArea(page, 'Benutzer');
  await page.getByRole('button', { name: 'Benutzer anlegen' }).click();
  await dlg.getByLabel('E-Mail-Adresse').fill('bea@example.com');
  await dlg.getByLabel('Name', { exact: true }).fill('Bea');
  await dlg.getByLabel('Benutzername (freiwillig)').fill('bea.b');
  await dlg.getByLabel('Chor').check();
  await dlg.getByRole('button', { name: 'Speichern' }).click();
  const beaRow = page.getByRole('row', { name: /bea@example.com/ });
  await expect(beaRow).toContainText('Benutzername: bea.b');
  await expect(beaRow).toContainText('Noch nicht bestätigt');
  await expect(beaRow.getByRole('button', { name: 'Willkommensmail erneut senden bea@example.com' })).toBeVisible();
  await page.getByLabel('Benutzer filtern').fill('bea.b');
  await expect(page.locator('main tbody tr:visible')).toHaveCount(1);
  await adminArea(page, 'Rollen');
  await page.getByRole('button', { name: 'Rolle anlegen' }).click();
  await dlg.getByLabel('Listen (Vorlage)').check();
  await expect(dlg.getByLabel('Liste löschen')).toBeVisible();
  await checkA11y(page, 'admin role dialog');
  await dlg.getByRole('button', { name: 'Abbrechen' }).click();
  await adminArea(page, 'Papierkorb');
  await expect(page.getByText('Der Papierkorb ist leer.')).toBeVisible();
  await adminArea(page, 'Aufbewahrung');
  const trashDays = page.getByLabel('Gelöschte Listen im Papierkorb (Tage)');
  await expect(trashDays).toHaveValue('30');
  await page.getByLabel('Änderungsprotokoll (Tage)').fill('5');
  await page.locator('form').filter({ has: trashDays }).getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByText('Protokoll 30 bis 3650')).toBeVisible();
  await page.getByLabel('Änderungsprotokoll (Tage)').fill('365');
  await page.locator('form').filter({ has: trashDays }).getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByText('Protokoll 30 bis 3650')).toBeHidden();
  // leaving with unsaved changes asks first; "Speichern" saves and goes on
  const mailDays = page.getByLabel('Empfänger und Betreff gesendeter Mails (Tage)');
  await mailDays.fill('91');
  await page.getByRole('link', { name: 'Zurück zur Verwaltung' }).click();
  await expect(dlg.getByRole('heading', { name: 'Änderungen speichern?' })).toBeVisible();
  await checkA11y(page, 'admin leaving unsaved');
  await dlg.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Verwaltung' })).toBeVisible();
  await adminArea(page, 'Aufbewahrung');
  await expect(mailDays).toHaveValue('91');
  // typed while the save is under way: that change still counts as unsaved
  let goOn;
  await page.route('**/api/v1/retention', async (r) => { if (r.request().method() === 'PUT') await new Promise(res => { goOn = res; }); await r.continue(); });
  await mailDays.fill('92');
  await page.locator('form').filter({ has: mailDays }).getByRole('button', { name: 'Speichern' }).click();
  await expect.poll(() => !!goOn).toBe(true);
  await mailDays.fill('93');
  const saved92 = page.waitForResponse(r => r.url().endsWith('/api/v1/retention') && r.request().method() === 'PUT');
  goOn();
  await saved92;
  await expect(page.locator('#live')).toContainText('Gespeichert');
  await page.unroute('**/api/v1/retention');
  await page.getByRole('link', { name: 'Zurück zur Verwaltung' }).click();
  await dlg.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Verwaltung' })).toBeVisible();
  await adminArea(page, 'Aufbewahrung');
  await expect(mailDays).toHaveValue('93');
  // notifications: default urgency for all devices
  await adminArea(page, 'Mitteilungen');
  const urgency = page.getByLabel('Standard-Dringlichkeit für alle Geräte');
  await expect(urgency).toHaveValue('high');
  // the message of an earlier save may still be there: wait for the one of this save
  const saveUrgency = async () => {
    await page.locator('#live').evaluate(el => { el.textContent = ''; });
    await page.locator('form').filter({ has: urgency }).getByRole('button', { name: 'Speichern' }).click();
    await expect(page.locator('#live')).toContainText('Gespeichert');
  };
  await urgency.selectOption('normal');
  await saveUrgency();
  await urgency.selectOption('high');
  await saveUrgency();
  // appearance: name and colours (contrast checked), logo upload and removal
  await adminArea(page, 'Aussehen');
  // an area that fails after the person has left it does not replace the page with what was typed
  let failNow;
  await page.route('**/api/v1/users', async (r) => { await new Promise(res => { failNow = res; }); await r.fulfill({ status: 500, json: {} }); });
  await page.evaluate(() => { location.hash = '#/admin/users'; });
  await expect.poll(() => !!failNow).toBe(true);
  await page.locator('h1').evaluate(el => { el.dataset.old = '1'; });
  await page.evaluate(() => { location.hash = '#/admin/brand'; });
  await expect(page.locator('h1[data-old]')).toHaveCount(0); // the same page again: only then type
  await page.getByLabel('Name der Seite').fill('Getippt');
  const failed = page.waitForResponse(r => r.url().endsWith('/api/v1/users'));
  failNow();
  await (await failed).finished();
  await page.evaluate(() => new Promise(res => { setTimeout(res, 100); }));
  await expect(page.getByLabel('Name der Seite')).toHaveValue('Getippt');
  await page.unroute('**/api/v1/users');
  await page.getByLabel('Akzentfarbe hell').fill('#ffff00');
  const brandForm = page.locator('form').filter({ has: page.getByLabel('Name der Seite') });
  await brandForm.getByRole('button', { name: 'Speichern' }).click();
  await expect(brandForm.getByRole('alert')).toContainText('zu wenig Kontrast');
  await page.getByLabel('Name der Seite').fill('Musikverein');
  await page.getByLabel('Akzentfarbe hell').fill('#005a32');
  await brandForm.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.locator('header .brand-name')).toHaveText('Musikverein');
  await expect(page).toHaveTitle(/– Musikverein$/);
  await expect.poll(() => page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--accent').trim())).toBe('#005a32');
  await page.getByLabel('Akzentfarbe dunkel').fill('#a9a3ff'); // typed, not saved: the logo must not throw it away
  await page.getByLabel('Logo', { exact: true }).setInputFiles('web/public/icons/icon-192.png');
  await page.getByRole('button', { name: 'Logo hochladen' }).click();
  await expect(page.locator('header .brand-logo')).toHaveAttribute('src', /^logo\.png\?v=1$/);
  await checkA11y(page, 'admin appearance');
  await page.getByRole('button', { name: 'Logo entfernen' }).click();
  await dlg.getByRole('button', { name: 'Löschen' }).click();
  await expect(page.locator('header .brand-logo')).toHaveAttribute('src', /icons\/icon\.svg/);
  await expect(page.getByRole('button', { name: 'Logo entfernen' })).toHaveCount(0);
  await expect(page.getByLabel('Akzentfarbe dunkel')).toHaveValue('#a9a3ff');
  // a chosen logo is an unsaved change, too: "Speichern" uploads it and goes on
  await page.locator('form').filter({ has: page.getByLabel('Name der Seite') }).getByRole('button', { name: 'Speichern' }).click();
  await expect(page.locator('#live')).toContainText('Gespeichert');
  await page.getByLabel('Logo', { exact: true }).setInputFiles('web/public/icons/icon-192.png');
  await page.getByRole('link', { name: 'Zurück zur Verwaltung' }).click();
  await dlg.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Verwaltung' })).toBeVisible();
  await expect(page.locator('header .brand-logo')).toHaveAttribute('src', /^logo\.png/);
  await page.locator('main').getByRole('link', { name: 'Aussehen', exact: true }).click(); // the menu carries the new name now
  // stored, but the page could not be read again: it counts as saved and is not sent again
  const file = page.getByLabel('Logo', { exact: true });
  await file.setInputFiles('web/public/icons/icon-192.png');
  await page.route('**/api/v1/site', r => r.fulfill({ status: 500, json: {} }), { times: 1 });
  await page.getByRole('button', { name: 'Logo hochladen' }).click();
  const logoForm = page.locator('form').filter({ has: file });
  await expect(file).toHaveValue('');
  await expect(logoForm.getByRole('alert')).toBeHidden();
  await page.getByRole('link', { name: 'Zurück zur Verwaltung' }).click(); // nothing left to save: no question
  await expect(page.getByRole('heading', { level: 1, name: 'Verwaltung' })).toBeVisible();
  await page.locator('main').getByRole('link', { name: 'Aussehen', exact: true }).click();
  // a failed save of the name stays unsaved, also when the logo was uploaded meanwhile
  let failBrand;
  await page.route('**/api/v1/branding', async (r) => { await new Promise(res => { failBrand = res; }); await r.fulfill({ status: 500, json: {} }); }, { times: 1 });
  await page.getByLabel('Name der Seite').fill('Verein');
  await page.locator('form').filter({ has: page.getByLabel('Name der Seite') }).getByRole('button', { name: 'Speichern' }).click();
  await expect.poll(() => !!failBrand).toBe(true);
  await file.setInputFiles('web/public/icons/icon-192.png');
  await page.getByRole('button', { name: 'Logo hochladen' }).click();
  await expect(file).toHaveValue('');
  failBrand();
  await expect(page.locator('form').filter({ has: page.getByLabel('Name der Seite') }).getByRole('alert')).toBeVisible();
  await page.getByRole('link', { name: 'Zurück zur Verwaltung' }).click();
  await dlg.getByRole('button', { name: 'Weiter bearbeiten' }).click();
  await page.getByLabel('Name der Seite').fill('Musikverein');
  // leaving while the logo is still on its way waits for it, and stays when it fails
  let failLogo, uploads = 0;
  await page.route('**/api/v1/branding/logo', async (r) => { uploads++; await new Promise(res => { failLogo = res; }); await r.fulfill({ status: 500, json: {} }); });
  await file.setInputFiles('web/public/icons/icon-192.png');
  await page.getByRole('button', { name: 'Logo hochladen' }).click();
  await expect.poll(() => !!failLogo).toBe(true);
  await page.getByLabel('Name der Seite').fill('Blasmusik');
  await page.getByRole('link', { name: 'Zurück zur Verwaltung' }).click();
  await dlg.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.locator('header .brand-name')).toHaveText('Blasmusik');
  await page.evaluate(() => new Promise(res => { setTimeout(res, 300); })); // now only the logo is missing
  expect(uploads).toBe(1);
  await expect(page.getByRole('heading', { level: 1, name: 'Aussehen' })).toBeVisible();
  failLogo();
  await expect(logoForm.getByRole('alert')).toBeVisible();
  await page.evaluate(() => new Promise(res => { setTimeout(res, 300); }));
  await expect(page.getByRole('heading', { level: 1, name: 'Aussehen' })).toBeVisible();
  expect(uploads).toBe(1);
  await page.unroute('**/api/v1/branding/logo');
  // removing the logo while a new one is on its way: one after the other, none is left
  let sendLogo;
  await page.route('**/api/v1/branding/logo', async (r) => { if (r.request().method() === 'PUT') await new Promise(res => { sendLogo = res; }); await r.continue(); });
  await page.getByRole('button', { name: 'Logo hochladen' }).click();
  await expect.poll(() => !!sendLogo).toBe(true);
  await page.getByRole('button', { name: 'Logo entfernen' }).click();
  await dlg.getByRole('button', { name: 'Löschen' }).click();
  await page.evaluate(() => new Promise(res => { setTimeout(res, 300); }));
  sendLogo();
  await expect(page.getByRole('button', { name: 'Logo entfernen' })).toHaveCount(0);
  await page.evaluate(() => new Promise(res => { setTimeout(res, 300); }));
  await expect(page.locator('header .brand-logo')).toHaveAttribute('src', /icons\/icon\.svg/);
  await page.unroute('**/api/v1/branding/logo');
  await file.setInputFiles('web/public/icons/icon-192.png');
  await page.getByRole('button', { name: 'Logo hochladen' }).click();
  await expect(page.locator('header .brand-logo')).toHaveAttribute('src', /^logo\.png/);
  // removing the logo also drops a new one that was chosen
  await file.setInputFiles('web/public/icons/icon-192.png');
  await page.getByRole('button', { name: 'Logo entfernen' }).click();
  await dlg.getByRole('button', { name: 'Löschen' }).click();
  await expect(page.locator('header .brand-logo')).toHaveAttribute('src', /icons\/icon\.svg/);
  const brandPut = page.waitForResponse(r => r.url().endsWith('/api/v1/branding') && r.request().method() === 'PUT');
  await page.locator('form').filter({ has: page.getByLabel('Name der Seite') }).getByRole('button', { name: 'Speichern' }).click();
  await brandPut;
  await page.evaluate(() => new Promise(res => { setTimeout(res, 300); }));
  await expect(page.locator('header .brand-logo')).toHaveAttribute('src', /icons\/icon\.svg/);
  await page.getByLabel('Akzentfarbe dunkel').fill('');
  await page.getByLabel('Name der Seite').fill('');
  await page.getByLabel('Akzentfarbe hell').fill('');
  await page.locator('form').filter({ has: page.getByLabel('Name der Seite') }).getByRole('button', { name: 'Speichern' }).click();
  await expect(page.locator('header .brand-name')).toHaveText('Tickytally');
  // mail templates: wrong placeholders are refused, a change can be reset
  await adminArea(page, 'Mailvorlagen');
  const reminderRow = page.getByRole('row', { name: /Geplante Erinnerung \(Deutsch\)/ });
  await expect(reminderRow).toContainText('Standard');
  await reminderRow.getByRole('button', { name: 'Bearbeiten' }).click();
  await dlg.getByLabel('Text').fill('Hallo {{owner}}');
  await dlg.getByRole('button', { name: 'Speichern' }).click();
  await expect(dlg.getByRole('alert')).toContainText('Unbekannter Platzhalter');
  await checkA11y(page, 'mail template dialog');
  await dlg.getByRole('button', { name: 'Standardtext einfügen' }).click();
  await dlg.getByLabel('Betreff').fill('Nicht vergessen: ');
  await dlg.getByLabel('Platzhalter', { exact: true }).selectOption('title');
  await dlg.getByRole('button', { name: 'Platzhalter einfügen' }).click();
  await expect(dlg.getByLabel('Betreff')).toHaveValue('Nicht vergessen: {{title}}');
  await expect(dlg.getByLabel('Betreff')).toBeFocused();
  await dlg.getByRole('button', { name: 'Speichern' }).click();
  await expect(reminderRow).toContainText('Angepasst');
  await expect(reminderRow).toContainText('Nicht vergessen: {{title}}');
  await reminderRow.getByRole('button', { name: 'Auf Standard zurücksetzen' }).click();
  await dlg.getByRole('button', { name: 'Auf Standard zurücksetzen' }).click();
  await expect(reminderRow).toContainText('Standard');
  await expect(reminderRow).not.toContainText('Angepasst');
  // private groups: create with a new person, check, delete
  await menu(page, 'Gruppen');
  await expect(page.getByRole('heading', { level: 1, name: 'Gruppen' })).toBeVisible();
  await page.getByRole('button', { name: 'Gruppe anlegen' }).click();
  await dlg.getByLabel('Name der Gruppe').fill('Bläser');
  await dlg.getByRole('button', { name: 'Person hinzufügen' }).click();
  const p1 = dlg.getByRole('group', { name: 'Person 1' });
  await expect(p1.getByLabel('E-Mail-Adresse')).toBeFocused();
  await p1.getByLabel('E-Mail-Adresse').fill('hanna@example.com');
  await p1.getByLabel('Name').fill('Hanna');
  await checkA11y(page, 'private group dialog');
  await dlg.getByRole('button', { name: 'Speichern' }).click();
  const row = page.getByRole('row', { name: /Bläser/ });
  await expect(row).toContainText('1');
  await checkA11y(page, 'groups');
  await row.getByRole('button', { name: 'Löschen' }).click();
  await dlg.getByRole('button', { name: 'Löschen' }).click();
  await expect(page.getByText('Du hast noch keine eigenen Gruppen.')).toBeVisible();
  // login settings: OpenID Connect (tests/e2e/fakeidp on another site) and login through a proxy
  await adminArea(page, 'Anmeldung');
  // matching: by mail address unless chosen otherwise
  await expect(page.getByLabel('Konten finden über')).toHaveValue('email');
  await expect(page.getByLabel('Die Kopfzeile enthält')).toHaveValue('email');
  const ls = page.locator('form').filter({ has: page.getByLabel('Anmeldung über OpenID Connect einschalten') });
  await ls.getByLabel('Passkey-Knopf (Deutsch)').fill('Mit Fingerabdruck anmelden');
  await ls.getByLabel('Anmeldung über OpenID Connect einschalten').check();
  await ls.getByLabel('Text des Knopfs (Deutsch)').fill('Mit Firmenkonto anmelden');
  await ls.getByRole('button', { name: 'Speichern' }).click();
  await expect(ls.getByRole('alert')).toContainText('braucht es die Adresse des Anbieters');
  await ls.getByLabel('Adresse des Anbieters (Issuer)').fill('http://127.0.0.1:8092');
  await ls.getByLabel('Client-ID').fill('tickytally');
  await ls.getByLabel('Client-Secret').fill('e2e-secret');
  await ls.getByLabel('Neue Personen über OpenID Connect').selectOption('user');
  await ls.getByLabel('Claim mit den Gruppen').fill('groups');
  await ls.getByLabel('Beim Abmelden auch beim Anbieter abmelden').check();
  await ls.getByLabel('Anmeldung über den Proxy einschalten').check();
  await ls.getByLabel('IP-Adressen oder Netze des Proxys').fill('127.0.0.1, ::1');
  await ls.getByLabel('Neue Personen über den Proxy').selectOption('guest');
  // the page cannot be read again afterwards: it is saved all the same
  await page.route('**/api/v1/site', r => r.fulfill({ status: 500, json: {} }), { times: 1 });
  await ls.getByRole('button', { name: 'Speichern' }).click();
  await expect(ls.getByLabel('Client-Secret')).toHaveValue(''); // emptied after saving
  await expect(page.locator('#live')).toContainText('Gespeichert');
  await expect(ls.getByRole('alert')).toBeHidden();
  await page.reload();
  await expect(ls.getByText('Ist gespeichert. Leer lassen, um es zu behalten.')).toBeVisible();
  await checkA11y(page, 'admin login settings');
  const sso = await newPage(browser);
  await sso.goto('/');
  await expect(sso.getByRole('button', { name: 'Mit Firmenkonto anmelden' })).toBeVisible();
  await checkA11y(sso, 'login with single sign-on');
  await sso.getByRole('button', { name: 'Mit Firmenkonto anmelden' }).click();
  await expect(sso.getByRole('heading', { level: 1, name: 'Übersicht' })).toBeVisible();
  await menu(sso, 'Profil');
  await expect(sso.getByText('Angemeldet als oidc@example.com')).toBeAttached(); // in a folded part
  // single logout: through the provider back to the login page
  await menu(sso, 'Abmelden', 'button');
  await expect(sso.getByRole('button', { name: 'Mit Firmenkonto anmelden' })).toBeVisible();
  expect(await sso.evaluate(async () => (await (await fetch('api/v1/me')).json()).user)).toBeNull();
  // behind the proxy: logged in at once, as a restricted account
  const behind = await (await track(await browser.newContext({ locale: 'de-AT', extraHTTPHeaders: { 'Remote-User': 'proxy@example.com' } }))).newPage();
  await behind.goto('/');
  await expect(behind.getByRole('heading', { level: 1, name: 'Übersicht' })).toBeVisible();
  expect(await behind.evaluate(async () => (await (await fetch('api/v1/me')).json()).user)).toMatchObject({ email: 'proxy@example.com', kind: 'guest' });
  // switch both off again: the other tests see the plain login page
  await adminArea(page, 'Gruppen');
  await expect(page.getByRole('rowheader', { name: 'E2E-Gruppe (von OpenID Connect)' })).toBeVisible(); // group from the claim
  await adminArea(page, 'Anmeldung');
  await ls.getByLabel('Anmeldung über OpenID Connect einschalten').uncheck();
  await ls.getByLabel('Anmeldung über den Proxy einschalten').uncheck();
  const saved = page.waitForResponse(r => r.url().endsWith('/api/v1/login-settings') && r.request().method() === 'PUT');
  await ls.getByRole('button', { name: 'Speichern' }).click();
  expect((await saved).status()).toBe(200); // the login page is opened next: not before it is saved
  await expect(ls.getByRole('alert')).toBeHidden();
  const plain = await newPage(browser);
  await plain.goto('/');
  await expect(plain.getByRole('button', { name: 'Anmelde-Link senden' })).toBeVisible();
  await expect(plain.getByRole('button', { name: 'Mit Firmenkonto anmelden' })).toHaveCount(0);
  await expect(plain.getByRole('button', { name: 'Mit Fingerabdruck anmelden' })).toBeVisible();
  // directory (LDAP): no server in the browser tests, so preview and run fail visibly
  await adminArea(page, 'Verzeichnis (LDAP)');
  const dir = page.locator('form').filter({ has: page.getByLabel('Adresse des Verzeichnisses') });
  await expect(page.getByText('Noch keine Läufe.')).toBeVisible();
  await dir.getByLabel('Adresse des Verzeichnisses').fill('ldap://ldap.example.com');
  await dir.getByLabel('Basis-DN der Personen').fill('dc=example,dc=com');
  await dir.getByRole('button', { name: 'Speichern' }).click();
  await expect(dir.getByRole('alert')).toContainText('Unverschlüsselt (ldap:// ohne StartTLS) nur zum eigenen Rechner');
  await dir.getByLabel('Adresse des Verzeichnisses').fill('ldaps://127.0.0.1:9');
  await dir.getByRole('button', { name: 'Vorschau (ändert nichts)' }).click();
  await expect(page.getByRole('status').getByText('Fehlgeschlagen. Das Verzeichnis ist nicht erreichbar')).toBeVisible();
  await dir.getByRole('button', { name: 'Jetzt abgleichen' }).click();
  await expect(page.getByRole('listitem').filter({ hasText: 'Fehlgeschlagen.' })).toHaveCount(2); // the preview is recorded too
  await checkA11y(page, 'admin directory');
  // secrets from the server environment: the address is fixed there (first both given, then both missing)
  const env = await newPage(browser);
  await env.context().addCookies(await page.context().cookies());
  let given = true;
  for (const [path, flags] of [['directory', () => ({ password_env: true, url_env: given, url_missing: !given })],
    ['login-settings', () => ({ oidc_secret_env: true, oidc_issuer_env: given, oidc_issuer_missing: !given })]])
    await env.route(`**/api/v1/${path}`, async r => { const res = await r.fetch(); await r.fulfill({ response: res, json: { ...await res.json(), ...flags() } }); });
  const dirUrl = env.getByLabel('Adresse des Verzeichnisses'), issuer = env.getByLabel('Adresse des Anbieters (Issuer)');
  await env.goto('/#/admin/directory');
  await expect(dirUrl).toHaveAttribute('readonly', '');
  await expect(dirUrl).toHaveAccessibleDescription(/TT_LDAP_URL/);
  await checkA11y(env, 'admin directory with the address from the server');
  await env.goto('/#/admin/login');
  await expect(issuer).toHaveAttribute('readonly', '');
  await expect(issuer).toHaveAccessibleDescription(/TT_OIDC_ISSUER/);
  await checkA11y(env, 'admin login with the address from the server');
  given = false;
  await env.reload();
  await expect(env.getByText('Diese Anmeldung ist aus: Auf dem Server ist TT_OIDC_CLIENT_SECRET gesetzt')).toBeVisible();
  await checkA11y(env, 'admin login with the address missing on the server');
  await env.goto('/#/admin/directory');
  await expect(env.getByText('Der Abgleich ruht: Auf dem Server ist TT_LDAP_BIND_PASSWORD gesetzt')).toBeVisible();
  await expect(dirUrl).toBeEditable();
  await checkA11y(env, 'admin directory with the address missing on the server');
  // change log: loaded only on request, filtered, with details of what changed, and as CSV
  await adminArea(page, 'Protokoll');
  const changes = page.getByRole('heading', { level: 2, name: 'Änderungen' }).locator('xpath=..'); // its own section
  await expect(changes.getByRole('table')).toHaveCount(0);
  await changes.getByLabel('Bereich').selectOption({ label: 'Mitteilungen' });
  await changes.getByRole('button', { name: 'Anzeigen' }).click();
  await expect(changes.getByRole('rowheader', { name: 'Standard-Dringlichkeit gespeichert' })).toHaveCount(2);
  await expect(changes.getByRole('rowheader').filter({ hasNotText: 'Standard-Dringlichkeit gespeichert' })).toHaveCount(0);
  const details = changes.getByRole('button', { name: /^Details zu Standard-Dringlichkeit gespeichert/ }).first(); // newest: normal -> high
  await expect(details).toHaveAttribute('aria-expanded', 'false');
  await details.click();
  await expect(details).toHaveAttribute('aria-expanded', 'true');
  await expect(changes.getByRole('row', { name: 'urgency normal high' })).toBeVisible();
  await checkA11y(page, 'admin change log');
  const csvDl = page.waitForEvent('download');
  await changes.getByRole('button', { name: 'Als CSV exportieren' }).click();
  expect((await csvDl).suggestedFilename()).toBe('tickytally-protokoll.csv');
  await changes.getByLabel('Bereich').selectOption({ label: 'Protokoll angesehen' });
  await changes.getByRole('button', { name: 'Anzeigen' }).click();
  await expect(changes.getByRole('rowheader', { name: 'Protokoll exportiert' })).toBeVisible(); // looking is recorded
  await changes.getByLabel('Von (Datum)').fill('2999-01-01');
  await changes.getByRole('button', { name: 'Anzeigen' }).click();
  await expect(changes.getByRole('status')).toHaveText('Keine Einträge für diese Auswahl.'); // read out
  await expect(changes.getByRole('table')).toHaveCount(0);
  // sent mails: recipient and subject only
  const sent = page.getByRole('heading', { level: 2, name: 'Gesendete Mails' }).locator('xpath=..');
  await sent.getByLabel('Suchen (Empfänger oder Betreff)').fill('bea@example.com');
  await sent.getByRole('button', { name: 'Anzeigen' }).click();
  await expect(sent.getByRole('cell', { name: 'bea@example.com' }).first()).toBeVisible();
  await checkA11y(page, 'admin sent mails');
  // small screen: no page and no dialog scrolls sideways (WCAG 1.4.10 reflow)
  await page.setViewportSize({ width: 320, height: 640 });
  await menu(page, 'Verwaltung');
  await noOverflow(page, 'admin');
  await checkA11y(page, 'admin on a small screen');
  const add = { Benutzer: 'Benutzer anlegen', Gruppen: 'Gruppe anlegen', Rollen: 'Rolle anlegen' };
  for (const name of await areas.allTextContents()) {
    await adminArea(page, name);
    await noOverflow(page, `admin ${name}`);
    await checkA11y(page, `admin ${name} on a small screen`);
    if (!add[name]) continue;
    await page.getByRole('button', { name: add[name], exact: true }).click();
    await expect(page.getByRole('dialog')).toBeVisible();
    await noOverflow(page, add[name]);
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toBeHidden();
  }
  await page.setViewportSize({ width: 1280, height: 720 });
});

test('create a sign-up list, sign up, edit, export', async ({ page }) => {
  await loginAgain(page, 'admin@example.com');
  // nothing open yet: the big logo as decoration (empty alt text), a sentence and "New list"
  const empty = page.locator('.todo-empty');
  await expect(empty.getByText('Alles erledigt: Gerade ist nichts für dich offen.')).toBeVisible();
  await expect(empty.locator('img')).toHaveAttribute('alt', '');
  await expect(empty.getByRole('button', { name: 'Neue Liste' })).toBeVisible();
  await checkA11y(page, 'home');
  await menu(page, 'Neue Anmeldeliste');
  await expect(page.getByRole('heading', { level: 1, name: 'Neue Anmeldeliste' })).toBeVisible();
  await page.getByLabel('Titel').fill('Sommerfest');
  await page.getByLabel('Beschreibung').fill('Wer bringt was mit?');
  await page.getByRole('button', { name: 'Spalte hinzufügen' }).click();
  const col2 = page.getByRole('group', { name: 'Spalte 2' });
  await col2.getByLabel('Bezeichnung').fill('Mitbringsel');
  await col2.getByLabel('Art').selectOption('select');
  // choices one by one in a dialog: only a saved choice counts as added
  for (const choice of ['Kuchen', 'Salat', 'Getränke']) {
    await col2.getByRole('button', { name: 'Auswahlmöglichkeit hinzufügen' }).click();
    const cdlg = page.getByRole('dialog', { name: 'Auswahlmöglichkeit hinzufügen' });
    if (choice === 'Kuchen') {
      await cdlg.getByRole('button', { name: 'Hinzufügen', exact: true }).click(); // empty: error at the field
      await expect(cdlg.getByLabel('Auswahlmöglichkeit')).toHaveAttribute('aria-invalid', 'true');
      await checkA11y(page, 'choice dialog');
    }
    await cdlg.getByLabel('Auswahlmöglichkeit').fill(choice);
    await cdlg.getByRole('button', { name: 'Hinzufügen', exact: true }).click();
    await expect(cdlg).toBeHidden();
    await expect(page.locator('#live')).toHaveText(`„${choice}“ hinzugefügt.`);
    await expect(col2.getByRole('button', { name: 'Auswahlmöglichkeit hinzufügen' })).toBeFocused();
  }
  await expect(col2.getByRole('list', { name: 'Auswahlmöglichkeiten' }).getByRole('listitem')).toHaveCount(3);
  await col2.getByRole('button', { name: 'Nach oben Getränke' }).click();
  await expect(col2.getByRole('listitem').nth(1)).toContainText('Getränke');
  await col2.getByLabel('Pflichtfeld').check();
  await moreSettings(page);
  await page.getByLabel('Höchstens Einträge pro Person').fill('2');
  await page.getByLabel('Plätze insgesamt (0 = unbegrenzt)').fill('3');
  await page.getByLabel('Alle mit dem Link').check();
  await page.getByLabel('Eintragen ohne Konto erlauben').check();
  await checkA11y(page, 'list editor');
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Sommerfest' })).toBeVisible();
  await checkA11y(page, 'list view (manager)');

  // missing required field: error at the field, focus moves there
  await page.getByLabel('Name').fill('Ada');
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('alert')).toContainText('Mitbringsel');
  await expect(page.getByLabel('Mitbringsel')).toBeFocused();
  await page.getByLabel('Mitbringsel').selectOption('Kuchen');
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('cell', { name: 'Kuchen' })).toBeVisible();

  await page.getByRole('button', { name: 'Eintrag 1 bearbeiten' }).click();
  await expect(page.getByRole('heading', { level: 2, name: 'Eintrag bearbeiten' })).toBeVisible();
  await expect(page.getByLabel('Name')).toBeFocused();
  await page.getByLabel('Mitbringsel').selectOption('Salat');
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('cell', { name: 'Salat' })).toBeVisible();

  await page.getByRole('button', { name: 'Als CSV exportieren' }).click();
  await checkA11y(page, 'export dialog');
  const download = page.waitForEvent('download');
  await page.getByRole('dialog').getByRole('button', { name: 'Herunterladen' }).click();
  const file = await download;
  const text = await (await file.createReadStream()).toArray().then(c => Buffer.concat(c).toString('utf8'));
  expect(text).toContain('Name;E-Mail;Eingetragen;Name;Mitbringsel');
  expect(text).toContain('Salat');

  // waiting list (own list): beyond the places entries wait and move up by themselves
  await menu(page, 'Neue Anmeldeliste');
  await page.getByLabel('Titel').fill('Kurs');
  await moreSettings(page);
  await page.getByLabel('Höchstens Einträge pro Person').fill('2');
  await page.getByLabel('Plätze insgesamt (0 = unbegrenzt)').fill('1');
  await page.getByLabel('Warteliste, wenn alle Plätze belegt sind').check();
  await page.getByRole('button', { name: 'Speichern', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Kurs' })).toBeVisible();
  await page.getByLabel('Name').fill('Ada');
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('cell', { name: 'Ada' })).toBeVisible();
  await expect(page.getByText(/^Alle Plätze sind belegt\. Neue Einträge kommen auf die Warteliste/)).toBeVisible();
  await page.getByLabel('Name').fill('Bob');
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.locator('#live')).toContainText('Dein Eintrag steht auf Platz 1 der Warteliste.');
  const wait = page.locator('section.waitlist');
  await expect(wait.getByRole('heading', { level: 2 })).toHaveText('Warteliste');
  await expect(wait.getByRole('heading', { level: 3 })).toHaveText(/^Platz 1: /);
  await expect(page.getByText('1 auf der Warteliste')).toBeVisible();
  await checkA11y(page, 'waiting list');
  await page.getByRole('button', { name: 'Eintrag 1 löschen' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Löschen' }).click();
  await expect(wait).toHaveCount(0);
  await expect(page.getByRole('cell', { name: 'Bob' })).toBeVisible();
});

test('guest signs up on a public list without account', async ({ page, browser }) => {
  await loginAgain(page, 'admin@example.com');
  await menu(page, 'Listen');
  await page.getByRole('link', { name: 'Sommerfest' }).click();
  const url = page.url();
  const guest = await newPage(browser);
  await guest.goto(url);
  await expect(guest.getByRole('heading', { level: 1, name: 'Sommerfest' })).toBeVisible();
  await checkA11y(guest, 'public list (anonymous)');
  const t0 = Date.now();
  await guest.getByLabel('E-Mail-Adresse').fill('gast@example.com');
  await guest.getByRole('button', { name: 'Anmelde-Link senden' }).click();
  const token = await loginLink('gast@example.com', t0);
  await guest.goto('/#/login/' + token);
  await guest.getByRole('button', { name: 'Anmelden', exact: true }).click();
  await expect(guest.getByRole('heading', { level: 1, name: 'Sommerfest' })).toBeVisible();
  await guest.getByLabel('Name').fill('Gustav');
  await guest.getByLabel('Mitbringsel').selectOption('Getränke');
  await guest.getByRole('button', { name: 'Speichern' }).click();
  await expect(guest.getByRole('cell', { name: 'Getränke' })).toBeVisible();
  await expect(guest.getByRole('link', { name: /Neue/ })).toHaveCount(0);
  await checkA11y(guest, 'list view (guest)');

  // invitation link: register through the link (also in the QR code)
  await page.getByRole('link', { name: 'Liste bearbeiten' }).click();
  await moreSettings(page);
  await page.getByRole('button', { name: 'Einladungslink einschalten' }).click();
  const invite = page.getByLabel('Einladungslink', { exact: true });
  await expect(invite).toBeFocused();
  await checkA11y(page, 'edit list with invitation link');
  const inviteUrl = await invite.inputValue();
  expect(inviteUrl).toMatch(/#\/join\/[\w-]+\/[\w-]{20,}$/);
  const newcomer = await newPage(browser);
  await newcomer.goto(inviteUrl);
  await expect(newcomer.getByRole('heading', { level: 1, name: 'Einladung: Sommerfest' })).toBeVisible();
  await checkA11y(newcomer, 'invitation');
  const t1 = Date.now();
  await newcomer.getByLabel('E-Mail-Adresse').fill('neu@example.com');
  await newcomer.getByRole('button', { name: 'Anmelde-Link senden' }).click();
  const token2 = await loginLink('neu@example.com', t1);
  await newcomer.goto('/#/login/' + token2);
  await newcomer.getByRole('button', { name: 'Anmelden', exact: true }).click();
  await expect(newcomer.getByRole('heading', { level: 1, name: 'Sommerfest' })).toBeVisible();
  await newcomer.goto(inviteUrl.replace(/[\w-]+$/, 'falsch-falsch-falsch-falsch'));
  await expect(newcomer.getByRole('alert')).toContainText('Einladungslink gilt nicht');
});

test('small screens: no horizontal scrolling (WCAG 1.4.10 reflow)', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 });
  // first login with the link from the welcome mail (admin test); per address only 5 links per hour (also in tests)
  const welcome = await loginLink('bea@example.com');
  await page.goto('/');
  await page.evaluate(() => localStorage.setItem('tt-pk-asked', '1'));
  await page.goto('/#/login/' + welcome);
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Übersicht' })).toBeVisible();
  for (const name of ['Listen', 'Sommerfest', 'Neue Anmeldeliste', 'Profil', 'Übersicht']) {
    if (name === 'Sommerfest') await page.getByRole('link', { name }).first().click();
    else await menu(page, name);
    await expect(page.getByRole('heading', { level: 1 })).toBeFocused();
    await noOverflow(page, name);
  }
});

test('schedule, review link and "all correct"', async ({ page, browser }) => {
  await loginByMail(page, 'bea@example.com');
  await menu(page, 'Neue Anmeldeliste');
  await page.getByLabel('Titel').fill('Probenplan');
  const d = new Date(Date.now() + 10 * 86400e3), p = (n) => String(n).padStart(2, '0');
  await page.getByLabel('Läuft ab am').fill(`${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T18:00`);
  await moreSettings(page);
  const r1 = page.getByRole('group', { name: 'Erinnerung 1' });
  await r1.getByLabel('Wie lange vorher').fill('2');
  await r1.getByLabel('Einheit').selectOption({ label: 'Tage' });
  await checkA11y(page, 'list editor with schedule');
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Probenplan' })).toBeVisible();
  await expect(page.getByText(/offen bis/)).toBeVisible();
  await expect(page.getByRole('link', { name: 'In Kalender eintragen' })).toHaveAttribute('href', /\/calendar\.ics$/);
  await page.getByLabel('Name').fill('Bea');
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('cell', { name: 'Bea' }).first()).toBeVisible();

  // the editor shows the saved reminder again as 2 days
  await page.getByRole('link', { name: 'Liste bearbeiten' }).click();
  await moreSettings(page);
  await expect(r1.getByLabel('Wie lange vorher')).toHaveValue('2');
  await expect(r1.getByLabel('Einheit')).toHaveValue('1440');
  await page.getByRole('link', { name: 'Abbrechen' }).click();

  // request the review: the mail carries a personal link
  const t0 = Date.now();
  await page.getByRole('button', { name: 'Überprüfung an alle senden' }).click();
  await checkA11y(page, 'review dialog');
  await page.getByRole('dialog').getByRole('button', { name: 'Senden' }).click();
  await expect(page.getByRole('row', { name: /noch offen/ })).toBeVisible();
  await checkA11y(page, 'list view with review status');
  const token = await mailLink('bea@example.com', t0, /#\/review\/([\w-]+)/);

  // the link works without login, the entry can still be changed
  const other = await newPage(browser);
  await other.goto('/#/review/' + token);
  await expect(other.getByRole('heading', { level: 1, name: '„Probenplan“ prüfen' })).toBeVisible();
  await checkA11y(other, 'review page');
  await other.getByRole('button', { name: 'Eintrag 1 bearbeiten' }).click();
  await expect(other.getByLabel('Name')).toBeFocused();
  await other.getByLabel('Name').fill('Bea B.');
  await other.getByRole('button', { name: 'Speichern' }).click();
  await expect(other.getByRole('cell', { name: 'Bea B.' })).toBeVisible();
  await other.getByRole('button', { name: 'Alles korrekt' }).click();
  await expect(other.getByText(/bestätigt am/)).toBeVisible();
  await checkA11y(other, 'review page confirmed');

  // the manager sees the confirmation in the overview
  await menu(page, 'Listen');
  await expect(page.getByRole('listitem').filter({ hasText: 'Probenplan' }).getByText('alles bestätigt')).toBeVisible();
  await page.emulateMedia({ colorScheme: 'dark' });
  await checkA11y(page, 'home with confirmed badge, dark');
});

test('roles per list: give a template role and an own role', async ({ page }) => {
  await loginByMail(page, 'bea@example.com');
  await menu(page, 'Neue Anmeldeliste');
  await page.getByLabel('Titel').fill('Kassabuch');
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Kassabuch' })).toBeVisible();
  await page.getByRole('link', { name: 'Rollen', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Rollen in „Kassabuch“' })).toBeVisible();
  await checkA11y(page, 'list roles');
  await page.getByLabel('Rolle', { exact: true }).selectOption({ label: 'Mitverwaltung' });
  await page.getByLabel('eine Gruppe').check();
  await page.getByLabel('Gruppe', { exact: true }).selectOption({ label: 'Chor' });
  await expect(page.getByLabel('Personen benachrichtigen')).toBeChecked();
  await page.getByRole('button', { name: 'Vergeben' }).click();
  await expect(page.getByRole('row', { name: /Gruppe Chor.*Mitverwaltung/ })).toBeVisible();
  // suggestions from 3 characters (people who share a list or group): combobox with arrow keys
  await page.getByLabel('eine Person').check();
  const who = page.getByRole('combobox', { name: 'E-Mail-Adresse' });
  await who.pressSequentially('be');
  await expect(page.getByRole('listbox')).toBeHidden();
  await who.pressSequentially('a');
  await expect(page.getByRole('option', { name: /bea@example\.com/ })).toBeVisible();
  await expect(who).toHaveAttribute('aria-expanded', 'true');
  await checkA11y(page, 'address suggestions');
  await who.press('ArrowDown');
  await expect(page.getByRole('option', { name: /bea@example\.com/ })).toHaveAttribute('aria-selected', 'true');
  await who.press('Enter');
  await expect(who).toHaveValue('bea@example.com');
  await expect(page.getByRole('listbox')).toBeHidden();
  // unknown person: the error is shown, nothing else happens
  await page.getByLabel('E-Mail-Adresse').fill('niemand@example.com');
  await page.getByRole('button', { name: 'Vergeben' }).click();
  await expect(page.getByRole('alert')).toContainText('kein aktives Konto');

  await page.getByRole('button', { name: 'Rolle anlegen' }).click();
  const dlg = page.getByRole('dialog');
  await dlg.getByLabel('Name der Rolle').fill('Kasse');
  await dlg.getByLabel('Alle Einträge mit Mail-Adresse sehen und exportieren').check();
  await checkA11y(page, 'list role dialog');
  await dlg.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('listitem').filter({ hasText: /^Kasse:/ })).toBeVisible();
  await page.getByRole('button', { name: 'Rolle entfernen (Chor)' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Rolle entfernen' }).click();
  await expect(page.getByText('Noch niemand hat eine Rolle in dieser Liste.')).toBeVisible();
});

test('entries: search, sort and card view', async ({ page }) => {
  test.setTimeout(150_000); // goes through all list types in one login (login links are limited per hour)
  await loginByMail(page, 'bea@example.com');
  await menu(page, 'Neue Anmeldeliste');
  await page.getByLabel('Titel').fill('Fahrgemeinschaft');
  await page.getByRole('button', { name: 'Spalte hinzufügen' }).click();
  await page.getByRole('group', { name: 'Spalte 2' }).getByLabel('Bezeichnung').fill('Fahrzeit');
  await page.getByRole('group', { name: 'Spalte 2' }).getByLabel('Art').selectOption('duration');
  await moreSettings(page);
  await page.getByLabel('Höchstens Einträge pro Person').fill('5');
  await page.getByLabel('Zusammenfassung unter der Liste').check();
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Fahrgemeinschaft' })).toBeVisible();
  // duration: h:mm or h:mm:ss; anything else is refused at the field
  await page.getByLabel('Name').fill('Berta');
  await page.getByLabel('Fahrzeit').fill('eine Stunde');
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByLabel('Fahrzeit')).toHaveAttribute('aria-invalid', 'true');
  for (const [name, time] of [['Berta', '1:30'], ['Carla', '0:45:30'], ['Anton', '']]) {
    await page.getByLabel('Name').fill(name);
    await page.getByLabel('Fahrzeit').fill(time);
    await page.getByRole('button', { name: 'Speichern' }).click();
    await expect(page.getByRole('cell', { name, exact: true })).toBeVisible();
  }
  await expect(page.getByRole('cell', { name: '0:45:30' })).toBeVisible();
  const summary = page.locator('section.summary');
  await expect(summary).toContainText('Einträge insgesamt');
  await expect(summary.getByRole('definition').filter({ hasText: '2:15:30' })).toBeVisible();
  await page.getByRole('button', { name: 'Name' }).click();
  await expect(page.getByRole('columnheader', { name: 'Name' })).toHaveAttribute('aria-sort', 'ascending');
  await expect(page.getByRole('button', { name: 'Name' })).toBeFocused();
  await expect(page.locator('tbody tr').first()).toContainText('Anton');
  await expect(page.locator('tbody')).not.toContainText('bea@example.com'); // default: only the name
  await page.getByLabel('Reihenfolge', { exact: true }).selectOption('desc');
  await expect(page.locator('tbody tr').first()).toContainText('Carla');
  await page.getByLabel('Einträge durchsuchen').fill('anto');
  await expect(page.getByRole('status').filter({ hasText: '1 von 3 Einträgen' })).toBeVisible();
  await page.getByLabel('Karten').check();
  await expect(page.getByRole('heading', { level: 3 })).toHaveCount(1);
  await checkA11y(page, 'entries as cards');
  // on a phone the label stands above its value, so the value gets the whole card width
  await page.setViewportSize({ width: 360, height: 800 });
  const card = page.locator('.cards.entries li').first();
  const [dtBox, ddBox] = [await card.locator('dt').first().boundingBox(), await card.locator('dd').first().boundingBox()];
  expect(ddBox.y).toBeGreaterThan(dtBox.y + dtBox.height - 1);
  expect(Math.abs(ddBox.x - dtBox.x)).toBeLessThan(2);
  await page.setViewportSize({ width: 1280, height: 720 });
  await page.reload();
  await expect(page.getByLabel('Karten')).toBeChecked(); // the view stays on this device

  // print view: only the list, without controls
  await expect(page.getByRole('button', { name: 'Drucken (auch als PDF)' })).toBeVisible();
  await page.getByLabel('Tabelle').check();
  await page.emulateMedia({ media: 'print' });
  await expect(page.getByText(/^Stand: /)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Drucken (auch als PDF)' })).toBeHidden();
  await expect(page.getByRole('navigation')).toBeHidden();
  await expect(page.getByText(/ · von /)).toBeHidden(); // status line of the list
  await expect(page.getByLabel('Einträge durchsuchen')).toBeHidden();
  await expect(page.getByRole('columnheader', { name: 'Fahrzeit' })).toBeVisible(); // headers stay
  await expect(page.locator('section.summary')).toBeVisible();
  await page.emulateMedia({ media: 'screen' });

  // the order of the managers: move entries (only then, top to bottom); not in print
  await page.getByLabel('Sortieren nach').selectOption({ label: 'Reihenfolge der Verwaltung' });
  await page.getByLabel('Reihenfolge', { exact: true }).selectOption('asc');
  const rowsNow = page.locator('tbody tr');
  await expect(rowsNow.first()).toContainText('Berta');
  await expect(page.getByRole('button', { name: 'Nach oben Eintrag 1', exact: true })).toHaveCount(0); // already first
  await page.getByRole('button', { name: 'Nach oben Eintrag 3', exact: true }).click();
  await expect(page.locator('#live')).toContainText('Eintrag verschoben.');
  await expect(page.getByRole('button', { name: 'Nach oben Eintrag 3', exact: true })).toBeFocused();
  await expect(rowsNow.nth(1)).toContainText('Anton');
  await checkA11y(page, 'entries in the order of the managers');
  await page.emulateMedia({ media: 'print' });
  await expect(page.getByRole('button', { name: 'Nach oben Eintrag 3', exact: true })).toBeHidden();
  await page.emulateMedia({ media: 'screen' });
  // numbered and fixed: numbers follow the order of the managers, no choice of sorting
  await page.getByRole('link', { name: 'Liste bearbeiten' }).click();
  await moreSettings(page);
  await page.getByLabel(/^Nummerierte Liste/).check();
  await page.getByLabel(/^Feste Reihenfolge/).check();
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Fahrgemeinschaft' })).toBeVisible();
  await expect(page.getByRole('columnheader', { name: 'Nr.' })).toBeVisible();
  await expect(rowsNow.nth(1).getByRole('cell').first()).toHaveText('2.');
  await expect(rowsNow.nth(1)).toContainText('Anton');
  await expect(page.getByLabel('Sortieren nach')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Name', exact: true })).toHaveCount(0);
  await checkA11y(page, 'numbered list with fixed order');

  // remove a column and restore it with its values
  await page.getByRole('link', { name: 'Liste bearbeiten' }).click();
  await page.getByRole('button', { name: 'Spalte hinzufügen' }).click();
  await page.getByRole('group', { name: 'Spalte 3' }).getByLabel('Bezeichnung').fill('Sitze');
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Fahrgemeinschaft' })).toBeVisible();
  await page.getByRole('link', { name: 'Liste bearbeiten' }).click();
  await page.getByRole('group', { name: 'Spalte 3' }).getByRole('button', { name: /^Entfernen/ }).click();
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Fahrgemeinschaft' })).toBeVisible();
  await page.getByRole('link', { name: 'Liste bearbeiten' }).click();
  await expect(page.getByRole('heading', { level: 3, name: 'Entfernte Spalten' })).toBeVisible();
  await checkA11y(page, 'editor with removed columns');
  await page.getByRole('button', { name: 'Wiederherstellen (Sitze)' }).click();
  await expect(page.getByRole('group', { name: 'Spalte 3' }).getByLabel('Bezeichnung')).toBeFocused();
  await expect(page.getByRole('heading', { level: 3, name: 'Entfernte Spalten' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByText('Sitze').first()).toBeVisible();
  // people shown with name and e-mail address (setting); a wide window gives the table more room
  await page.getByRole('link', { name: 'Liste bearbeiten' }).click();
  await moreSettings(page);
  await page.getByLabel('Anzeige der Personen').selectOption({ label: 'Name und Mail-Adresse' });
  // a choice with several options at once
  await page.getByRole('button', { name: 'Spalte hinzufügen' }).click();
  const col4 = page.getByRole('group', { name: 'Spalte 4' });
  await col4.getByLabel('Bezeichnung').fill('Extras');
  await col4.getByLabel('Art').selectOption('select');
  await col4.getByLabel('Mehrfachauswahl erlauben').check();
  for (const choice of ['Kindersitz', 'Dachbox']) {
    await col4.getByRole('button', { name: 'Auswahlmöglichkeit hinzufügen' }).click();
    const cdlg = page.getByRole('dialog', { name: 'Auswahlmöglichkeit hinzufügen' });
    await cdlg.getByLabel('Auswahlmöglichkeit').fill(choice);
    await cdlg.getByRole('button', { name: 'Hinzufügen', exact: true }).click();
    await expect(cdlg).toBeHidden();
  }
  await page.getByRole('button', { name: 'Speichern', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Fahrgemeinschaft' })).toBeVisible();
  await expect(page.locator('tbody')).toContainText('bea@example.com');
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill('Dora');
  const extras = page.getByRole('group', { name: 'Extras' });
  await extras.getByLabel('Dachbox').check();
  await extras.getByLabel('Kindersitz').check();
  await checkA11y(page, 'several choices');
  await page.getByRole('button', { name: 'Speichern', exact: true }).click();
  await expect(page.getByRole('cell', { name: 'Kindersitz, Dachbox' })).toBeVisible();
  await page.setViewportSize({ width: 1800, height: 800 });
  await expect.poll(async () => {
    const wrap = await page.locator('.table-wrap').first().boundingBox();
    return wrap.x + wrap.width <= 1800 - 15; // never beyond the window edge
  }).toBe(true);
  await page.setViewportSize({ width: 1280, height: 720 });

  await page.getByRole('link', { name: 'QR-Code' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'QR-Code für „Fahrgemeinschaft“' })).toBeVisible();
  const qr = page.getByRole('img', { name: /^QR-Code mit dem Link zur Liste: http:\/\/localhost:\d+\/#\/l\// });
  await expect(qr).toBeVisible();
  expect(await qr.evaluate(img => img.complete && img.naturalWidth > 0)).toBe(true);
  await expect(page.getByLabel('Link zur Liste')).toHaveValue(/\/#\/l\/[\w-]+$/);
  await expect(page.getByRole('link', { name: 'Per Mail senden' })).toHaveAttribute('href', /^mailto:\?subject=Fahrgemeinschaft&body=/);
  await checkA11y(page, 'list QR code');
  await page.emulateMedia({ media: 'print' });
  await expect(qr).toBeVisible();
  await expect(page.getByRole('button', { name: 'Drucken' })).toBeHidden();
  await page.emulateMedia({ media: 'screen' });
  await page.getByRole('link', { name: 'Zurück zur Liste' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Fahrgemeinschaft' })).toBeVisible();

  await menu(page, 'Listen');
  await page.getByLabel('Status').selectOption({ label: 'alles bestätigt' });
  await expect(page.getByRole('status').filter({ hasText: '1 Treffer' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Probenplan' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Fahrgemeinschaft' })).toBeHidden();
  await checkA11y(page, 'home with status filter');

  // checklist: two people per point, assignment, comment
  await menu(page, 'Neue Checkliste');
  await page.getByLabel('Titel').fill('Aufbau');
  await expect(page.getByRole('heading', { level: 2, name: 'Spalten' })).toHaveCount(0);
  await moreSettings(page);
  await page.getByLabel('Wie viele Personen müssen einen Punkt abhaken?').fill('2');
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Aufbau' })).toBeVisible();
  await expect(page.getByText('Diese Checkliste hat noch keine Punkte.')).toBeVisible();
  for (const title of ['Tische', 'Beamer']) {
    await page.getByRole('button', { name: 'Punkt hinzufügen' }).click();
    const d = page.getByRole('dialog', { name: 'Punkt hinzufügen' });
    await d.getByLabel('Punkt').fill(title);
    if (title === 'Beamer') {
      await d.getByLabel('Fällig am').fill('2030-05-01T10:00');
      await d.getByLabel('Zugewiesen an (Mail-Adressen)').fill('bea@example.com');
      await checkA11y(page, 'item dialog');
    }
    await d.getByRole('button', { name: 'Speichern' }).click();
    await expect(d).toBeHidden();
  }
  const tische = page.getByRole('checkbox', { name: 'Tische' });
  await tische.check();
  await expect(page.getByRole('checkbox', { name: 'Tische' })).toBeFocused();
  await expect(page.getByText('1 von 2 Häkchen · offen')).toBeVisible();
  await expect(page.getByText('0 von 2 erledigt')).toBeVisible();
  // order, change, add and remove only in the edit form, applied with "Save"
  await expect(page.getByRole('button', { name: /^Nach oben/ })).toHaveCount(0);
  await page.getByRole('link', { name: 'Liste bearbeiten' }).click();
  const pointRows = page.locator('ul.pending-dates');
  await expect(pointRows.getByRole('listitem')).toHaveCount(2);
  await pointRows.getByRole('button', { name: /^Nach oben Beamer/ }).click();
  await expect(pointRows.getByRole('button', { name: /^Nach unten Beamer/ })).toBeFocused();
  await page.getByRole('button', { name: 'Punkt hinzufügen' }).click();
  const extra = page.getByRole('dialog', { name: 'Punkt hinzufügen' });
  await extra.getByLabel('Punkt').fill('Kabel');
  await extra.getByRole('button', { name: 'Hinzufügen', exact: true }).click();
  await expect(pointRows.getByRole('listitem')).toHaveCount(3);
  await pointRows.getByRole('button', { name: 'Bearbeiten Kabel' }).click();
  const change = page.getByRole('dialog', { name: '„Kabel“ bearbeiten' });
  await change.getByLabel('Punkt').fill('Verlängerungskabel');
  await change.getByRole('button', { name: 'Übernehmen' }).click();
  await expect(pointRows.getByRole('listitem').last()).toContainText('Verlängerungskabel');
  await pointRows.getByRole('button', { name: 'Löschen Verlängerungskabel' }).click(); // not saved yet: no question
  await pointRows.getByRole('button', { name: /^Löschen Tische/ }).click();
  const ask = page.getByRole('dialog', { name: 'Beim Speichern löschen?' });
  await checkA11y(page, 'edit list points');
  await ask.getByRole('button', { name: 'Abbrechen' }).click();
  await expect(pointRows.getByRole('listitem')).toHaveCount(2);
  // leaving with changes not saved: a question first
  await menu(page, 'Listen');
  const leaveQ = page.getByRole('dialog', { name: 'Änderungen speichern?' });
  await expect(leaveQ.getByRole('button', { name: 'Speichern' })).toBeFocused();
  await checkA11y(page, 'leave question');
  await leaveQ.getByRole('button', { name: 'Weiter bearbeiten' }).click();
  await expect(leaveQ).toBeHidden();
  await expect(pointRows.getByRole('listitem')).toHaveCount(2);
  await menu(page, 'Listen');
  await leaveQ.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Listen' })).toBeVisible(); // saved, then where the person wanted
  await page.getByRole('link', { name: 'Aufbau' }).first().click();
  await expect(page.getByRole('heading', { level: 1, name: 'Aufbau' })).toBeVisible();
  await expect(page.getByRole('listitem').filter({ has: page.getByRole('checkbox') }).first()).toContainText('Beamer');
  await expect(page.getByText('Verlängerungskabel')).toHaveCount(0);
  await page.getByText('Kommentare (0)').first().click();
  await page.getByLabel('Neuer Kommentar zu „Beamer“').fill('Kabel nicht vergessen.');
  await page.getByRole('button', { name: 'Kommentar senden' }).first().click();
  await expect(page.getByText('Kabel nicht vergessen.')).toBeHidden(); // details closed after reload
  await page.getByText('Kommentare (1)').click();
  await expect(page.getByText('Kabel nicht vergessen.')).toBeVisible();
  await checkA11y(page, 'checklist');
  await page.emulateMedia({ colorScheme: 'dark' });
  await checkA11y(page, 'checklist dark');
  await page.emulateMedia({ colorScheme: 'light' });
  await menu(page, 'Listen');
  await expect(page.getByText(/0 von 2 erledigt/)).toBeVisible();
  await expect(page.locator('section.todo')).toHaveCount(0); // open points are on the overview
  // overview: points assigned to me are open for me
  await menu(page, 'Übersicht');
  const todo = page.locator('section.todo');
  await expect(todo.getByRole('heading', { level: 2, name: /Für dich offen/ })).toBeVisible();
  await expect(todo.getByRole('link', { name: 'Aufbau' })).toBeVisible();
  await expect(todo.getByText('1 Punkt für dich offen')).toBeVisible();
  await checkA11y(page, 'home with open points');
  // modern look (glass, gradient) once signed in, also accessible in dark mode
  await expect(page.locator('html')).toHaveClass(/fancy/);
  await page.emulateMedia({ colorScheme: 'dark' });
  await checkA11y(page, 'home dark');
  await page.emulateMedia({ colorScheme: 'light' });
  // new checklist with its first points; others may add points; sorting by name
  await menu(page, 'Neue Checkliste');
  await page.getByLabel('Titel').fill('Einkauf');
  for (const title of ['Brot', 'Äpfel']) {
    await page.getByRole('button', { name: 'Punkt hinzufügen' }).click();
    const d = page.getByRole('dialog', { name: 'Punkt hinzufügen' });
    await d.getByLabel('Punkt').fill(title);
    await d.getByRole('button', { name: 'Hinzufügen', exact: true }).click();
    await expect(d).toBeHidden();
  }
  await moreSettings(page);
  await page.getByLabel('Andere dürfen Punkte hinzufügen').check();
  await checkA11y(page, 'new checklist with points');
  await page.getByRole('button', { name: 'Speichern', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Einkauf' })).toBeVisible();
  const boxes = page.getByRole('listitem').filter({ has: page.getByRole('checkbox') });
  await expect(boxes.first()).toContainText('Brot');
  await page.getByLabel('Sortieren nach').selectOption({ label: 'Name' });
  await expect(boxes.first()).toContainText('Äpfel');
  await expect(page.getByRole('button', { name: /^Nach (oben|unten)/ })).toHaveCount(0);
  await checkA11y(page, 'checklist sorted');
  await page.getByRole('radio', { name: 'Raster' }).check();
  await expect(page.locator('ul.items.grid')).toBeVisible();
  await checkA11y(page, 'checklist grid');
  await page.getByRole('radio', { name: 'Liste' }).check();
  await page.getByLabel('Sortieren nach').selectOption({ label: 'Reihenfolge der Liste' });
  // copy and template: the form of a new list starts filled; nothing is saved before "Speichern"
  await page.getByRole('link', { name: 'Liste kopieren' }).click();
  await expect(page.getByLabel('Titel')).toHaveValue('Einkauf (Kopie)');
  await expect(page.locator('.pending-dates li')).toHaveCount(2);
  await moreSettings(page);
  await expect(page.getByLabel('Andere dürfen Punkte hinzufügen')).toBeChecked();
  await checkA11y(page, 'copy of a list');
  await page.getByLabel(/^Nummerierte Liste/).check();
  await page.getByLabel(/^Feste Reihenfolge/).check();
  await page.getByRole('button', { name: 'Speichern', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Einkauf (Kopie)' })).toBeVisible();
  await expect(boxes).toHaveCount(2);
  // numbered, in the fixed order of the list
  await expect(page.getByRole('checkbox', { name: '1. Brot' })).toBeVisible();
  await expect(page.getByRole('checkbox', { name: '2. Äpfel' })).toBeVisible();
  await expect(page.getByLabel('Sortieren nach')).toHaveCount(0);
  await page.getByRole('button', { name: 'Vorlage daraus machen' }).click();
  const td = page.getByRole('dialog', { name: 'Vorlage daraus machen' });
  await td.getByLabel('Name der Vorlage').fill('Wocheneinkauf');
  await checkA11y(page, 'template dialog');
  await td.getByRole('button', { name: 'Speichern' }).click();
  await expect(td).toBeHidden();
  await expect(page.locator('#live')).toContainText('Vorlage „Wocheneinkauf“ gespeichert.');
  await menu(page, 'Listen');
  const tpls = page.locator('section.templates');
  await expect(tpls.getByRole('heading', { level: 2 })).toHaveText('Meine Vorlagen (1)');
  await checkA11y(page, 'lists with templates');
  await tpls.getByRole('link', { name: /^Neue Liste daraus \(Wocheneinkauf\)$/ }).click();
  await expect(page.getByLabel('Titel')).toHaveValue('Einkauf (Kopie)');
  await expect(page.locator('.pending-dates li')).toHaveCount(2);
  await page.getByRole('link', { name: 'Abbrechen' }).first().click();
  await tpls.getByRole('button', { name: /^Löschen \(Wocheneinkauf\)$/ }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Löschen' }).click();
  await expect(tpls).toHaveCount(0);

  // date finding: propose, answer, fix
  await menu(page, 'Neue Terminfindung');
  await page.getByLabel('Titel').fill('Probe');
  // the first dates right away while creating; a wrong one is removed again
  for (const day of ['2030-05-06T18:00', '2030-05-08T18:00']) {
    await page.getByRole('button', { name: 'Termin hinzufügen' }).click();
    const d = page.getByRole('dialog', { name: 'Termin vorschlagen' });
    await d.getByLabel('Beginn').fill(day);
    await d.getByRole('button', { name: 'Hinzufügen', exact: true }).click();
    await expect(d).toBeHidden();
    await expect(page.getByRole('button', { name: 'Termin hinzufügen' })).toBeFocused();
  }
  await checkA11y(page, 'new date finding with dates');
  await page.locator('.pending-dates li').nth(1).getByRole('button', { name: /^Löschen/ }).click();
  await expect(page.locator('.pending-dates li')).toHaveCount(1);
  await moreSettings(page);
  await expect(page.getByLabel('Andere dürfen Termine vorschlagen')).not.toBeChecked();
  await page.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Probe' })).toBeVisible();
  await expect(page.getByRole('listitem').filter({ has: page.getByRole('heading', { level: 2 }) })).toHaveCount(1);
  for (const day of ['2030-05-07T18:00']) {
    await page.getByRole('button', { name: 'Termin vorschlagen' }).click();
    const d = page.getByRole('dialog', { name: 'Termin vorschlagen' });
    await d.getByLabel('Beginn').fill(day);
    if (day.startsWith('2030-05-07')) {
      await d.getByLabel('Notiz (optional)').fill('Saal 2');
      await checkA11y(page, 'date dialog');
    }
    await d.getByRole('button', { name: 'Speichern' }).click();
    await expect(d).toBeHidden();
  }
  const first = page.getByRole('listitem').filter({ has: page.getByRole('heading', { level: 2 }) }).first();
  await first.getByRole('radio', { name: 'Ja' }).check();
  await expect(first.getByRole('radio', { name: 'Ja' })).toBeFocused();
  await expect(first.getByText('Ja 1 · Vielleicht 0 · Nein 0 · beste Wahl')).toBeVisible();
  await checkA11y(page, 'date finding');
  // table view: people as rows, the own answer with a select; the choice stays
  await page.getByRole('radio', { name: 'Tabelle' }).check();
  const table = page.getByRole('table', { name: 'Antworten je Termin' });
  await expect(table).toBeVisible();
  await checkA11y(page, 'date finding table');
  await table.getByRole('combobox', { name: /Saal 2$/ }).selectOption({ label: 'Vielleicht' });
  await expect(page.locator('#live')).toContainText('Vielleicht gespeichert');
  await page.reload();
  await expect(page.getByRole('table', { name: 'Antworten je Termin' })).toBeVisible();
  await page.getByRole('radio', { name: 'Liste' }).check();
  await expect(page.getByRole('table')).toHaveCount(0);
  await page.getByRole('button', { name: 'Erinnerung senden' }).click();
  const remind = page.getByRole('dialog', { name: 'Erinnerung senden?' });
  await checkA11y(page, 'remind dialog');
  await remind.getByRole('button', { name: 'Erinnerung senden' }).click();
  await expect(remind).toBeHidden();
  await expect(page.locator('#live')).toHaveText('Alle haben schon reagiert, keine Erinnerung nötig.');
  await first.getByRole('button', { name: /^Diesen Termin festlegen/ }).click();
  await page.getByRole('dialog', { name: 'Termin festlegen?' }).getByRole('button', { name: 'Diesen Termin festlegen' }).click();
  await expect(page.getByRole('status').filter({ hasText: 'Der Termin steht fest' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Kalenderdatei herunterladen' })).toBeVisible();
  await expect(page.getByRole('group', { name: 'Deine Antwort' })).toHaveCount(0);
  await checkA11y(page, 'date finding fixed');
  // extra questions: each person answers once; the export offers dates or answers
  await page.getByRole('link', { name: 'Liste bearbeiten' }).click();
  await page.getByRole('button', { name: 'Zusatzfrage hinzufügen' }).click();
  const xq = page.getByRole('group', { name: 'Zusatzfrage 1' });
  await xq.getByLabel('Bezeichnung').fill('Essenswunsch');
  await checkA11y(page, 'date finding with extra question');
  await page.getByRole('button', { name: 'Speichern', exact: true }).first().click();
  await expect(page.getByRole('heading', { level: 2, name: 'Zusatzfragen' })).toBeVisible();
  const xform = page.locator('section.extra-questions form');
  await xform.getByLabel('Essenswunsch').fill('Pizza');
  await xform.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.locator('section.extra-questions').getByRole('cell', { name: 'Pizza' })).toBeVisible();
  await expect(page.locator('section.extra-questions form').getByLabel('Essenswunsch')).toHaveValue('Pizza');
  await checkA11y(page, 'date finding extra answers');
  await page.getByRole('button', { name: 'Als CSV exportieren' }).click();
  const xd = page.getByRole('dialog');
  await expect(xd.getByLabel('Termine mit Antworten')).toBeChecked();
  await expect(xd.getByRole('group', { name: 'Spalten' })).toBeHidden();
  await xd.getByLabel('Antworten auf Zusatzfragen').check();
  await expect(xd.getByRole('group', { name: 'Spalten' })).toBeVisible();
  await checkA11y(page, 'export dialog of a date finding');
  const xdl = page.waitForEvent('download');
  await xd.getByRole('button', { name: 'Herunterladen' }).click();
  const xtext = await (await (await xdl).createReadStream()).toArray().then(c => Buffer.concat(c).toString('utf8'));
  expect(xtext).toContain('Essenswunsch');
  expect(xtext).toContain('Pizza');

  // office hours: one own answer "Buchen", one place per date
  await menu(page, 'Neue Terminfindung');
  await page.getByLabel('Titel').fill('Sprechstunde');
  await page.getByRole('button', { name: 'Termin hinzufügen' }).click();
  const slot = page.getByRole('dialog', { name: 'Termin vorschlagen' });
  await slot.getByLabel('Beginn').fill('2030-06-03T09:00');
  await slot.getByLabel('Plätze (optional)').fill('1');
  await slot.getByRole('button', { name: 'Hinzufügen', exact: true }).click();
  await expect(slot).toBeHidden();
  await moreSettings(page);
  const answers = page.getByRole('list', { name: 'Antwortmöglichkeiten' });
  await answers.getByRole('button', { name: 'Löschen Nein' }).click();
  await expect(page.locator('#live')).toHaveText('Antwort „Nein“ entfernt.');
  await expect(answers.getByRole('button', { name: 'Bearbeiten Vielleicht' })).toBeFocused();
  await answers.getByRole('button', { name: 'Löschen Vielleicht' }).click();
  await expect(answers.getByRole('button', { name: 'Löschen Ja' })).toHaveCount(0); // at least one answer stays
  await answers.getByRole('button', { name: 'Bearbeiten Ja' }).click();
  const ad = page.getByRole('dialog', { name: 'Antwort „Ja“ ändern' });
  await ad.getByLabel('Name der Antwort').fill('Buchen');
  await checkA11y(page, 'answer dialog');
  await ad.getByRole('button', { name: 'Übernehmen' }).click();
  await expect(answers.getByRole('button', { name: 'Bearbeiten Buchen' })).toBeFocused();
  await expect(answers).toContainText('Buchen (zählt als Zusage)');
  await checkA11y(page, 'answer options');
  await page.getByRole('button', { name: 'Speichern', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Sprechstunde' })).toBeVisible();
  // only one answer: a toggle button instead of radio buttons
  const book = page.getByRole('button', { name: 'Buchen', exact: true });
  await book.click();
  await expect(book).toHaveAttribute('aria-pressed', 'true');
  await expect(book).toBeFocused();
  await expect(page.getByText('Buchen 1 · ausgebucht')).toBeVisible();
  await checkA11y(page, 'office hours');
  await book.click();
  await expect(book).toHaveAttribute('aria-pressed', 'false');
  await expect(page.locator('#live')).toContainText('Buchen entfernt');

  // several answers per date, shown first as a table
  await page.evaluate(() => localStorage.removeItem('tt-dates-view'));
  await menu(page, 'Neue Terminfindung');
  await page.getByLabel('Titel').fill('Chorwoche');
  await page.getByRole('button', { name: 'Termin hinzufügen' }).click();
  const week = page.getByRole('dialog', { name: 'Termin vorschlagen' });
  await week.getByLabel('Beginn').fill('2030-07-01T19:00');
  await week.getByRole('button', { name: 'Hinzufügen', exact: true }).click();
  await expect(week).toBeHidden();
  await moreSettings(page);
  await page.getByLabel('Mehrfachauswahl').check();
  await page.getByLabel('Standardansicht').selectOption({ label: 'Tabelle' });
  await page.getByRole('button', { name: 'Speichern', exact: true }).click();
  const multi = page.getByRole('table', { name: 'Antworten je Termin' });
  await expect(multi).toBeVisible();
  await multi.getByRole('checkbox', { name: /^Ja / }).check();
  await expect(page.locator('#live')).toContainText('Ja gespeichert');
  await multi.getByRole('checkbox', { name: /^Vielleicht / }).check();
  await expect(multi.getByRole('checkbox', { name: /^Ja / })).toBeChecked();
  await expect(multi.getByRole('checkbox', { name: /^Vielleicht / })).toBeChecked();
  await checkA11y(page, 'several answers');

  // whole days without time, also several in a row
  await menu(page, 'Neue Terminfindung');
  await page.getByLabel('Titel').fill('Wandertag');
  await page.getByRole('button', { name: 'Termin hinzufügen' }).click();
  const wd = page.getByRole('dialog', { name: 'Termin vorschlagen' });
  await wd.getByLabel('Ganzer Tag (ohne Uhrzeit)').check();
  await wd.getByLabel(/^Tag/).fill('2030-07-11');
  await wd.getByLabel('Letzter Tag (optional)').fill('2030-07-12');
  await checkA11y(page, 'whole day dialog');
  await wd.getByRole('button', { name: 'Hinzufügen', exact: true }).click();
  await expect(page.locator('.pending-dates li')).toContainText(/^\S+ 11\. Juli 2030 bis \S+ 12\. Juli 2030/);
  await page.getByRole('button', { name: 'Speichern', exact: true }).click();
  const hike = page.getByRole('heading', { level: 2, name: /11\. Juli 2030 bis .*12\. Juli 2030/ });
  await expect(hike).toBeVisible();
  await expect(hike).not.toContainText(':');
  await page.getByRole('link', { name: 'Liste bearbeiten' }).click();
  await page.locator('.pending-dates').getByRole('button', { name: /^Bearbeiten/ }).click();
  const wd2 = page.getByRole('dialog', { name: 'Terminvorschlag bearbeiten' });
  await expect(wd2.getByLabel('Ganzer Tag (ohne Uhrzeit)')).toBeChecked();
  await expect(wd2.getByLabel(/^Tag/)).toHaveValue('2030-07-11');
  await wd2.getByLabel('Letzter Tag (optional)').fill('');
  await wd2.getByRole('button', { name: 'Übernehmen' }).click();
  await page.getByRole('button', { name: 'Speichern', exact: true }).click();
  await expect(page.getByRole('heading', { level: 2, name: /^\S+ 11\. Juli 2030$/ })).toBeVisible();

  // simple survey: points with the same answers; the first point while creating
  await menu(page, 'Neue Umfrage (einfach)');
  await page.getByLabel('Titel').fill('Sommerfest');
  await page.getByRole('button', { name: 'Punkt hinzufügen' }).click();
  const pd = page.getByRole('dialog', { name: 'Punkt hinzufügen' });
  await pd.getByRole('textbox', { name: 'Punkt', exact: true }).fill('Grillen');
  await checkA11y(page, 'survey point dialog');
  await pd.getByRole('button', { name: 'Hinzufügen', exact: true }).click();
  await expect(pd).toBeHidden();
  await moreSettings(page);
  await page.getByLabel('Geheim (niemand sieht Namen, auch die Verwaltung nicht)').check();
  await page.getByRole('button', { name: 'Speichern', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Sommerfest' })).toBeVisible();
  await expect(page.getByText(/^Geheim: Niemand sieht/)).toBeVisible();
  await expect(page.getByRole('textbox', { name: /^Neuer Kommentar/ })).toHaveCount(0);
  await checkA11y(page, 'secret survey');
  const grill = page.getByRole('listitem').filter({ has: page.getByRole('heading', { level: 2, name: 'Grillen' }) });
  await grill.getByRole('radio', { name: 'Ja' }).check();
  await expect(grill.getByText('Ja 1 · Vielleicht 0 · Nein 0 · beste Wahl')).toBeVisible();
  await checkA11y(page, 'simple survey');

  // complex survey: each point with its own answers
  await menu(page, 'Neue Umfrage (komplex)');
  await page.getByLabel('Titel').fill('Ausflug');
  await page.getByRole('button', { name: 'Speichern', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Ausflug' })).toBeVisible();
  await page.getByRole('button', { name: 'Frage hinzufügen' }).click();
  const cd = page.getByRole('dialog', { name: 'Frage hinzufügen' });
  await expect(cd.getByLabel('Art', { exact: true })).toHaveValue('choice');
  await cd.getByRole('textbox', { name: 'Frage', exact: true }).fill('Ziel');
  await cd.getByRole('button', { name: 'Löschen Nein' }).click();
  for (const [old, name, counts] of [['Ja', 'Berg', true], ['Vielleicht', 'See', true]]) {
    await cd.getByRole('button', { name: `Bearbeiten ${old}` }).click();
    const ad2 = page.getByRole('dialog', { name: `Antwort „${old}“ ändern` });
    await ad2.getByLabel('Name der Antwort').fill(name);
    if (counts) await ad2.getByLabel('Zählt als Zusage').check();
    await ad2.getByRole('button', { name: 'Übernehmen' }).click();
    await expect(ad2).toBeHidden();
  }
  await expect(cd).toBeVisible(); // the point dialog stays open
  await checkA11y(page, 'complex survey point dialog');
  await cd.getByRole('button', { name: 'Speichern' }).click();
  await expect(cd).toBeHidden();
  const goal = page.getByRole('listitem').filter({ has: page.getByRole('heading', { level: 2, name: 'Ziel' }) });
  await goal.getByRole('radio', { name: 'See' }).check();
  await expect(goal.getByText('Berg 0 · See 1')).toBeVisible();
  // questionnaire: other kinds of questions, saved right away
  await page.getByRole('button', { name: 'Frage hinzufügen' }).click();
  await expect(cd.getByLabel('Art', { exact: true }).locator('option', { hasText: 'Neue Seite' })).toHaveCount(0); // pages only in a questionnaire
  await cd.getByLabel('Art', { exact: true }).selectOption({ label: 'Skala' });
  await expect(cd.getByRole('group', { name: 'Skala' })).toBeVisible();
  await expect(cd.getByRole('heading', { name: 'Antwortmöglichkeiten' })).toBeHidden();
  await cd.getByRole('textbox', { name: 'Frage', exact: true }).fill('Wie schön?');
  await cd.getByLabel('Beschriftung des niedrigsten Werts').fill('gar nicht');
  await cd.getByLabel('Beschriftung des höchsten Werts').fill('sehr');
  await cd.getByLabel('Pflichtfrage').check();
  await checkA11y(page, 'question dialog scale');
  await cd.getByRole('button', { name: 'Speichern' }).click();
  await expect(cd).toBeHidden();
  await page.getByRole('button', { name: 'Frage hinzufügen' }).click();
  await cd.getByLabel('Art', { exact: true }).selectOption({ label: 'Text (lang)' });
  await cd.getByRole('textbox', { name: 'Frage', exact: true }).fill('Anmerkungen');
  await cd.getByRole('button', { name: 'Speichern' }).click();
  await expect(cd).toBeHidden();
  const nice = page.getByRole('listitem').filter({ has: page.getByRole('heading', { level: 2, name: /Wie schön\?/ }) });
  await expect(nice.getByRole('heading', { level: 2 })).toHaveText('Wie schön? * (Pflichtfrage)');
  await expect(nice.getByText('1 = gar nicht, 5 = sehr')).toBeVisible();
  await nice.getByRole('radio', { name: '4' }).check();
  await expect(page.locator('#live')).toContainText('Antwort zu „Wie schön?“ gespeichert.');
  const notes = page.getByRole('textbox', { name: 'Deine Antwort' });
  await notes.fill('Gerne wieder!');
  await notes.blur();
  await expect(page.locator('#live')).toContainText('Antwort zu „Anmerkungen“ gespeichert.');
  await page.reload();
  await expect(page.getByRole('textbox', { name: 'Deine Antwort' })).toHaveValue('Gerne wieder!');
  await expect(nice.getByText('1 Antwort · Durchschnitt 4,0 · 1: 0 · 2: 0 · 3: 0 · 4: 1 · 5: 0')).toBeVisible();
  await checkA11y(page, 'complex survey');
  // chart view: bars with the numbers as text; the most given answer is named
  await page.getByRole('radio', { name: 'Diagramm' }).check();
  const chart = page.getByRole('region', { name: 'Ergebnis' });
  await expect(chart.getByText('Berg 0, See 1. am häufigsten: See')).toBeAttached();
  await expect(chart.locator('.ball')).toHaveCount(1);
  await checkA11y(page, 'survey chart');
  await page.emulateMedia({ colorScheme: 'dark' });
  await checkA11y(page, 'survey chart dark');
  await page.emulateMedia({ colorScheme: 'light' });
  await page.getByRole('radio', { name: 'Liste' }).check();

  // slider in the complex survey: "take this value" saves the starting value
  await page.getByRole('button', { name: 'Frage hinzufügen' }).click();
  await cd.getByLabel('Art', { exact: true }).selectOption({ label: 'Schieberegler' });
  await cd.getByRole('textbox', { name: 'Frage', exact: true }).fill('Lust');
  await checkA11y(page, 'question dialog slider');
  await cd.getByRole('button', { name: 'Speichern' }).click();
  await expect(cd).toBeHidden();
  const lust = page.getByRole('listitem').filter({ has: page.getByRole('heading', { level: 2, name: 'Lust' }) });
  await expect(lust.getByText('Noch nicht beantwortet.')).toBeVisible();
  await lust.getByRole('button', { name: /^Diesen Wert übernehmen/ }).click();
  await expect(page.locator('#live')).toContainText('Antwort zu „Lust“ gespeichert.');
  await expect(lust.getByText('Gespeichert: 50')).toBeVisible();
  await checkA11y(page, 'complex survey slider');

  // questionnaire: page breaks without title, filled page by page; auto-advance only after a click
  await menu(page, 'Neuer Fragebogen');
  await page.getByLabel('Titel').fill('Feedback');
  const qs = [['Ja/Nein', 'Wieder dabei?'], ['Neue Seite (Seitenumbruch)'], ['Skala', 'Wie schön?'], ['Schieberegler', 'Zufriedenheit'], ['Neue Seite (Seitenumbruch)'], ['Text (kurz)', 'Wohnort']];
  for (const [kind, q] of qs) {
    await page.getByRole('button', { name: 'Frage hinzufügen' }).click();
    const qd = page.getByRole('dialog', { name: 'Frage hinzufügen' });
    await qd.getByLabel('Art', { exact: true }).selectOption({ label: kind });
    if (!q) {
      await expect(qd.getByRole('textbox', { name: 'Frage', exact: true })).toBeHidden();
      await expect(qd.getByText(/^Beim Ausfüllen beginnt hier eine neue Seite/)).toBeVisible();
      await checkA11y(page, 'question dialog page break');
    } else await qd.getByRole('textbox', { name: 'Frage', exact: true }).fill(q);
    if (kind === 'Schieberegler') {
      await qd.getByRole('group', { name: 'Schieberegler' }).getByLabel('Bis', { exact: true }).fill('10');
      await qd.getByLabel('Beschriftung am Ende').fill('sehr');
    }
    if (q === 'Wohnort') await qd.getByLabel('Pflichtfrage').check();
    await qd.getByRole('button', { name: 'Hinzufügen', exact: true }).click();
    await expect(qd).toBeHidden();
  }
  await expect(page.locator('.pending-dates li')).toHaveCount(6);
  await moreSettings(page);
  await page.getByLabel('Dankestext am Ende').fill('Danke, bis zum Ausflug!');
  await page.getByRole('button', { name: 'Speichern', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Feedback' })).toBeVisible();
  await expect(page.getByText('Neue Seite')).toHaveCount(0); // page breaks only while filling in
  await page.getByRole('link', { name: 'Fragebogen ausfüllen' }).click();
  await expect(page.getByText('Seite 1 von 3')).toBeVisible();
  await expect(page.locator('#live')).toContainText('Seite 1 von 3');
  await checkA11y(page, 'questionnaire page');
  await page.getByRole('radio', { name: 'Ja' }).click(); // a click goes on by itself
  await expect(page.getByText('Seite 2 von 3')).toBeVisible();
  const scale = page.getByRole('radio', { name: '4' });
  await scale.focus();
  await page.keyboard.press('Space'); // the keyboard never goes on by itself
  await expect(page.locator('#live')).toContainText('Antwort zu „Wie schön?“ gespeichert.');
  const happy = page.getByRole('slider', { name: /^Zufriedenheit/ });
  await expect(page.getByText('Noch nicht beantwortet.')).toBeVisible();
  await happy.focus();
  await page.keyboard.press('ArrowRight');
  await expect(happy).toHaveAttribute('aria-valuetext', '6');
  await expect(page.locator('#live')).toContainText('Antwort zu „Zufriedenheit“ gespeichert.');
  await expect(page.getByText('Gespeichert: 6')).toBeVisible();
  await checkA11y(page, 'questionnaire slider');
  await page.getByRole('button', { name: 'Weiter' }).click();
  await expect(page.getByText('Seite 3 von 3')).toBeVisible();
  await page.getByRole('button', { name: 'Zurück' }).click();
  await expect(page.getByRole('slider', { name: /^Zufriedenheit/ })).toHaveValue('6');
  await page.getByRole('button', { name: 'Weiter' }).click();
  await page.getByRole('button', { name: 'Fertig' }).click();
  const missing = page.getByRole('alert').filter({ hasText: 'Bitte noch beantworten:' });
  await expect(missing).toBeFocused();
  await checkA11y(page, 'questionnaire required');
  await missing.getByRole('link', { name: 'Wohnort' }).click();
  const where = page.getByRole('textbox', { name: /^Wohnort/ });
  await expect(where).toBeFocused();
  await where.fill('Wien');
  await page.getByRole('button', { name: 'Fertig' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Danke!' })).toBeVisible();
  await expect(page.getByText('Danke, bis zum Ausflug!')).toBeVisible();
  await checkA11y(page, 'questionnaire thanks');
  await page.getByRole('link', { name: 'Antworten und Ergebnisse ansehen' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Feedback' })).toBeVisible();

  await menu(page, 'Listen');
  await menu(page, 'Neue Abstimmung');
  await page.getByLabel('Titel').fill('Ausflugsziel');
  // the first answer option right away while creating
  await page.getByRole('button', { name: 'Antwort hinzufügen' }).click();
  const first1 = page.getByRole('dialog', { name: 'Antwort hinzufügen' });
  await first1.getByLabel('Antwort').fill('Berg');
  await first1.getByRole('button', { name: 'Hinzufügen', exact: true }).click();
  await expect(first1).toBeHidden();
  await expect(page.locator('.pending-dates li')).toHaveCount(1);
  await moreSettings(page);
  await page.getByLabel('Anonym (Namen sehen nur die Verwaltenden)').check();
  await expect(page.getByLabel('Andere dürfen Antworten hinzufügen')).not.toBeChecked();
  await page.getByRole('button', { name: 'Speichern', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Ausflugsziel' })).toBeVisible();
  for (const answer of ['See']) {
    await page.getByRole('button', { name: 'Antwort hinzufügen' }).click();
    const d = page.getByRole('dialog', { name: 'Antwort hinzufügen' });
    await d.getByLabel('Antwort').fill(answer);
    if (answer === 'See') await checkA11y(page, 'poll dialog');
    await d.getByRole('button', { name: 'Speichern' }).click();
    await expect(d).toBeHidden();
  }
  await expect(page.getByText(/^Anonym: Nur die Verwaltenden/)).toBeVisible();
  const vote = page.getByRole('group', { name: 'Deine Stimme' });
  await vote.getByRole('radio', { name: 'Berg' }).check();
  await expect(vote.getByRole('radio', { name: 'Berg' })).toBeFocused();
  await vote.getByRole('radio', { name: 'See' }).check();
  await expect(vote.getByRole('radio', { name: 'See' })).toBeChecked();
  // the new count is there: the page has been drawn again after the second vote
  await expect(vote.getByRole('listitem').filter({ hasText: 'See' })).toContainText('deine Stimme');
  await expect(page.getByText('1 Person hat abgestimmt.')).toBeVisible();
  await expect(page.getByText('1 Stimme (100 %) · meiste Stimmen · deine Stimme')).toBeVisible();
  await expect(page.getByText(/^0 Stimmen \(0 %\)$/)).toBeVisible();
  await checkA11y(page, 'poll');
  await page.getByRole('radio', { name: 'Diagramm' }).check();
  await expect(page.getByRole('region', { name: 'Ergebnis' }).getByText(/^See · 1 Stimme \(100 %\)/)).toBeVisible();
  await checkA11y(page, 'poll chart');
  await page.getByRole('radio', { name: 'Liste' }).check();
  await vote.getByRole('radio', { name: 'Keine Stimme' }).check();
  await expect(page.getByText('0 Personen haben abgestimmt.')).toBeVisible();
  // ranking: places per answer in one form
  await menu(page, 'Neue Abstimmung');
  await page.getByLabel('Titel').fill('Reihenfolge');
  for (const answer of ['Rot', 'Blau', 'Gelb']) {
    await page.getByRole('button', { name: 'Antwort hinzufügen' }).click();
    const d = page.getByRole('dialog', { name: 'Antwort hinzufügen' });
    await d.getByLabel('Antwort').fill(answer);
    await d.getByRole('button', { name: 'Hinzufügen', exact: true }).click();
    await expect(d).toBeHidden();
  }
  await moreSettings(page);
  await page.getByLabel('Art der Abstimmung').selectOption({ label: 'Rangfolge' });
  await page.getByRole('button', { name: 'Speichern', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Reihenfolge' })).toBeVisible();
  const ranking = page.locator('form.ballot');
  await expect(ranking.getByRole('heading', { name: 'Deine Rangfolge' })).toBeVisible();
  await ranking.getByLabel('Rot').selectOption({ label: 'Platz 2' });
  await ranking.getByLabel('Blau').selectOption({ label: 'Platz 2' });
  await ranking.getByRole('button', { name: 'Stimme abgeben' }).click();
  await expect(ranking.getByLabel('Blau')).toBeFocused();
  await expect(ranking.getByText('Jeder Platz darf nur einmal vorkommen, ohne Lücke ab Platz 1.')).toBeVisible();
  await ranking.getByLabel('Blau').selectOption({ label: 'Platz 1' });
  await ranking.getByRole('button', { name: 'Stimme abgeben' }).click();
  await expect(page.getByText('1 Person hat abgestimmt.')).toBeVisible();
  await expect(page.getByText('3 Rangpunkte von 1 Person · meiste Stimmen · dein Platz: 1')).toBeVisible();
  await expect(page.getByText('2 Rangpunkte von 1 Person · dein Platz: 2')).toBeVisible();
  await expect(page.locator('form.ballot').getByLabel('Blau')).toHaveValue('1');
  await checkA11y(page, 'ranking poll');

  // distributing points: live count of what is left
  await menu(page, 'Neue Abstimmung');
  await page.getByLabel('Titel').fill('Budget');
  for (const answer of ['Bücher', 'Spiele']) {
    await page.getByRole('button', { name: 'Antwort hinzufügen' }).click();
    const d = page.getByRole('dialog', { name: 'Antwort hinzufügen' });
    await d.getByLabel('Antwort').fill(answer);
    await d.getByRole('button', { name: 'Hinzufügen', exact: true }).click();
    await expect(d).toBeHidden();
  }
  await moreSettings(page);
  await page.getByLabel('Art der Abstimmung').selectOption({ label: 'Punkte verteilen' });
  await page.getByLabel(/^Punkte pro Person/).fill('5');
  await page.getByRole('button', { name: 'Speichern', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Budget' })).toBeVisible();
  const points = page.locator('form.ballot');
  await expect(points.getByText('Noch 5 von 5 Punkten übrig.')).toBeVisible();
  await points.getByLabel('Bücher').fill('4');
  await points.getByLabel('Spiele').fill('3');
  await expect(points.getByText('2 Punkte zu viel, höchstens 5.')).toBeVisible();
  await points.getByRole('button', { name: 'Stimme abgeben' }).click();
  await expect(points.getByText('Bitte verteile höchstens die vorgegebenen Punkte, jede Antwort 0 oder mehr.')).toBeVisible();
  await points.getByLabel('Spiele').fill('1');
  await points.getByRole('button', { name: 'Stimme abgeben' }).click();
  await expect(page.getByText('4 Punkte von 1 Person · meiste Stimmen · deine Punkte: 4')).toBeVisible();
  await checkA11y(page, 'points poll');
  await page.locator('form.ballot').getByRole('button', { name: 'Stimme zurücknehmen' }).click();
  await expect(page.getByText('0 Personen haben abgestimmt.')).toBeVisible();
});

