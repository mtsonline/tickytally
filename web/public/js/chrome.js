// Everything around the page: name and logo, menu, app view, installing, connection, updates.
import { APP_VERSION, state, main } from './state.js?v=0.11.7';
import { h, announce, dialog, uid } from './dom.js?v=0.11.7';
import { get, post } from './api.js?v=0.11.7';
import { t, tx, loadLang, lang, setZone } from './i18n.js?v=0.11.7';
import { setTitle, markCurrent, route, update, hasUnsavedInput, applyUpdate } from './page.js?v=0.11.7';
import { creatableTypes, newLabel } from './lists.js?v=0.11.7';

/** Shows the name, logo and browser colour set by admins. */
export function applyBrand() {
  setTitle();
  const b = state.site.brand || {};
  for (const el of document.querySelectorAll('.brand-name')) el.textContent = state.site.brand_name;
  for (const el of document.querySelectorAll('.brand-logo')) el.src = b.logo ? `logo.png?v=${b.logo}` : `icons/icon.svg?v=${APP_VERSION}`;
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', state.site.theme_color);
}

/** Loads name, look and login buttons again after an admin changed them. They are saved: when this fails, they show with the next start. */
export async function reloadSite() {
  try { state.site = await get('/site'); } catch { return; }
  applyBrand();
  const css = document.getElementById('theme-css');
  css.href = `theme.css?t=${Date.now()}`;
}

export async function refreshMe() {
  const r = await get('/me');
  state.me = r.user;
  setZone(state.me?.time_zone);
  state.perms = r.perms || [];
  state.admin = !!r.admin;
  state.canSuggest = !!r.can_suggest;
  if (state.me && state.me.lang !== lang) {
    localStorage.setItem('tt-lang', state.me.lang);
    await loadLang(state.me.lang);
  }
  renderChrome();
}

export function renderChrome() {
  document.querySelector('.skip-link').textContent = t('skip');
  const nav = document.getElementById('nav');
  const links = state.me ? [['#/', t('nav.overview')], ['#/lists', t('nav.lists')]] : [['#/', t('nav.lists')]];
  let newBox = null;
  if (state.me && state.me.kind !== 'guest') {
    // "New list" opens the types this person may create, in alphabetical order
    const types = creatableTypes();
    if (types.length) {
      const sub = h('ul', { class: 'subnav', id: 'nav-new' }, types.map(lt => h('li', {}, h('a', { href: `#/new/${lt.id}`, 'aria-label': newLabel(lt) }, tx(lt.label)))));
      const btn = h('button', { type: 'button', class: 'linklike disclosure', 'aria-expanded': 'false', 'aria-controls': 'nav-new', onclick: () => {
        const open = btn.getAttribute('aria-expanded') !== 'true';
        btn.setAttribute('aria-expanded', String(open)); sub.hidden = !open;
      } }, t('nav.new_list'));
      sub.hidden = true;
      newBox = h('li', {}, btn, sub);
    }
    links.push(['#/profile', t('nav.profile')]);
    links.push(['#/groups', t('nav.groups')]);
    if (state.admin) links.push(['#/admin', t('nav.admin')]);
    else if (state.perms.includes('core.audit.read')) links.push(['#/audit', t('nav.audit')]);
  }
  if (state.me && state.me.kind === 'guest') links.push(['#/groups', t('nav.groups')]);
  links.push(['#/help', t('nav.help')]);
  links.push(['#/about', t('nav.about')]);
  const tabs = state.me ? ['#/', '#/lists', '#/groups', '#/profile'].filter(x => links.some(([href]) => href === x)) : [];
  // in the app view the four areas are in the bar at the bottom; the menu keeps the rest
  const ul = h('ul', {}, links.map(([href, text]) => h('li', { class: tabs.includes(href) ? 'tab-dup' : null }, h('a', { href }, text))));
  if (newBox) ul.children[1].after(newBox); // after "Lists"
  if (install.prompt) ul.append(h('li', {}, h('button', { class: 'linklike', onclick: installApp }, t('install.button'))));
  else if (install.ios) ul.append(h('li', {}, h('p', { class: 'help install-hint' }, t('install.ios'))));
  if (state.me) ul.append(h('li', {}, h('button', { class: 'linklike', onclick: logout }, t('nav.logout'))));
  nav.setAttribute('aria-label', t('nav.label'));
  nav.replaceChildren(ul);
  const bar = document.getElementById('tabbar');
  bar.setAttribute('aria-label', t('tabbar.label'));
  bar.replaceChildren(h('ul', {}, tabs.map(href => h('li', {}, h('a', { href }, h('span', { class: 'tab-icon', 'aria-hidden': 'true' }, TAB_ICONS[href]),
    h('span', {}, links.find(([x]) => x === href)[1]))))));
  applyView();
  document.getElementById('menu-label').textContent = t('nav.menu');
  document.getElementById('menu-close').setAttribute('aria-label', t('nav.close'));
  markCurrent();
}

