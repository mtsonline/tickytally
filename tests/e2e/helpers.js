import { readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import AxeBuilder from '@axe-core/playwright';
import { expect } from '@playwright/test';

const MAILDIR = process.env.TT_E2E_MAILDIR || '/tmp/tt-e2e-mail';

/** Waits for the newest login link mailed to an address (the outbox sends in the background). */
export const loginLink = (email, after = 0) => mailLink(email, after, /#\/login\/([\w-]+)/);

/** Waits for the newest mail to an address with a link matching re and returns its first group. */
export async function mailLink(email, after, re) {
  for (let i = 0; i < 100; i++) {
    let files = [];
    try { files = readdirSync(MAILDIR).filter(f => f.endsWith('.eml')).sort(); } catch {}
    for (const f of files.reverse()) {
      if (Number(f.split('-')[0]) / 1e6 < after) continue;
      const raw = readFileSync(join(MAILDIR, f), 'utf8');
      const cut = raw.indexOf('\r\n\r\n');
      const head = raw.slice(0, cut), body = raw.slice(cut + 4);
      if (!head.includes(`To: <${email}>`)) continue;
      const text = body.replace(/=\r\n/g, '').replace(/=([0-9A-F]{2})/g, (_, h) => String.fromCharCode(parseInt(h, 16)));
      const m = text.match(re);
      if (m) return m[1];
    }
    await new Promise(r => setTimeout(r, 200));
  }
  throw new Error(`no link ${re} for ${email}`);
}

/** Logs in by e-mail link through the user interface. */
export async function loginByMail(page, email) {
  const t0 = Date.now();
  await page.goto('/');
  // the passkey offer after a mail-link login is checked in the login test only
  await page.evaluate(() => localStorage.setItem('tt-pk-asked', '1'));
  await page.getByLabel('E-Mail-Adresse').fill(email);
  await page.getByRole('button', { name: 'Anmelde-Link senden' }).click();
  await expect(page.getByRole('status').filter({ hasText: 'Link unterwegs' })).toBeVisible();
  const token = await loginLink(email, t0);
  await page.goto('/#/login/' + token);
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Übersicht' })).toBeVisible();
}

const sessions = {};

/** Logged in as this person: the first time by e-mail link, then with that session again (5 links per hour and address). */
export async function loginAgain(page, email) {
  if (sessions[email]) {
    await page.context().addCookies(sessions[email]);
    await page.goto('/');
    await expect(page.getByRole('heading', { level: 1, name: 'Übersicht' })).toBeVisible();
    return;
  }
  await loginByMail(page, email);
  sessions[email] = await page.context().cookies();
}

/** axe with the WCAG 2.2 A/AA rules; fails on any violation. */
export async function checkA11y(page, what) {
  // from the top: in the middle of a page, whatever is just half under the sticky bar would count as too small a target
  await page.evaluate(() => scrollTo(0, 0));
  const r = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa', 'best-practice']).analyze();
  const v = r.violations.map(x => `${x.id}: ${x.nodes.map(n => n.target.join(' ')).join(', ')}`);
  expect(v, `axe violations in ${what}`).toEqual([]);
  // every visible checkbox or radio button stays on the same line as its text
  const off = await page.evaluate(() => [...document.querySelectorAll('input[type=checkbox], input[type=radio]')].filter(i => i.offsetParent).flatMap(i => {
    const l = i.labels?.[0];
    if (!l || !l.offsetParent) return [];
    const a = i.getBoundingClientRect(), b = l.getBoundingClientRect();
    return b.top < a.bottom && b.bottom > a.top && b.left >= a.right - 1 ? [] : [l.textContent.trim().slice(0, 40)];
  }));
  expect(off, `checkbox text not beside its box in ${what}`).toEqual([]);
}

/** The page and an open dialog do not scroll sideways (WCAG 1.4.10); names what sticks out. Tables may scroll inside. */
export async function noOverflow(page, what) {
  const wide = await page.evaluate(() => [document.documentElement, ...document.querySelectorAll('dialog[open]')].filter(r => r.scrollWidth > r.clientWidth)
    .flatMap(r => { const right = r.getBoundingClientRect().left + r.clientLeft + r.clientWidth;
      return [`${r.localName}: ${r.scrollWidth} > ${r.clientWidth}`, ...[...r.querySelectorAll('*')].filter(e => e.getClientRects().length && !e.closest('.table-wrap') && e.getBoundingClientRect().right > right + 1)
        .slice(0, 15).map(e => `${e.localName}.${e.className} ${e.id} ${e.textContent.trim().slice(0, 40)}`)]; }));
  expect(wide, `horizontal scrolling on ${what}`).toEqual([]);
}

/** Opens the main menu and activates an entry (link or button). */
export async function menu(page, name, role = 'link') {
  await page.getByRole('button', { name: /^(Menü|Menu)$/ }).click();
  const dlg = page.getByRole('dialog', { name: 'Tickytally' });
  const target = dlg.getByRole(role, { name, exact: true });
  // the list types are inside "Neue Liste"
  if (!(await target.isVisible()) && /^(Neue|Neuer|Neues) /.test(name)) await dlg.getByRole('button', { name: 'Neue Liste' }).click();
  await target.click();
  await expect(dlg).toBeHidden();
}

/** Opens the folded "Weitere Einstellungen" of the list form (if not open yet). */
export async function moreSettings(page) {
  const d = page.locator('details.more-settings');
  if (!(await d.evaluate(el => el.open))) await d.locator('summary').click();
}

const uiRequests = [];

/** Records the API requests of a page or browser context for tools/uicoverage. */
export function track(target) {
  target.on('response', res => {
    const u = new URL(res.url());
    if (u.pathname.startsWith('/api/')) uiRequests.push({ method: res.request().method(), path: u.pathname, status: res.status() });
  });
  return target;
}

/** Opens a page in a new browser context whose API requests are recorded. */
export async function newPage(browser) {
  return (await track(await browser.newContext({ locale: 'de-AT' }))).newPage();
}

/** Writes the recorded requests to TT_E2E_UI_REQUESTS (if set). */
export function writeRequests() {
  if (process.env.TT_E2E_UI_REQUESTS) writeFileSync(process.env.TT_E2E_UI_REQUESTS, JSON.stringify(uiRequests));
}

/** Opens an area of the administration from its overview. */
export async function adminArea(page, name) {
  await menu(page, 'Verwaltung');
  await page.locator('main').getByRole('link', { name, exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name, exact: true })).toBeVisible();
}
