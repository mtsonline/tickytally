import { test, expect } from '@playwright/test';
import { loginByMail, loginLink, checkA11y } from './helpers.js';

test.describe.configure({ mode: 'serial' });

test('login view is accessible, also in dark mode and English', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1, name: 'Anmelden' })).toBeVisible();
  await checkA11y(page, 'login');
  await page.emulateMedia({ colorScheme: 'dark' });
  await checkA11y(page, 'login dark');
  await page.evaluate(() => localStorage.setItem('tt-lang', 'en'));
  await page.reload();
  await expect(page.getByRole('heading', { level: 1, name: 'Log in' })).toBeVisible();
  await checkA11y(page, 'login en');
});

test('a login link works once and only after the click on the page', async ({ page }) => {
  const t0 = Date.now();
  await page.goto('/');
  await page.getByLabel('E-Mail-Adresse').fill('admin@example.com');
  await page.getByRole('button', { name: 'Anmelde-Link senden' }).click();
  const token = await loginLink('admin@example.com', t0);
  await page.goto('/#/login/' + token);
  await checkA11y(page, 'confirm login');
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Listen' })).toBeVisible();
  await page.getByRole('button', { name: 'Abmelden' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Anmelden' })).toBeVisible();
  await page.goto('/#/login/' + token);
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText('abgelaufen oder wurde schon verwendet');
});

test('passkey: add, log out, log in with it', async ({ page }) => {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('WebAuthn.enable');
  await cdp.send('WebAuthn.addVirtualAuthenticator', { options: { protocol: 'ctap2', transport: 'internal', hasResidentKey: true, hasUserVerification: true, isUserVerified: true } });
  await loginByMail(page, 'admin@example.com');
  await page.getByRole('link', { name: 'Profil' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Profil' })).toBeVisible();
  await checkA11y(page, 'profile');
  await page.getByLabel('Name für den Passkey').fill('Testgerät');
  await page.getByRole('button', { name: 'Passkey anlegen' }).click();
  await expect(page.getByText(/^Testgerät – angelegt am/)).toBeVisible();
  await page.getByRole('button', { name: 'Abmelden' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Anmelden' })).toBeVisible();
  await page.getByRole('button', { name: 'Mit Passkey anmelden' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Listen' })).toBeVisible();
});

test('admin creates a group and a user', async ({ page }) => {
  await loginByMail(page, 'admin@example.com');
  await page.getByRole('link', { name: 'Verwaltung' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Verwaltung' })).toBeVisible();
  await checkA11y(page, 'admin');
  await page.getByRole('button', { name: 'Gruppe anlegen' }).click();
  const dlg = page.getByRole('dialog');
  await dlg.getByLabel('Name der Gruppe').fill('Chor');
  await checkA11y(page, 'group dialog');
  await dlg.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('row', { name: /Chor/ })).toBeVisible();
  await page.getByRole('button', { name: 'Benutzer anlegen' }).click();
  await dlg.getByLabel('E-Mail-Adresse').fill('bea@example.com');
  await dlg.getByLabel('Name', { exact: true }).fill('Bea');
  await dlg.getByLabel('Chor').check();
  await dlg.getByRole('button', { name: 'Speichern' }).click();
  await expect(page.getByRole('row', { name: /bea@example.com/ })).toBeVisible();
});

test('create a sign-up list, sign up, edit, export', async ({ page }) => {
  await loginByMail(page, 'admin@example.com');
  await checkA11y(page, 'home');
  await page.getByRole('link', { name: 'Neue Anmeldeliste' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Neue Anmeldeliste' })).toBeVisible();
  await page.getByLabel('Titel').fill('Sommerfest');
  await page.getByLabel('Beschreibung').fill('Wer bringt was mit?');
  await page.getByRole('button', { name: 'Spalte hinzufügen' }).click();
  const col2 = page.getByRole('group', { name: 'Spalte 2' });
  await col2.getByLabel('Bezeichnung').fill('Mitbringsel');
  await col2.getByLabel('Art').selectOption('select');
  await col2.getByLabel('Auswahlmöglichkeiten').fill('Kuchen\nSalat\nGetränke');
  await col2.getByLabel('Pflichtfeld').check();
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
});

test('guest signs up on a public list without account', async ({ page, browser }) => {
  await loginByMail(page, 'admin@example.com');
  await page.getByRole('link', { name: 'Sommerfest' }).click();
  const url = page.url();
  const guest = await (await browser.newContext({ locale: 'de-AT' })).newPage();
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
});

test('small screens: no horizontal scrolling (WCAG 1.4.10 reflow)', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 });
  await loginByMail(page, 'bea@example.com'); // per address only 5 links per hour (also in tests)
  for (const name of ['Sommerfest', 'Neue Anmeldeliste', 'Profil', 'Listen']) {
    await page.getByRole('link', { name }).first().click();
    await expect(page.getByRole('heading', { level: 1 })).toBeFocused();
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
    expect(overflow, `horizontal scrolling on ${name}`).toBe(false);
  }
});