// Menu: a modal side drawer (focus stays inside, Escape closes, focus returns to the button).
export function setupMenu() {
  const dlg = document.getElementById('menu');
  const btn = document.getElementById('menu-btn');
  const open = () => {
    if (dlg.open) return;
    dlg.showModal(); btn.setAttribute('aria-expanded', 'true');
    (dlg.querySelector('#nav [aria-current]') || dlg.querySelector('#nav a, #nav button'))?.focus();
  };
  const close = () => { if (dlg.open) dlg.close(); };
  dlg.addEventListener('close', () => { btn.setAttribute('aria-expanded', 'false'); if (!dlg.dataset.nav) btn.focus(); delete dlg.dataset.nav; });
  btn.addEventListener('click', open);
  document.getElementById('menu-close').addEventListener('click', close);
  dlg.addEventListener('click', (ev) => { if (ev.target === dlg) close(); }); // click on the backdrop
  dlg.addEventListener('click', (ev) => {
    const el = ev.target.closest('#nav a, #nav button:not([aria-controls])'); // "New list" only opens its types
    if (!el) return;
    // a new page gets the focus itself; for the current page the focus goes back to the menu button
    if (!(el.tagName === 'A' && el.getAttribute('href') === (location.hash || '#/'))) dlg.dataset.nav = '1';
    close();
  });
  document.addEventListener('keydown', (ev) => {
    if ((ev.ctrlKey || ev.metaKey) && !ev.altKey && !ev.shiftKey && ev.key.toLowerCase() === 'm') { ev.preventDefault(); dlg.open ? close() : open(); }
  });
}

// The app view: a bar with the main areas at the bottom and, in forms, "Cancel" and "Save" at the top.
// Per device: automatic (installed app or phone), always app, always web.
export const VIEW_KEY = 'tt-view';

const TAB_ICONS = { '#/': '⌂', '#/lists': '☰', '#/groups': '👥', '#/profile': '👤' };
export const viewSetting = () => { try { return localStorage.getItem(VIEW_KEY) || 'auto'; } catch { return 'auto'; } };
const standaloneMQ = matchMedia('(display-mode: standalone)');
const phone = matchMedia('(pointer: coarse) and (max-width: 48rem)');

export function appView() {
  const v = viewSetting();
  return !!state.me && (v === 'app' || (v === 'auto' && (standalone() || phone.matches)));
}

export function applyView() {
  const on = appView();
  document.documentElement.classList.toggle('appview', on);
  document.getElementById('tabbar').hidden = !on;
}

[standaloneMQ, phone].forEach(m => m.addEventListener('change', () => { applyView(); }));

/** In the app view: a bar above a form with "Cancel" (link) and "Save" (submits the form). */
export function formBar(form, cancelHref) {
  if (!appView()) return null;
  form.id ||= uid('form');
  return h('div', { class: 'formbar' }, h('a', { class: 'btn', href: cancelHref }, t('cancel')),
    h('button', { class: 'btn primary', type: 'submit', form: form.id }, t('save')));
}

async function logout() {
  const r = await post('/auth/logout');
  // single logout: on to the provider, which sends the browser back to the start page
  if (r?.redirect && /^https?:\/\//.test(r.redirect)) { location.assign(r.redirect); return; }
  await refreshMe();
  announce(t('logged_out'));
  if (location.hash && location.hash !== '#/') location.hash = '#/'; else route();
}

// Install as an app: Chrome/Edge/Android offer a prompt, iPhone/iPad need "Add to Home Screen".
export const standalone = () => matchMedia('(display-mode: standalone)').matches || navigator.standalone === true;

const install = { prompt: null, ios: /iPad|iPhone|iPod/.test(navigator.userAgent) && !standalone() };
window.addEventListener('beforeinstallprompt', (ev) => { ev.preventDefault(); install.prompt = ev; renderChrome(); });
window.addEventListener('appinstalled', () => { install.prompt = null; renderChrome(); announce(t('install.done')); });

async function installApp() {
  const ev = install.prompt;
  if (!ev) return;
  install.prompt = null;
  document.getElementById('menu').close();
  await ev.prompt();
  renderChrome();
}

// Connection state for everyone, also screen reader users (WCAG 4.1.3).
export function setupOnline() {
  const bar = document.getElementById('offline');
  const show = () => { bar.hidden = navigator.onLine; bar.textContent = navigator.onLine ? '' : t('offline.text'); };
  window.addEventListener('online', () => { show(); announce(t('offline.back')); });
  window.addEventListener('offline', show);
  show();
}

/** After an update: a dialog with heading says which version now runs; the focus is on "OK".
 * Also when the new version came with a reload by hand (F5) or in a new tab: the device keeps
 * the last version it showed. The first start on a device shows nothing. */
function showUpdated() {
  const reloaded = sessionStorage.getItem('tt-updated') === '1';
  sessionStorage.removeItem('tt-updated');
  let seen = null;
  try { seen = localStorage.getItem('tt-version'); localStorage.setItem('tt-version', String(APP_VERSION)); } catch { /* storage off */ }
  if (!reloaded && (seen === null || seen === String(APP_VERSION))) return;
  const dlg = dialog(t('update.done_title'), [h('p', {}, t('update.done', { version: APP_VERSION }))],
    [h('button', { class: 'btn primary', onclick: () => dlg.close() }, t('update.ok'))]);
  dlg.addEventListener('close', () => setTimeout(() => main().focus()));
}

/** A new version while something is typed or a dialog is open: ask, nothing gets lost. */
function offerUpdate() {
  const dlg = dialog(t('update.ready_title'), [h('p', {}, t('update.ready'))], [
    h('button', { class: 'btn primary', onclick: () => dlg.close() }, t('update.later')),
    h('button', { class: 'btn', onclick: () => { dlg.close(); applyUpdate(); } }, t('update.reload'))]);
}

export function registerSW() {
  showUpdated();
  document.addEventListener('input', (ev) => { if (!ev.target.closest?.('#menu')) update.dirty = true; });
  if (!('serviceWorker' in navigator)) return;
  // a tapped notification while the app is open: show its page (own addresses only)
  navigator.serviceWorker.addEventListener('message', (ev) => {
    if (ev.data?.type !== 'open') return;
    let u;
    try { u = new URL(ev.data.url, location.href); } catch { return; }
    if (u.origin !== location.origin) return;
    const hash = u.hash || '#/';
    if (location.hash === hash) route(); else location.hash = hash;
  });
  const hadController = !!navigator.serviceWorker.controller;
  navigator.serviceWorker.addEventListener('controllerchange', () => {
    if (!hadController || update.pending) return; // the first install is no update
    update.pending = true;
    if (!hasUnsavedInput()) return applyUpdate();
    offerUpdate();
  });
  navigator.serviceWorker.register('sw.js').then(reg => {
    setInterval(() => reg.update().catch(() => {}), 60 * 60 * 1000);
    document.addEventListener('visibilitychange', () => { if (!document.hidden) reg.update().catch(() => {}); });
  }).catch(() => {});
}
