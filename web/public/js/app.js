// Tickytally – Oberfläche. Hash-Router, Fokus-Management, Ansichten.
import { h, field, setFieldError, announce, clearAnnouncement, dialog, uid } from './dom.js?v=0.7.2';
import { api, get, post, put, del, ApiError } from './api.js?v=0.7.2';
import { t, tx, loadLang, lang, errText, fmtDate, fmtDay, toDayInput, fromDayInput, setZone, deviceZone, toZoneInput, fromZoneInput } from './i18n.js?v=0.7.2';
import * as passkey from './passkey.js?v=0.7.2';
import * as notify from './notify.js?v=0.7.2';

export const APP_VERSION = '0.7.2';

const state = { me: null, perms: [], admin: false, site: null };
const main = () => document.getElementById('main');

// ------------------------------------------------------------ start

async function start() {
  const pref = (navigator.language || 'de').startsWith('de') ? 'de' : 'en';
  await loadLang(localStorage.getItem('tt-lang') || pref);
  state.site = await get('/site');
  applyBrand();
  await refreshMe();
  setupMenu();
  // window width without the scroll bar, for tables wider than the content (app.css --vw)
  const root = document.documentElement;
  new ResizeObserver(() => root.style.setProperty('--vw', `${root.clientWidth}px`)).observe(root);
  // the skip link jumps to the content without changing the address (the address is the page)
  document.querySelector('.skip-link')?.addEventListener('click', (ev) => { ev.preventDefault(); main().focus(); main().scrollIntoView(); });
  window.addEventListener('hashchange', onHashChange);
  window.addEventListener('beforeunload', (ev) => { if (leave.dirty && leave.form?.isConnected) ev.preventDefault(); });
  document.addEventListener('input', (ev) => { if (leave.form && ev.target.closest?.('form') === leave.form) markDirty(); });
  registerSW();
  await route();
  offerPush(); // people who were already logged in get the one offer too
  // notifications switched on here are renewed by themselves (also when the app comes back)
  const heal = () => { if (state.me) notify.heal(state.me.email).catch(() => {}); };
  heal();
  document.addEventListener('visibilitychange', () => { if (!document.hidden) heal(); });
}

const setTitle = () => { document.title = state.title ? `${state.title} – ${state.site.brand_name}` : state.site.brand_name; };

/** Shows the name, logo and browser colour set by admins. */
function applyBrand() {
  setTitle();
  const b = state.site.brand || {};
  for (const el of document.querySelectorAll('.brand-name')) el.textContent = state.site.brand_name;
  for (const el of document.querySelectorAll('.brand-logo')) el.src = b.logo ? `logo.png?v=${b.logo}` : `icons/icon.svg?v=${APP_VERSION}`;
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', state.site.theme_color);
}

/** Loads the look again after an admin changed it. */
async function reloadBrand() {
  state.site = await get('/site');
  applyBrand();
  const css = document.getElementById('theme-css');
  css.href = `theme.css?t=${Date.now()}`;
}

async function refreshMe() {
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

function renderChrome() {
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
function setupMenu() {
  const dlg = document.getElementById('menu');
  const btn = document.getElementById('menu-btn');
  const open = () => {
    if (dlg.open) return;
    dlg.showModal(); btn.setAttribute('aria-expanded', 'true');
    (dlg.querySelector('#nav [aria-current="page"]') || dlg.querySelector('#nav a, #nav button'))?.focus();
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
const VIEW_KEY = 'tt-view';
const TAB_ICONS = { '#/': '⌂', '#/lists': '☰', '#/groups': '👥', '#/profile': '👤' };
const viewSetting = () => { try { return localStorage.getItem(VIEW_KEY) || 'auto'; } catch { return 'auto'; } };
const standaloneMQ = matchMedia('(display-mode: standalone)');
const phone = matchMedia('(pointer: coarse) and (max-width: 48rem)');
function appView() {
  const v = viewSetting();
  return !!state.me && (v === 'app' || (v === 'auto' && (standalone() || phone.matches)));
}
function applyView() {
  const on = appView();
  document.documentElement.classList.toggle('appview', on);
  document.getElementById('tabbar').hidden = !on;
}
[standaloneMQ, phone].forEach(m => m.addEventListener('change', () => { applyView(); }));

/** In the app view: a bar above a form with "Cancel" (link) and "Save" (submits the form). */
function formBar(form, cancelHref) {
  if (!appView()) return null;
  form.id ||= uid('form');
  return h('div', { class: 'formbar' }, h('a', { class: 'btn', href: cancelHref }, t('cancel')),
    h('button', { class: 'btn primary', type: 'submit', form: form.id }, t('save')));
}

function markCurrent() {
  const cur = location.hash || '#/';
  for (const a of document.querySelectorAll('#nav a, #tabbar a')) {
    if (a.getAttribute('href') === cur) a.setAttribute('aria-current', 'page'); else a.removeAttribute('aria-current');
  }
  // the current page is a new list: its type stays visible in the open "New list"
  const sub = document.getElementById('nav-new');
  if (sub?.querySelector('[aria-current]')) { sub.hidden = false; document.querySelector('[aria-controls="nav-new"]')?.setAttribute('aria-expanded', 'true'); }
}

async function logout() {
  const r = await post('/auth/logout');
  // single logout: on to the provider, which sends the browser back to the start page
  if (r?.redirect && /^https?:\/\//.test(r.redirect)) { location.assign(r.redirect); return; }
  await refreshMe();
  announce(t('logged_out'));
  if (location.hash && location.hash !== '#/') location.hash = '#/'; else route();
}

// ------------------------------------------------------------ router

const routes = [
  [/^#?\/?$/, overview],
  [/^#\/lists$/, home],
  [/^#\/login\/([\w-]+)$/, loginLink],
  [/^#\/new\/([a-z0-9_]+)$/, (type) => editList(null, type)],
  [/^#\/new\/([a-z0-9_]+)\/copy\/([\w-]+)$/, (type, from) => editList(null, type, { copy: from })],
  [/^#\/new\/([a-z0-9_]+)\/template\/(\d+)$/, (type, tpl) => editList(null, type, { template: tpl })],
  [/^#\/l\/([\w-]+)$/, showList],
  [/^#\/l\/([\w-]+)\/edit$/, (id) => editList(id)],
  [/^#\/l\/([\w-]+)\/roles$/, listRoles],
  [/^#\/l\/([\w-]+)\/qr$/, listQR],
  [/^#\/l\/([\w-]+)\/fill(?:\/(\d+))?$/, (id, n) => fillView(id, Number(n || 1))],
  [/^#\/l\/([\w-]+)\/done$/, doneView],
  [/^#\/review\/([\w-]+)$/, reviewView],
  [/^#\/join\/([\w-]+)\/([\w-]+)$/, joinView],
  [/^#\/profile$/, profile],
  [/^#\/groups$/, groupsView],
  [/^#\/help$/, helpView],
  [/^#\/about$/, aboutView],
  [/^#\/admin$/, adminView],
  [/^#\/audit$/, auditView],
];

async function route() {
  if (location.hash === '#main') { history.replaceState(null, '', '#/'); } // old skip-link address
  if (update.pending && !document.querySelector('dialog[open]:not(#menu)')) return applyUpdate(); // a new version waits: load it with the new page
  clearAnnouncement(1500); // old messages go with the page; one from the action that led here stays
  markCurrent();
  const hash = location.hash || '#/';
  for (const [re, fn] of routes) {
    const m = hash.match(re);
    if (m) {
      try { await fn(...m.slice(1)); } catch (e) { showError(e); }
      return;
    }
  }
  page(t('notfound.title'), h('p', {}, t('notfound.text')));
}

// Leaving a form with changes not saved yet: first a question (save, discard or stay). Closing the
// tab or the app gets the browser's own question. A page registers its form with guardForm().
const leave = { form: null, save: null, dirty: false, from: location.hash || '#/', next: null, asking: false };

function guardForm(form, save) {
  Object.assign(leave, { form, save, dirty: false });
}

/** Something in the guarded form (or in its dialogs, which change it) was changed. */
const markDirty = () => { if (leave.form?.isConnected) leave.dirty = true; };

/** After a successful save: go on to where the person wanted to go, else to target. */
function saved(target) {
  leave.dirty = false;
  const to = leave.next || target;
  leave.next = null;
  if (location.hash === to) route(); else location.hash = to;
}

function onHashChange() {
  if (leave.dirty && leave.form?.isConnected) {
    const to = location.hash || '#/';
    history.replaceState(null, '', leave.from); // stay until the person decides
    if (!leave.asking) askLeave(to);
    return;
  }
  leave.from = location.hash || '#/';
  route();
}

function askLeave(to) {
  leave.asking = true;
  const err = errBox();
  const go = () => { leave.dirty = false; location.hash = to; };
  const dlg = dialog(t('leave.title'), [h('p', {}, t('leave.text')), err], [
    h('button', { class: 'btn primary', onclick: async () => {
      dlg.close();
      leave.next = to;
      const ok = await leave.save?.();
      if (!ok) leave.next = null; // the form shows what is missing
    } }, t('leave.save')),
    h('button', { class: 'btn danger', onclick: () => { dlg.close(); go(); } }, t('leave.discard')),
    h('button', { class: 'btn', onclick: () => dlg.close() }, t('leave.stay'))]);
  dlg.addEventListener('close', () => { leave.asking = false; });
}

const groupLabel = (g) => g.private ? `${g.name} (${t('groups.private')})` : g.name;

/** Replaces the main area, sets the title and moves the focus to the heading. */
function page(title, ...content) {
  state.title = title;
  setTitle();
  // the modern look (glass, gradient) for signed-in people; the login page stays as it is
  document.documentElement.classList.toggle('fancy', !!state.me);
  const h1 = h('h1', { tabindex: '-1' }, title);
  update.dirty = false;
  Object.assign(leave, { form: null, save: null, dirty: false, from: location.hash || '#/' });
  main().replaceChildren(h1, ...content.filter(c => c !== null && c !== undefined && c !== false));
  h1.focus();
  // no slide-in of the page: in Chromium, animating <main> right after a modal dialog closed could leave
  // the whole content inert (nothing clickable or focusable) until the next dialog
}

function showError(e) {
  if (e instanceof ApiError && e.status === 401) return loginView();
  const msg = e instanceof ApiError ? errText(e) : t('err.internal');
  if (!(e instanceof ApiError)) console.error(e);
  page(t('error.title'), h('p', { role: 'alert' }, msg));
}

/** Error box in a form (role=alert is read at once). */
function formError(box, e, columns) {
  box.textContent = e ? (e instanceof ApiError ? errText(e, columns) : t('err.internal')) : '';
  box.hidden = !e;
  if (e && !(e instanceof ApiError)) console.error(e);
}

const errBox = () => h('p', { class: 'form-error', role: 'alert', hidden: true });

// ------------------------------------------------------------ login

function loginForm({ list, invite, next } = {}) {
  const email = h('input', { type: 'email', autocomplete: 'email', name: 'email' });
  const err = errBox();
  const done = h('p', { role: 'status', class: 'success' });
  const form = h('form', { class: 'card', novalidate: true, onsubmit: async (ev) => {
    ev.preventDefault();
    setFieldError(email, email.value.trim() && email.checkValidity() ? '' : t('err.email'));
    if (!email.value.trim() || !email.checkValidity()) return email.focus();
    try {
      await post('/auth/link', { email: email.value.trim(), next: next || location.hash.slice(1) || '/', lang, list: list || '', invite: invite || '' });
      formError(err, null);
      done.textContent = t('login.sent');
    } catch (e) { formError(err, e); }
  } },
  h('h2', {}, t('login.mail_heading')),
  field(t('login.email'), email, { required: true, help: t('login.email_help') }),
  err, h('button', { class: 'btn primary', type: 'submit' }, t('login.send')), done);
  const parts = [form];
  const lg = state.site?.login || {};
  // set by an admin, per language; empty = the default text
  const label = (o, key) => (o && (o[lang] || o.de)) || t(key);
  if (lg.oidc && (!list || invite)) {
    parts.unshift(h('div', { class: 'card' }, h('button', { class: 'btn primary', type: 'button', onclick: () => {
      location.assign(`api/v1/auth/oidc/start?next=${encodeURIComponent(next || location.hash.slice(1) || '/')}`);
    } }, label(lg.oidc_label, 'login.oidc'))));
  }
  if (passkey.supported() && (!list || invite)) {
    const perr = errBox();
    parts.push(h('div', { class: 'card' }, h('h2', {}, t('login.passkey_heading')), h('p', {}, t('login.passkey_text')), perr,
      h('button', { class: 'btn', type: 'button', onclick: async () => {
        try { await passkey.login(); await refreshMe(); announce(t('logged_in')); await route(); offerPush(); } catch (e) { formError(perr, e instanceof ApiError ? e : new ApiError(0, 'passkey', 'err.passkey')); }
      } }, label(lg.passkey_label, 'login.passkey'))));
  }
  return parts;
}

function loginView() {
  const failed = loginError;
  loginError = '';
  page(t('login.title'), h('p', {}, t('login.intro')), ...(failed && t(failed) !== failed ? [h('p', { class: 'form-error', role: 'alert' }, t(failed))] : []), ...loginForm());
  proxyLogin();
  // the big logo above the heading (an uploaded logo of the site replaces it)
  const b = state.site?.brand || {};
  main().prepend(h('img', { class: 'login-logo', src: b.logo ? `logo.png?v=${b.logo}` : `icons/logo.svg?v=${APP_VERSION}`,
    alt: state.site?.brand_name || 'Tickytally', width: '200', height: '200' }));
  document.documentElement.classList.remove('fancy');
}

// error of a login through OpenID Connect (the server sends /?login_error=err.…); only known keys are shown
let loginError = (() => {
  const k = new URLSearchParams(location.search).get('login_error') || '';
  if (k) history.replaceState(null, '', location.pathname + location.hash);
  return /^err\.[a-z_]+$/.test(k) ? k : '';
})();

// behind a reverse proxy that logs people in (REMOTE_USER): try once per tab, so logging out stays logged out
async function proxyLogin() {
  if (!state.site?.login?.proxy || sessionStorage.getItem('tt-proxy-tried')) return;
  sessionStorage.setItem('tt-proxy-tried', '1');
  try { await post('/auth/proxy'); } catch { return; }
  await refreshMe();
  announce(t('logged_in'));
  await route();
}

async function loginLink(token) {
  const err = errBox();
  page(t('login.title'), h('p', {}, t('login.confirm_text')), err,
    h('button', { class: 'btn primary', onclick: async () => {
      try {
        const r = await post('/auth/link/consume', { token });
        await refreshMe();
        announce(t('logged_in'));
        location.hash = '#' + (r.next || '/');
        await offerPasskey();
        offerPush();
      } catch (e) { formError(err, e); }
    } }, t('login.confirm')));
}

/** After a login by mail link: offer a passkey for this device (once per device). */
async function offerPasskey() {
  if (!state.me || state.me.kind === 'guest' || !passkey.supported() || localStorage.getItem('tt-pk-asked')) return;
  const keys = await get('/me/passkeys').catch(() => null);
  if (!keys || keys.length) return;
  localStorage.setItem('tt-pk-asked', '1');
  const err = errBox();
  let done;
  const closed = new Promise(r => { done = r; });
  const dlg = dialog(t('passkey.offer_title'), [h('p', {}, t('passkey.text')), h('p', { class: 'help' }, t('passkey.offer_later')), err], [
    h('button', { class: 'btn primary', onclick: async () => {
      try { await passkey.register(''); dlg.close(); announce(t('passkey.added')); } catch (e) { formError(err, e instanceof ApiError ? e : new ApiError(0, 'passkey', 'err.passkey')); }
    } }, t('passkey.add')),
    h('button', { class: 'btn', onclick: () => dlg.close() }, t('passkey.offer_no'))]);
  dlg.addEventListener('close', () => done());
  return closed;
}

/** The one offer to allow notifications on this device: only once per
 *  account, never again (afterwards only in the profile). */
async function offerPush() {
  const me = state.me;
  if (!me || me.push_asked || !me.notify_push || !notify.supported() || Notification.permission !== 'default' || document.querySelector('dialog[open]')) return;
  me.push_asked = true;
  try { await post('/me/push-asked'); } catch { return; }
  const err = errBox();
  const dlg = dialog(t('push.offer_title'), [h('p', {}, t('push.offer_text')), h('p', { class: 'help' }, t('push.offer_later')), err], [
    h('button', { class: 'btn primary', onclick: async () => {
      try { await notify.enable(state.me.email); dlg.close(); announce(t('push.on_done')); } catch (e) { formError(err, e instanceof ApiError ? e : new ApiError(0, 'push', Notification.permission === 'denied' ? 'push.denied' : 'err.push')); }
    } }, t('push.allow')),
    h('button', { class: 'btn', onclick: () => dlg.close() }, t('push.offer_no'))]);
}

// ------------------------------------------------------------ status

/** Status of a list as text (never by colour alone). */
function listStatus(l) {
  if (!l.published && l.publish_at) return t('list.scheduled', { date: fmtDate(l.publish_at) });
  if (l.closed || l.expired) return t('list.closed');
  return l.closes_at ? t('list.open_until', { date: fmtDate(l.closes_at) }) : t('list.open');
}

/** Name of a role: built-in roles are translated. */
const roleName = (r) => (r.builtin ? t('role.builtin.' + r.builtin) : r.name);
const permLabel = (k) => tx(state.site.permissions.find(p => p.key === k)?.label) || k;

const listState = (l) => (!l.published && l.publish_at ? 'scheduled' : l.closed || l.expired ? 'closed' : 'open');

const confirmedBadge = () => h('span', { class: 'badge ok' }, t('review.all_confirmed'));

// ------------------------------------------------------------ home

const todoText = (d) => d.kind === 'items' ? t(d.n === 1 ? 'todo.items_1' : 'todo.items_n', { n: d.n }) : t(`todo.${d.kind}`);

/** Start page: what is open for me (lists without my reaction, points assigned to me). */
async function overview() {
  if (!state.me) return loginView();
  const lists = await get('/lists');
  const todo = lists.filter(l => l.todo);
  page(t('overview.title'), h('section', { class: 'todo' },
    h('h2', {}, t('todo.title'), ' ', h('span', { class: 'muted' }, `(${todo.length})`)),
    todo.length ? h('ul', { class: 'cards' }, todo.map(l => h('li', {}, h('a', { href: `#/l/${l.id}` }, l.title),
      h('p', {}, todoText(l.todo), l.closes_at ? [' · ', listStatus(l)] : ''))))
      : emptyOverview()),
    h('p', {}, h('a', { href: '#/lists' }, t('overview.all_lists'))));
}

/** Nothing open: the big logo (decoration only, empty alt text), a short sentence and "New list". */
function emptyOverview() {
  const b = state.site?.brand || {};
  return h('div', { class: 'todo-empty' },
    h('img', { class: 'empty-logo', src: b.logo ? `logo.png?v=${b.logo}` : `icons/logo.svg?v=${APP_VERSION}`, alt: '', width: '200', height: '200' }),
    h('p', {}, t('todo.empty')), newListBox());
}

/** All lists I can see, with search and filter. */
/** The list types this person may create, in alphabetical order. */
function creatableTypes() {
  if (!state.me || state.me.kind === 'guest') return [];
  const coll = new Intl.Collator(lang === 'en' ? 'en' : 'de');
  return state.site.list_types.filter(lt => state.perms.includes(lt.create_perm)).sort((a, b) => coll.compare(tx(a.label), tx(b.label)));
}

/** "New list" on the Lists page: a button that shows the types. */
function newListBox() {
  const types = creatableTypes();
  if (!types.length) return null;
  const sub = h('ul', { class: 'type-choice', id: uid('types') }, types.map(lt => h('li', {}, h('a', { class: 'btn', href: `#/new/${lt.id}`, 'aria-label': newLabel(lt) }, tx(lt.label)))));
  sub.hidden = true;
  const btn = h('button', { type: 'button', class: 'btn primary disclosure', 'aria-expanded': 'false', 'aria-controls': sub.id, onclick: () => {
    const open = btn.getAttribute('aria-expanded') !== 'true';
    btn.setAttribute('aria-expanded', String(open)); sub.hidden = !open;
  } }, t('nav.new_list'));
  return h('div', { class: 'new-list no-print' }, btn, sub);
}

async function home() {
  if (!state.me) return loginView();
  const lists = await get('/lists');
  const filter = h('input', { type: 'search', autocomplete: 'off' });
  const isMine = (l) => l.mine || l.my_roles.length > 0;
  const mine = lists.filter(isMine), other = lists.filter(l => !isMine(l));
  const section = (title, items, empty) => {
    const ul = h('ul', { class: 'cards' }, items.map(l => h('li', { dataset: { title: l.title.toLowerCase(), state: listState(l), confirmed: l.confirmed ? '1' : '' } },
      h('a', { href: `#/l/${l.id}` }, l.title),
      h('p', { class: 'muted' }, [
        listStatus(l), ' · ', l.progress ? t('items.progress', l.progress) : t('list.entries_n', { n: l.entry_count }),
        l.my_entries ? [' · ', t('list.mine_n', { n: l.my_entries })] : '', l.mine ? '' : [' · ', t('list.by', { owner: l.owner })],
        l.my_roles.length ? [' · ', t('role.yours', { roles: l.my_roles.map(roleName).join(', ') })] : '']),
      l.confirmed ? confirmedBadge() : null)));
    return h('section', {}, h('h2', {}, title, ' ', h('span', { class: 'muted' }, `(${items.length})`)),
      items.length ? ul : h('p', { class: 'muted' }, empty));
  };
  const status = h('p', { role: 'status', class: 'sr-only' });
  const stateSel = h('select', {}, ['', 'open', 'closed', 'scheduled', 'confirmed'].map(v => h('option', { value: v }, t('filter.state_' + (v || 'all')))));
  const apply = () => {
    const q = filter.value.trim().toLowerCase(), want = stateSel.value;
    let n = 0;
    for (const li of main().querySelectorAll('section > .cards > li')) {
      const show = li.dataset.title.includes(q) && (!want || (want === 'confirmed' ? li.dataset.confirmed === '1' : li.dataset.state === want));
      li.hidden = !show; n += show;
    }
    status.textContent = t('filter.count', { n });
  };
  filter.addEventListener('input', apply);
  stateSel.addEventListener('change', apply);
  page(t('home.title'), newListBox(), h('div', { class: 'inline-fields' }, field(t('filter.label'), filter), field(t('filter.state'), stateSel)), status,
    state.me.kind !== 'guest' ? section(t('home.mine'), mine, t('home.mine_empty')) : null,
    section(t('home.other'), other, t('home.other_empty')),
    await templatesSection());
}

/** Own templates on the Lists page: start a new list from one, or delete it. */
async function templatesSection() {
  if (!creatableTypes().length) return null;
  const tpls = (await get('/templates')).filter(x => canCreate(x.type));
  if (!tpls.length) return null;
  const typeName = (type) => tx(state.site.list_types.find(x => x.id === type)?.label);
  return h('section', { class: 'templates no-print' }, h('h2', {}, t('template.title'), ' ', h('span', { class: 'muted' }, `(${tpls.length})`)),
    h('p', { class: 'help' }, t('template.list_help')),
    h('ul', { class: 'plain' }, tpls.map(x => h('li', {}, h('span', {}, x.name, h('span', { class: 'muted' }, ` (${typeName(x.type)})`)), ' ',
      h('a', { class: 'btn small', href: `#/new/${x.type}/template/${x.id}` }, t('template.use'), h('span', { class: 'sr-only' }, ` (${x.name})`)), ' ',
      h('button', { type: 'button', class: 'btn small danger', onclick: () =>
        confirmDialog(t('template.delete_title'), t('template.delete_text', { name: x.name }), t('delete'), async () => {
          await del(`/templates/${x.id}`); announce(t('template.deleted', { name: x.name })); home();
        }) }, t('delete'), h('span', { class: 'sr-only' }, ` (${x.name})`))))));
}

// ------------------------------------------------------------ list view

// durations are whole seconds, written as h:mm (h:mm:ss with seconds)
function fmtDuration(sec) {
  const hh = Math.floor(sec / 3600), mm = Math.floor(sec / 60) % 60, ss = sec % 60;
  return `${hh}:${String(mm).padStart(2, '0')}` + (ss ? `:${String(ss).padStart(2, '0')}` : '');
}

function parseDuration(s) {
  const m = s.trim().match(/^(\d{1,5}):([0-5]?\d)(?::([0-5]?\d))?$/);
  return m ? Number(m[1]) * 3600 + Number(m[2]) * 60 + Number(m[3] || 0) : null;
}

function valueText(c, v) {
  if (v === undefined || v === null || v === '') return '';
  if (c.type === 'checkbox') return v ? t('yes') : t('no');
  if (c.type === 'duration' && typeof v === 'number') return fmtDuration(v);
  if (c.type === 'number') return Number(v).toLocaleString(lang === 'en' ? 'en-GB' : 'de-AT');
  if (c.type === 'date') return new Date(v + 'T00:00').toLocaleDateString(lang === 'en' ? 'en-GB' : 'de-AT', { dateStyle: 'medium' });
  if (Array.isArray(v)) return v.join(', '); // several choices
  return String(v);
}

function inputFor(c, value) {
  let el;
  switch (c.type) {
    case 'checkbox': el = h('input', { type: 'checkbox', checked: !!value }); break;
    case 'select':
      if (c.multiple) { // several choices: a group of check boxes (its own label as legend)
        const picked = Array.isArray(value) ? value : value ? [value] : [];
        el = h('fieldset', { class: 'choices', id: uid('choices') },
          h('legend', {}, c.label, c.required ? h('span', { 'aria-hidden': 'true' }, ' *') : null),
          c.options.map(o => field(o, h('input', { type: 'checkbox', value: o, checked: picked.includes(o) }))));
        el.setAttribute('aria-describedby', el.id + '-err');
        el.append(h('p', { id: el.id + '-err', class: 'error', hidden: true }));
        break;
      }
      el = h('select', {}, h('option', { value: '' }, t('select.choose')), c.options.map(o => h('option', { value: o, selected: o === value }, o))); break;
    case 'number': el = h('input', { type: 'number', step: 'any', inputmode: 'decimal', value: value ?? '' }); break;
    case 'duration': el = h('input', { type: 'text', maxlength: '12', autocomplete: 'off', spellcheck: 'false', value: typeof value === 'number' ? fmtDuration(value) : value ?? '' }); break;
    case 'date': el = h('input', { type: 'date', value: value ?? '' }); break;
    case 'email': el = h('input', { type: 'email', autocomplete: 'email', value: value ?? '' }); break;
    default: el = h('input', { type: 'text', maxlength: '1000', value: value ?? '' });
  }
  el.dataset.col = c.id;
  return el;
}

function readValues(inputs, columns) {
  const v = {};
  for (const el of inputs) {
    const c = columns.find(x => x.id === el.dataset.col);
    if (el.localName === 'fieldset') v[c.id] = [...el.querySelectorAll('input:checked')].map(i => i.value);
    else if (c.type === 'checkbox') v[c.id] = el.checked;
    else if (c.type === 'number') { if (el.value !== '') v[c.id] = Number(el.value); }
    else if (c.type === 'duration') { if (el.value.trim() !== '') v[c.id] = parseDuration(el.value) ?? el.value.trim(); } // the server rejects text
    else if (el.value.trim() !== '') v[c.id] = el.value.trim();
  }
  return v;
}

function entryForm(list, entry, onDone, opts = {}) {
  const inputs = list.columns.map(c => inputFor(c, entry ? entry.values[c.id] : undefined));
  const err = errBox();
  return h('form', { class: 'card', novalidate: true, onsubmit: async (ev) => {
    ev.preventDefault();
    inputs.forEach(i => setFieldError(i, ''));
    try {
      const values = readValues(inputs, list.columns);
      if (entry) await put(`/lists/${list.id}/entries/${entry.id}`, { values });
      const r = entry ? null : await post(`/lists/${list.id}/entries`, { values });
      announce(entry ? t('entry.saved') : r?.waiting ? t('waitlist.added', { n: r.waiting }) : t('entry.added'));
      onDone();
    } catch (e) {
      formError(err, e, list.columns);
      const col = String(e.message || '').split(':')[1];
      const bad = inputs.find(i => i.dataset.col === col);
      if (bad) { setFieldError(bad, errText(e, list.columns)); (bad.localName === 'fieldset' ? bad.querySelector('input') : bad).focus(); } else err.focus?.();
    }
  } },
  h(opts.level || 'h2', {}, opts.title || (entry ? t('entry.edit') : t('entry.add'))),
  list.columns.map((c, i) => inputs[i].localName === 'fieldset' ? inputs[i] : field(c.label, inputs[i], { required: c.required, help: c.type === 'duration' ? t('duration.help') : undefined })),
  err, h('div', { class: 'actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('save')),
    entry && !opts.noCancel ? h('button', { class: 'btn', type: 'button', onclick: onDone }, t('cancel')) : null));
}

const isItems = (type) => ['items', 'dates', 'poll', 'survey'].includes(state.site.list_types.find(x => x.id === type)?.model);

// buttons above a list (both list models)
const canCreate = (type) => creatableTypes().some(lt => lt.id === type);

/** What a new list takes over from an existing one: settings, columns and points,
 *  never entries, answers, people or the invitation link. Times only for a copy and only in the future. */
/** "New questionnaire": from the type when it has its own wording (grammatical gender), else "New {type}". */
const newLabel = (lt) => (lt.new_label ? tx(lt.new_label) : t('nav.new', { type: tx(lt.label) }));

async function listSnapshot(id, withTimes) {
  const l = await get(`/lists/${id}`);
  const lt = state.site.list_types.find(x => x.id === l.type);
  const future = (s) => (withTimes && s && Date.parse(s) > Date.now() ? s : null);
  const snap = { type: l.type, title: l.title, description: l.description || '',
    columns: (l.columns || []).map(c => ({ ...c, id: '' })), settings: { ...l.settings }, visibility: l.visibility,
    group_ids: l.group_ids || [], allow_guests: !!l.allow_guests, entries_public: !!l.entries_public,
    publish_at: future(l.publish_at), closes_at: future(l.closes_at), reminders: l.reminders || [], answers: l.answers || null, items: [] };
  if (['dates', 'items', 'survey', 'poll'].includes(lt?.model)) {
    const v = await get(`/lists/${id}/items`);
    snap.items = v.items.map(it => {
      const b = { title: it.title || '', description: it.description || '' };
      if (it.starts_at) { b.starts_at = it.starts_at; b.ends_at = it.ends_at || null; if (it.all_day) b.all_day = true; }
      if (it.due_at) b.due_at = it.due_at;
      if (it.capacity) b.capacity = it.capacity;
      if (lt.item_answers) {
        b.kind = it.kind || 'choice'; b.required = !!it.required;
        if (it.config && Object.keys(it.config).length) b.config = it.config;
        if (['choice', 'choices'].includes(b.kind) && it.answers?.length) b.answers = it.answers.map(a => ({ ...a }));
      }
      return b;
    });
  }
  return snap;
}

/** Keeps a list as an own template (name, then saved; the list itself stays as it is). */
function templateDialog(list) {
  const name = h('input', { type: 'text', maxlength: '200', value: list.title, autocomplete: 'off' });
  const err = errBox();
  const save = h('button', { class: 'btn primary', type: 'button', onclick: async () => {
    setFieldError(name, name.value.trim() ? '' : t('err.name'));
    if (!name.value.trim()) return name.focus();
    try {
      await post('/templates', { name: name.value, type: list.type, data: await listSnapshot(list.id, false) });
      dlg.close(); announce(t('template.saved', { name: name.value.trim() }));
    } catch (e) { formError(err, e); }
  } }, t('save'));
  const dlg = dialog(t('template.save'), [h('p', { class: 'help' }, t('template.help')), field(t('template.name'), name, { required: true }), err],
    [save, h('button', { class: 'btn', type: 'button', onclick: () => dlg.close() }, t('cancel'))]);
  name.select();
}

function listActions(list) {
  const id = list.id;
  const printHelp = h('p', { class: 'help no-print', id: uid('help') }, t('print.help'));
  const anon = list.settings?.secret ? t('anon.secret_notice') : list.settings?.anonymous ? t('anon.notice') : '';
  return [anon ? h('p', { class: 'notice' }, anon) : null, h('p', { class: 'print-only' }, t('print.stand', { date: fmtDate(new Date().toISOString()) })), printHelp, h('div', { class: 'actions' },
    list.can_manage ? h('a', { class: 'btn', href: `#/l/${id}/edit` }, t('list.edit')) : null,
    list.can_roles ? h('a', { class: 'btn', href: `#/l/${id}/roles` }, t('roles.manage')) : null,
    list.can_manage ? h('a', { class: 'btn', href: `#/l/${id}/qr` }, t('qr.button')) : null,
    list.can_manage && canCreate(list.type) ? h('a', { class: 'btn', href: `#/new/${list.type}/copy/${id}` }, t('copy.button')) : null,
    list.can_manage && canCreate(list.type) ? h('button', { class: 'btn', onclick: () => templateDialog(list) }, t('template.save')) : null,
    list.can_manage && !list.closed && !list.expired && state.site.list_types.find(x => x.id === list.type)?.model !== 'items'
      ? h('button', { class: 'btn', onclick: () => confirmDialog(t('remind.title'), t('remind.text'), t('remind.button'), async () => {
        const r = await post(`/lists/${id}/remind`);
        announce(r.sent === 0 ? t('remind.none') : r.sent === 1 ? t('remind.sent_one') : t('remind.sent', { n: r.sent }));
      }) }, t('remind.button')) : null,
    list.can_read ? h('button', { class: 'btn', onclick: () => exportDialog(list) }, t('export.button')) : null,
    list.closes_at && !list.closed && !list.expired ? h('a', { class: 'btn', href: `/api/v1/lists/${id}/calendar.ics`, download: 'liste.ics' }, t('cal.add_list')) : null,
    h('button', { class: 'btn', onclick: () => window.print(), 'aria-describedby': printHelp.id }, t('print.button')),
    list.can_delete ? h('button', { class: 'btn danger', onclick: () => deleteList(list) }, t('list.delete')) : null)];
}

async function showList(id, editEntry) {
  const { list, entries, missing } = await get(`/lists/${id}/entries`);
  if (isItems(list.type)) return showChecklist(id);
  const info = h('p', { class: 'muted no-print' }, [
    listStatus(list), ' · ', t('list.by', { owner: list.owner }),
    ' · ', t('list.entries_n', { n: list.entry_count }),
    list.settings.capacity ? [' · ', t('list.capacity', { free: Math.max(0, list.settings.capacity - list.entry_count), n: list.settings.capacity })] : '',
    list.waiting_count ? [' · ', t('waitlist.count', { n: list.waiting_count })] : '']);
  const parts = [info];
  if (list.description) parts.push(h('p', { class: 'description' }, list.description));
  parts.push(...listActions(list));
  const reload = () => showList(id);
  const max = list.settings.per_user_max || 0;
  const full = !!list.settings.capacity && list.entry_count >= list.settings.capacity;
  const placed = entries.filter(e => !e.waiting), waiting = entries.filter(e => e.waiting);
  if (!state.me) {
    parts.push(h('p', { class: 'no-print' }, list.allow_guests ? t('list.guest_hint') : t('list.login_hint')), ...loginForm({ list: list.allow_guests ? id : '', next: `/l/${id}` }));
  } else if (editEntry) {
    parts.push(entryForm(list, editEntry, reload));
  } else if (list.can_enter && (!max || list.my_entries < max) && (!full || list.settings.waitlist)) {
    if (full) parts.push(h('p', { class: 'notice no-print' }, t('waitlist.full_hint')));
    parts.push(entryForm(list, null, reload));
  } else if (list.can_enter) {
    parts.push(h('p', { class: 'notice no-print' }, list.my_entries >= max && max ? t('entry.max_reached', { n: max }) : t('err.full')));
  }
  parts.push(entriesTable(list, placed, reload, { order: true }));
  if (waiting.length) parts.push(waitlistSection(list, waiting, reload));
  if (list.settings.summary && placed.length) parts.push(summarySection(list, placed));
  if (missing && missing.length) {
    parts.push(h('section', { class: 'no-print' }, h('h2', {}, t('list.missing_title')), h('ul', {}, missing.map(m => h('li', {}, t('list.missing_item', { name: m.name, email: m.email, n: m.missing }))))));
  }
  if (list.can_read) parts.push(await reviewSection(list, entries));
  page(list.title, ...parts);
  // editing an entry: the focus goes to its first field, not to the heading
  if (editEntry) main().querySelector('form input, form select')?.focus();
}

function entriesTable(list, entries, reload, opts = {}) {
  const showWho = list.can_read || list.entries_public;
  const heading = h(opts.level || 'h2', {}, opts.heading || (showWho ? t('entries.all') : t('entries.mine')));
  if (!entries.length) return h('section', {}, heading, h('p', { class: 'muted' }, t('entries.none')));
  const capId = uid('cap');
  heading.id = capId;
  // view settings per list stay on this device
  const key = `tt-view-${list.id}`;
  let saved = {};
  try { saved = JSON.parse(localStorage.getItem(key)) || {}; } catch { /* ignore */ }
  const st = { q: '', sort: saved.sort || '', dir: saved.dir === 'desc' ? 'desc' : 'asc', view: ['table', 'cards'].includes(saved.view) ? saved.view : list.settings?.default_view === 'cards' ? 'cards' : 'table' };
  const save = () => { try { localStorage.setItem(key, JSON.stringify({ sort: st.sort, dir: st.dir, view: st.view })); } catch { /* ignore */ } };
  // the order of the managers (sign-up lists): as a choice, or fixed (setting); numbers belong to the entry
  const ordered = !!opts.order && entries.every(e => e.nr > 0);
  const fixed = ordered && !!list.settings?.sort_fixed;
  const numbered = ordered && !!list.settings?.numbered;
  if (fixed) Object.assign(st, { sort: 'manual', dir: 'asc' });
  else if (st.sort === 'manual' && !ordered) st.sort = '';
  const lastNr = Math.max(0, ...entries.map(e => e.nr || 0));
  const rows = entries.map((e, i) => ({ e, n: numbered ? e.nr : i + 1 }));
  // how people are shown (setting): name, name and e-mail or only e-mail; e-mails only for readers
  const display = list.settings?.person_display || 'name';
  const mail = (e) => (list.can_read && !e.hidden && !e.deleted && e.email) || '';
  const who = (e) => e.hidden ? t('anon.someone') : e.deleted ? t('entries.deleted_person')
    : (display === 'email' && mail(e)) || e.name || mail(e) || t('entries.no_name');
  const mailBelow = (e) => display === 'name_email' && e.name && mail(e) ? mail(e) : '';
  const coll = new Intl.Collator(lang === 'en' ? 'en' : 'de', { numeric: true, sensitivity: 'base' });
  const sortVal = (e, id) => (id === '_who' ? who(e) : Array.isArray(e.values[id]) ? e.values[id].join(', ') : e.values[id]);
  const cmp = (a, b) => {
    const x = sortVal(a.e, st.sort), y = sortVal(b.e, st.sort);
    const ex = x === undefined || x === null || x === '', ey = y === undefined || y === null || y === '';
    if (st.sort === 'manual') return st.dir === 'desc' ? b.e.nr - a.e.nr : a.e.nr - b.e.nr;
    if (ex || ey) return ex === ey ? a.n - b.n : (ex ? 1 : -1); // empty values always last
    const r = typeof x === 'number' && typeof y === 'number' ? x - y : typeof x === 'boolean' ? Number(x) - Number(y) : coll.compare(String(x), String(y));
    return (st.dir === 'desc' ? -r : r) || a.n - b.n;
  };
  const text = (e) => [showWho ? who(e) : '', list.can_read ? e.email || '' : '', ...list.columns.map(c => valueText(c, e.values[c.id]))].join(' ').toLowerCase();
  const actions = (e, n) => (e.mine && list.can_enter) || list.can_edit_all ? h('div', { class: 'row-actions' },
    opts.noEdit ? null : h('button', { class: 'btn small', 'aria-label': t('entry.edit_n', { n }), onclick: () => showList(list.id, e) }, t('edit')),
    h('button', { class: 'btn small danger', 'aria-label': t('entry.delete_n', { n }), onclick: () => deleteEntry(list, e, reload) }, t('delete'))) : null;
  const cols = [...(showWho ? [{ id: '_who', label: t('entries.who') }] : []), ...list.columns];
  // managers move entries in their order (only shown while sorted that way, top to bottom)
  const moves = (e, n) => ordered && list.can_manage && st.sort === 'manual' && st.dir === 'asc' ? h('div', { class: 'row-actions' },
    [[-1, 'up'], [1, 'down']].filter(([d]) => (d < 0 ? e.nr > 1 : e.nr < lastNr)).map(([d, k]) =>
      h('button', { type: 'button', class: 'btn small', dataset: { move: `${e.id}:${k}` }, onclick: async () => {
        try {
          await post(`/lists/${list.id}/entries/${e.id}/move`, { dir: d });
          await reload();
          announce(t('entries.moved'));
          const at = main().querySelector(`[data-move="${e.id}:${k}"]`) || main().querySelector(`[data-move^="${e.id}:"]`);
          at?.focus();
        } catch (err) { showError(err); }
      } }, t('items.' + k), h('span', { class: 'sr-only' }, ` ${t('entries.entry_n', { n })}`)))) : null;

  const search = h('input', { type: 'search', autocomplete: 'off' });
  const count = h('p', { role: 'status', class: 'muted no-print' });
  const viewName = uid('view');
  const views = ['table', 'cards'].map(v => h('input', { type: 'radio', name: viewName, value: v, checked: st.view === v }));
  const box = h('div', {});
  const sortSel = h('select', {}, h('option', { value: '' }, t('sort.entered')),
    ordered ? h('option', { value: 'manual', selected: st.sort === 'manual' }, t('sort.manual')) : null,
    cols.map(c => h('option', { value: c.id, selected: st.sort === c.id }, c.label)));
  const dirSel = h('select', {}, ['asc', 'desc'].map(d => h('option', { value: d, selected: st.dir === d }, t('sort.' + d))));
  const setSort = () => { st.sort = sortSel.value; st.dir = dirSel.value; save(); draw(true); };
  sortSel.addEventListener('change', setSort);
  dirSel.addEventListener('change', setSort);

  const sortButton = (c) => {
    if (fixed) return c.label; // fixed order: nothing to sort
    const on = st.sort === c.id;
    return h('button', { type: 'button', class: 'sort', onclick: () => {
      if (st.sort === c.id) st.dir = st.dir === 'asc' ? 'desc' : 'asc'; else { st.sort = c.id; st.dir = 'asc'; }
      sortSel.value = st.sort; dirSel.value = st.dir;
      save(); draw(true);
      box.querySelector(`button.sort[data-col="${CSS.escape(c.id)}"]`)?.focus();
      announce(t(st.dir === 'asc' ? 'sort.done_asc' : 'sort.done_desc', { col: c.label }));
    }, dataset: { col: c.id } }, c.label, h('span', { 'aria-hidden': 'true' }, on ? (st.dir === 'asc' ? ' ▲' : ' ▼') : ''));
  };

  function draw(quiet) {
    const shown = rows.filter(r => !st.q || text(r.e).includes(st.q));
    if (st.sort === 'manual' || (st.sort && cols.some(c => c.id === st.sort))) shown.sort(cmp);
    count.textContent = quiet && shown.length === rows.length ? '' : t('entries.shown', { n: shown.length, of: rows.length });
    if (!shown.length) return box.replaceChildren(h('p', { class: 'muted' }, t('entries.none_match')));
    if (st.view === 'cards') {
      return box.replaceChildren(h('ul', { class: 'cards entries', 'aria-labelledby': capId }, shown.map(({ e, n }) => h('li', {},
        h('h3', {}, showWho ? (numbered ? `${n}. ${who(e)}` : who(e)) : t('entries.entry_n', { n })),
        showWho && mailBelow(e) ? h('p', { class: 'muted' }, mailBelow(e)) : null,
        h('dl', {}, list.columns.map(c => [h('dt', {}, c.label), h('dd', {}, valueText(c, e.values[c.id]) || '–')])),
        actions(e, n), moves(e, n)))));
    }
    box.replaceChildren(h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': capId }, h('table', { 'aria-labelledby': capId },
      h('thead', {}, h('tr', {}, numbered ? h('th', { scope: 'col' }, t('entries.nr')) : null,
        cols.map(c => h('th', { scope: 'col', 'aria-sort': st.sort === c.id ? (st.dir === 'asc' ? 'ascending' : 'descending') : null }, sortButton(c))),
        h('th', { scope: 'col', class: 'no-print' }, t('entries.actions')))),
      h('tbody', {}, shown.map(({ e, n }) => h('tr', {},
        numbered ? h('td', {}, `${n}.`) : null,
        showWho ? h('th', { scope: 'row' }, who(e), mailBelow(e) ? h('span', { class: 'muted block' }, mailBelow(e)) : null) : null,
        list.columns.map(c => h('td', {}, valueText(c, e.values[c.id]))),
        h('td', { class: 'no-print' }, actions(e, n) || '', moves(e, n) || '')))))));
  }

  let timer;
  search.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(() => { st.q = search.value.trim().toLowerCase(); draw(); }, 200); });
  views.forEach(r => r.addEventListener('change', () => { st.view = r.value; save(); draw(true); }));
  draw(true);
  const tools = rows.length > 1 ? h('div', { class: 'entry-tools' }, field(t('entries.filter'), search, { help: t('entries.filter_help') }),
    h('fieldset', { class: 'inline' }, h('legend', {}, t('view.legend')), views.map(r => field(t('view.' + r.value), r))),
    fixed ? null : h('div', { class: 'inline-fields' }, field(t('sort.by'), sortSel), field(t('sort.dir'), dirSel))) : null;
  return h('section', {}, heading, tools, count, box);
}

// totals under a list (setting "summary"): count, sums, answers per choice
function summarySection(list, entries) {
  const nf = (n) => n.toLocaleString(lang === 'en' ? 'en-GB' : 'de-AT');
  const rows = [[t('summary.entries'), nf(entries.length)]];
  for (const c of list.columns) {
    const vals = entries.map(e => e.values[c.id]).filter(v => v !== undefined && v !== null && v !== '');
    if (c.type === 'number' || c.type === 'duration') {
      const nums = vals.filter(v => typeof v === 'number');
      const sum = nums.reduce((a, b) => a + b, 0);
      rows.push([t('summary.sum', { col: c.label }), c.type === 'duration' ? fmtDuration(sum) : nf(Math.round(sum * 1e6) / 1e6)]);
    } else if (c.type === 'select') {
      rows.push([c.label, c.options.map(o => t('summary.n', { what: o, n: nf(vals.filter(v => v === o || (Array.isArray(v) && v.includes(o))).length) })).join(', ')]);
    } else if (c.type === 'checkbox') {
      rows.push([c.label, [true, false].map(b => t('summary.n', { what: t(b ? 'yes' : 'no'), n: nf(vals.filter(v => v === b).length) })).join(', ')]);
    }
  }
  return h('section', { class: 'summary' }, h('h2', {}, t('summary.title')),
    h('dl', {}, rows.map(([k, v]) => [h('dt', {}, k), h('dd', {}, v)])));
}

function confirmDialog(title, text, okLabel, action) {
  const err = errBox();
  const dlg = dialog(title, [h('p', {}, text), err], [
    h('button', { class: 'btn danger', onclick: async () => { try { await action(); dlg.close(); } catch (e) { formError(err, e); } } }, okLabel),
    h('button', { class: 'btn', onclick: () => dlg.close() }, t('cancel'))]);
}

// the waiting list under the entries: in order, each with its place; it moves up by itself
function waitlistSection(list, waiting, reload) {
  const showWho = list.can_read || list.entries_public;
  const who = (e) => e.hidden ? t('anon.someone') : e.deleted ? t('entries.deleted_person') : e.name || (list.can_read && e.email) || t('entries.no_name');
  return h('section', { class: 'waitlist' }, h('h2', {}, t('waitlist.title')),
    h('p', { class: 'help' }, t('waitlist.help')),
    h('ol', { class: 'cards entries', role: 'list' }, waiting.map(e => h('li', {},
      h('h3', {}, t('waitlist.place', { n: e.waiting }), ': ', showWho ? who(e) : t('waitlist.yours')),
      h('dl', {}, list.columns.map(c => [h('dt', {}, c.label), h('dd', {}, valueText(c, e.values[c.id]) || '–')])),
      (e.mine && list.can_enter) || list.can_edit_all ? h('div', { class: 'row-actions' },
        h('button', { class: 'btn small', 'aria-label': t('waitlist.edit_n', { n: e.waiting }), onclick: () => showList(list.id, e) }, t('edit')),
        h('button', { class: 'btn small danger', 'aria-label': t('waitlist.delete_n', { n: e.waiting }), onclick: () => deleteEntry(list, e, reload) }, t('delete'))) : null))));
}

function deleteEntry(list, e, reload) {
  confirmDialog(t('entry.delete_title'), t('entry.delete_text'), t('delete'), async () => {
    await del(`/lists/${list.id}/entries/${e.id}`);
    announce(t('entry.deleted'));
    reload();
  });
}

function deleteList(list) {
  confirmDialog(t('list.delete_title'), t('list.delete_text', { title: list.title }), t('delete'), async () => {
    await del(`/lists/${list.id}`);
    announce(t('list.deleted'));
    location.hash = '#/lists';
  });
}

function exportDialog(list) {
  // lists with points export their points; a date finding may export the answers to its extra questions instead
  const points = isItems(list.type);
  const partName = uid('part');
  const parts = points && list.columns.length ? ['items', 'answers'].map((v, i) => h('input', { type: 'radio', name: partName, value: v, checked: i === 0 })) : [];
  const boxes = list.columns.map(c => h('input', { type: 'checkbox', checked: true, value: c.id }));
  const meta = h('input', { type: 'checkbox', checked: true });
  const sep = h('select', {}, h('option', { value: 'semicolon' }, t('export.semicolon')), h('option', { value: 'comma' }, t('export.comma')));
  const err = errBox();
  const fs = list.columns.length ? h('fieldset', {}, h('legend', {}, t('export.columns')), list.columns.map((c, i) => field(c.label, boxes[i]))) : null;
  const metaField = field(t('export.meta'), meta);
  const answersPart = () => !points || parts[1]?.checked;
  const sync = () => { if (fs) fs.hidden = !answersPart(); metaField.hidden = !answersPart(); };
  parts.forEach(r => r.addEventListener('change', sync));
  sync();
  const partFs = parts.length ? h('fieldset', {}, h('legend', {}, t('export.part')), field(t('export.part_items'), parts[0]), field(t('xq.answers'), parts[1])) : null;
  const dlg = dialog(t('export.title'), [partFs, fs, metaField, field(t('export.sep'), sep), err], [
    h('button', { class: 'btn primary', onclick: async () => {
      const cols = answersPart() ? boxes.filter(b => b.checked).map(b => b.value) : [];
      if (answersPart() && !cols.length) return formError(err, new ApiError(400, 'bad_request', 'err.columns'));
      const q = new URLSearchParams({ columns: cols.join(','), meta: meta.checked ? '1' : '0', sep: sep.value, lang });
      if (points && answersPart()) q.set('part', 'answers');
      try {
        const res = await fetch(`/api/v1/lists/${list.id}/export.csv?${q}`, { credentials: 'same-origin' });
        if (!res.ok) throw new ApiError(res.status, 'error', (await res.json()).error.message);
        const url = URL.createObjectURL(await res.blob());
        const a = h('a', { href: url, download: `${list.title.replace(/[^\p{L}\p{N} _-]/gu, '').trim() || 'liste'}.csv` });
        document.body.append(a); a.click(); a.remove();
        setTimeout(() => URL.revokeObjectURL(url), 10000);
        dlg.close();
        announce(t('export.done'));
      } catch (e) { formError(err, e); }
    } }, t('export.download')),
    h('button', { class: 'btn', onclick: () => dlg.close() }, t('cancel'))]);
}

// ------------------------------------------------------------ review

/** Manager part: request reviews and see who confirmed. */
async function reviewSection(list, entries) {
  const rs = await get(`/lists/${list.id}/reviews`);
  const reload = () => showList(list.id);
  const request = (userId, title, text) => confirmDialog(title, text, t('review.send'), async () => {
    const r = await post(`/lists/${list.id}/reviews`, { user_id: userId });
    announce(t('review.sent', { n: r.requested }));
    reload();
  });
  const done = rs.filter(r => r.confirmed_at).length;
  const capId = uid('cap');
  const parts = [h('h2', { id: capId }, t('review.title')), h('p', { class: 'help' }, t('review.help'))];
  if (rs.length) {
    parts.push(h('p', {}, t('review.count', { n: done, of: rs.length }), ' ', rs.length === done ? confirmedBadge() : null),
      h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': capId }, h('table', { 'aria-labelledby': capId },
        h('thead', {}, h('tr', {}, h('th', { scope: 'col' }, t('entries.who')), h('th', { scope: 'col' }, t('review.requested')), h('th', { scope: 'col' }, t('review.state')), list.can_review ? h('th', { scope: 'col' }, t('entries.actions')) : null)),
        h('tbody', {}, rs.map(r => h('tr', {},
          h('th', { scope: 'row' }, r.name, r.name !== r.email ? h('span', { class: 'muted block' }, r.email) : null),
          h('td', {}, fmtDate(r.requested_at)),
          h('td', {}, r.confirmed_at ? h('span', { class: 'badge ok' }, t('review.confirmed_at', { date: fmtDate(r.confirmed_at) })) : t('review.open')),
          list.can_review ? h('td', {}, h('button', { class: 'btn small', onclick: () => request(r.user_id, t('review.resend_title'), t('review.resend_text', { name: r.name })) },
            t('review.resend'), h('span', { class: 'sr-only' }, ` (${r.name})`))) : null))))));
  }
  if (!list.can_review) return h('section', { class: 'no-print' }, parts);
  if (entries.length) parts.push(h('div', { class: 'actions' }, h('button', { class: 'btn', onclick: () => request(0, t('review.all_title'), t('review.all_text')) }, t('review.all'))));
  else parts.push(h('p', { class: 'muted' }, t('review.nobody')));
  return h('section', { class: 'no-print' }, parts);
}

/** Review link: one person checks, changes and confirms the own entries. No login needed. */
async function reviewView(token, editEntry) {
  const v = await get(`/reviews/${token}`);
  const { list, entries } = v;
  const reload = () => reviewView(token);
  const parts = [h('p', { class: 'muted no-print' }, listStatus(list), ' · ', t('list.by', { owner: list.owner }))];
  if (list.description) parts.push(h('p', { class: 'description' }, list.description));
  parts.push(h('p', {}, t('review.intro', { name: v.name })));
  if (editEntry) {
    const inputs = list.columns.map(c => inputFor(c, editEntry.values[c.id]));
    const err = errBox();
    parts.push(h('form', { class: 'card', novalidate: true, onsubmit: async (ev) => {
      ev.preventDefault();
      inputs.forEach(i => setFieldError(i, ''));
      try {
        await put(`/reviews/${token}/entries/${editEntry.id}`, { values: readValues(inputs, list.columns) });
        announce(t('entry.saved'));
        reload();
      } catch (e) {
        formError(err, e, list.columns);
        const col = String(e.message || '').split(':')[1];
        const bad = inputs.find(i => i.dataset.col === col);
        if (bad) { setFieldError(bad, errText(e, list.columns)); bad.focus(); }
      }
    } }, h('h2', {}, t('entry.edit')), list.columns.map((c, i) => inputs[i].localName === 'fieldset' ? inputs[i] : field(c.label, inputs[i], { required: c.required })),
    err, h('div', { class: 'actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('save')), h('button', { class: 'btn', type: 'button', onclick: reload }, t('cancel')))));
  }
  const capId = uid('cap');
  parts.push(h('section', {}, h('h2', { id: capId }, t('entries.mine')), entries.length
    ? h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': capId }, h('table', { 'aria-labelledby': capId },
      h('thead', {}, h('tr', {}, list.columns.map(c => h('th', { scope: 'col' }, c.label)), h('th', { scope: 'col' }, t('entries.actions')))),
      h('tbody', {}, entries.map((e, i) => h('tr', {}, list.columns.map(c => h('td', {}, valueText(c, e.values[c.id]))),
        h('td', {}, h('button', { class: 'btn small', 'aria-label': t('entry.edit_n', { n: i + 1 }), onclick: () => reviewView(token, e) }, t('edit'))))))))
    : h('p', { class: 'muted' }, t('entries.none'))));
  const result = h('p', { role: 'status' });
  if (v.confirmed_at) result.append(h('span', { class: 'badge ok' }, t('review.confirmed_at', { date: fmtDate(v.confirmed_at) })));
  else if (!editEntry) {
    const err = errBox();
    parts.push(h('div', { class: 'actions' }, h('button', { class: 'btn primary', onclick: async () => {
      try { await post(`/reviews/${token}/confirm`); announce(t('review.thanks')); reload(); } catch (e) { formError(err, e); }
    } }, t('review.confirm'))), err);
  }
  parts.push(result);
  page(t('review.page_title', { title: list.title }), ...parts);
  if (editEntry) main().querySelector('form input, form select')?.focus();
}

// ------------------------------------------------------------ roles of a list

// QR code of a list with sharing, mail, print and download (for those who manage it)
async function listQR(id) {
  if (!state.me) return loginView();
  const list = await get(`/lists/${id}`);
  if (!list.can_manage) return page(t('error.title'), h('p', { role: 'alert' }, t('err.forbidden')));
  const url = list.invite ? joinURL(id, list.invite) : `${location.origin}/#/l/${encodeURIComponent(id)}`;
  const src = `/api/v1/lists/${encodeURIComponent(id)}/qr.svg`;
  const link = h('input', { type: 'text', readonly: true, value: url });
  const share = navigator.share ? h('button', { class: 'btn', onclick: async () => {
    try { await navigator.share({ title: list.title, text: t('qr.share_text', { title: list.title }), url }); } catch (e) { if (e.name !== 'AbortError') announce(t('qr.share_failed')); }
  } }, t('qr.share')) : null;
  const mail = `mailto:?subject=${encodeURIComponent(list.title)}&body=${encodeURIComponent(t('qr.share_text', { title: list.title }) + '\n' + url)}`;
  page(t('qr.title', { title: list.title }),
    h('p', { class: 'no-print' }, h('a', { href: `#/l/${id}` }, t('roles.back'))),
    h('p', { class: 'no-print' }, t('qr.text')),
    list.invite ? h('p', { class: 'no-print notice' }, t('invite.qr_note')) : null,
    h('figure', { class: 'qr' }, h('img', { src, alt: t('qr.alt', { url }), width: '320', height: '320' }), h('figcaption', {}, url)),
    h('div', { class: 'no-print' }, field(t('qr.link'), link),
      h('button', { class: 'btn', onclick: async () => {
        try { await navigator.clipboard.writeText(url); announce(t('qr.copied')); } catch { link.select(); announce(t('qr.copy_failed')); }
      } }, t('qr.copy'))),
    h('div', { class: 'actions' }, share,
      h('a', { class: 'btn', href: mail }, t('qr.mail')),
      h('button', { class: 'btn', onclick: () => window.print() }, t('qr.print')),
      h('a', { class: 'btn', href: src + '?download=1', download: 'tickytally-qr.svg' }, t('qr.download'))));
}

// ------------------------------------------------------------ checklists

/** Suggestions while typing an address (combobox with a list box, WCAG/ARIA APG
 *  pattern). Only for people who manage lists or groups; the server limits who is
 *  found. onPick(person) runs after a choice. */
function suggest(input, { onPick } = {}) {
  if (!state.canSuggest) return input;
  const listId = uid('sug');
  const box = h('ul', { id: listId, role: 'listbox', class: 'suggest-list', hidden: true, 'aria-label': t('suggest.label') });
  const status = h('p', { role: 'status', class: 'sr-only' });
  input.setAttribute('role', 'combobox');
  input.setAttribute('aria-autocomplete', 'list');
  input.setAttribute('aria-expanded', 'false');
  input.setAttribute('aria-controls', listId);
  let people = [], active = -1, timer, seq = 0;
  const close = () => {
    box.hidden = true; box.replaceChildren(); people = []; active = -1;
    input.setAttribute('aria-expanded', 'false'); input.removeAttribute('aria-activedescendant');
  };
  const mark = (i) => {
    active = i;
    [...box.children].forEach((li, j) => li.setAttribute('aria-selected', String(j === i)));
    if (i >= 0) { input.setAttribute('aria-activedescendant', box.children[i].id); box.children[i].scrollIntoView({ block: 'nearest' }); } else input.removeAttribute('aria-activedescendant');
  };
  const pick = (i) => {
    const p = people[i];
    if (!p) return;
    input.value = p.email;
    close();
    input.focus();
    status.textContent = t('suggest.picked', { who: p.name ? `${p.name}, ${p.email}` : p.email });
    onPick?.(p);
  };
  const show = (list) => {
    people = list;
    box.replaceChildren(...list.map((p, i) => h('li', { id: `${listId}-${i}`, role: 'option', 'aria-selected': 'false',
      onmousedown: (ev) => { ev.preventDefault(); pick(i); } }, p.name ? [h('span', { class: 'sug-name' }, p.name), ' ', h('span', { class: 'muted' }, p.email)] : p.email)));
    box.hidden = !list.length;
    input.setAttribute('aria-expanded', String(!!list.length));
    active = -1;
    status.textContent = list.length ? (list.length === 1 ? t('suggest.one') : t('suggest.n', { n: list.length })) : '';
  };
  input.addEventListener('input', () => {
    clearTimeout(timer);
    const q = input.value.trim();
    if (q.length < 3) { close(); status.textContent = ''; return; }
    timer = setTimeout(async () => {
      const my = ++seq;
      try {
        const list = await get('/people?q=' + encodeURIComponent(q));
        if (my === seq && document.activeElement === input) show(list);
      } catch { close(); }
    }, 250);
  });
  input.addEventListener('keydown', (ev) => {
    if (box.hidden || !people.length) return;
    if (ev.key === 'ArrowDown') { ev.preventDefault(); mark((active + 1) % people.length); }
    else if (ev.key === 'ArrowUp') { ev.preventDefault(); mark(active <= 0 ? people.length - 1 : active - 1); }
    else if (ev.key === 'Enter' && active >= 0) { ev.preventDefault(); pick(active); }
    else if (ev.key === 'Escape') { ev.preventDefault(); ev.stopPropagation(); close(); }
    else if (ev.key === 'Tab') close();
  });
  input.addEventListener('blur', () => setTimeout(close, 150));
  queueMicrotask(() => input.after(box, status));
  return input;
}

const personName = (p) => p.hidden ? t('anon.someone') : p.deleted ? t('entries.deleted_person') : p.name || p.email || t('entries.no_name');

/** The main button of a point dialog: in the list form nothing is saved yet, so it says "Add" or "Apply". */
const stagedLabel = (onSave, it) => (onSave ? t(it ? 'dialog.apply' : 'dialog.add') : t('save'));

/** Dialog for a checklist point; onSave (new list, not saved yet) takes the point instead of the server. */
function itemDialog(list, it, reload, onSave) {
  const mayAssign = !list || list.can_manage; // only managers assign people
  const title = h('input', { type: 'text', maxlength: '200', value: it?.title || '' });
  const desc = h('textarea', { maxlength: '2000', rows: '3' }, it?.description || '');
  const due = h('input', { type: 'datetime-local', value: toLocalInput(it?.due_at) });
  const who = h('textarea', { rows: '2', autocomplete: 'off', spellcheck: false }, (it?.assignees || []).map(a => a.email).filter(Boolean).join('\n'));
  // a search field adds a suggested person as a new line
  const whoAdd = mayAssign && state.canSuggest ? suggest(h('input', { type: 'email', autocomplete: 'off', spellcheck: false }), { onPick: (p) => {
    if (!who.value.split(/[\s,;]+/).includes(p.email)) who.value = `${who.value.replace(/\s+$/, '')}${who.value.trim() ? '\n' : ''}${p.email}`;
    whoAdd.value = '';
    announce(t('suggest.added', { who: p.email }));
  } }) : null;
  const err = errBox();
  const dlg = dialog(it ? t('items.edit_title', { title: it.title }) : t('items.add'), [
    field(t('items.title'), title, { required: true }), field(t('items.description'), desc),
    field(t('items.due'), due), mayAssign ? field(t('items.assignees'), who, { help: t('items.assignees_help') }) : null,
    whoAdd ? field(t('suggest.add_person'), whoAdd, { help: t('suggest.add_help') }) : null, err], [
    h('button', { class: 'btn primary', onclick: async () => {
      const body = { title: title.value.trim(), description: desc.value.trim(), due_at: fromLocalInput(due.value),
        assignees: mayAssign ? who.value.split(/[\s,;]+/).map(x => x.trim()).filter(Boolean) : [] };
      try {
        if (onSave) {
          if (!body.title) throw new ApiError(400, 'bad_request', 'err.item_title');
          dlg.close(); onSave(body); return;
        }
        if (it) await put(`/lists/${list.id}/items/${it.id}`, body); else await post(`/lists/${list.id}/items`, body);
        dlg.close(); announce(t('saved')); reload();
      } catch (e) { formError(err, e); }
    } }, stagedLabel(onSave, it)),
    h('button', { class: 'btn', onclick: () => dlg.close() }, t('cancel'))]);
  title.focus();
}

function commentsBlock(list, it, name, reload) {
  const id = list.id;
  const body = h('textarea', { rows: '2', maxlength: '2000' });
  const cErr = errBox();
  return h('details', { class: 'comments no-print' }, h('summary', {}, t('items.comments', { n: it.comments.length })),
    it.comments.length ? h('ul', {}, it.comments.map(c => h('li', {}, h('p', {}, h('strong', {}, personName(c.author)), ' · ', h('span', { class: 'muted' }, fmtDate(c.created_at))), h('p', { class: 'comment-body' }, c.body),
      c.can_delete ? h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('items.comment_delete_title'), t('items.comment_delete_text'), t('delete'), async () => { await del(`/lists/${id}/comments/${c.id}`); announce(t('items.comment_deleted')); reload(); }) },
        t('delete'), h('span', { class: 'sr-only' }, ` ${t('items.comment_of', { name: personName(c.author) })}`)) : null))) : null,
    state.me && (list.can_enter || list.can_manage) && !list.settings?.anonymous && !list.settings?.secret ? [field(t('items.comment_new', { title: name }), body), cErr,
      h('button', { class: 'btn small', onclick: async () => {
        try { await post(`/lists/${id}/items/${it.id}/comments`, { body: body.value }); announce(t('items.comment_added')); reload(); } catch (e) { formError(cErr, e); }
      } }, t('items.comment_send'))] : null);
}

const dateText = (it) => {
  const f = it.all_day ? fmtDay : fmtDate; // whole days: without time and time zone
  return (it.ends_at ? t('dates.range', { from: f(it.starts_at), to: f(it.ends_at) }) : f(it.starts_at)) + (it.title ? ` – ${it.title}` : '');
};

/** Dialog for a proposed date; onSave (new list, not saved yet) takes the date instead of the server. */
/** A list of options, each added and changed in a small dialog, removed and moved with buttons:
 *  the same for answer options and for the choices of a column. Nothing counts as added before
 *  its dialog is saved. cfg: title, level, help, items, min, max, nameOf(item), text(item),
 *  form(item) -> { nodes, read(others) } (read marks a wrong field and gives null), keys: i18n prefix
 *  (add, add_title, edit_title, added, changed, removed, none), onChange(items). */
function optionList(cfg) {
  const items = [...cfg.items];
  const K = (k, vars) => t(`${cfg.keys}.${k}`, vars);
  const titleId = uid('opts');
  const ul = h('ul', { class: 'option-list', 'aria-labelledby': titleId });
  const none = h('p', { class: 'muted' }, K('none'));
  const addBtn = h('button', { type: 'button', class: 'btn', onclick: () => edit(-1) }, K('add'));
  const changed = () => { markDirty(); cfg.onChange?.(items); };
  const small = (label, name, onclick, cls = '') => h('button', { type: 'button', class: `btn small ${cls}`, onclick }, label, h('span', { class: 'sr-only' }, ` ${name}`));
  const focusRow = (i, which = 'edit') => {
    const li = ul.children[Math.min(i, items.length - 1)];
    (li?.querySelector(`[data-act="${which}"]`) || li?.querySelector('[data-act="edit"]') || addBtn).focus();
  };
  const draw = () => {
    ul.replaceChildren(...items.map((it, i) => {
      const name = cfg.nameOf(it);
      const act = (b, a) => { b.dataset.act = a; return b; };
      return h('li', {}, h('span', { class: 'option-text' }, cfg.text(it)), h('span', { class: 'row-actions' },
        act(small(t('edit'), name, () => edit(i)), 'edit'),
        i > 0 ? act(small(t('items.up'), name, () => move(i, -1)), 'up') : null,
        i < items.length - 1 ? act(small(t('items.down'), name, () => move(i, 1)), 'down') : null,
        items.length > (cfg.min || 0) ? act(small(t('delete'), name, () => remove(i), 'danger'), 'remove') : null));
    }));
    none.hidden = items.length > 0;
    addBtn.hidden = items.length >= cfg.max;
  };
  const move = (i, d) => {
    [items[i], items[i + d]] = [items[i + d], items[i]];
    draw(); changed(); announce(t('items.moved')); focusRow(i + d, d < 0 ? 'up' : 'down');
  };
  const remove = (i) => {
    const [gone] = items.splice(i, 1);
    draw(); changed(); announce(K('removed', { name: cfg.nameOf(gone) }));
    if (items.length) focusRow(i); else addBtn.focus();
  };
  function edit(i) {
    const it = i >= 0 ? items[i] : null;
    const f = cfg.form(it);
    const err = errBox();
    const dlg = dialog(it ? K('edit_title', { name: cfg.nameOf(it) }) : K('add_title'), [...f.nodes, err], [
      h('button', { type: 'button', class: 'btn primary', onclick: () => {
        try {
          const next = f.read(items.filter(x => x !== it));
          if (next === null) return; // the field shows the error
          if (it) items[i] = next; else items.push(next);
          dlg.close(); draw(); changed();
          announce(K(it ? 'changed' : 'added', { name: cfg.nameOf(next) }));
          if (it) focusRow(i); else if (addBtn.hidden) focusRow(items.length - 1); else addBtn.focus();
        } catch (e) { formError(err, e); }
      } }, t(it ? 'dialog.apply' : 'dialog.add')),
      h('button', { type: 'button', class: 'btn', onclick: () => dlg.close() }, t('cancel'))]);
  }
  draw();
  const box = h('section', { class: 'option-box' }, h(cfg.level, { id: titleId }, cfg.title), cfg.help ? h('p', { class: 'help' }, cfg.help) : null, none, ul, addBtn);
  return { box, items };
}

/** Editor for answer options; collect() gives them for the API. */
function answersEditor(initial, level, help) {
  const toItem = (a) => ({ id: a.id, counts: !!a.counts, label: a.label || '', builtin: a.label === '' && a.id ? t('dates.a_' + a.id) : null });
  const ed = optionList({
    title: t('answers.title'), level, help, keys: 'answers', min: 1, max: 6,
    items: (initial?.length ? initial : DEFAULT_ANSWERS).map(toItem),
    nameOf: (a) => a.label || a.builtin || '',
    text: (a) => (a.label || a.builtin) + (a.counts ? ` (${t('answers.counts_short')})` : ''),
    form: (a) => {
      const label = h('input', { type: 'text', maxlength: '40', value: a ? a.label || a.builtin || '' : '' });
      const counts = h('input', { type: 'checkbox', checked: !!a?.counts });
      return { nodes: [field(t('answers.label'), label, { required: true }), field(t('answers.counts'), counts, { help: t('answers.counts_help') })],
        read: (others) => {
          const name = label.value.trim();
          const twice = others.some(o => (o.label || o.builtin || '').toLowerCase() === name.toLowerCase());
          setFieldError(label, !name ? t('answers.empty') : twice ? t('answers.twice') : '');
          if (!name || twice) { label.focus(); return null; }
          const builtin = a?.builtin ?? null;
          return { id: a?.id, counts: counts.checked, builtin, label: builtin !== null && name === builtin ? '' : name };
        } };
    },
  });
  const collect = () => ed.items.map(a => ({ id: a.id, counts: a.counts, label: a.label }));
  return { box: ed.box, collect };
}

/** Add or change a point of a survey; complex surveys also set the point's answer options. */
const QUESTION_KINDS = ['choice', 'choices', 'yesno', 'scale', 'slider', 'number', 'date', 'text', 'textarea', 'section', 'page'];
const isChoiceKind = (k) => !k || k === 'choice' || k === 'choices' || k === 'yesno';
const isValueKind = (k) => ['scale', 'slider', 'number', 'date', 'text', 'textarea'].includes(k);

function pointDialog(list, it, reload, onSave, complex, pages) {
  const title = h('input', { type: 'text', maxlength: '200', value: it?.title || '' });
  const desc = h('textarea', { maxlength: '2000', rows: '2' }, it?.description || '');
  const cap = h('input', { type: 'number', min: '0', max: '10000', step: '1', inputmode: 'numeric', value: it?.capacity || '' });
  const ed = complex ? answersEditor(it && isChoiceKind(it.kind) && it.kind !== 'yesno' ? it.answers : null, 'h3', t('survey.answers_help')) : null;
  // questionnaire: kind of question, required, limits of scale, slider and number; page breaks only with pages
  const kinds = QUESTION_KINDS.filter(k => k !== 'page' || pages || it?.kind === 'page');
  const kind = h('select', {}, kinds.map(k => h('option', { value: k, selected: (it?.kind || 'choice') === k }, t('q.kind.' + k))));
  const required = h('input', { type: 'checkbox', checked: !!it?.required });
  const cfg = it?.config || {};
  const sMin = h('select', {}, ['0', '1'].map(x => h('option', { value: x, selected: String(cfg.min ?? 1) === x }, x)));
  const sMax = h('input', { type: 'number', min: '2', max: '10', step: '1', inputmode: 'numeric', value: String(it?.kind === 'scale' ? cfg.max ?? 5 : 5) });
  const sLow = h('input', { type: 'text', maxlength: '50', value: it?.kind === 'scale' ? cfg.low || '' : '' });
  const sHigh = h('input', { type: 'text', maxlength: '50', value: it?.kind === 'scale' ? cfg.high || '' : '' });
  const isSlider = it?.kind === 'slider';
  const rMin = h('input', { type: 'number', step: 'any', inputmode: 'decimal', value: String(isSlider ? cfg.min ?? 0 : 0) });
  const rMax = h('input', { type: 'number', step: 'any', inputmode: 'decimal', value: String(isSlider ? cfg.max ?? 100 : 100) });
  const rStep = h('input', { type: 'number', step: 'any', min: '0', inputmode: 'decimal', value: String(isSlider ? cfg.step ?? 1 : 1) });
  const rLow = h('input', { type: 'text', maxlength: '50', value: isSlider ? cfg.low || '' : '' });
  const rHigh = h('input', { type: 'text', maxlength: '50', value: isSlider ? cfg.high || '' : '' });
  const nMin = h('input', { type: 'number', step: 'any', inputmode: 'decimal', value: it?.kind === 'number' ? cfg.min ?? '' : '' });
  const nMax = h('input', { type: 'number', step: 'any', inputmode: 'decimal', value: it?.kind === 'number' ? cfg.max ?? '' : '' });
  const titleField = field(t('survey.point'), title, { required: true });
  const descField = field(t('items.description'), desc);
  const capField = field(t('dates.capacity'), cap, { help: t('survey.capacity_help') });
  const reqField = field(t('q.required'), required, { help: t('q.required_help') });
  const pageNote = h('p', { class: 'help' }, t('q.page_help'));
  const scaleBox = h('fieldset', {}, h('legend', {}, t('q.scale_legend')), h('div', { class: 'inline-fields' }, field(t('q.scale_min'), sMin), field(t('q.scale_max'), sMax)),
    field(t('q.scale_low'), sLow, { help: t('q.scale_low_help') }), field(t('q.scale_high'), sHigh));
  const sliderBox = h('fieldset', {}, h('legend', {}, t('q.slider_legend')),
    h('div', { class: 'inline-fields' }, field(t('q.slider_min'), rMin), field(t('q.slider_max'), rMax), field(t('q.slider_step'), rStep)),
    field(t('q.slider_low'), rLow, { help: t('q.scale_low_help') }), field(t('q.slider_high'), rHigh));
  const numberBox = h('fieldset', {}, h('legend', {}, t('q.number_legend')), h('div', { class: 'inline-fields' }, field(t('q.number_min'), nMin), field(t('q.number_max'), nMax)));
  const sync = () => {
    const k = kind.value;
    const brk = k === 'page'; // a page break has nothing to fill in: the next question brings title and text
    titleField.querySelector('label').firstChild.textContent = t(k === 'section' ? 'q.heading' : complex ? 'q.question' : 'survey.point');
    titleField.hidden = descField.hidden = brk;
    title.required = !brk;
    pageNote.hidden = !brk;
    if (ed) ed.box.hidden = !(isChoiceKind(k) && k !== 'yesno');
    capField.hidden = !isChoiceKind(k);
    reqField.hidden = k === 'section' || brk;
    scaleBox.hidden = k !== 'scale';
    sliderBox.hidden = k !== 'slider';
    numberBox.hidden = k !== 'number';
  };
  kind.addEventListener('change', sync);
  const err = errBox();
  const dlg = dialog(it ? (it.kind === 'page' ? t('q.page_edit') : t('survey.edit_title', { title: it.title })) : complex ? t('q.add') : t('survey.add'), [
    complex ? field(t('q.kind'), kind, { help: t(pages ? 'q.kind_help' : 'q.kind_help_nopages') }) : null, pageNote,
    titleField, descField,
    complex ? reqField : null, capField, ed?.box, complex ? scaleBox : null, complex ? sliderBox : null, complex ? numberBox : null, err], [
    h('button', { class: 'btn primary', onclick: async () => {
      const k = complex ? kind.value : 'choice';
      const brk = k === 'page';
      const body = { title: brk ? '' : title.value.trim(), description: brk ? '' : desc.value.trim(), capacity: isChoiceKind(k) && cap.value !== '' ? Number(cap.value) : 0 };
      if (complex) {
        body.kind = k;
        body.required = required.checked && !['section', 'page'].includes(k);
        if (k === 'scale') body.config = { min: Number(sMin.value), max: Number(sMax.value), low: sLow.value.trim(), high: sHigh.value.trim() };
        if (k === 'slider') body.config = { min: Number(rMin.value), max: Number(rMax.value), step: Number(rStep.value), low: rLow.value.trim(), high: rHigh.value.trim() };
        if (k === 'number') body.config = { min: nMin.value === '' ? undefined : Number(nMin.value), max: nMax.value === '' ? undefined : Number(nMax.value) };
      }
      if (ed && isChoiceKind(k) && k !== 'yesno') body.answers = ed.collect();
      try {
        if (!body.title && !brk) throw new ApiError(400, 'bad_request', 'err.item_title');
        if (!Number.isInteger(body.capacity) || body.capacity < 0 || body.capacity > 10000) throw new ApiError(400, 'bad_request', 'err.capacity');
        if (k === 'slider') {
          const { min, max, step } = body.config, n = (max - min) / step;
          if ([min, max, step].some(x => !Number.isFinite(x)) || max <= min || step <= 0 || n > 10000 || Math.abs(n - Math.round(n)) > 1e-9) throw new ApiError(400, 'bad_request', 'err.question_slider');
        }
        if (onSave) { dlg.close(); onSave(body); return; }
        if (it) await put(`/lists/${list.id}/items/${it.id}`, body); else await post(`/lists/${list.id}/items`, body);
        dlg.close(); announce(t('saved')); reload();
      } catch (e) { formError(err, e); }
    } }, stagedLabel(onSave, it)),
    h('button', { class: 'btn', onclick: () => dlg.close() }, t('cancel'))]);
  sync();
  (complex ? kind : title).focus();
}

function dateDialog(list, it, reload, onSave) {
  // whole days (without time) or a time of day; a new date starts like the last one
  const allDay = h('input', { type: 'checkbox', checked: it ? !!it.all_day : !!state.lastAllDay });
  const start = h('input', { type: 'datetime-local' });
  const end = h('input', { type: 'datetime-local' });
  const title = h('input', { type: 'text', maxlength: '200', value: it?.title || '' });
  const desc = h('textarea', { maxlength: '2000', rows: '2' }, it?.description || '');
  const cap = h('input', { type: 'number', min: '0', max: '10000', step: '1', inputmode: 'numeric', value: it ? (it.capacity || '') : (state.lastCapacity || '') });
  const startField = field(t('dates.start'), start, { required: true });
  const endField = field(t('dates.end'), end, { help: t('dates.end_help') });
  const setLabel = (f, text) => { f.querySelector('label').firstChild.textContent = text; };
  const setHelp = (f, text) => { const p = f.querySelector('.help'); if (p) p.textContent = text; };
  let days = allDay.checked;
  if (days) { start.type = end.type = 'date'; start.value = toDayInput(it?.starts_at); end.value = toDayInput(it?.ends_at); }
  else { start.value = toLocalInput(it?.starts_at); end.value = toLocalInput(it?.ends_at); }
  const sync = () => {
    if (allDay.checked !== days) { // keep the day when switching
      days = allDay.checked;
      for (const el of [start, end]) {
        const v = el.value;
        el.type = days ? 'date' : 'datetime-local';
        el.value = !v ? '' : days ? v.slice(0, 10) : `${v}T${el === start ? '09:00' : '10:00'}`;
      }
    }
    setLabel(startField, t(days ? 'dates.day' : 'dates.start'));
    setLabel(endField, t(days ? 'dates.last_day' : 'dates.end'));
    setHelp(endField, t(days ? 'dates.last_day_help' : 'dates.end_help'));
  };
  allDay.addEventListener('change', sync);
  const err = errBox();
  const dlg = dialog(it ? t('dates.edit_title') : t('dates.add'), [
    field(t('dates.all_day'), allDay, { help: t('dates.all_day_help') }), startField, endField,
    field(t('dates.note'), title, { help: t('dates.note_help') }), field(t('dates.capacity'), cap, { help: t('dates.capacity_help') }),
    field(t('items.description'), desc), err], [
    h('button', { class: 'btn primary', onclick: async () => {
      const from = days ? fromDayInput : fromLocalInput;
      const body = { title: title.value.trim(), description: desc.value.trim(), all_day: days, starts_at: from(start.value), ends_at: from(end.value),
        capacity: cap.value === '' ? 0 : Number(cap.value) };
      if (days && body.ends_at === body.starts_at) body.ends_at = null; // one day
      try {
        if (!Number.isInteger(body.capacity) || body.capacity < 0 || body.capacity > 10000) throw new ApiError(400, 'bad_request', 'err.capacity');
        state.lastCapacity = body.capacity || ''; // the next date gets the same number of places
        state.lastAllDay = days;
        if (onSave) {
          if (!body.starts_at || (body.ends_at && new Date(body.ends_at) <= new Date(body.starts_at))) throw new ApiError(400, 'bad_request', 'err.date_times');
          dlg.close(); onSave(body); return;
        }
        if (it) await put(`/lists/${list.id}/items/${it.id}`, body); else await post(`/lists/${list.id}/items`, body);
        dlg.close(); announce(t('saved')); reload();
      } catch (e) { formError(err, e); }
    } }, stagedLabel(onSave, it)),
    h('button', { class: 'btn', onclick: () => dlg.close() }, t('cancel'))]);
  sync();
  start.focus();
}

/** The view someone chose for a kind of list (kept in the browser), else the default. */
function savedView(key, views, def) {
  const v = localStorage.getItem(key);
  return views.includes(v) ? v : def;
}

/** Radio buttons to switch the view; the choice stays in the browser. */
function viewSwitch(key, views, current, rerender) {
  return h('fieldset', { class: 'inline view-switch no-print' }, h('legend', {}, t('dates.view')),
    views.map(k => {
      const r = h('input', { type: 'radio', name: key, id: `${key}-${k}`, value: k, checked: current === k });
      r.addEventListener('change', () => { localStorage.setItem(key, k); rerender(r.id); });
      return field(t('dates.view_' + k), r);
    }));
}

// date finding: answer options (own labels or the built-in yes, maybe, no)
const DEFAULT_ANSWERS = [{ id: 'yes', label: '', counts: true }, { id: 'maybe', label: '', counts: false }, { id: 'no', label: '', counts: false }];
const ansLabel = (a) => (a ? a.label || t('dates.a_' + a.id) : '');
const answersOf = (v, it) => (it?.answers?.length ? it.answers : v.answers); // complex surveys: own answers per point
const ansOf = (v, id, it) => answersOf(v, it).find(a => a.id === id);
// texts that differ between date finding and surveys
const SURVEY_KEYS = ['add', 'delete_text', 'delete_title', 'empty', 'full_hidden_1', 'full_hidden_n', 'list', 'table_caption', 'table_help'];
const myAnswers = (it) => it.my_answers || (it.my_answer ? [it.my_answer] : []);
const myPromise = (v, it) => myAnswers(it).some(a => ansOf(v, a, it)?.counts);
const theirAnswers = (c) => c.answers || (c.answer ? [c.answer] : []);

async function showDates(v, focusId) {
  const list = v.list, id = list.id;
  const reload = (fid) => showChecklist(id, fid);
  const survey = v.model === 'survey';
  const ltDef = state.site.list_types.find(x => x.id === list.type);
  const complex = survey && !!ltDef?.item_answers;
  const pagesType = complex && !!ltDef?.pages; // questionnaire: filled in page by page
  const D = (k, vars) => t((survey && SURVEY_KEYS.includes(k) ? 'survey.' : 'dates.') + k, vars);
  const nums = numberItems(v);
  const nameOf = (it) => numberedTitle(nums, it, survey ? it.title : dateText(it));
  const editDialog = (it) => (survey ? pointDialog(list, it, reload, null, complex, pagesType) : dateDialog(list, it, reload));
  const chosen = v.items.find(it => it.chosen);
  const parts = [h('p', { class: 'muted no-print' }, listStatus(list), ' · ', t('list.by', { owner: list.owner }))];
  if (chosen) parts.push(h('p', { class: 'notice chosen', role: 'status' }, t('dates.fixed', { date: dateText(chosen) }), ' ',
    h('a', { href: `/api/v1/lists/${id}/event.ics`, download: 'termin.ics' }, t('dates.ics'))));
  if (list.description) parts.push(h('p', { class: 'description' }, list.description));
  parts.push(...listActions(list));
  if (!state.me) parts.push(h('p', {}, list.allow_guests ? t('list.guest_hint') : t('list.login_hint')), ...loginForm({ list: list.allow_guests ? id : '', next: `/l/${id}` }));
  if (pagesType && v.items.some(it => isChoiceKind(it.kind) || isValueKind(it.kind)) && v.items.some(it => it.may_check)) {
    const answered = v.items.some(it => myAnswers(it).length || it.my_value);
    parts.push(h('p', { class: 'no-print' }, h('a', { class: 'btn primary', href: `#/l/${id}/fill` }, answered ? t('fill.change') : t('fill.start'))));
  }
  if (list.can_manage || v.may_propose) parts.push(h('p', { class: 'no-print' }, h('button', { class: complex ? 'btn' : 'btn primary', onclick: () => editDialog(null) }, complex ? t('q.add') : D('add'))));
  if (v.results_hidden) parts.push(h('p', { class: 'notice' }, t('dates.results_hidden')));
  // full dates are hidden for those without a place (managers see them)
  // page breaks only matter while filling in (and in the edit form), not in the overview
  const items = v.items.filter(it => it.kind !== 'page' && (!it.full || myPromise(v, it) || list.can_manage || it.chosen));
  const hiddenFull = v.items.filter(it => it.kind !== 'page').length - items.length;
  if (hiddenFull) parts.push(h('p', { class: 'notice' }, D(hiddenFull === 1 ? 'full_hidden_1' : 'full_hidden_n', { n: hiddenFull })));
  // view: list, grid or table; the default comes from the list, everyone may switch
  const viewKey = survey ? 'tt-survey-view' : 'tt-dates-view';
  const views = ['list', 'grid', 'table', 'chart'];
  const view = savedView(viewKey, views, views.includes(v.default_view) ? v.default_view : 'list');
  if (items.length) parts.push(viewSwitch(viewKey, views, view, (fid) => showDates(v, fid)));
  // answers the caller may pick for a date (full dates offer no counting answer to newcomers)
  const choices = (it) => answersOf(v, it).filter(a => !(a.counts && it.full && !myPromise(v, it))).map(a => a.id);
  const options = (it) => ['', ...choices(it)]; // '' = no answer
  const answerText = (a, it) => (a ? ansLabel(ansOf(v, a, it)) : t('dates.a_none'));
  const answersText = (list, it) => (list.length ? list.map(a => answerText(a, it)).join(', ') : t('dates.a_none'));
  // with several answers allowed each answer is set or removed on its own (checked)
  const multi = (it) => (complex ? it.kind === 'choices' : v.multiple); // questionnaire: per question
  const save = async (it, a, focus, checked) => {
    const label = nameOf(it);
    const body = multi(it) ? { answer: a, checked: !!checked } : { answer: checked === false ? '' : a };
    const msg = checked === false ? t('dates.unanswered', { date: label, answer: answerText(a, it) }) : t('dates.answered', { date: label, answer: answerText(a, it) });
    try { await put(`/lists/${id}/items/${it.id}/answer`, body); announce(msg); reload(focus); }
    catch (e) { announce(errText(e)); reload(focus); }
  };
  // the ways to answer one date: a toggle button (only one answer), check boxes (several allowed) or radio buttons
  const answerControls = (it, idp, dateLabel) => {
    const mine = myAnswers(it);
    if (answersOf(v, it).length === 1) {
      const a = answersOf(v, it)[0].id, on = mine.includes(a);
      if (!on && !choices(it).length) return null;
      return [h('button', { type: 'button', class: 'btn toggle', id: `${idp}-toggle`, 'aria-pressed': String(on), onclick: (ev) => save(it, a, ev.currentTarget.id, !on) },
        answerText(a, it), dateLabel ? h('span', { class: 'sr-only' }, ` ${dateLabel}`) : null)];
    }
    if (multi(it)) {
      const ids = [...new Set([...choices(it), ...mine])];
      return ids.map(a => {
        const c = h('input', { type: 'checkbox', id: `${idp}-${a}`, value: a, checked: mine.includes(a) });
        c.addEventListener('change', () => save(it, a, c.id, c.checked));
        return h('div', { class: 'field check' }, c, h('label', { for: c.id }, answerText(a, it), dateLabel ? h('span', { class: 'sr-only' }, ` ${dateLabel}`) : null));
      });
    }
    return null;
  };
  const facts = (it) => {
    const f = [v.results_hidden ? null : answersOf(v, it).map(a => `${ansLabel(a)} ${it.counts?.[a.id] || 0}`).join(' · ')];
    if (it.capacity) f.push(it.full ? t('dates.full') : v.results_hidden ? t('dates.places_n', { n: it.capacity }) : t('dates.places_free', { free: it.capacity - it.yes, n: it.capacity }));
    if (it.chosen) f.push(t('dates.chosen'));
    else if (it.best) f.push(t('dates.best'));
    const top = complex && !v.results_hidden ? topAnswers(v, it) : [];
    if (top.length) f.push(t('survey.top', { answer: top.map(a => ansLabel(a)).join(', ') }));
    return f.filter(Boolean).join(' · ');
  };
  // questionnaire: table and chart show the choice questions; free answers are in the list view
  const choiceItems = complex ? items.filter(it => isChoiceKind(it.kind)) : items;
  if ((view === 'chart' || view === 'table') && choiceItems.length < items.length) parts.push(h('p', { class: 'notice' }, t('q.free_in_list')));
  if (!items.length) parts.push(h('p', { class: 'notice' }, D('empty')));
  else if (view === 'chart') parts.push(answersChart(v, choiceItems, nameOf, complex));
  else if (view === 'table') parts.push(datesTable(v, choiceItems, { options, answersText, answerControls, save, facts, nameOf, D }));
  else {
    const manage = (it, label) => list.can_manage ? h('div', { class: 'row-actions' },
      h('button', { class: 'btn small', onclick: () => editDialog(it) }, t('edit'), h('span', { class: 'sr-only' }, ` ${label}`)),
      h('button', { class: 'btn small danger', onclick: () => confirmDialog(D('delete_title'), D('delete_text', { date: label }), t('delete'), async () => { await del(`/lists/${id}/items/${it.id}`); announce(t('items.deleted')); reload(); }) },
        t('delete'), h('span', { class: 'sr-only' }, ` ${label}`))) : null;
    const li = items.map(it => {
      if (complex && (it.kind === 'section')) { // structure of the questionnaire
        const label = it.title || t('q.kind.page');
        return h('li', { class: 'q-section' }, h('h2', {}, it.title),
          it.description ? h('p', { class: 'description' }, it.description) : null, manage(it, label));
      }
      if (complex && isValueKind(it.kind)) return valueQuestion(v, it, { reload, manage, commentsBlock: (lbl) => commentsBlock(list, it, lbl, reload) });
      const label = nameOf(it);
      const stateId = `date-${it.id}-state`;
      const special = it.may_check ? answerControls(it, `date-${it.id}`, '') : null;
      const group = !it.may_check ? (myAnswers(it).length ? h('p', {}, t('dates.your_answer_is', { answer: answersText(myAnswers(it), it) })) : null)
        : answersOf(v, it).length === 1 ? (special ? h('div', { class: 'answers', role: 'group', 'aria-label': t('dates.your_answer'), 'aria-describedby': stateId }, special) : null)
          : h('fieldset', { class: 'inline answers', 'aria-describedby': stateId }, h('legend', {}, t('dates.your_answer')),
            special || options(it).map(a => {
              const r = h('input', { type: 'radio', name: `date-${it.id}`, id: `date-${it.id}-${a || 'none'}`, value: a, checked: it.my_answer === a });
              r.addEventListener('change', () => save(it, a, r.id));
              return field(answerText(a, it), r);
            }));
      return h('li', { class: 'item card' + (it.chosen ? ' done' : '') },
        h('h2', { class: 'h3' }, it.best && !it.chosen ? bestBall() : null, label, complex && it.required ? requiredMark() : null),
        h('p', { id: stateId, class: 'muted' }, facts(it)),
        it.description ? h('p', { class: 'description' }, it.description) : null,
        group,
        it.checkers.length && !v.results_hidden ? h('p', { class: 'muted' }, t('dates.who', { names: it.checkers.map(c => `${personName(c)}: ${answersText(theirAnswers(c), it)}`).join('; ') })) : null,
        list.can_manage ? h('div', { class: 'row-actions' },
          survey ? null : it.chosen ? h('button', { class: 'btn small', onclick: async () => { await post(`/lists/${id}/choose`, { item: 0 }); announce(t('dates.unfixed')); reload(); } }, t('dates.unfix'))
            : h('button', { class: 'btn small', onclick: () => confirmDialog(t('dates.fix_title'), t('dates.fix_text', { date: label }), t('dates.fix'), async () => { await post(`/lists/${id}/choose`, { item: it.id }); announce(t('dates.fixed', { date: label })); reload(); }) },
              t('dates.fix'), h('span', { class: 'sr-only' }, ` ${label}`)),
          h('button', { class: 'btn small', onclick: () => editDialog(it) }, t('edit'), h('span', { class: 'sr-only' }, ` ${label}`)),
          h('button', { class: 'btn small danger', onclick: () => confirmDialog(D('delete_title'), D('delete_text', { date: label }), t('delete'), async () => { await del(`/lists/${id}/items/${it.id}`); announce(t('items.deleted')); reload(); }) },
            t('delete'), h('span', { class: 'sr-only' }, ` ${label}`)))
          : it.own ? h('div', { class: 'row-actions' }, // own proposal (others may propose)
            h('button', { class: 'btn small', onclick: () => editDialog(it) }, t('edit'), h('span', { class: 'sr-only' }, ` ${label}`)),
            h('button', { class: 'btn small danger', onclick: () => confirmDialog(D('delete_title'), D('delete_text', { date: label }), t('delete'), async () => { await del(`/lists/${id}/items/${it.id}`); announce(t('items.deleted')); reload(); }) },
              t('delete'), h('span', { class: 'sr-only' }, ` ${label}`))) : null,
        commentsBlock(list, it, label, reload));
    });
    parts.push(h('ul', { class: view === 'grid' ? 'items grid' : 'items', 'aria-label': D('list') }, li));
  }
  if (!survey && list.columns?.length) parts.push(await extraQuestions(list, () => reload()));
  page(list.title, ...parts);
  if (focusId) document.getElementById(focusId)?.focus();
}

/** Date finding: extra questions (the columns of the list), answered once per person. */
async function extraQuestions(list, reload) {
  const { entries } = await get(`/lists/${list.id}/entries`);
  const mine = entries.find(e => e.mine) || null;
  return h('section', { class: 'extra-questions' }, h('h2', {}, t('xq.title')),
    state.me && list.can_enter ? entryForm(list, mine, reload, { level: 'h3', title: t('xq.yours'), noCancel: true }) : null,
    entriesTable(list, entries, reload, { level: 'h3', heading: t('xq.answers'), noEdit: true }));
}

// ------------------------------------------------------------ questionnaire, page by page

/** The pages of a questionnaire: "New page" starts a page; with one_per_page every question is a page
 *  (a section goes with the question after it). */
function questionPages(v) {
  const per = !!v.list.settings.one_per_page;
  const pages = [];
  let cur = { title: '', items: [] }, intro = [];
  const close = () => { if (cur.items.length) pages.push(cur); cur = { title: '', items: [] }; };
  for (const it of v.items) {
    if (it.kind === 'page') { close(); cur.title = it.title; continue; }
    if (it.kind === 'section') { if (per) intro.push(it); else cur.items.push(it); continue; }
    if (per) { close(); cur.items.push(...intro, it); intro = []; close(); } else cur.items.push(it);
  }
  cur.items.push(...intro);
  close();
  return pages.filter(pg => pg.items.some(it => it.kind !== 'section'));
}

const answeredQ = (it) => (isValueKind(it.kind) ? !!it.my_value : myAnswers(it).length > 0);

async function fillView(id, n) {
  const v = await get(`/lists/${id}/items`);
  const list = v.list;
  if (v.model !== 'survey' || !state.site.list_types.find(x => x.id === list.type)?.pages) return page(t('notfound.title'), h('p', {}, t('notfound.text')));
  numberItems(v);
  const pages = questionPages(v);
  if (!pages.length || !v.items.some(it => it.may_check)) return page(list.title, h('p', { class: 'notice' }, t('fill.nothing')), h('p', {}, h('a', { href: `#/l/${id}` }, t('fill.back_to_list'))));
  n = Math.min(Math.max(1, n), pages.length);
  const pg = pages[n - 1];
  const questions = pg.items.filter(it => it.kind !== 'section');
  const pending = new Set();
  const failed = new Set(); // questions whose last save failed: the page does not go on until fixed
  let pointerAt = 0; // last tap or click: only then the page may go on by itself
  const auto = list.settings.auto_advance !== false && questions.length === 1 && ['choice', 'yesno', 'scale'].includes(questions[0].kind) && n < pages.length;
  const go = (to) => { location.hash = to; };
  const track = (promise) => { pending.add(promise); promise.finally(() => pending.delete(promise)); return promise; };
  const errFor = (it) => document.getElementById(`fq-${it.id}-err`);
  const showErr = (it, msg) => { const e = errFor(it); if (e) { e.textContent = msg; e.hidden = !msg; } };
  const answered = async (it, ev) => {
    showErr(it, '');
    if (auto && ev && Date.now() - pointerAt < 1500 && answeredQ(it)) {
      await Promise.allSettled([...pending]);
      announce(t('fill.auto_next', { n: n + 1, total: pages.length }));
      go(`#/l/${id}/fill/${n + 1}`);
    }
  };
  const saveChoice = (it, a, checked, ev) => track((async () => {
    const multi = it.kind === 'choices';
    const before = myAnswers(it);
    it.my_answers = multi ? (checked ? [...new Set([...before, a])] : before.filter(x => x !== a)) : (a ? [a] : []);
    try {
      await put(`/lists/${id}/items/${it.id}/answer`, multi ? { answer: a, checked } : { answer: a });
      announce(t('q.saved', { q: it.title }));
      failed.delete(it);
      return true;
    } catch (e) {
      it.my_answers = before;
      for (const inp of document.querySelectorAll(`[name="fq-${it.id}"]`)) inp.checked = before.includes(inp.value); // show what is saved
      failed.add(it); showErr(it, errText(e)); announce(errText(e)); return false;
    }
  })()).then(ok => ok && answered(it, ev)); // after the save left the pending set
  const saveValue = (it, value, input, ev) => track((async () => {
    const before = it.my_value || '';
    it.my_value = value;
    try {
      await put(`/lists/${id}/items/${it.id}/response`, { value });
      announce(value === '' ? t('q.removed', { q: it.title }) : t('q.saved', { q: it.title }));
      // a save error goes away now; "please answer" stays until the next check, so nothing jumps under the pointer
      if (failed.delete(it) && input) setFieldError(input, '');
      return true;
    } catch (e) {
      it.my_value = before;
      failed.add(it);
      if (input) setFieldError(input, errText(e)); else showErr(it, errText(e));
      announce(errText(e)); return false;
    }
  })()).then(ok => ok && answered(it, ev));
  const block = (it) => {
    if (it.kind === 'section') return h('section', { class: 'q-intro' }, h('h2', {}, it.title), it.description ? h('p', { class: 'description' }, it.description) : null);
    const idp = `fq-${it.id}`;
    const err = h('p', { class: 'error', id: `${idp}-err`, hidden: true });
    const desc = it.description ? h('p', { class: 'help', id: `${idp}-desc` }, it.description) : null;
    const described = [desc ? `${idp}-desc` : null, `${idp}-err`].filter(Boolean).join(' ');
    const legend = h('legend', {}, shownTitle(it), it.required ? requiredMark() : null);
    const cfg = it.config || {};
    if (!it.may_check) return h('div', { class: 'card q-fill' }, h('h2', { class: 'h3' }, shownTitle(it)), h('p', {}, answeredQ(it) ? t('fill.closed_answered') : t('fill.closed')));
    if (it.kind === 'slider') return h('div', { class: 'card q-fill' }, sliderControl(it, idp, shownTitle(it), { save: (x, input) => saveValue(it, x, input, null), help: it.description, required: it.required }));
    if (isChoiceKind(it.kind) || it.kind === 'scale') {
      const multi = it.kind === 'choices';
      let opts;
      if (it.kind === 'scale') { opts = []; for (let x = cfg.min ?? 1; x <= (cfg.max ?? 5); x++) opts.push({ id: String(x), text: String(x) }); }
      else opts = answersOf(v, it).map(a => ({ id: a.id, text: ansLabel(a) }));
      const mine = it.kind === 'scale' ? [it.my_value || ''] : myAnswers(it);
      const inputs = opts.map(o => {
        const inp = h('input', { type: multi ? 'checkbox' : 'radio', name: idp, id: `${idp}-${o.id}`, value: o.id, checked: mine.includes(o.id) });
        inp.addEventListener('change', (ev) => {
          if (it.kind === 'scale') saveValue(it, o.id, null, ev); else saveChoice(it, o.id, multi ? inp.checked : true, ev);
        });
        return field(o.text, inp);
      });
      return h('fieldset', { class: 'card q-fill answers' + (it.kind === 'scale' ? ' scale' : ''), 'aria-describedby': described },
        legend, desc, it.kind === 'scale' && (cfg.low || cfg.high) ? h('p', { class: 'help' }, t('q.scale_ends', { min: cfg.min ?? 1, low: cfg.low || '–', max: cfg.max ?? 5, high: cfg.high || '–' })) : null,
        multi ? h('p', { class: 'help' }, t('fill.several')) : null, inputs, err);
    }
    const attrs = { id: `${idp}-in`, autocomplete: 'off', required: it.required || undefined };
    const input = it.kind === 'textarea' ? h('textarea', { ...attrs, maxlength: '5000', rows: '5' }, it.my_value || '')
      : it.kind === 'text' ? h('input', { ...attrs, type: 'text', maxlength: '500', value: it.my_value || '' })
        : it.kind === 'date' ? h('input', { ...attrs, type: 'date', value: it.my_value || '' })
          : h('input', { ...attrs, type: 'number', step: 'any', inputmode: 'decimal', min: cfg.min ?? undefined, max: cfg.max ?? undefined, value: it.my_value || '' });
    input.addEventListener('change', () => {
      if (input.validity?.badInput) { failed.add(it); setFieldError(input, t('err.value_number')); return; }
      saveValue(it, input.value, input, null);
    });
    const help = [it.description, it.kind === 'number' && (cfg.min != null || cfg.max != null) ? t('q.number_range', { min: cfg.min ?? '–', max: cfg.max ?? '–' }) : null].filter(Boolean).join(' ');
    return h('div', { class: 'card q-fill' }, field(shownTitle(it), input, { help: help || undefined, required: it.required }));
  };
  const summary = h('div', { class: 'error-summary', role: 'alert', tabindex: '-1', hidden: true });
  const check = async () => {
    // text fields save when they lose the focus: wait for that, then for every save
    document.activeElement?.blur?.();
    await new Promise(r => setTimeout(r));
    await Promise.allSettled([...pending]);
    const missing = questions.filter(it => it.required && it.may_check && !answeredQ(it) && !failed.has(it));
    for (const it of questions) {
      const inp = document.getElementById(`fq-${it.id}-in`);
      const msg = missing.includes(it) ? t('fill.required_missing') : '';
      if (failed.has(it)) continue; // its own error stays
      if (inp) setFieldError(inp, msg); else if (msg) showErr(it, msg);
    }
    const open = questions.filter(it => missing.includes(it) || failed.has(it));
    if (!open.length) { summary.hidden = true; return true; }
    summary.replaceChildren(h('h2', {}, t('fill.missing_title')), h('ul', {}, open.map(it => h('li', {},
      h('a', { href: '#', onclick: (ev) => { ev.preventDefault(); (document.getElementById(`fq-${it.id}-in`) || document.querySelector(`[name="fq-${it.id}"]`))?.focus(); } }, shownTitle(it))))));
    summary.hidden = false;
    summary.focus();
    return false;
  };
  const nav = h('div', { class: 'actions fill-nav' },
    n > 1 ? h('button', { type: 'button', class: 'btn', onclick: async () => { await Promise.allSettled([...pending]); go(`#/l/${id}/fill/${n - 1}`); } }, t('fill.back')) : null,
    h('button', { type: 'button', class: 'btn primary', onclick: async () => {
      if (!(await check())) return;
      go(n < pages.length ? `#/l/${id}/fill/${n + 1}` : `#/l/${id}/done`);
    } }, n < pages.length ? t('fill.next') : t('fill.done')));
  const bar = h('progress', { max: String(pages.length), value: String(n), 'aria-hidden': 'true' });
  const content = h('div', { class: 'q-page-body' }, pg.items.map(block));
  content.addEventListener('pointerdown', () => { pointerAt = Date.now(); });
  content.addEventListener('keydown', () => { pointerAt = 0; }); // keyboard: never go on by itself (WCAG 3.2.2)
  page(list.title,
    h('p', { class: 'fill-step' }, t('fill.step', { n, total: pages.length })), bar,
    auto ? h('p', { class: 'help' }, t('fill.auto_hint')) : null,
    summary,
    pg.title ? h('h2', {}, pg.title) : null,
    content, nav,
    h('p', { class: 'no-print' }, h('a', { href: `#/l/${id}` }, t('fill.back_to_list'))));
  announce(t('fill.step', { n, total: pages.length }));
}

async function doneView(id) {
  const { list } = await get(`/lists/${id}/items`);
  const text = (list.settings.thanks || '').trim() || t('fill.thanks_default');
  page(t('fill.thanks_title'), h('p', { class: 'thanks' }, text),
    h('div', { class: 'actions' }, h('a', { class: 'btn primary', href: `#/l/${id}` }, t('fill.see_answers')), h('a', { class: 'btn', href: '#/' }, t('nav.overview'))));
}

/** Marks a required question: a star for the eye, the word for screen readers. */
const requiredMark = () => h('span', { class: 'req' }, h('span', { 'aria-hidden': 'true' }, ' *'), h('span', { class: 'sr-only' }, ` (${t('q.required_sr')})`));

/** A free answer for display: dates in the local format, numbers with the local decimal sign. */
function freeText(it, value) {
  if (it.kind === 'date') return new Date(value + 'T12:00:00').toLocaleDateString(lang === 'en' ? 'en-GB' : 'de-AT', { dateStyle: 'long' });
  if (it.kind === 'number' || it.kind === 'scale' || it.kind === 'slider') return Number(value).toLocaleString(lang === 'en' ? 'en-GB' : 'de-AT');
  return value;
}

/** Slider question: a value from min to max in steps. It is saved a moment after the last move;
 *  "Take this value" saves the starting value, "Remove answer" clears it. save(value, input) stores. */
function sliderControl(it, idp, label, { save, help, required }) {
  const cfg = it.config || {};
  const lo = cfg.min ?? 0, hi = cfg.max ?? 100, st = cfg.step ?? 1;
  const has = () => it.my_value !== '' && it.my_value != null;
  const start = lo + Math.round((hi - lo) / st / 2) * st;
  const input = h('input', { type: 'range', id: `${idp}-in`, min: String(lo), max: String(hi), step: String(st), value: String(has() ? Number(it.my_value) : start) });
  const say = (x) => {
    const n = Number(x);
    return freeText(it, n) + (n === lo && cfg.low ? ` (${cfg.low})` : n === hi && cfg.high ? ` (${cfg.high})` : '');
  };
  const out = h('output', { for: input.id, class: 'slider-value', 'aria-hidden': 'true' });
  const status = h('p', { class: 'muted' });
  let timer = 0;
  const commit = async () => { clearTimeout(timer); await save(input.value, input); show(); };
  const take = h('button', { type: 'button', class: 'btn small', onclick: commit }, t('q.slider_take'), h('span', { class: 'sr-only' }, ` (${label})`));
  const remove = h('button', { type: 'button', class: 'btn small', onclick: async () => {
    clearTimeout(timer); await save('', input);
    if (!has()) { input.value = String(start); take.focus(); }
    show();
  } }, t('q.slider_remove'), h('span', { class: 'sr-only' }, ` (${label})`));
  const show = () => {
    input.setAttribute('aria-valuetext', say(input.value));
    out.textContent = say(input.value);
    status.textContent = has() ? t('q.slider_saved', { value: say(it.my_value) }) : t('q.slider_unset');
    take.hidden = has(); remove.hidden = !has();
  };
  input.addEventListener('input', () => { show(); clearTimeout(timer); timer = setTimeout(commit, 800); });
  show();
  const ends = t('q.scale_ends', { min: freeText(it, lo), low: cfg.low || '–', max: freeText(it, hi), high: cfg.high || '–' });
  return h('div', { class: 'slider' }, field(label, input, { help: [help, ends, t('q.slider_help')].filter(Boolean).join(' '), required }),
    out, status, h('div', { class: 'actions' }, take, remove));
}

/** Average of numbers in the local format, with min to max decimals. */
const avgText = (nums, min, max) => (nums.reduce((a, b) => a + b, 0) / nums.length)
  .toLocaleString(lang === 'en' ? 'en-GB' : 'de-AT', { minimumFractionDigits: min, maximumFractionDigits: max });

/** Questionnaire: a question with a free answer (scale, number, date, text), saved right away. */
function valueQuestion(v, it, { reload, manage, commentsBlock }) {
  const label = shownTitle(it), idp = `q-${it.id}`;
  const err = h('p', { class: 'error', id: `${idp}-err`, hidden: true }); // scale (a group of radio buttons)
  const showErr = (input, msg) => { if (input) setFieldError(input, msg); else { err.textContent = msg; err.hidden = !msg; } };
  const store = async (value, focusId, input) => {
    showErr(input, '');
    try {
      await put(`/lists/${v.list.id}/items/${it.id}/response`, { value });
      announce(value === '' ? t('q.removed', { q: label }) : t('q.saved', { q: label }));
      it.my_value = value;
    } catch (e) { showErr(input, errText(e)); announce(errText(e)); document.getElementById(focusId)?.focus(); }
  };
  let control = null;
  const cfg = it.config || {};
  if (it.may_check && it.kind === 'slider') {
    control = sliderControl(it, idp, t('dates.your_answer'), { save: (x, input) => store(x, input.id, input) });
  } else if (it.may_check && it.kind === 'scale') {
    const vals = [''];
    for (let x = cfg.min ?? 1; x <= (cfg.max ?? 5); x++) vals.push(String(x));
    control = h('fieldset', { class: 'inline answers scale', 'aria-describedby': `${idp}-err` }, h('legend', {}, t('dates.your_answer')),
      cfg.low || cfg.high ? h('p', { class: 'help' }, t('q.scale_ends', { min: cfg.min ?? 1, low: cfg.low || '–', max: cfg.max ?? 5, high: cfg.high || '–' })) : null,
      vals.map(x => {
        const r = h('input', { type: 'radio', name: idp, id: `${idp}-${x || 'none'}`, value: x, checked: (it.my_value || '') === x });
        r.addEventListener('change', () => store(x, r.id));
        return field(x || t('dates.a_none'), r);
      }));
  } else if (it.may_check) {
    const attrs = { id: `${idp}-in`, autocomplete: 'off' };
    const input = it.kind === 'textarea' ? h('textarea', { ...attrs, maxlength: '5000', rows: '4' }, it.my_value || '')
      : it.kind === 'text' ? h('input', { ...attrs, type: 'text', maxlength: '500', value: it.my_value || '' })
        : it.kind === 'date' ? h('input', { ...attrs, type: 'date', value: it.my_value || '' })
          : h('input', { ...attrs, type: 'number', step: 'any', inputmode: 'decimal', min: cfg.min ?? undefined, max: cfg.max ?? undefined, value: it.my_value || '' });
    input.addEventListener('change', () => {
      // a number field with letters gives an empty value: that must not delete the saved answer
      if (input.validity?.badInput) { showErr(input, t('err.value_number')); announce(t('err.value_number')); return; }
      store(input.value, input.id, input);
    });
    const help = it.kind === 'number' && (cfg.min != null || cfg.max != null) ? t('q.number_range', { min: cfg.min ?? '–', max: cfg.max ?? '–' }) : t('q.saved_help');
    control = field(t('dates.your_answer'), input, { help });
  } else if (it.my_value) control = h('p', {}, t('dates.your_answer_is', { answer: freeText(it, it.my_value) }));
  // the answers of everyone (unless hidden until the end)
  const vals = (it.values || []).map(r => r.value);
  let summary = null, listing = null;
  if (!v.results_hidden && vals.length) {
    const nums = vals.map(Number);
    const count = vals.length === 1 ? t('q.answers_1') : t('q.answers_n', { n: vals.length });
    if (it.kind === 'scale') {
      const counts = [];
      for (let x = cfg.min ?? 1; x <= (cfg.max ?? 5); x++) counts.push(`${x}: ${nums.filter(n => n === x).length}`);
      summary = t('q.scale_summary', { count, avg: avgText(nums, 1, 1), counts: counts.join(' · ') });
    } else if (it.kind === 'number' || it.kind === 'slider') {
      summary = t('q.number_summary', { count, avg: avgText(nums, 0, 2),
        min: freeText(it, Math.min(...nums)), max: freeText(it, Math.max(...nums)) });
    } else summary = count;
    if (it.kind !== 'scale') listing = h('ul', { class: 'q-values' }, it.values.map(r => h('li', {}, r.who.hidden ? null : h('span', { class: 'muted' }, `${personName(r.who)}: `), freeText(it, r.value))));
  }
  return h('li', { class: 'item card q-value' },
    h('h2', { class: 'h3' }, label, it.required ? requiredMark() : null),
    it.description ? h('p', { class: 'description' }, it.description) : null,
    control, it.kind === 'scale' ? err : null,
    summary ? h('p', { class: 'muted' }, summary) : null, listing,
    manage(it, label), commentsBlock(label));
}

/** Green ball for the best option; the text next to it says it (never colour alone). */
const bestBall = () => h('span', { class: 'ball', 'aria-hidden': 'true' });

/** Complex survey: the answers given most often for a point (all of them on a tie). */
function topAnswers(v, it) {
  const opts = answersOf(v, it);
  const max = Math.max(0, ...opts.map(a => it.counts?.[a.id] || 0));
  return max ? opts.filter(a => (it.counts?.[a.id] || 0) === max) : [];
}

/** Colour of an answer in the chart: built-in ones fixed, own ones by position. */
function answerColor(a, i) {
  return { yes: 1, maybe: 2, no: 3 }[a.id] || 4 + (i % 4);
}

/** One part of a bar; the width is set through the CSSOM (the content security policy forbids style attributes). */
function segment(cls, n, max, title) {
  const el = h('span', { class: cls, title: title || undefined }, h('span', { class: 'seg-n' }, String(n)));
  el.style.inlineSize = `${(n * 100 / max).toFixed(2)}%`;
  return el;
}

/** Chart view: one stacked bar per date or point; numbers in text for screen readers. */
function answersChart(v, items, nameOf, complex) {
  if (v.results_hidden) return h('p', { class: 'notice' }, t('chart.hidden'));
  const total = (it) => answersOf(v, it).reduce((n, a) => n + (it.counts?.[a.id] || 0), 0);
  const max = Math.max(1, ...items.map(total));
  const shared = !complex;
  const legend = shared ? h('ul', { class: 'chart-legend', 'aria-hidden': 'true' },
    v.answers.map((a, i) => h('li', {}, h('span', { class: `swatch c${answerColor(a, i)}` }), ansLabel(a)))) : null;
  const rows = items.map(it => {
    const opts = answersOf(v, it), top = complex ? topAnswers(v, it) : [];
    const summary = opts.map(a => `${ansLabel(a)} ${it.counts?.[a.id] || 0}`).join(', ');
    const segs = opts.map((a, i) => {
      const n = it.counts?.[a.id] || 0;
      if (!n) return null;
      return segment(`seg c${answerColor(a, i)}`, n, max, `${ansLabel(a)}: ${n}`);
    });
    return h('li', { class: 'chart-row' },
      h('p', { class: 'chart-label' }, it.best ? bestBall() : null, h('strong', {}, nameOf(it)),
        it.best ? h('span', { class: 'muted' }, ` · ${t('dates.best')}`) : null),
      h('div', { class: 'bar', 'aria-hidden': 'true' }, segs),
      complex ? h('ul', { class: 'chart-legend', 'aria-hidden': 'true' }, opts.map((a, i) => h('li', {},
        h('span', { class: `swatch c${answerColor(a, i)}` }), ansLabel(a), ` ${it.counts?.[a.id] || 0}`, top.includes(a) ? bestBall() : null))) : null,
      h('p', { class: 'sr-only' }, summary, top.length ? `. ${t('survey.top', { answer: top.map(a => ansLabel(a)).join(', ') })}` : ''));
  });
  return h('section', { class: 'chart', 'aria-labelledby': 'chart-title' },
    h('h2', { id: 'chart-title', class: 'h3' }, t('chart.title')), legend, h('ul', { class: 'chart-rows' }, rows),
    h('p', { class: 'help no-print' }, t('chart.help')));
}

/** Table view: people as rows, dates as columns, the own row to answer, totals below. */
function datesTable(v, items, { options, answersText, answerControls, save, facts, nameOf, D }) {
  const capId = uid('cap');
  const none = () => [h('span', { 'aria-hidden': 'true' }, '–'), h('span', { class: 'sr-only' }, t('dates.a_none'))];
  const people = new Map(); // other people by ref, in the order of their first answer
  for (const it of items) for (const c of it.checkers) {
    if (c.me) continue;
    if (!people.has(c.ref)) people.set(c.ref, { name: personName(c), answers: {} });
    people.get(c.ref).answers[it.id] = theirAnswers(c);
  }
  const head = h('tr', {}, h('th', { scope: 'col' }, t('dates.person')), items.map(it => h('th', { scope: 'col' }, nameOf(it),
    it.chosen ? h('span', { class: 'badge ok' }, ' ', t('dates.chosen')) : it.best ? h('span', { class: 'muted' }, ' ', bestBall(), t('dates.best')) : null)));
  const mine = state.me ? h('tr', { class: 'mine' }, h('th', { scope: 'row' }, t('dates.you')), items.map(it => {
    if (!it.may_check) return h('td', {}, myAnswers(it).length ? answersText(myAnswers(it), it) : none());
    const special = answerControls(it, `date-${it.id}-cell`, nameOf(it));
    if (special || answersOf(v, it).length === 1) return h('td', {}, special || none());
    const sel = h('select', { id: `date-${it.id}-select`, 'aria-label': t('dates.your_answer_for', { date: nameOf(it) }) },
      options(it).map(a => h('option', { value: a, selected: it.my_answer === a }, answersText(a ? [a] : [], it))));
    sel.addEventListener('change', () => save(it, sel.value, sel.id));
    return h('td', {}, sel);
  })) : null;
  const rows = [...people.values()].map(p => h('tr', {}, h('th', { scope: 'row' }, p.name),
    items.map(it => h('td', {}, p.answers[it.id]?.length ? answersText(p.answers[it.id], it) : none()))));
  const foot = h('tr', {}, h('th', { scope: 'row' }, t('dates.total')), items.map(it => h('td', {}, facts(it))));
  return h('div', {}, h('div', { class: 'table-wrap', role: 'region', 'aria-labelledby': capId, tabindex: '0' },
    h('table', { class: 'dates-table' }, h('caption', { id: capId }, D('table_caption')),
      h('thead', {}, head), h('tbody', {}, mine, rows), h('tfoot', {}, foot))),
    h('p', { class: 'help no-print' }, D('table_help')));
}

/** Add or change an answer option of a poll; onSave (new poll, not saved yet) takes it instead of the server. */
function pollDialog(list, it, reload, onSave) {
  const title = h('input', { type: 'text', maxlength: '200', value: it?.title || '' });
  const desc = h('textarea', { maxlength: '2000', rows: '2' }, it?.description || '');
  const err = errBox();
  const dlg = dialog(it ? t('poll.edit_title', { title: it.title }) : t('poll.add'), [
    field(t('poll.answer'), title, { required: true }), field(t('items.description'), desc), err], [
    h('button', { class: 'btn primary', onclick: async () => {
      const body = { title: title.value.trim(), description: desc.value.trim() };
      try {
        if (onSave) {
          if (!body.title) throw new ApiError(400, 'bad_request', 'err.item_title');
          dlg.close(); onSave(body); return;
        }
        if (it) await put(`/lists/${list.id}/items/${it.id}`, body); else await post(`/lists/${list.id}/items`, body);
        dlg.close(); announce(t('saved')); reload();
      } catch (e) { formError(err, e); }
    } }, stagedLabel(onSave, it)),
    h('button', { class: 'btn', onclick: () => dlg.close() }, t('cancel'))]);
  title.focus();
}

/** Poll results as bars (share of the people who voted). */
function pollChart(v) {
  if (v.results_hidden) return h('p', { class: 'notice' }, t('chart.hidden'));
  const max = Math.max(1, ...v.items.map(it => it.yes));
  const rows = v.items.map(it => {
    const text = pollResult(v, it);
    return h('li', { class: 'chart-row' },
      h('p', { class: 'chart-label' }, it.best ? bestBall() : null, h('strong', {}, shownTitle(it)), ` · ${text}`,
        it.best ? h('span', { class: 'muted' }, ` · ${t('poll.best')}`) : null),
      h('div', { class: 'bar', 'aria-hidden': 'true' }, it.yes ? segment('seg c4', it.yes, max, '') : null));
  });
  return h('section', { class: 'chart', 'aria-labelledby': 'chart-title' },
    h('h2', { id: 'chart-title', class: 'h3' }, t('chart.title')), h('ul', { class: 'chart-rows' }, rows),
    h('p', { class: 'help no-print' }, t('chart.help_poll')));
}

/** Result of one answer: votes with share, Borda points of a ranking or the sum of points. */
function pollResult(v, it) {
  if (v.method === 'rank' || v.method === 'points') {
    const key = v.method === 'rank' ? 'poll.rank_score' : 'poll.points_sum';
    return it.marks === 1 ? t(key + '_one', { n: it.yes }) : t(key, { n: it.yes, people: it.marks });
  }
  const pct = v.voters ? Math.round(it.yes * 100 / v.voters) : 0;
  return it.yes === 1 ? t('poll.votes_one', { pct }) : t('poll.votes', { n: it.yes, pct });
}

/** Ranking or points: the own vote as one form, sent at once. */
function ballotForm(v, reload) {
  const list = v.list, id = list.id, rank = v.method === 'rank', total = v.points_total || 0;
  const n = v.items.length;
  const inputs = v.items.map(it => {
    const el = rank
      ? h('select', { id: `ballot-${it.id}` }, h('option', { value: '' }, t('poll.rank_none')),
        Array.from({ length: n }, (_, i) => h('option', { value: String(i + 1), selected: it.my_value === String(i + 1) }, t('poll.rank_place', { n: i + 1 }))))
      : h('input', { id: `ballot-${it.id}`, type: 'number', min: '0', max: String(total), step: '1', inputmode: 'numeric', value: it.my_value || '0' });
    el.dataset.item = String(it.id);
    return el;
  });
  const left = rank ? null : h('p', { class: 'muted', role: 'status' });
  const sum = () => inputs.reduce((a, el) => a + (Number.isInteger(Number(el.value)) ? Number(el.value) : 0), 0);
  const showLeft = () => {
    if (!left) return;
    const rest = total - sum();
    left.textContent = rest < 0 ? t('poll.points_over', { over: -rest, total }) : t('poll.points_left', { left: rest, total });
  };
  inputs.forEach(el => el.addEventListener(rank ? 'change' : 'input', showLeft));
  showLeft();
  const err = errBox();
  const voted = v.items.some(it => it.my_value);
  const send = async (values) => {
    try {
      await put(`/lists/${id}/ballot`, { values });
      announce(Object.keys(values).length ? t('poll.ballot_saved') : t('poll.ballot_removed'));
      reload();
    } catch (e) { formError(err, e); }
  };
  return h('form', { class: 'card ballot', novalidate: true, onsubmit: (ev) => {
    ev.preventDefault();
    inputs.forEach(el => setFieldError(el, ''));
    const values = {};
    const used = new Set();
    for (const el of inputs) {
      if (el.value === '' || (!rank && Number(el.value) === 0)) continue;
      const x = Number(el.value);
      if (!Number.isInteger(x) || x < 0 || (!rank && x > total) || (rank && used.has(x))) {
        setFieldError(el, t(rank ? 'err.vote_rank' : 'err.vote_points')); el.focus(); return;
      }
      used.add(x); values[el.dataset.item] = x;
    }
    if (!rank && sum() > total) { formError(err, new ApiError(400, 'bad_request', 'err.vote_points')); return; }
    send(values);
  } },
  h('h2', { class: 'h3' }, rank ? t('poll.rank_title') : t('poll.points_title', { n: total })),
  h('p', { class: 'help' }, rank ? t('poll.rank_help') : t('poll.points_help', { n: total })),
  v.items.map((it, i) => field(shownTitle(it), inputs[i])), left, err,
  h('div', { class: 'actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('poll.ballot_send')),
    voted ? h('button', { class: 'btn', type: 'button', onclick: () => send({}) }, t('poll.ballot_remove')) : null));
}

function showPoll(v, focusId) {
  const list = v.list, id = list.id;
  numberItems(v);
  const reload = (fid) => showChecklist(id, fid);
  const mode = v.method === 'rank' ? t('poll.mode_rank') : v.method === 'points' ? t('poll.mode_points', { n: v.points_total })
    : v.multiple ? t('poll.mode_multi') : t('poll.mode_one');
  const info = [listStatus(list), t('list.by', { owner: list.owner }), mode];
  const parts = [h('p', { class: 'muted no-print' }, info.join(' · '))];
  if (v.results_hidden) parts.push(h('p', { class: 'notice' }, t('poll.hidden')));
  else parts.push(h('p', { class: 'progress' }, v.voters === 1 ? t('poll.voters_one') : t('poll.voters', { n: v.voters })));
  if (list.description) parts.push(h('p', { class: 'description' }, list.description));
  parts.push(...listActions(list));
  if (!state.me) parts.push(h('p', {}, list.allow_guests ? t('list.guest_hint') : t('list.login_hint')), ...loginForm({ list: list.allow_guests ? id : '', next: `/l/${id}` }));
  if (list.can_manage || v.may_propose) parts.push(h('p', { class: 'no-print' }, h('button', { class: 'btn primary', onclick: () => pollDialog(list, null, reload) }, t('poll.add'))));
  const ballot = v.method === 'rank' || v.method === 'points';
  const canVote = v.items.some(it => it.may_check) && !ballot;
  const group = `poll-${id}`;
  const vote = async (it, on, el) => {
    try {
      await put(`/lists/${id}/items/${it.id}/check`, { checked: on });
      announce(on ? t('poll.voted', { title: it.title }) : t('poll.unvoted', { title: it.title })); reload(el.id);
    } catch (e) { announce(errText(e)); reload(); }
  };
  const li = v.items.map((it, i) => {
    const stateId = `poll-${it.id}-state`;
    const facts = [];
    if (!v.results_hidden) {
      facts.push(pollResult(v, it));
      if (it.best) facts.push(t('poll.best'));
    }
    if (ballot && it.my_value) facts.push(t(v.method === 'rank' ? 'poll.my_place' : 'poll.my_points', { n: it.my_value }));
    else if (it.mine) facts.push(t('poll.mine'));
    let input = null;
    if (canVote) {
      input = h('input', { type: v.multiple ? 'checkbox' : 'radio', name: group, id: `poll-${it.id}`, checked: it.mine, disabled: !it.may_check, 'aria-describedby': stateId });
      input.addEventListener('change', () => vote(it, v.multiple ? input.checked : true, input));
    }
    return h('li', { class: 'item card' + (it.best ? ' done' : '') },
      input ? h('div', { class: 'field check' }, input, h('label', { for: input.id }, it.best ? bestBall() : null, shownTitle(it)))
        : h('h2', { class: 'h3' }, it.best ? bestBall() : null, shownTitle(it)),
      facts.length ? h('p', { id: stateId, class: 'muted' }, facts.join(' · ')) : h('span', { id: stateId, hidden: true }),
      it.description ? h('p', { class: 'description' }, it.description) : null,
      !v.results_hidden && it.checkers.length ? h('p', { class: 'muted' }, t('poll.who', { names: it.checkers.map(personName).join(', ') })) : null,
      !v.results_hidden && ballot && it.values?.length ? h('p', { class: 'muted' }, t('poll.who', { names: it.values.map(r => `${personName(r.who)}: ${r.value}`).join(', ') })) : null,
      list.can_manage ? h('div', { class: 'row-actions' },
        h('button', { class: 'btn small', onclick: () => pollDialog(list, it, reload) }, t('edit'), h('span', { class: 'sr-only' }, ` ${it.title}`)),
        h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('poll.delete_title'), t('poll.delete_text', { title: it.title }), t('delete'), async () => { await del(`/lists/${id}/items/${it.id}`); announce(t('items.deleted')); reload(); }) },
          t('delete'), h('span', { class: 'sr-only' }, ` ${it.title}`)))
        : it.own ? h('div', { class: 'row-actions' }, // own answer option (others may add)
          h('button', { class: 'btn small', onclick: () => pollDialog(list, it, reload) }, t('edit'), h('span', { class: 'sr-only' }, ` ${it.title}`)),
          h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('poll.delete_title'), t('poll.delete_text', { title: it.title }), t('delete'), async () => { await del(`/lists/${id}/items/${it.id}`); announce(t('items.deleted')); reload(); }) },
            t('delete'), h('span', { class: 'sr-only' }, ` ${it.title}`))) : null);
  });
  const mine = v.items.find(it => it.mine);
  const views = ['list', 'chart'];
  const view = savedView('tt-poll-view', views, list.settings?.default_view === 'chart' ? 'chart' : 'list');
  if (v.items.length) parts.push(viewSwitch('tt-poll-view', views, view, (fid) => showPoll(v, fid)));
  if (!v.items.length) parts.push(h('p', { class: 'notice' }, t('poll.empty')));
  else if (view === 'chart') parts.push(pollChart(v));
  else if (ballot) {
    if (v.items.some(it => it.may_check)) parts.push(ballotForm(v, reload));
    parts.push(h('ul', { class: 'items', 'aria-label': t('poll.list') }, li));
  } else if (canVote) {
    const none = !v.multiple ? h('input', { type: 'radio', name: group, id: `poll-${id}-none`, checked: !mine }) : null;
    if (none) none.addEventListener('change', () => mine && vote(mine, false, none));
    parts.push(h('fieldset', { class: 'poll' }, h('legend', {}, v.multiple ? t('poll.your_votes') : t('poll.your_vote')),
      h('ul', { class: 'items', 'aria-label': t('poll.list') }, li),
      none ? h('div', { class: 'field check' }, none, h('label', { for: none.id }, t('poll.none'))) : null));
  } else parts.push(h('ul', { class: 'items', 'aria-label': t('poll.list') }, li));
  page(list.title, ...parts);
  if (focusId) document.getElementById(focusId)?.focus();
}

// numbered list (setting): each point keeps its number from the order of the managers;
// sections and page breaks of a questionnaire get none
const itemNumbers = (list, items) => (list.settings?.numbered
  ? new Map(items.filter(it => it.kind !== 'section' && it.kind !== 'page').map((it, i) => [it.id, i + 1])) : null);
const numberedTitle = (nums, it, text) => (nums?.has(it.id) ? `${nums.get(it.id)}. ${text}` : text);
/** Sets it.shown (the title as shown, with its number) on the points of a list view. */
function numberItems(v) {
  const nums = itemNumbers(v.list, v.items);
  for (const it of v.items) it.shown = numberedTitle(nums, it, it.title);
  return nums;
}
const shownTitle = (it) => it.shown || it.title;

async function showChecklist(id, focusId) {
  const v = await get(`/lists/${id}/items`);
  if (v.model === 'dates' || v.model === 'survey') return showDates(v, focusId);
  if (v.model === 'poll') return showPoll(v, focusId);
  const list = v.list;
  const reload = (fid) => showChecklist(id, fid);
  const progress = h('p', { class: 'progress' }, v.needed === 0 && state.me ? t('items.progress_mine', v) : t('items.progress', v));
  const parts = [h('p', { class: 'muted no-print' }, listStatus(list), ' · ', t('list.by', { owner: list.owner }), ' · ',
    v.needed === 0 ? t('items.mode_each') : v.needed === 1 ? t('items.mode_one') : t('items.mode_n', { n: v.needed })), progress];
  if (list.description) parts.push(h('p', { class: 'description' }, list.description));
  parts.push(...listActions(list));
  if (!state.me) parts.push(h('p', {}, list.allow_guests ? t('list.guest_hint') : t('list.login_hint')), ...loginForm({ list: list.allow_guests ? id : '', next: `/l/${id}` }));
  if (list.can_manage || v.may_propose) parts.push(h('p', { class: 'no-print' }, h('button', { class: 'btn primary', onclick: () => itemDialog(list, null, reload) }, t('items.add'))));
  const now = Date.now();
  // sorting: the order of the list (managers move points) or by a field; the choice stays
  const sortKey = 'tt-items-sort';
  const fixed = !!list.settings?.sort_fixed; // fixed order (setting): always the order of the list
  const sortBy = fixed ? 'manual' : localStorage.getItem(sortKey) || 'manual';
  const nums = itemNumbers(list, v.items);
  const cmp = new Intl.Collator(lang, { sensitivity: 'base', numeric: true }).compare;
  const last = '\uffff';
  const sorters = {
    title: (a, b) => cmp(a.title, b.title),
    description: (a, b) => cmp(a.description || last, b.description || last),
    person: (a, b) => cmp(a.assignees.map(personName).sort(cmp)[0] || last, b.assignees.map(personName).sort(cmp)[0] || last),
    due: (a, b) => (a.due_at ? Date.parse(a.due_at) : Infinity) - (b.due_at ? Date.parse(b.due_at) : Infinity),
    state: (a, b) => Number(a.done) - Number(b.done),
  };
  const items = v.items.filter(it => it.for_me || list.can_manage || v.needed > 0);
  if (sorters[sortBy]) items.sort((a, b) => sorters[sortBy](a, b) || cmp(a.title, b.title));
  if (items.length > 1 && !fixed) {
    const sel = h('select', { id: 'items-sort' }, ['manual', 'title', 'description', 'person', 'due', 'state'].map(k => h('option', { value: k, selected: sortBy === k }, t('items.sort_' + k))));
    sel.addEventListener('change', () => { localStorage.setItem(sortKey, sel.value); announce(t('items.sorted', { by: t('items.sort_' + sel.value) })); reload(sel.id); });
    parts.push(h('div', { class: 'no-print' }, field(t('items.sort'), sel)));
  }
  const view = savedView('tt-items-view', ['list', 'grid'], list.settings?.default_view === 'grid' ? 'grid' : 'list');
  if (items.length > 1) parts.push(viewSwitch('tt-items-view', ['list', 'grid'], view, reload));
  const li = items.map((it, i) => {
    const box = h('input', { type: 'checkbox', id: `item-${it.id}`, checked: v.needed === 0 ? it.mine : it.mine || it.done, disabled: !it.may_check });
    const stateId = `item-${it.id}-state`;
    const overdue = it.due_at && !it.done && new Date(it.due_at).getTime() < now;
    const facts = [];
    if (v.needed > 1) facts.push(t('items.marks', { n: it.marks, need: v.needed }));
    facts.push(it.done ? t('items.done') : t('items.open'));
    if (it.due_at) facts.push(overdue ? t('items.overdue', { date: fmtDate(it.due_at) }) : t('items.due_on', { date: fmtDate(it.due_at) }));
    if (it.assignees.length) facts.push(t('items.assigned_to', { names: it.assignees.map(personName).join(', ') }));
    if (!it.may_check && state.me && !it.done) facts.push(t('items.not_yours'));
    box.setAttribute('aria-describedby', stateId);
    box.addEventListener('change', async () => {
      try { await put(`/lists/${id}/items/${it.id}/check`, { checked: box.checked }); announce(box.checked ? t('items.checked', { title: it.title }) : t('items.unchecked', { title: it.title })); reload(box.id); }
      catch (e) { box.checked = !box.checked; announce(errText(e)); }
    });
    const comments = commentsBlock(list, it, it.title, reload);
    return h('li', { class: 'item card' + (it.done ? ' done' : '') },
      h('div', { class: 'field check' }, box, h('label', { for: box.id }, numberedTitle(nums, it, it.title))),
      h('p', { id: stateId, class: 'muted' }, facts.join(' · ')),
      it.description ? h('p', { class: 'description' }, it.description) : null,
      it.checkers.length ? h('p', { class: 'muted' }, t('items.checked_by', { names: it.checkers.map(c => `${personName(c)} (${fmtDate(c.at)})`).join(', ') })) : null,
      list.can_manage ? h('div', { class: 'row-actions' },
        h('button', { class: 'btn small', onclick: () => itemDialog(list, it, reload) }, t('edit'), h('span', { class: 'sr-only' }, ` ${it.title}`)),
        h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('items.delete_title'), t('items.delete_text', { title: it.title }), t('delete'), async () => { await del(`/lists/${id}/items/${it.id}`); announce(t('items.deleted')); reload(); }) },
          t('delete'), h('span', { class: 'sr-only' }, ` ${it.title}`)))
        : it.own ? h('div', { class: 'row-actions' }, // own point (others may add)
          h('button', { class: 'btn small', onclick: () => itemDialog(list, it, reload) }, t('edit'), h('span', { class: 'sr-only' }, ` ${it.title}`)),
          h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('items.delete_title'), t('items.delete_text', { title: it.title }), t('delete'), async () => { await del(`/lists/${id}/items/${it.id}`); announce(t('items.deleted')); reload(); }) },
            t('delete'), h('span', { class: 'sr-only' }, ` ${it.title}`))) : null,
      comments);
  });
  parts.push(items.length ? h('ul', { class: view === 'grid' ? 'items grid' : 'items', 'aria-label': t('items.list') }, li) : h('p', { class: 'notice' }, t('items.empty')));
  page(list.title, ...parts);
  if (focusId) document.getElementById(focusId)?.focus();
}

async function listRoles(id) {
  if (!state.me) return loginView();
  const [list, v, groups] = await Promise.all([get(`/lists/${id}`), get(`/lists/${id}/roles`), get('/groups')]);
  const reload = () => listRoles(id);
  const capId = uid('cap');
  const byId = Object.fromEntries(v.roles.map(r => [r.id, r]));

  // members
  const memberTable = v.members.length ? h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': capId }, h('table', { 'aria-labelledby': capId },
    h('thead', {}, h('tr', {}, [t('entries.who'), t('roles.role'), t('entries.actions')].map(x => h('th', { scope: 'col' }, x)))),
    h('tbody', {}, v.members.map(m => h('tr', {},
      h('th', { scope: 'row' }, m.group_id ? t('roles.group', { name: m.name }) : m.name, m.email && m.email !== m.name ? h('span', { class: 'muted block' }, m.email) : null),
      h('td', {}, byId[m.role_id] ? roleName(byId[m.role_id]) : ''),
      h('td', {}, m.assignable ? h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('roles.remove_title'), t('roles.remove_text', { name: m.name }), t('roles.remove'), async () => {
        await del(`/lists/${id}/members/${m.id}`); announce(t('roles.removed')); reload();
      }) }, t('roles.remove'), h('span', { class: 'sr-only' }, ` (${m.name})`)) : ''))))))
    : h('p', { class: 'muted' }, t('roles.no_members'));

  // add a member: role + person (e-mail) or group
  const usable = v.roles.filter(r => r.perms.every(k => v.perms.includes(k)));
  const roleSel = h('select', {}, usable.map(r => h('option', { value: String(r.id) }, roleName(r))));
  const whoName = uid('who');
  const whoPerson = h('input', { type: 'radio', name: whoName, value: 'person', checked: true });
  const whoGroup = h('input', { type: 'radio', name: whoName, value: 'group' });
  const email = suggest(h('input', { type: 'email', autocomplete: 'off' }));
  const groupSel = h('select', {}, groups.map(g => h('option', { value: String(g.id) }, groupLabel(g))));
  const emailField = field(t('login.email'), email, { help: t('roles.email_help') });
  const groupField = field(t('roles.group_choose'), groupSel);
  const sync = () => { emailField.hidden = !whoPerson.checked; groupField.hidden = whoPerson.checked; };
  [whoPerson, whoGroup].forEach(r => r.addEventListener('change', sync));
  if (!groups.length) whoGroup.disabled = true;
  sync();
  const addNotify = h('input', { type: 'checkbox', checked: true });
  const addErr = errBox();
  const addForm = h('form', { class: 'card', novalidate: true, onsubmit: async (ev) => {
    ev.preventDefault();
    setFieldError(email, '');
    const body = { role_id: Number(roleSel.value), notify: addNotify.checked };
    if (whoPerson.checked) {
      if (!email.value.trim()) { setFieldError(email, t('err.email')); return email.focus(); }
      body.email = email.value.trim();
    } else body.group_id = Number(groupSel.value);
    try { await post(`/lists/${id}/members`, body); announce(t('roles.added')); reload(); } catch (e) { formError(addErr, e); }
  } }, h('h2', {}, t('roles.add')), field(t('roles.role'), roleSel),
  h('fieldset', {}, h('legend', {}, t('roles.who')), field(t('roles.person'), whoPerson), field(t('roles.a_group'), whoGroup)),
  emailField, groupField, field(t('notify.people'), addNotify, { help: t('notify.people_help') }),
  addErr, h('div', { class: 'actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('roles.add_button'))));

  // own roles of this list
  const own = v.roles.filter(r => r.own);
  const roleDialog = (r) => {
    const name = h('input', { type: 'text', maxlength: '100', value: r?.name || '' });
    const boxes = v.perms.map(k => h('input', { type: 'checkbox', value: k, checked: r?.perms.includes(k) }));
    const err = errBox();
    const dlg = dialog(r ? t('roles.edit_title', { name: r.name }) : t('roles.new'), [field(t('roles.name'), name, { required: true }),
      h('fieldset', {}, h('legend', {}, t('roles.perms')), v.perms.map((k, i) => field(permLabel(k), boxes[i]))), err], [
      h('button', { class: 'btn primary', onclick: async () => {
        const body = { name: name.value, perms: boxes.filter(b => b.checked).map(b => b.value) };
        try { if (r) await put(`/lists/${id}/roles/${r.id}`, body); else await post(`/lists/${id}/roles`, body); dlg.close(); announce(t('saved')); reload(); } catch (e) { formError(err, e); }
      } }, t('save')), h('button', { class: 'btn', onclick: () => dlg.close() }, t('cancel'))]);
  };
  const rolesList = h('ul', { class: 'plain' }, v.roles.map(r => h('li', {}, h('strong', {}, roleName(r)), ': ', r.perms.map(permLabel).join(', ') || t('roles.no_perms'),
    r.own && r.perms.every(k => v.perms.includes(k)) ? h('span', { class: 'row-actions inline' },
      h('button', { class: 'btn small', onclick: () => roleDialog(r) }, t('edit'), h('span', { class: 'sr-only' }, ` (${r.name})`)),
      h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('roles.delete_title'), t('roles.delete_text', { name: r.name }), t('delete'), async () => {
        await del(`/lists/${id}/roles/${r.id}`); announce(t('roles.deleted')); reload();
      }) }, t('delete'), h('span', { class: 'sr-only' }, ` (${r.name})`))) : null)));

  page(t('roles.title', { title: list.title }),
    h('p', {}, h('a', { href: `#/l/${id}` }, t('roles.back'))),
    h('p', { class: 'help' }, t('roles.help')),
    h('section', {}, h('h2', { id: capId }, t('roles.members')), memberTable),
    usable.length ? addForm : null,
    h('section', {}, h('h2', {}, t('roles.available')), rolesList, h('button', { class: 'btn', onclick: () => roleDialog(null) }, t('roles.new'))),
  );
}

// ------------------------------------------------------------ list editor

async function editList(id, type, from) {
  if (!state.me) return loginView();
  let list = null;
  if (id) list = await get(`/lists/${id}`);
  const lt = state.site.list_types.find(x => x.id === (list ? list.type : type));
  if (!lt) return page(t('notfound.title'), h('p', {}, t('notfound.text')));
  // a new list from a copy or a template: the form starts filled; nothing is saved before "Save"
  let src = list, srcNote = null;
  if (!id && from) {
    const snap = from.copy ? await listSnapshot(from.copy, true) : (await get(`/templates/${from.template}`)).data;
    if (snap?.type !== lt.id) return page(t('notfound.title'), h('p', {}, t('notfound.text')));
    src = snap;
    srcNote = h('p', { class: 'notice' }, from.copy ? t('copy.notice') : t('template.notice'));
  }
  const groups = await get('/groups');
  const title = h('input', { type: 'text', maxlength: '200', value: from?.copy ? t('copy.title', { title: src.title }) : src?.title || '' });
  const desc = h('textarea', { rows: '4', maxlength: '5000' }, src?.description || '');
  const err = errBox();

  // columns
  // date finding: the columns are optional extra questions, answered once per person
  const extraQ = lt.model === 'dates';
  const ck = (k) => (extraQ ? 'xq.' : 'col.') + k;
  let cols = src?.columns?.length ? structuredClone(src.columns) : extraQ ? [] : [{ id: '', label: t('col.default_name'), type: 'text', required: true }];
  const colBox = h('div', { class: 'columns' });
  // removed columns keep their values and can come back
  const removed = structuredClone(list?.removed_columns || []);
  const removedBox = h('div', {});
  const drawRemoved = () => {
    removedBox.replaceChildren(...(removed.length ? [h('h3', {}, t('col.removed_title')), h('p', { class: 'help' }, t('col.removed_help')),
      h('ul', { class: 'plain' }, removed.map((c, i) => h('li', {}, `${c.label} (${t('col.type.' + c.type)}) `,
        h('button', { type: 'button', class: 'btn small', onclick: () => {
          cols.push(removed.splice(i, 1)[0]); drawRemoved(); drawCols(cols.length - 1); announce(t('col.restored', { name: c.label }));
        } }, t('col.restore'), h('span', { class: 'sr-only' }, ` (${c.label})`)))))] : []));
  };
  const types = ['text', 'number', 'duration', 'email', 'date', 'checkbox', 'select'];
  const drawCols = (focusIdx) => {
    colBox.replaceChildren(...cols.map((c, i) => {
      const lab = h('input', { type: 'text', maxlength: '100', value: c.label, oninput: () => { c.label = lab.value; } });
      const typ = h('select', { onchange: () => { c.type = typ.value; drawCols(i); } }, types.map(x => h('option', { value: x, selected: x === c.type }, t('col.type.' + x))));
      const req = h('input', { type: 'checkbox', checked: c.required, onchange: () => { c.required = req.checked; } });
      const opts = c.type === 'select' ? optionList({
        title: t('col.options'), level: 'h3', keys: 'choice', min: 0, max: 50, items: c.options || [],
        nameOf: (o) => o, text: (o) => o, onChange: (items) => { c.options = [...items]; },
        form: (o) => {
          const inp = h('input', { type: 'text', maxlength: '100', value: o || '' });
          return { nodes: [field(t('choice.label'), inp, { required: true })], read: (others) => {
            const v = inp.value.trim();
            setFieldError(inp, !v ? t('choice.empty') : others.includes(v) ? t('choice.twice') : '');
            if (!v || others.includes(v)) { inp.focus(); return null; }
            return v;
          } };
        } }).box : null;
      const multi = c.type === 'select' ? h('input', { type: 'checkbox', checked: !!c.multiple, onchange: () => { c.multiple = multi.checked; } }) : null;
      const n = i + 1;
      return h('fieldset', { class: 'card column' }, h('legend', {}, t(ck('legend'), { n })),
        field(t('col.label'), lab, { required: true }), field(t('col.type'), typ), field(t('col.required'), req),
        multi ? field(t('col.multiple'), multi, { help: t('col.multiple_help') }) : null, opts,
        h('div', { class: 'actions' },
          h('button', { type: 'button', class: 'btn small', disabled: i === 0, onclick: () => { [cols[i - 1], cols[i]] = [cols[i], cols[i - 1]]; drawCols(i - 1); announce(t('col.moved', { n: i })); } }, t('col.up'), h('span', { class: 'sr-only' }, ` (${t(ck('legend'), { n })})`)),
          h('button', { type: 'button', class: 'btn small', disabled: i === cols.length - 1, onclick: () => { [cols[i + 1], cols[i]] = [cols[i], cols[i + 1]]; drawCols(i + 1); announce(t('col.moved', { n: i + 2 })); } }, t('col.down'), h('span', { class: 'sr-only' }, ` (${t(ck('legend'), { n })})`)),
          h('button', { type: 'button', class: 'btn small danger', disabled: cols.length === 1 && !extraQ, onclick: () => {
            const [gone] = cols.splice(i, 1); if (gone.id) { removed.push(gone); drawRemoved(); }
            drawCols(Math.min(i, cols.length - 1)); if (!cols.length) addCol.focus(); announce(t('col.removed'));
          } }, t('col.remove'), h('span', { class: 'sr-only' }, ` (${t(ck('legend'), { n })})`))));
    }));
    if (focusIdx !== undefined) { markDirty(); colBox.querySelectorAll('fieldset')[focusIdx]?.querySelector('input')?.focus(); }
  };
  drawCols();
  drawRemoved();
  const addCol = h('button', { type: 'button', class: 'btn', onclick: () => { cols.push({ id: '', label: '', type: 'text', required: false }); drawCols(cols.length - 1); } }, t(ck('add')));

  // type settings from the manifest
  const settingInputs = (lt.settings || []).map(s => {
    let v = src ? src.settings?.[s.key] : s.default;
    if (s.key === 'default_view' && list && v === undefined) v = list.settings.table_view ? 'table' : s.default; // lists from before default_view
    if (v === undefined) v = s.default; // a setting newer than the list
    const el = s.type === 'boolean' ? h('input', { type: 'checkbox', checked: !!v })
      : s.type === 'text' ? h('textarea', { maxlength: String(s.max), rows: '3' }, v || '')
      : s.type === 'choice' ? h('select', {}, s.options.map(o => h('option', { value: o.value, selected: v === o.value }, tx(o.label))))
        : h('input', { type: 'number', min: String(s.min), max: String(s.max), step: '1', inputmode: 'numeric', value: String(v) });
    el.dataset.key = s.key; el.dataset.type = s.type;
    return field(tx(s.label), el, { help: s.help ? tx(s.help) : undefined });
  });

  // visibility
  const visName = uid('vis');
  const vis = ['public', 'authenticated', 'groups'].map(v => h('input', { type: 'radio', name: visName, value: v, checked: (src?.visibility || 'authenticated') === v }));
  const groupFilter = h('input', { type: 'search', autocomplete: 'off' });
  const groupBoxes = groups.map(g => h('input', { type: 'checkbox', value: String(g.id), checked: src?.group_ids?.includes(g.id) }));
  const groupNotify = h('input', { type: 'checkbox', checked: true });
  const groupFs = h('fieldset', { class: 'card' }, h('legend', {}, t('vis.groups_choose')),
    groups.length ? [field(t('filter.groups'), groupFilter), h('div', { class: 'checklist' }, groups.map((g, i) => field(groupLabel(g), groupBoxes[i])))] : h('p', { class: 'muted' }, t('vis.no_groups')));
  groupFilter.addEventListener('input', () => {
    const q = groupFilter.value.trim().toLowerCase();
    groups.forEach((g, i) => { groupBoxes[i].closest('.field').hidden = !g.name.toLowerCase().includes(q); });
  });
  const guests = h('input', { type: 'checkbox', checked: !!src?.allow_guests });
  const pub = h('input', { type: 'checkbox', checked: !!src?.entries_public });
  const closed = h('input', { type: 'checkbox', checked: !!list?.closed });
  // schedule: dates in local time, reminders as number + unit
  const publishAt = h('input', { type: 'datetime-local', value: toLocalInput(src?.publish_at) });
  const closesAt = h('input', { type: 'datetime-local', value: toLocalInput(src?.closes_at) });
  const units = [['minutes', 1], ['hours', 60], ['days', 1440]];
  const remRows = [0, 1, 2].map(i => {
    const m = src?.reminders?.[i];
    const [unit, f] = m ? [...units].reverse().find(([, f]) => m % f === 0) : ['hours', 60];
    const num = h('input', { type: 'number', min: '1', step: '1', inputmode: 'numeric', value: m ? String(m / f) : '' });
    const sel = h('select', {}, units.map(([u, f2]) => h('option', { value: String(f2), selected: u === unit }, t('unit.' + u))));
    return { num, sel, el: h('fieldset', { class: 'inline' }, h('legend', {}, t('schedule.reminder_n', { n: i + 1 })), field(t('schedule.amount'), num), field(t('schedule.unit'), sel)) };
  });
  const remHelp = h('p', { class: 'help', id: uid('help') }, t('schedule.reminders_help'));
  const remFs = h('fieldset', { 'aria-describedby': remHelp.id }, h('legend', {}, t('schedule.reminders')), remHelp, remRows.map(r => r.el));
  const syncVis = () => { const v = vis.find(r => r.checked).value; groupFs.hidden = v !== 'groups'; guests.disabled = v !== 'public'; if (v !== 'public') guests.checked = false; };
  vis.forEach(r => r.addEventListener('change', syncVis));
  syncVis();

  // invitation link: register and take part through the link or QR code (existing lists)
  const inviteBox = h('div', { class: 'card' });
  const drawInvite = (focus) => {
    const parts = [h('h3', {}, t('invite.title')), h('p', { class: 'help' }, t('invite.help'))];
    if (!list) parts.push(h('p', { class: 'muted' }, t('invite.after_save')));
    else if (list.invite) {
      const link = h('input', { type: 'text', readonly: true, value: joinURL(id, list.invite) });
      parts.push(field(t('invite.link'), link),
        h('div', { class: 'actions' },
          h('button', { type: 'button', class: 'btn', onclick: async () => {
            try { await navigator.clipboard.writeText(link.value); announce(t('qr.copied')); } catch { link.select(); announce(t('qr.copy_failed')); }
          } }, t('qr.copy')),
          h('a', { class: 'btn', href: `#/l/${id}/qr` }, t('qr.button')),
          h('button', { type: 'button', class: 'btn', onclick: () => confirmDialog(t('invite.renew_title'), t('invite.renew_text'), t('invite.renew'), async () => {
            list.invite = (await post(`/lists/${id}/invite`)).invite; announce(t('invite.renewed')); drawInvite('input');
          }) }, t('invite.renew')),
          h('button', { type: 'button', class: 'btn danger', onclick: () => confirmDialog(t('invite.off_title'), t('invite.off_text'), t('invite.off'), async () => {
            await del(`/lists/${id}/invite`); list.invite = ''; announce(t('invite.switched_off')); drawInvite('button');
          }) }, t('invite.off'))));
    } else {
      parts.push(h('button', { type: 'button', class: 'btn', onclick: async () => {
        try { list.invite = (await post(`/lists/${id}/invite`)).invite; announce(t('invite.switched_on')); drawInvite('input'); } catch (e) { announce(errText(e)); }
      } }, t('invite.on')));
    }
    inviteBox.replaceChildren(...parts);
    if (focus) inviteBox.querySelector(focus)?.focus();
  };
  drawInvite();

  // date finding, simple survey: answer options (default yes, maybe, no), add and remove
  const ltModel = state.site.list_types.find(x => x.id === lt.id);
  const answersEd = ['dates', 'survey'].includes(ltModel?.model) && !ltModel.item_answers
    ? answersEditor(src?.answers, 'h2', t(ltModel.model === 'dates' ? 'answers.help' : 'survey.answers_help')) : null;
  const answersBox = answersEd?.box || null;
  // less important, optional settings: folded away so the form stays clear
  const more = h('details', { class: 'more-settings' }, h('summary', {}, t('edit.more')), answersBox,
    settingInputs.length ? h('section', {}, h('h2', {}, t('edit.rules')), settingInputs) : null,
    h('section', {}, h('h2', {}, t('edit.more_access')),
      field(t('edit.guests'), guests, { help: t('edit.guests_help') }), field(t('edit.entries_public'), pub, { help: t('edit.entries_public_help') }),
      field(t('edit.closed'), closed), inviteBox),
    h('section', {}, h('h2', {}, t('edit.schedule')),
      field(t('schedule.publish_at'), publishAt, { help: t('schedule.publish_at_help') }), remFs));
  // the points of the list (dates, questions, answers): the same editor when creating and when
  // editing; nothing goes to the server before "Save", "Cancel" drops every change
  let datesBox = null, itemsEd = null;
  const model = state.site.list_types.find(x => x.id === lt.id)?.model;
  if (['dates', 'items', 'survey', 'poll'].includes(model)) {
    const isDates = model === 'dates', isSurvey = model === 'survey', isPoll = model === 'poll';
    const complexQ = isSurvey && !!ltModel?.item_answers;
    const pre = isDates ? 'dates' : isSurvey ? 'survey' : isPoll ? 'poll' : 'items';
    // entries: { id (saved point), it (as saved), body (changed or new, else null) }
    const current = id ? (await get(`/lists/${id}/items`)).items : [];
    const entries = id ? current.map(it => ({ id: it.id, it, body: null }))
      : (src?.items || []).map(b => ({ id: 0, it: null, body: structuredClone(b) })); // from a copy or template
    const gone = []; // saved points to delete with "Save"
    const asItem = (e) => {
      const o = { ...(e.it || {}), ...(e.body || {}) };
      if (Array.isArray(o.assignees)) o.assignees = o.assignees.map(a => (typeof a === 'string' ? { email: a } : a));
      return o;
    };
    const textOf = (e) => {
      const b = asItem(e);
      if (isDates) return dateText(b) + (b.capacity ? ` (${t('dates.places_n', { n: b.capacity })})` : '');
      const name = b.title || (b.kind ? t('q.kind.' + b.kind) : '');
      return name + (b.due_at ? ` (${t('items.due_on', { date: fmtDate(b.due_at) })})` : '') + (b.capacity ? ` (${t('dates.places_n', { n: b.capacity })})` : '');
    };
    const openDialog = (e, done) => {
      const it = e ? asItem(e) : null;
      if (isDates) dateDialog(null, it, null, done);
      else if (isSurvey) pointDialog(null, it, null, done, complexQ, !!ltModel?.pages);
      else if (isPoll) pollDialog(null, it, null, done);
      else itemDialog(null, it, null, done);
    };
    const ul = h('ul', { class: 'pending-dates' });
    const none = h('p', { class: 'muted' }, t(pre + '.empty'));
    const focusRow = (i, ...acts) => { // the first of these buttons the row still has
      const row = ul.children[i];
      ([...acts, 'edit'].map(x => row?.querySelector(`[data-act="${x}"]`)).find(Boolean) || addBtn).focus();
    };
    const addBtn = h('button', { type: 'button', class: 'btn', onclick: () => openDialog(null, (b) => {
      entries.push({ id: 0, it: null, body: b }); draw(); markDirty(); announce(t('dates.added', { date: textOf(entries.at(-1)) })); addBtn.focus();
    }) }, t(isDates ? 'dates.add_new' : complexQ ? 'q.add' : pre + '.add'));
    const draw = () => {
      none.hidden = entries.length > 0;
      ul.replaceChildren(...entries.map((e, i) => {
        const label = textOf(e);
        const btn = (act, text, onclick, cls = 'btn small') => h('button', { type: 'button', class: cls, 'data-act': act, onclick }, text, h('span', { class: 'sr-only' }, ` ${label}`));
        const move = (d) => { [entries[i], entries[i + d]] = [entries[i + d], entries[i]]; draw(); markDirty(); announce(t('items.moved')); focusRow(i + d, d < 0 ? 'up' : 'down', d < 0 ? 'down' : 'up'); };
        return h('li', {}, label, ' ',
          btn('edit', t('edit'), () => openDialog(e, (b) => { e.body = b; draw(); markDirty(); announce(t('dates.changed', { date: textOf(e) })); focusRow(i, 'edit'); })),
          !isDates && i > 0 ? btn('up', t('items.up'), () => move(-1)) : null,
          !isDates && i < entries.length - 1 ? btn('down', t('items.down'), () => move(1)) : null,
          btn('delete', t('delete'), () => {
            const drop = () => { entries.splice(i, 1); if (e.id) gone.push({ id: e.id, label }); draw(); markDirty(); announce(t('dates.removed', { date: label })); focusRow(Math.min(i, entries.length - 1), 'delete'); };
            if (e.id) confirmDialog(t('edit.item_delete_title'), t('edit.item_delete_text', { title: label }), t('delete'), async () => drop());
            else drop();
          }, 'btn small danger'));
      }));
    };
    draw();
    // with "Save": delete, change, add, then the order; done steps are kept, so saving again
    // after an error only repeats what is still open
    const apply = async (lid) => {
      const failed = [];
      for (const x of [...gone]) {
        try { await del(`/lists/${lid}/items/${x.id}`); gone.splice(gone.indexOf(x), 1); } catch (e) {
          if (e instanceof ApiError && e.status === 404) gone.splice(gone.indexOf(x), 1); else failed.push(x.label);
        }
      }
      for (const e of entries) {
        if (!e.body) continue;
        try {
          if (e.id) await put(`/lists/${lid}/items/${e.id}`, e.body);
          else e.id = (await post(`/lists/${lid}/items`, e.body)).id;
          e.it = asItem(e); e.body = null;
        } catch { failed.push(textOf(e)); }
      }
      const ids = entries.filter(e => e.id).map(e => e.id);
      if (id && !isDates && ids.join() !== current.map(it => it.id).join()) {
        try { await put(`/lists/${lid}/items/order`, { ids }); current.splice(0, current.length, ...ids.map(x => ({ id: x }))); } catch { failed.push(t('edit.order')); }
      }
      return failed;
    };
    itemsEd = { apply };
    datesBox = h('section', {}, h('h2', {}, t(pre + '.list')), h('p', { class: 'help' }, t(id ? 'edit.items_help' : pre + '.new_help')), none, ul, addBtn);
  }
  // saving: also from the question when leaving the page with changes (then it goes on to where the person wanted)
  const save = async () => {
    setFieldError(title, title.value.trim() ? '' : t('err.title'));
    if (!title.value.trim()) { title.focus(); return false; }
    const settings = {};
    for (const el of form.querySelectorAll('[data-key]')) settings[el.dataset.key] = el.dataset.type === 'boolean' ? el.checked : el.dataset.type === 'choice' || el.dataset.type === 'text' ? el.value : Number(el.value);
    const body = { type: lt.id, title: title.value, description: desc.value, columns: cols.map(c => ({ ...c, options: c.type === 'select' ? c.options || [] : undefined, multiple: c.type === 'select' ? !!c.multiple : undefined })),
      settings, visibility: vis.find(r => r.checked).value, group_ids: [...groupBoxes.filter(b => b.checked).map(b => Number(b.value)),
        ...(list?.group_ids || []).filter(id => !groups.some(g => g.id === id))], // private groups of others stay
      allow_guests: guests.checked, entries_public: pub.checked, closed: closed.checked, notify: groupNotify.checked,
      publish_at: fromLocalInput(publishAt.value), closes_at: fromLocalInput(closesAt.value),
      reminders: remRows.filter(r => r.num.value !== '').map(r => Math.round(Number(r.num.value) * Number(r.sel.value))),
      answers: answersEd ? answersEd.collect() : undefined };
    try {
      if (id) {
        await put(`/lists/${id}`, body);
        const failed = itemsEd ? await itemsEd.apply(id) : [];
        if (failed.length) { // the list is saved; what is still open stays in the form
          err.textContent = t('edit.items_not_saved', { items: failed.join('; ') }); err.hidden = false; err.scrollIntoView({ block: 'center' }); return false;
        }
        announce(t('list.saved')); saved(`#/l/${id}`);
      } else {
        const r = await post('/lists', body);
        const failed = itemsEd ? await itemsEd.apply(r.id) : [];
        announce(failed.length ? t('dates.not_saved', { dates: failed.join('; ') }) : t('list.created'));
        saved(`#/l/${r.id}`);
      }
      return true;
    } catch (e) { more.open = true; formError(err, e); err.scrollIntoView({ block: 'center' }); return false; }
  };
  const form = h('form', { novalidate: true, onsubmit: (ev) => { ev.preventDefault(); save(); } },
  h('section', {}, h('h2', {}, t('edit.basics')), field(t('edit.title'), title, { required: true }), field(t('edit.description'), desc)),
  datesBox,
  isItems(lt.id) && !extraQ ? null : h('section', {}, h('h2', {}, t(extraQ ? 'xq.title' : 'edit.columns')), h('p', { class: 'help' }, t(extraQ ? 'xq.help' : 'edit.columns_help')), colBox, addCol, removedBox),
  h('section', {}, h('h2', {}, t('edit.access')),
    h('fieldset', {}, h('legend', {}, t('vis.legend')), vis.map(r => field(t('vis.' + r.value), r, { help: t('vis.' + r.value + '_help') }))),
    groupFs, field(t('schedule.closes_at'), closesAt, { help: t('schedule.closes_at_help') }),
    field(t('notify.people'), groupNotify, { help: t('notify.list_help') })),
  more,
  err, h('div', { class: 'actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('save')),
    h('a', { class: 'btn', href: id ? `#/l/${id}` : '#/lists' }, t('cancel'))));
  page(id ? t('edit.title_edit', { title: list.title }) : newLabel(lt), srcNote, formBar(form, id ? `#/l/${id}` : '#/lists'), form);
  guardForm(form, save);
}

// ------------------------------------------------------------ invitation link

const joinURL = (id, token) => `${location.origin}/#/join/${encodeURIComponent(id)}/${encodeURIComponent(token)}`;

// Someone opens the invitation link of a list (also from the QR code).
async function joinView(id, token) {
  let info;
  try { info = await post('/invite', { list: id, token }); }
  catch (e) { return page(t('invite.invalid_title'), h('p', { role: 'alert' }, t('err.invite_invalid'))); }
  if (state.me) {
    await post(`/lists/${id}/join`, { token });
    announce(t('invite.joined', { title: info.title }));
    location.replace(`#/l/${id}`);
    return;
  }
  page(t('invite.join_title', { title: info.title }), h('p', {}, t('invite.join_text')),
    ...loginForm({ list: id, invite: token, next: `/l/${id}` }));
}

// ------------------------------------------------------------ profile

// ------------------------------------------------------------ guide

/**
 * Guide text as blocks: a line "### …" is a sub-heading (h3), lines "- …" in a row form a list,
 * every other line is a paragraph. The text comes from the translation files only.
 */
function helpBlocks(text) {
  const out = [];
  let list = null;
  for (const line of text.split('\n')) {
    if (line.startsWith('- ')) {
      if (!list) out.push(list = h('ul', {}));
      list.append(h('li', {}, line.slice(2)));
      continue;
    }
    list = null;
    out.push(line.startsWith('### ') ? h('h3', {}, line.slice(4)) : h('p', {}, line));
  }
  return out;
}

function helpView() {
  const n = Number(t('help.count'));
  const secs = Array.from({ length: n }, (_, i) => String(i + 1).padStart(2, '0'));
  // accordion: each heading opens its text right below it; opening one closes the others
  const store = 'tt-help-open';
  const parts = secs.map(k => {
    const panel = h('div', { id: `help-text-${k}`, class: 'fold-body', hidden: true }, ...helpBlocks(t(`help.s${k}.text`)));
    const btn = h('button', { type: 'button', class: 'fold', 'aria-expanded': 'false', 'aria-controls': panel.id }, t(`help.s${k}.title`));
    return { k, panel, btn, el: h('section', { class: 'card' }, h('h2', { id: `help-${k}` }, btn), panel) };
  });
  const show = (key) => {
    for (const x of parts) {
      x.btn.setAttribute('aria-expanded', String(x.k === key));
      x.panel.hidden = x.k !== key;
    }
    sessionStorage.setItem(store, key || '');
  };
  for (const x of parts) {
    x.btn.addEventListener('click', () => {
      const open = x.btn.getAttribute('aria-expanded') === 'true';
      show(open ? '' : x.k);
      // a section above may have closed: keep the heading in view
      if (!open) x.el.scrollIntoView({ block: 'nearest' });
    });
  }
  page(t('help.title'), h('p', { class: 'help' }, t('help.intro')), ...parts.map(x => x.el));
  show(sessionStorage.getItem(store) || '');
}

/** Short facts about the app: versions, licence, source. */
function aboutView() {
  // X.Y.Z+commit from the image; older images only had the commit
  const sv = state.site.version || '';
  const server = (sv.includes('.') ? sv : sv.slice(0, 7)) || t('about.unknown');
  page(t('about.title'), h('p', {}, t('about.text')),
    h('dl', { class: 'about' },
      h('dt', {}, t('about.version')), h('dd', {}, APP_VERSION),
      h('dt', {}, t('about.server')), h('dd', {}, server),
      h('dt', {}, t('about.mode')), h('dd', {}, t(standalone() ? 'about.mode_app' : 'about.mode_browser')),
      h('dt', {}, t('about.license')), h('dd', {}, 'Apache-2.0'),
      h('dt', {}, t('about.source')), h('dd', {}, h('a', { href: 'https://github.com/mtsonline/tickytally' }, 'github.com/mtsonline/tickytally'))),
    h('p', {}, t('about.a11y')),
    h('p', {}, t('about.update')));
}

// ------------------------------------------------------------ private groups

async function groupsView() {
  if (!state.me) return loginView();
  const { groups, memberships } = await get('/my-groups');
  const may = state.perms.includes('core.groups.own') || state.admin;
  const groupDialog = (g) => {
    const name = h('input', { type: 'text', maxlength: '200', value: g?.name || '' });
    const rows = h('div', { class: 'stack' });
    const rowsStatus = h('p', { role: 'status', class: 'sr-only' });
    const renumber = () => [...rows.children].forEach((fs, i) => { fs.querySelector('legend').textContent = t('groups.person_n', { n: i + 1 }); });
    const addRow = (m, focus) => {
      const pname = h('input', { type: 'text', autocomplete: 'off', maxlength: '200', value: m?.name || '' });
      const email = suggest(h('input', { type: 'email', autocomplete: 'off', value: m?.email || '', spellcheck: false }), { onPick: (p) => { if (!pname.value && p.name) pname.value = p.name; } });
      const fs = h('fieldset', { class: 'card member' }, h('legend', {}), field(t('login.email'), email, { required: true }), field(t('profile.name'), pname),
        h('button', { type: 'button', class: 'btn small danger', onclick: () => {
          const next = fs.nextElementSibling || fs.previousElementSibling;
          fs.remove(); renumber(); rowsStatus.textContent = t('groups.person_removed');
          (next ? next.querySelector('input') : addBtn).focus();
        } }, t('groups.person_remove')));
      fs.dataset.member = '1';
      rows.append(fs); renumber();
      if (focus) email.focus();
    };
    const addBtn = h('button', { type: 'button', class: 'btn', onclick: () => addRow(null, true) }, t('groups.person_add'));
    (g?.members || []).forEach(m => addRow(m));
    const err = errBox();
    const dlg = dialog(g ? t('groups.edit_title', { name: g.name }) : t('groups.new'), [
      h('p', { class: 'help' }, t('groups.dialog_help')),
      field(t('groups.name'), name, { required: true }),
      h('h3', {}, t('groups.members')), rows, rowsStatus, addBtn, err], [
      h('button', { class: 'btn primary', onclick: async () => {
        const members = [...rows.children].map(fs => { const [e, n] = fs.querySelectorAll('input'); return { email: e.value.trim(), name: n.value.trim() }; }).filter(m => m.email);
        try {
          if (g) await put(`/my-groups/${g.id}`, { name: name.value, members }); else await post('/my-groups', { name: name.value, members });
          dlg.close(); announce(t('saved')); groupsView();
        } catch (e) { formError(err, e); }
      } }, t('save')), h('button', { class: 'btn', onclick: () => dlg.close() }, t('cancel'))]);
  };
  const cap = uid('cap');
  const own = groups.length ? h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': cap }, h('table', { 'aria-labelledby': cap },
    h('thead', {}, h('tr', {}, [t('groups.name'), t('admin.members'), t('entries.actions')].map(x => h('th', { scope: 'col' }, x)))),
    h('tbody', {}, groups.map(g => h('tr', {}, h('th', { scope: 'row' }, g.name), h('td', {}, String(g.members.length)),
      h('td', {}, h('div', { class: 'row-actions' },
        may ? h('button', { class: 'btn small', onclick: () => groupDialog(g) }, t('edit'), h('span', { class: 'sr-only' }, ` ${g.name}`)) : null,
        h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('groups.delete_title'), t('groups.delete_text', { name: g.name }), t('delete'),
          async () => { await del(`/my-groups/${g.id}`); announce(t('groups.deleted')); groupsView(); }) }, t('delete'), h('span', { class: 'sr-only' }, ` ${g.name}`))))))))) :
    h('p', { class: 'muted' }, t('groups.none'));
  const mCap = uid('cap');
  const mem = memberships.length ? h('ul', { 'aria-labelledby': mCap }, memberships.map(m => h('li', {}, t('groups.member_of', { name: m.name, owner: m.owner || t('entries.deleted_person') }), ' ',
    h('button', { class: 'btn small', onclick: () => confirmDialog(t('groups.leave_title'), t('groups.leave_text', { name: m.name }), t('groups.leave'),
      async () => { await del(`/memberships/${m.id}`); announce(t('groups.left', { name: m.name })); groupsView(); }) }, t('groups.leave'), h('span', { class: 'sr-only' }, ` ${m.name}`))))) :
    h('p', { class: 'muted' }, t('groups.no_memberships'));
  page(t('groups.title'),
    state.me.kind !== 'guest' ? h('section', {}, h('h2', { id: cap }, t('groups.own')), h('p', { class: 'help' }, may ? t('groups.help') : t('groups.no_perm')),
      may ? h('button', { class: 'btn', onclick: () => groupDialog(null) }, t('groups.new')) : null, own) : null,
    h('section', {}, h('h2', { id: mCap }, t('groups.memberships')), h('p', { class: 'help' }, t('groups.memberships_help')), mem));
}

/**
 * A card that opens and closes with its heading (disclosure pattern: a button in the heading with
 * aria-expanded). The open state stays for the browser tab, also when the page is drawn again.
 */
function fold(key, title, ...content) {
  const store = `tt-open-${key}`;
  const open = sessionStorage.getItem(store) === '1';
  const panel = h('div', { id: uid('fold'), class: 'fold-body', hidden: !open }, ...content);
  const btn = h('button', { type: 'button', class: 'fold', 'aria-expanded': String(open), 'aria-controls': panel.id, onclick: () => {
    const now = btn.getAttribute('aria-expanded') !== 'true';
    btn.setAttribute('aria-expanded', String(now));
    panel.hidden = !now;
    sessionStorage.setItem(store, now ? '1' : '0');
  } }, title);
  return h('section', { class: 'card' }, h('h2', { id: `fold-${key}` }, btn), panel);
}

async function profile() {
  if (!state.me) return loginView();
  const name = h('input', { type: 'text', autocomplete: 'name', maxlength: '200', value: state.me.name });
  const sug = h('input', { type: 'checkbox', checked: state.me.suggest !== false });
  const lng = h('select', {}, h('option', { value: 'de', selected: state.me.lang === 'de' }, 'Deutsch'), h('option', { value: 'en', selected: state.me.lang === 'en' }, 'English'));
  const mine = state.me.time_zone || '';
  const zones = [...new Set(['UTC', mine, ...(Intl.supportedValuesOf?.('timeZone') || [])])].filter(Boolean).sort();
  const tz = h('select', { autocomplete: 'off' }, h('option', { value: '', selected: !mine }, t('profile.zone_auto', { zone: deviceZone() })),
    zones.map(z => h('option', { value: z, selected: z === mine }, z.replaceAll('_', ' '))));
  const err = errBox();
  const form = fold('data', t('profile.data'), h('form', { onsubmit: async (ev) => {
    ev.preventDefault();
    try { await put('/me', { name: name.value, lang: lng.value, suggest: sug.checked, time_zone: tz.value }); await refreshMe(); announce(t('saved')); profile(); } catch (e) { formError(err, e); }
  } }, h('p', {}, t('profile.email', { email: state.me.email })),
    state.me.username ? h('p', {}, t('profile.username', { name: state.me.username })) : null,
  field(t('profile.name'), name), field(t('profile.lang'), lng), field(t('profile.zone'), tz, { help: t('profile.zone_help') }), field(t('profile.suggest'), sug, { help: t('profile.suggest_help') }), err, h('button', { class: 'btn primary', type: 'submit' }, t('save'))));

  // notifications: by mail, on devices, and this device
  const byMail = h('input', { type: 'checkbox', checked: state.me.notify_mail !== false });
  const byPush = h('input', { type: 'checkbox', checked: state.me.notify_push !== false });
  const nErr = errBox();
  const device = h('div', {});
  const drawDevice = async (focus) => {
    let parts;
    if (!notify.supported()) parts = [h('p', { class: 'notice' }, t(notify.needsInstall() ? 'push.ios_install' : 'push.unsupported'))];
    else if (notify.blocked()) parts = [h('p', { class: 'notice' }, t('push.blocked'))];
    else {
      const st = await notify.status().catch(() => null);
      const on = !!st?.this;
      const dErr = errBox();
      parts = [h('p', {}, t(on ? 'push.device_on' : 'push.device_off')), dErr,
        h('button', { type: 'button', class: 'btn', onclick: async () => {
          try {
            if (on) { await notify.disable(); announce(t('push.off_done')); } else { await notify.enable(state.me.email); announce(t('push.on_done')); }
            drawDevice('button');
          } catch (e) { formError(dErr, e instanceof ApiError ? e : new ApiError(0, 'push', notify.blocked() ? 'push.denied' : 'err.push')); }
        } }, t(on ? 'push.device_disable' : 'push.allow'))];
      if (on) { // how urgent: "high" at once, "normal" lets the device collect them (saves battery)
        const urg = h('select', {},
          h('option', { value: '', selected: !st.urgency }, t('push.urgency_default', { value: t('push.urgency_' + (st.default_urgency || 'high') + '_short') })),
          ['high', 'normal'].map(u => h('option', { value: u, selected: st.urgency === u }, t('push.urgency_' + u))));
        const uErr = errBox();
        parts.push(h('form', { onsubmit: async (ev) => {
          ev.preventDefault();
          try { await notify.setUrgency(urg.value); formError(uErr, null); announce(t('saved')); } catch (e) { formError(uErr, e instanceof ApiError ? e : new ApiError(0, 'push', 'err.push')); }
        } }, field(t('push.urgency'), urg, { help: t('push.urgency_help') }), uErr, h('button', { class: 'btn', type: 'submit' }, t('save'))));
      }
    }
    device.replaceChildren(h('h3', {}, t('push.device')), ...parts);
    if (focus) device.querySelector(focus)?.focus();
  };
  await drawDevice();
  const notif = fold('notify', t('push.title'), h('form', { onsubmit: async (ev) => {
    ev.preventDefault();
    try { await put('/me', { name: state.me.name, lang: state.me.lang, notify_mail: byMail.checked, notify_push: byPush.checked }); await refreshMe(); announce(t('saved')); } catch (e) { formError(nErr, e); }
  } },
  h('fieldset', {}, h('legend', {}, t('push.how')), field(t('push.by_mail'), byMail), field(t('push.by_push'), byPush)),
  h('p', { class: 'help' }, t('push.how_help')), nErr, h('button', { class: 'btn primary', type: 'submit' }, t('save'))), device);

  const keys = await get('/me/passkeys');
  const pkErr = errBox();
  const pkName = h('input', { type: 'text', maxlength: '100', value: '' });
  const pk = fold('passkey', t('passkey.title'), h('p', {}, t('passkey.text')),
    keys.length ? h('ul', {}, keys.map(k => h('li', {}, `${k.name || t('passkey.unnamed')} – ${t('passkey.created', { date: fmtDate(k.created_at) })} `,
      h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('passkey.delete_title'), t('passkey.delete_text'), t('delete'), async () => { await del(`/me/passkeys/${k.id}`); profile(); }) },
        t('delete'), h('span', { class: 'sr-only' }, ` ${k.name || t('passkey.unnamed')}`))))) : h('p', { class: 'notice' }, t('passkey.none')),
    passkey.supported() ? [field(t('passkey.name'), pkName, { help: t('passkey.name_help') }), pkErr,
      h('button', { class: 'btn primary', onclick: async () => {
        try { await passkey.register(pkName.value); announce(t('passkey.added')); profile(); } catch (e) { formError(pkErr, e instanceof ApiError ? e : new ApiError(0, 'passkey', 'err.passkey')); }
      } }, t('passkey.add'))] : h('p', {}, t('passkey.unsupported')));

  const apiKeys = await get('/me/apikeys');
  const akName = h('input', { type: 'text', maxlength: '100' });
  const akErr = errBox();
  const ak = fold('apikey', t('apikey.title'), h('p', {}, t('apikey.text')),
    apiKeys.length ? h('ul', {}, apiKeys.map(k => h('li', {}, `${k.name} – ${t('passkey.created', { date: fmtDate(k.created_at) })} `,
      h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('apikey.delete_title'), t('apikey.delete_text'), t('delete'), async () => { await del(`/me/apikeys/${k.id}`); profile(); }) },
        t('delete'), h('span', { class: 'sr-only' }, ` ${k.name}`))))) : null,
    field(t('apikey.name'), akName), akErr,
    h('button', { class: 'btn', onclick: async () => {
      try {
        const r = await post('/me/apikeys', { name: akName.value });
        const out = h('input', { type: 'text', readonly: true, value: r.token });
        const dlg = dialog(t('apikey.created_title'), [h('p', {}, t('apikey.created_text')), field(t('apikey.token'), out)],
          [h('button', { class: 'btn primary', onclick: () => { dlg.close(); profile(); } }, t('close'))]);
        out.select();
      } catch (e) { formError(akErr, e); }
    } }, t('apikey.create')));
  const dataErr = errBox();
  const mydata = fold('mydata', t('mydata.title'), h('p', {}, t('mydata.text')), dataErr,
    h('button', { class: 'btn', onclick: async () => {
      try {
        const res = await fetch('/api/v1/me/export', { credentials: 'same-origin' });
        if (!res.ok) throw new ApiError(res.status, 'error', (await res.json()).error.message);
        const url = URL.createObjectURL(await res.blob());
        const link = h('a', { href: url, download: 'tickytally-meine-daten.json' });
        document.body.append(link); link.click(); link.remove();
        setTimeout(() => URL.revokeObjectURL(url), 10000);
        formError(dataErr, null);
        announce(t('mydata.done'));
      } catch (e) { formError(dataErr, e); }
    } }, t('mydata.download')));
  const delEmail = h('input', { type: 'email', autocomplete: 'off', spellcheck: false });
  const delErr = errBox();
  const delAcc = fold('delete', t('account.delete_title'), h('p', {}, t('account.delete_text')),
    h('button', { class: 'btn danger', onclick: () => {
      delEmail.value = '';
      formError(delErr, null);
      const dlg = dialog(t('account.delete_title'), [h('p', {}, t('account.delete_confirm_text')),
        field(t('account.delete_confirm', { email: state.me.email }), delEmail, { required: true }), delErr], [
        h('button', { class: 'btn danger', onclick: async () => {
          try {
            await api('DELETE', '/me', { confirm: delEmail.value });
            dlg.close();
            await refreshMe();
            announce(t('account.deleted'));
            if (location.hash && location.hash !== '#/') location.hash = '#/'; else route();
          } catch (e) { formError(delErr, e); }
        } }, t('account.delete_button')),
        h('button', { class: 'btn', onclick: () => dlg.close() }, t('cancel'))]);
    } }, t('account.delete_button')));
  const everywhere = fold('everywhere', t('session.all_title'), h('p', {}, t('session.all_text')),
    h('button', { class: 'btn', onclick: () => confirmDialog(t('session.all_title'), t('session.all_confirm'), t('session.all_button'), async () => {
      await post('/auth/logout-all');
      await refreshMe(); announce(t('logged_out'));
      if (location.hash && location.hash !== '#/') location.hash = '#/'; else route();
    }) }, t('session.all_button')));
  const cal = await get('/calendar');
  const calErr = errBox();
  const calShow = (r) => {
    const out = h('input', { type: 'text', readonly: true, value: r.url });
    const webcal = r.url.replace(/^https?:/, 'webcal:');
    const dlg = dialog(t('cal.created_title'), [h('p', {}, t('cal.created_text')), field(t('cal.url'), out),
      h('p', {}, h('a', { href: webcal }, t('cal.subscribe')))],
    [h('button', { class: 'btn', onclick: async () => {
      try { await navigator.clipboard.writeText(r.url); announce(t('cal.copied')); } catch { out.select(); announce(t('cal.copy_failed')); }
    } }, t('cal.copy')), h('button', { class: 'btn primary', onclick: () => dlg.close() }, t('close'))]);
    dlg.addEventListener('close', () => profile()); // also on Escape: shows the new state
    out.select();
  };
  const calNew = async () => { try { calShow(await post('/calendar')); } catch (e) { formError(calErr, e); } };
  const calBox = fold('calendar', t('cal.title'), h('p', {}, t('cal.text')),
    h('p', {}, cal.active ? t('cal.active', { date: fmtDate(cal.created_at) }) : t('cal.inactive')), calErr,
    h('div', { class: 'actions' }, cal.active
      ? [h('button', { class: 'btn', onclick: () => confirmDialog(t('cal.renew_title'), t('cal.renew_text'), t('cal.renew'), async () => {
        const r = await post('/calendar');
        setTimeout(() => calShow(r)); // after the question has closed and given back the focus
      }) }, t('cal.renew')),
        h('button', { class: 'btn danger', onclick: () => confirmDialog(t('cal.end_title'), t('cal.end_text'), t('cal.end'), async () => { await del('/calendar'); announce(t('cal.ended')); profile(); }) }, t('cal.end'))]
      : h('button', { class: 'btn', onclick: calNew }, t('cal.create'))));
  const viewName = uid('view');
  const viewRadios = ['auto', 'app', 'web'].map(v => h('input', { type: 'radio', name: viewName, value: v, checked: viewSetting() === v, onchange: () => {
    try { localStorage.setItem(VIEW_KEY, v); } catch {}
    applyView();
    announce(appView() ? t('view.now_app') : t('view.now_web'));
  } }));
  const viewBox = fold('view', t('view.title'), h('fieldset', {}, h('legend', {}, t('view.legend')),
    viewRadios.map(r => field(t('view.' + r.value), r, { help: t('view.' + r.value + '_help') }))));
  page(t('profile.title'), h('p', { class: 'help' }, t('profile.fold_help')), form, viewBox, notif, calBox, pk, everywhere, ak, mydata, delAcc);
}

// ------------------------------------------------------------ admin

// ------------------------------------------------------------ change log

/** Areas of the filter: the first part of the action keys (texts audit.area.*). */
const AUDIT_AREAS = ['apikey', 'audit', 'branding', 'comment', 'date', 'directory', 'entry', 'group', 'item', 'list', 'login_settings', 'mail_log', 'mailtpl', 'mygroup', 'passkey', 'push_urgency', 'retention', 'role', 'session_days', 'template', 'user'];

/** The day of an <input type=date> as the start of that day in the chosen zone (ISO), next = the day after. */
function dayStart(v, next) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(v)) return '';
  const d = new Date(`${v}T00:00:00Z`);
  if (next) d.setUTCDate(d.getUTCDate() + 1);
  return fromZoneInput(d.toISOString().slice(0, 16));
}

/** Short text of a stored value (before/after of the log). */
function auditValue(v) {
  if (v === undefined || v === null || v === '') return t('audit.empty');
  if (typeof v === 'boolean') return v ? t('yes') : t('no');
  if (typeof v === 'object') return JSON.stringify(v);
  return String(v);
}

/** Only what changed: one row per field with the value before and after. */
function auditDiff(before, after) {
  const obj = (x) => x !== null && typeof x === 'object' && !Array.isArray(x);
  if (!obj(before) && !obj(after)) {
    return before === null && after === null ? [] : [['', before, after]];
  }
  const b = obj(before) ? before : {}, a = obj(after) ? after : {};
  return [...new Set([...Object.keys(b), ...Object.keys(a)])].sort()
    .filter(k => JSON.stringify(b[k]) !== JSON.stringify(a[k]))
    .map(k => [k, b[k], a[k]]);
}

/** Download of the change log as CSV with the filter in q. */
async function auditCSV(q, err) {
  try {
    const res = await fetch(`/api/v1/audit/export.csv?${q}`, { credentials: 'same-origin' });
    if (!res.ok) throw new ApiError(res.status, 'error', (await res.json()).error.message);
    const url = URL.createObjectURL(await res.blob());
    const a = h('a', { href: url, download: 'tickytally-protokoll.csv' });
    document.body.append(a); a.click(); a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 10000);
    announce(t('export.done'));
  } catch (e) { formError(err, e); }
}

/**
 * The change log and the sent mails (permission core.audit.read). Nothing is loaded before
 * "Show", because every look into the log is recorded. hl: level of the two sub-headings.
 */
function auditPanel(hl) {
  const tag = `h${hl}`;
  // changes
  const from = h('input', { type: 'date' }), to = h('input', { type: 'date' });
  const email = h('input', { type: 'email', autocomplete: 'off', maxlength: '320' });
  const listQ = h('input', { type: 'text', autocomplete: 'off', maxlength: '200' });
  const area = h('select', {}, h('option', { value: '' }, t('audit.area_any')),
    AUDIT_AREAS.map(a => [a, t('audit.area.' + a)]).sort((x, y) => x[1].localeCompare(y[1], lang)).map(([a, l]) => h('option', { value: a }, l)));
  const err = errBox();
  const out = h('div', {});
  const status = h('p', { role: 'status', class: 'sr-only' });
  const capId = uid('audit-cap');
  let pageNo = 1, query = null, body = null;
  const filter = () => {
    const q = new URLSearchParams();
    const f = dayStart(from.value, false), e = dayStart(to.value, true);
    if (f) q.set('from', f);
    if (e) q.set('to', e);
    if (email.value.trim()) q.set('email', email.value.trim());
    if (listQ.value.trim()) q.set('list_title', listQ.value.trim());
    if (area.value) q.set('area', area.value);
    return q;
  };
  const object = (x) => {
    const parts = [];
    if (x.list_id) parts.push(x.list_title || t('audit.deleted_list', { id: x.list_id }));
    if (x.entity === 'user' && (x.target_name || x.target_email)) parts.push(x.target_email ? `${x.target_name} <${x.target_email}>`.trim() : x.target_name);
    if (!parts.length) parts.push(t('audit.area.' + x.action.split('.')[0]));
    return parts.join(', ');
  };
  const rows = (entries) => entries.flatMap(x => {
    const action = t('audit.action.' + x.action);
    const time = fmtDate(x.at);
    const diff = auditDiff(x.before, x.after);
    const det = h('tr', { id: uid('audit-det'), hidden: true }, h('td', { colspan: '5' }, diff.length
      ? h('table', { class: 'audit-diff' }, h('caption', { class: 'sr-only' }, t('audit.details', { action, time })),
        h('thead', {}, h('tr', {}, [t('audit.field'), t('audit.before'), t('audit.after')].map(c => h('th', { scope: 'col' }, c)))),
        h('tbody', {}, diff.map(([k, b, a]) => h('tr', {}, h('th', { scope: 'row' }, k || '–'), h('td', {}, auditValue(b)), h('td', {}, auditValue(a))))))
      : h('p', { class: 'muted' }, t(x.before === null && x.after === null ? 'audit.no_fields' : 'audit.no_change'))));
    const btn = h('button', { type: 'button', class: 'btn small', 'aria-expanded': 'false', 'aria-controls': det.id, 'aria-label': t('audit.details', { action, time }), onclick: () => {
      const open = btn.getAttribute('aria-expanded') !== 'true';
      btn.setAttribute('aria-expanded', String(open)); det.hidden = !open;
    } }, t('audit.col_details'));
    const who = x.actor_id ? `${x.actor_name}${x.actor_email ? ` <${x.actor_email}>` : ''}`.trim() : t('audit.system');
    return [h('tr', { class: 'audit-row' }, h('td', {}, h('time', { datetime: x.at }, time)), h('td', {}, who), h('th', { scope: 'row' }, action), h('td', {}, object(x)), h('td', {}, btn)), det];
  });
  const load = async (more) => {
    try {
      if (!more) { query = filter(); pageNo = 1; } else pageNo++;
      const q = new URLSearchParams(query); if (pageNo > 1) q.set('page', String(pageNo));
      const res = await get(`/audit?${q}`);
      formError(err, null);
      if (!more) {
        body = h('tbody', {});
        out.replaceChildren(res.entries.length ? h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': capId },
          h('table', {}, h('caption', { id: capId }, t('audit.caption')),
            h('thead', {}, h('tr', {}, [t('audit.col_time'), t('audit.col_person'), t('audit.col_action'), t('audit.col_object'), t('audit.col_details')].map(c => h('th', { scope: 'col' }, c)))), body))
          : h('p', { class: 'muted' }, t('audit.none')));
      }
      const first = rows(res.entries);
      body?.append(...first);
      const n = body ? body.querySelectorAll(':scope > tr.audit-row').length : 0;
      out.querySelector('.audit-more')?.remove();
      if (res.more) out.append(h('button', { type: 'button', class: 'btn audit-more', onclick: async (ev) => { ev.currentTarget.disabled = true; await load(true); } }, t('audit.more')));
      status.textContent = res.entries.length ? t('audit.loaded', { n }) : t('audit.none');
      if (more && first.length) first[0].querySelector('button')?.focus(); // keep the place: on the first new row
    } catch (e) { formError(err, e); }
  };
  const changes = h('section', {}, h(tag, {}, t('audit.changes')), h('p', { class: 'help' }, t('audit.help')),
    h('form', { class: 'audit-filter', novalidate: true, onsubmit: (ev) => { ev.preventDefault(); load(false); } },
      field(t('audit.from'), from), field(t('audit.to'), to), field(t('audit.person'), email), field(t('audit.list'), listQ), field(t('audit.area'), area), err,
      h('div', { class: 'actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('audit.show')),
        h('button', { class: 'btn', type: 'button', onclick: () => auditCSV(filter(), err) }, t('audit.export')))),
    status, out);

  // sent mails
  const mFrom = h('input', { type: 'date' }), mTo = h('input', { type: 'date' });
  const mq = h('input', { type: 'search', autocomplete: 'off', maxlength: '200' });
  const mErr = errBox(), mOut = h('div', {}), mStatus = h('p', { role: 'status', class: 'sr-only' });
  const mCap = uid('mail-cap');
  let mPage = 1, mQuery = null, mBody = null;
  const mRows = (mails) => mails.map(m => h('tr', {}, h('td', {}, h('time', { datetime: m.created_at }, fmtDate(m.created_at))), h('td', {}, m.to), h('th', { scope: 'row' }, m.subject),
    h('td', {}, t('audit.status_' + m.status), m.status !== 'sent' && m.error ? h('span', { class: 'help' }, ' ' + t('audit.attempts', { n: m.attempts, error: m.error })) : null)));
  const mLoad = async (more) => {
    try {
      if (!more) {
        mQuery = new URLSearchParams(); mPage = 1;
        const f = dayStart(mFrom.value, false), e = dayStart(mTo.value, true);
        if (f) mQuery.set('from', f);
        if (e) mQuery.set('to', e);
        if (mq.value.trim()) mQuery.set('q', mq.value.trim());
      } else mPage++;
      const q = new URLSearchParams(mQuery); if (mPage > 1) q.set('page', String(mPage));
      const res = await get(`/mail-log?${q}`);
      formError(mErr, null);
      if (!more) {
        mBody = h('tbody', {});
        mOut.replaceChildren(res.mails.length ? h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': mCap },
          h('table', {}, h('caption', { id: mCap }, t('audit.mails_caption')),
            h('thead', {}, h('tr', {}, [t('audit.col_time'), t('audit.col_to'), t('audit.col_subject'), t('audit.col_status')].map(c => h('th', { scope: 'col' }, c)))), mBody))
          : h('p', { class: 'muted' }, t('audit.none')));
      }
      const added = mRows(res.mails);
      mBody?.append(...added);
      mOut.querySelector('.audit-more')?.remove();
      if (res.more) mOut.append(h('button', { type: 'button', class: 'btn audit-more', onclick: async (ev) => { ev.currentTarget.disabled = true; await mLoad(true); } }, t('audit.more')));
      mStatus.textContent = res.mails.length ? t('audit.loaded', { n: mBody.children.length }) : t('audit.none');
      if (more && added.length) { added[0].tabIndex = -1; added[0].focus(); }
    } catch (e) { formError(mErr, e); }
  };
  const mails = h('section', {}, h(tag, {}, t('audit.mails')), h('p', { class: 'help' }, t('audit.mails_help')),
    h('form', { class: 'audit-filter', novalidate: true, onsubmit: (ev) => { ev.preventDefault(); mLoad(false); } },
      field(t('audit.from'), mFrom), field(t('audit.to'), mTo), field(t('audit.search'), mq), mErr,
      h('div', { class: 'actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('audit.show')))),
    mStatus, mOut);
  return [changes, mails];
}

/** Own page for people who may read the log without being admins. */
function auditView() {
  if (!state.me) return loginView();
  if (!state.perms.includes('core.audit.read')) return page(t('error.title'), h('p', { role: 'alert' }, t('err.forbidden')));
  page(t('audit.title'), ...auditPanel(2));
}

async function adminView() {
  if (!state.admin) return page(t('error.title'), h('p', { role: 'alert' }, t('err.forbidden')));
  const [users, groups, roles, trash, ret, mails, sess, pushU, ls, dirSet, dirRuns] = await Promise.all([get('/users'), get('/groups'), get('/roles'), get('/trash'), get('/retention'), get('/mail-templates'), get('/session-days'), get('/push-urgency'), get('/login-settings'), get('/directory'), get('/directory/runs')]);
  const perms = state.site.permissions;
  const assignable = roles.filter(r => r.scope === 'global' && r.builtin !== 'everyone');
  const roleBoxes = (have) => assignable.map(r => h('input', { type: 'checkbox', value: String(r.id), checked: (have || []).includes(r.id) }));
  const roleFs = (boxes) => h('fieldset', {}, h('legend', {}, t('admin.roles')), assignable.map((r, i) => field(roleName(r), boxes[i])));
  const roleById = (id) => roles.find(r => r.id === id);

  const roleDialog = (r) => {
    const name = h('input', { type: 'text', maxlength: '100', value: r?.name || '', disabled: !!r?.builtin });
    const scopeName = uid('scope');
    const scopes = ['global', 'list'].map(v => h('input', { type: 'radio', name: scopeName, value: v, checked: (r?.scope || 'global') === v, disabled: !!r }));
    const box = h('div', {});
    let boxes = [];
    const draw = () => {
      const sc = scopes.find(x => x.checked).value;
      const list = perms.filter(p => (p.scope === 'list') === (sc === 'list'));
      boxes = list.map(p => h('input', { type: 'checkbox', value: p.key, checked: r?.perms.includes(p.key), disabled: r?.builtin === 'admin' }));
      box.replaceChildren(h('fieldset', {}, h('legend', {}, t('roles.perms')), list.map((p, i) => field(tx(p.label), boxes[i]))));
    };
    scopes.forEach(x => x.addEventListener('change', draw));
    draw();
    const err = errBox();
    const dlg = dialog(r ? t('roles.edit_title', { name: roleName(r) }) : t('roles.new'), [
      r?.builtin ? h('p', {}, t('roles.builtin_help', { name: roleName(r) })) : field(t('roles.name'), name, { required: true }),
      h('fieldset', {}, h('legend', {}, t('roles.scope')), scopes.map(x => field(t('roles.scope_' + x.value), x, { help: t('roles.scope_' + x.value + '_help') }))),
      box, err], [
      h('button', { class: 'btn primary', onclick: async () => {
        const body = { name: name.value, scope: scopes.find(x => x.checked).value, perms: boxes.filter(b => b.checked).map(b => b.value) };
        try { if (r) await put(`/roles/${r.id}`, body); else await post('/roles', body); dlg.close(); announce(t('saved')); adminView(); } catch (e) { formError(err, e); }
      } }, t('save')), h('button', { class: 'btn', onclick: () => dlg.close() }, t('cancel'))]);
  };

  const welcomeOpen = (u) => u.kind === 'user' && !u.confirmed && !u.disabled;
  const userDialog = (u) => {
    const email = h('input', { type: 'email', value: u?.email || '', disabled: !!u, autocomplete: 'off' });
    const name = h('input', { type: 'text', value: u?.name || '' });
    const uname = h('input', { type: 'text', value: u?.username || '', maxlength: '100', autocomplete: 'off', spellcheck: false });
    const lng = h('select', {}, ['de', 'en'].map(l => h('option', { value: l, selected: (u?.lang || 'de') === l }, l === 'de' ? 'Deutsch' : 'English')));
    const dis = h('input', { type: 'checkbox', checked: !!u?.disabled });
    const shared = groups.filter(g => !g.private);
    const gb = shared.map(g => h('input', { type: 'checkbox', value: String(g.id), checked: u?.groups.includes(g.id), disabled: g.synced }));
    const pb = roleBoxes(u?.roles);
    const err = errBox();
    const dlg = dialog(u ? t('admin.user_edit', { email: u.email }) : t('admin.user_new'), [
      field(t('login.email'), email, { required: true, help: u ? undefined : t('admin.welcome_help') }), field(t('profile.name'), name),
      field(t('admin.username'), uname, { help: t('admin.username_help') }), field(t('profile.lang'), lng),
      u ? field(t('admin.disabled'), dis, { help: t('admin.disabled_help') }) : null,
      shared.length ? h('fieldset', {}, h('legend', {}, t('admin.groups')), shared.some(g => g.synced) ? h('p', { class: 'help' }, t('synced.groups_help')) : null,
        shared.map((g, i) => field(g.synced ? `${g.name} (${t('synced.' + g.source)})` : g.name, gb[i]))) : null,
      roleFs(pb), err], [
      h('button', { class: 'btn primary', onclick: async () => {
        const body = { email: email.value.trim(), name: name.value, username: uname.value.trim(), lang: lng.value, disabled: dis.checked,
          groups: gb.filter(b => b.checked && !b.disabled).map(b => Number(b.value)), roles: pb.filter(b => b.checked).map(b => Number(b.value)) };
        try { if (u) await put(`/users/${u.id}`, body); else await post('/users', body); dlg.close(); announce(u ? t('saved') : t('admin.welcome_sent', { email: body.email })); adminView(); } catch (e) { formError(err, e); }
      } }, t('save')), h('button', { class: 'btn', onclick: () => dlg.close() }, t('cancel'))]);
  };

  const groupDialog = (g) => {
    const name = h('input', { type: 'text', maxlength: '200', value: g?.name || '', readonly: !!g?.synced });
    const pb = roleBoxes(g?.roles);
    const err = errBox();
    const dlg = dialog(g ? t('admin.group_edit', { name: g.name }) : t('admin.group_new'), [
      field(t('admin.group_name'), name, { required: true, help: g?.synced ? t('synced.' + g.source + '_help') : undefined }), g?.private ? h('p', { class: 'help' }, t('groups.private_admin', { owner: g.owner })) : roleFs(pb), err], [
      h('button', { class: 'btn primary', onclick: async () => {
        const body = { name: name.value, roles: pb.filter(b => b.checked).map(b => Number(b.value)) };
        try { if (g) await put(`/groups/${g.id}`, body); else await post('/groups', body); dlg.close(); announce(t('saved')); adminView(); } catch (e) { formError(err, e); }
      } }, t('save')), h('button', { class: 'btn', onclick: () => dlg.close() }, t('cancel'))]);
  };

  const uFilter = h('input', { type: 'search', autocomplete: 'off' });
  const uStatus = h('p', { role: 'status', class: 'sr-only' });
  const uCap = 'fold-admin-users'; // heading of its folded part
  const uTable = h('table', { 'aria-labelledby': uCap },
    h('thead', {}, h('tr', {}, [t('login.email'), t('profile.name'), t('admin.kind'), t('admin.groups'), t('entries.actions')].map(x => h('th', { scope: 'col' }, x)))),
    h('tbody', {}, users.map(u => h('tr', { dataset: { q: (u.email + ' ' + u.name + ' ' + (u.username || '')).toLowerCase() } },
      h('th', { scope: 'row' }, u.email), h('td', {}, u.name, u.username ? h('span', { class: 'muted block' }, t('admin.username_is', { name: u.username })) : null), h('td', {}, u.kind === 'deleted' ? t('admin.kind.deleted') : u.disabled ? t('admin.is_disabled') : t('admin.kind.' + u.kind),
        welcomeOpen(u) ? [h('br'), h('span', { class: 'muted' }, t('admin.unconfirmed'))] : null),
      h('td', {}, u.groups.map(id => groups.find(g => g.id === id)?.name).filter(Boolean).join(', ')),
      h('td', {}, h('div', { class: 'row-actions' }, h('button', { class: 'btn small', onclick: () => userDialog(u) }, t('edit'), h('span', { class: 'sr-only' }, ` ${u.email}`)),
        welcomeOpen(u) ? h('button', { class: 'btn small', onclick: async (ev) => {
          try { await post(`/users/${u.id}/welcome`); announce(t('admin.welcome_sent', { email: u.email })); } catch (e) { announce(errText(e)); ev.target.focus(); }
        } }, t('admin.welcome_again'), h('span', { class: 'sr-only' }, ` ${u.email}`)) : null))))));
  uFilter.addEventListener('input', () => {
    const q = uFilter.value.trim().toLowerCase(); let n = 0;
    for (const tr of uTable.tBodies[0].rows) { const s = tr.dataset.q.includes(q); tr.hidden = !s; n += s; }
    uStatus.textContent = t('filter.count', { n });
  });
  const gCap = 'fold-admin-groups';
  const gTable = groups.length ? h('table', { 'aria-labelledby': gCap },
    h('thead', {}, h('tr', {}, [t('admin.group_name'), t('admin.members'), t('admin.roles'), t('entries.actions')].map(x => h('th', { scope: 'col' }, x)))),
    h('tbody', {}, groups.map(g => h('tr', {}, h('th', { scope: 'row' }, g.private ? t('groups.private_of', { name: g.name, owner: g.owner }) : g.synced ? `${g.name} (${t('synced.' + g.source)})` : g.name), h('td', {}, String(g.members)),
      h('td', {}, (g.roles || []).map(id => roleById(id)).filter(Boolean).map(roleName).join(', ')),
      h('td', {}, h('div', { class: 'row-actions' },
        h('button', { class: 'btn small', onclick: () => groupDialog(g) }, t('edit'), h('span', { class: 'sr-only' }, ` ${g.name}`)),
        g.synced ? null : h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('admin.group_delete_title'), t('admin.group_delete_text', { name: g.name }), t('delete'), async () => { await del(`/groups/${g.id}`); adminView(); }) },
          t('delete'), h('span', { class: 'sr-only' }, ` ${g.name}`)))))))) : h('p', { class: 'muted' }, t('vis.no_groups'));
  const rCap = 'fold-admin-roles';
  const rTable = h('table', { 'aria-labelledby': rCap },
    h('thead', {}, h('tr', {}, [t('roles.name'), t('roles.scope'), t('roles.perms'), t('admin.members'), t('entries.actions')].map(x => h('th', { scope: 'col' }, x)))),
    h('tbody', {}, roles.map(r => h('tr', {}, h('th', { scope: 'row' }, roleName(r)), h('td', {}, t('roles.scope_' + r.scope)),
      h('td', {}, r.perms.map(permLabel).join(', ') || t('roles.no_perms')), h('td', {}, r.builtin === 'everyone' ? t('roles.everyone_members') : String(r.members)),
      h('td', {}, h('div', { class: 'row-actions' },
        h('button', { class: 'btn small', onclick: () => roleDialog(r) }, t('edit'), h('span', { class: 'sr-only' }, ` ${roleName(r)}`)),
        r.builtin ? null : h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('roles.delete_title'), t('roles.delete_text', { name: r.name }), t('delete'), async () => { await del(`/roles/${r.id}`); adminView(); }) },
          t('delete'), h('span', { class: 'sr-only' }, ` ${r.name}`))))))));
  const tCap = 'fold-admin-trash';
  const tTable = trash.length ? h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': tCap }, h('table', { 'aria-labelledby': tCap },
    h('thead', {}, h('tr', {}, [t('trash.list'), t('trash.owner'), t('trash.entries'), t('trash.deleted_at'), t('trash.purge_at'), t('entries.actions')].map(x => h('th', { scope: 'col' }, x)))),
    h('tbody', {}, trash.map(l => h('tr', {}, h('th', { scope: 'row' }, l.title), h('td', {}, l.owner || t('entries.deleted_person')), h('td', {}, String(l.entries)),
      h('td', {}, fmtDate(l.deleted_at)), h('td', {}, fmtDate(l.purge_at)),
      h('td', {}, h('button', { class: 'btn small', onclick: async () => {
        try { await post(`/trash/${l.id}/restore`); announce(t('trash.restored', { title: l.title })); adminView(); } catch (e) { showError(e); }
      } }, t('trash.restore'), h('span', { class: 'sr-only' }, ` ${l.title}`)))))))) : h('p', { class: 'muted' }, t('trash.empty'));
  const days = (v, min) => h('input', { type: 'number', min: String(min), max: '3650', step: '1', required: true, value: String(v), inputmode: 'numeric' });
  const rTrash = days(ret.trash_days, 1), rAudit = days(ret.audit_days, 30), rMail = days(ret.mail_days, 1);
  const retErr = errBox();
  const retForm = h('form', { novalidate: true, onsubmit: async (ev) => {
    ev.preventDefault();
    try {
      await put('/retention', { trash_days: Number(rTrash.value), audit_days: Number(rAudit.value), mail_days: Number(rMail.value) });
      formError(retErr, null); announce(t('saved'));
    } catch (e) { formError(retErr, e); }
  } }, h('p', { class: 'help' }, t('retention.help')),
    field(t('retention.trash'), rTrash, { required: true }), field(t('retention.audit'), rAudit, { required: true, help: t('retention.audit_help') }),
    field(t('retention.mail'), rMail, { required: true }), retErr, h('button', { class: 'btn primary', type: 'submit' }, t('save')));
  const sPk = days(sess.passkey_days, 0), sLink = days(sess.link_days, 0);
  const sessErr = errBox();
  const sessForm = h('form', { novalidate: true, onsubmit: async (ev) => {
    ev.preventDefault();
    try { await put('/session-days', { passkey_days: Number(sPk.value), link_days: Number(sLink.value) }); formError(sessErr, null); announce(t('saved')); } catch (e) { formError(sessErr, e); }
  } }, h('p', { class: 'help' }, t('session.help')),
    field(t('session.passkey'), sPk, { required: true }), field(t('session.link'), sLink, { required: true }),
    sessErr, h('button', { class: 'btn primary', type: 'submit' }, t('save')));
  const puSel = h('select', {}, ['high', 'normal'].map(u => h('option', { value: u, selected: pushU.urgency === u }, t('push.urgency_' + u))));
  const puErr = errBox();
  const puForm = h('form', { novalidate: true, onsubmit: async (ev) => {
    ev.preventDefault();
    try { await put('/push-urgency', { urgency: puSel.value }); formError(puErr, null); announce(t('saved')); } catch (e) { formError(puErr, e); }
  } }, field(t('push.admin_urgency'), puSel, { help: t('push.admin_help') }), puErr, h('button', { class: 'btn primary', type: 'submit' }, t('save')));
  const lsForm = loginSettingsForm(ls);
  const dirPart = directoryPart(dirSet, dirRuns);
  const brand = state.site.brand || {};
  const bName = h('input', { type: 'text', maxlength: '60', value: brand.name || '', placeholder: 'Tickytally', autocomplete: 'off' });
  const colorIn = (v) => h('input', { type: 'text', value: v || '', placeholder: '#2f2a8f', pattern: '#[0-9a-fA-F]{6}', maxlength: '7', autocomplete: 'off', spellcheck: false });
  const bAccent = colorIn(brand.accent), bDark = colorIn(brand.accent_dark);
  bDark.placeholder = '#a9a3ff';
  const brandErr = errBox();
  const brandForm = h('form', { novalidate: true, onsubmit: async (ev) => {
    ev.preventDefault();
    try {
      await put('/branding', { name: bName.value, accent: bAccent.value, accent_dark: bDark.value });
      formError(brandErr, null); await reloadBrand(); announce(t('saved'));
    } catch (e) { formError(brandErr, e); }
  } }, h('p', { class: 'help' }, t('brand.help')),
    field(t('brand.name'), bName, { help: t('brand.name_help') }),
    field(t('brand.accent'), bAccent, { help: t('brand.accent_help') }),
    field(t('brand.accent_dark'), bDark, { help: t('brand.accent_dark_help') }),
    brandErr, h('button', { class: 'btn primary', type: 'submit' }, t('save')));
  const logoFile = h('input', { type: 'file', accept: 'image/png,image/jpeg' });
  const logoErr = errBox();
  const logoForm = h('form', { novalidate: true, onsubmit: async (ev) => {
    ev.preventDefault();
    const f = logoFile.files[0];
    if (!f) { formError(logoErr, new ApiError(400, 'bad_request', 'err.logo_format')); return; }
    try {
      const data = await new Promise((res, rej) => { const r = new FileReader(); r.onload = () => res(String(r.result).split(',')[1] || ''); r.onerror = rej; r.readAsDataURL(f); });
      await put('/branding/logo', { data });
      formError(logoErr, null); await reloadBrand(); announce(t('brand.logo_saved')); adminView();
    } catch (e) { formError(logoErr, e); }
  } }, field(t('brand.logo'), logoFile, { help: t('brand.logo_help') }), logoErr,
    h('div', { class: 'row-actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('brand.logo_upload')),
      brand.logo ? h('button', { class: 'btn danger', type: 'button', onclick: () => confirmDialog(t('brand.logo_delete_title'), t('brand.logo_delete_text'), t('delete'),
        async () => { await del('/branding/logo'); await reloadBrand(); announce(t('brand.logo_deleted')); adminView(); }) }, t('brand.logo_delete')) : null));
  const langName = (l) => (l === 'en' ? 'English' : 'Deutsch');
  const mailName = (m) => `${t('mailtpl.' + m.key)} (${langName(m.lang)})`;
  const mailDialog = (m) => {
    const subject = h('input', { type: 'text', maxlength: '200', value: m.text.subject, lang: m.lang, spellcheck: true });
    const body = h('textarea', { rows: '12', maxlength: '5000', lang: m.lang, spellcheck: true }, m.text.body);
    const vars = m.vars.map(v => `{{${v}}} ${t('mailtpl.var.' + v)}`).join(', ');
    const err = errBox();
    // insert a placeholder where the cursor was last (subject or text)
    let target = body;
    subject.addEventListener('focus', () => { target = subject; });
    body.addEventListener('focus', () => { target = body; });
    const varSel = h('select', {}, m.vars.map(v => h('option', { value: v }, `{{${v}}} ${t('mailtpl.var.' + v)}`)));
    const insert = h('button', { type: 'button', class: 'btn', onclick: () => {
      const text = `{{${varSel.value}}}`;
      target.setRangeText(text, target.selectionStart ?? target.value.length, target.selectionEnd ?? target.value.length, 'end');
      target.focus();
      announce(t('mailtpl.inserted', { v: text, field: t(target === subject ? 'mailtpl.subject' : 'mailtpl.body') }));
    } }, t('mailtpl.insert'));
    const dlg = dialog(t('mailtpl.edit_title', { name: mailName(m) }), [
      h('p', { class: 'help' }, t('mailtpl.help')),
      field(t('mailtpl.subject'), subject, { required: true }),
      field(t('mailtpl.body'), body, { required: true, help: t('mailtpl.vars', { vars }) }),
      h('div', { class: 'inline-fields' }, field(t('mailtpl.var_choose'), varSel, { help: t('mailtpl.insert_help') }), h('p', {}, insert)), err], [
      h('button', { class: 'btn primary', onclick: async () => {
        try { await put(`/mail-templates/${m.key}/${m.lang}`, { subject: subject.value, body: body.value }); dlg.close(); announce(t('saved')); adminView(); } catch (e) { formError(err, e); }
      } }, t('save')),
      h('button', { class: 'btn', onclick: () => { subject.value = m.default.subject; body.value = m.default.body; announce(t('mailtpl.default_filled')); } }, t('mailtpl.fill_default')),
      h('button', { class: 'btn', onclick: () => dlg.close() }, t('cancel'))]);
  };
  const mCap = 'fold-admin-mail';
  const mTable = h('table', { 'aria-labelledby': mCap },
    h('thead', {}, h('tr', {}, [t('mailtpl.mail'), t('mailtpl.subject'), t('mailtpl.state'), t('entries.actions')].map(x => h('th', { scope: 'col' }, x)))),
    h('tbody', {}, mails.map(m => h('tr', {}, h('th', { scope: 'row' }, mailName(m)), h('td', {}, m.text.subject),
      h('td', {}, m.custom ? t('mailtpl.custom') : t('mailtpl.builtin')),
      h('td', {}, h('div', { class: 'row-actions' },
        h('button', { class: 'btn small', onclick: () => mailDialog(m) }, t('edit'), h('span', { class: 'sr-only' }, ` ${mailName(m)}`)),
        m.custom ? h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('mailtpl.reset_title'), t('mailtpl.reset_text', { name: mailName(m) }), t('mailtpl.reset'),
          async () => { await del(`/mail-templates/${m.key}/${m.lang}`); announce(t('mailtpl.reset_done')); adminView(); }) },
          t('mailtpl.reset'), h('span', { class: 'sr-only' }, ` ${mailName(m)}`)) : null))))));
  // every part folded (aufgeräumt); open parts stay open in this tab
  page(t('admin.title'), h('p', { class: 'help' }, t('admin.fold_help')),
    fold('admin-users', t('admin.users'), h('button', { class: 'btn', onclick: () => userDialog(null) }, t('admin.user_new')),
      field(t('filter.users'), uFilter), uStatus, h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': 'fold-admin-users' }, uTable)),
    fold('admin-groups', t('admin.groups'), h('button', { class: 'btn', onclick: () => groupDialog(null) }, t('admin.group_new')),
      groups.length ? h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': 'fold-admin-groups' }, gTable) : gTable),
    fold('admin-roles', t('admin.roles'), h('p', { class: 'help' }, t('roles.admin_help')), h('button', { class: 'btn', onclick: () => roleDialog(null) }, t('roles.new')),
      h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': 'fold-admin-roles' }, rTable)),
    fold('admin-trash', t('trash.title'), h('p', { class: 'help' }, t('trash.help')), tTable),
    fold('admin-brand', t('brand.title'), brandForm, logoForm),
    fold('admin-mail', t('mailtpl.title'), h('p', { class: 'help' }, t('mailtpl.intro')),
      h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': 'fold-admin-mail' }, mTable)),
    fold('admin-login', t('loginset.title'), lsForm),
    fold('admin-directory', t('directory.title'), ...dirPart),
    fold('admin-session', t('session.title'), sessForm),
    fold('admin-push', t('push.admin_title'), puForm),
    fold('admin-retention', t('retention.title'), retForm),
    fold('admin-audit', t('audit.title'), ...auditPanel(3)));
}

/** Admin: sync of people and groups from a directory (LDAP), with preview, run and the newest runs. */
function directoryPart(ds, runs) {
  const text = (v, o = {}) => h('input', { type: 'text', value: v ?? '', autocomplete: 'off', spellcheck: false, ...o });
  const check = (v) => h('input', { type: 'checkbox', checked: !!v });
  const num = (v, min, max) => h('input', { type: 'number', inputmode: 'numeric', min: String(min), max: String(max), value: String(v) });
  const sel = (v, opts, key) => h('select', {}, opts.map(o => h('option', { value: o, selected: v === o }, t(key + o))));
  const f = {
    enabled: check(ds.enabled), url: text(ds.url, { type: 'url', placeholder: 'ldaps://ldap.example.com', readonly: ds.url_env }), start_tls: check(ds.start_tls),
    ca_cert: h('textarea', { rows: '4', spellcheck: false }, ds.ca_cert || ''),
    bind_dn: text(ds.bind_dn, { placeholder: 'cn=tickytally,ou=services,dc=example,dc=com' }),
    bind_password: h('input', { type: 'password', autocomplete: 'new-password', disabled: ds.password_env }),
    base_dn: text(ds.base_dn, { placeholder: 'dc=example,dc=com' }), user_filter: text(ds.user_filter), disabled_filter: text(ds.disabled_filter),
    attr_subject: text(ds.attr_subject), attr_email: text(ds.attr_email), attr_name: text(ds.attr_name), attr_username: text(ds.attr_username, { placeholder: 'uid' }),
    group_mode: sel(ds.group_mode, ['none', 'memberof', 'search'], 'directory.group_mode_'), attr_groups: text(ds.attr_groups),
    group_base_dn: text(ds.group_base_dn), group_filter: text(ds.group_filter), group_member_attr: text(ds.group_member_attr),
    group_name_attr: text(ds.group_name_attr), interval_minutes: num(ds.interval_minutes, 5, 10080), create_users: check(ds.create_users),
    new_kind: sel(ds.new_kind, ['user', 'guest'], 'directory.new_'), disable_missing: check(ds.disable_missing),
    max_disable_percent: num(ds.max_disable_percent, 0, 100),
  };
  const body = () => {
    const b = {};
    for (const [k, el] of Object.entries(f)) b[k] = el.type === 'checkbox' ? el.checked : el.type === 'number' ? Number(el.value) : el.value;
    return b;
  };
  const err = errBox();
  const result = h('div', { role: 'status' });
  const counts = (c) => Object.entries(c || {}).filter(([, n]) => n).map(([k, n]) => `${t('directory.count_' + k)}: ${n}`).join(', ');
  const show = (r) => {
    result.replaceChildren(h('p', {}, t('directory.status_' + r.status), r.message ? ` ${t(r.message)}` : '', ' ', counts(r.counts)),
      r.notes?.length ? h('ul', {}, r.notes.map(n => { const [k, v] = n.split(/:(.*)/s); return h('li', {}, t('directory.note_' + k, { v })); })) : null,
      r.status === 'refused' ? h('button', { class: 'btn danger', type: 'button', onclick: () => run(false, true) }, t('directory.force')) : null);
  };
  const run = async (preview, force = false) => {
    try {
      const r = await post('/directory/run', { preview, force });
      formError(err, null); show(r);
      if (!preview) renderRuns(await get('/directory/runs'));
    } catch (e) { formError(err, e); }
  };
  const save = async () => { await put('/directory', body()); f.bind_password.value = ''; };
  const pwHelp = ds.password_env ? t('directory.password_env') : ds.password_set ? t('loginset.secret_set') : t('directory.password_help');
  const when = (x) => x ? fmtDate(x) : '';
  const runRows = (rs) => rs.map(r => h('li', {}, `${when(r.started_at)}: ${t('directory.status_' + r.status)}`, r.message ? ` ${t(r.message)}` : '',
    ` (${r.triggered_by || t(r.manual ? 'directory.by_deleted' : 'directory.schedule')})`, counts(r.counts) ? ` – ${counts(r.counts)}` : ''));
  const runBox = h('div', {});
  const renderRuns = (rs) => runBox.replaceChildren(rs.length ? h('ul', {}, runRows(rs)) : h('p', { class: 'muted' }, t('directory.no_runs')));
  renderRuns(runs);
  const form = h('form', { novalidate: true, onsubmit: async (ev) => {
    ev.preventDefault();
    try { await save(); formError(err, null); announce(t('saved')); } catch (e) { formError(err, e); }
  } }, h('p', { class: 'help' }, t('directory.help')),
    field(t('directory.enabled'), f.enabled, { help: t('directory.enabled_help') }),
    h('fieldset', {}, h('legend', {}, t('directory.connection')),
      ds.url_missing ? h('p', { class: 'notice' }, t('err.ldap_env_url')) : null,
      field(t('directory.url'), f.url, { help: t(ds.url_env ? 'directory.url_env' : 'directory.url_help') }), field(t('directory.start_tls'), f.start_tls),
      field(t('directory.ca_cert'), f.ca_cert, { help: t('directory.ca_help') }),
      field(t('directory.bind_dn'), f.bind_dn), field(t('directory.password'), f.bind_password, { help: pwHelp })),
    h('fieldset', {}, h('legend', {}, t('directory.people')),
      field(t('directory.base_dn'), f.base_dn), field(t('directory.user_filter'), f.user_filter),
      field(t('directory.disabled_filter'), f.disabled_filter, { help: t('directory.disabled_help') }),
      field(t('directory.attr_subject'), f.attr_subject, { help: t('directory.subject_help') }),
      field(t('directory.attr_email'), f.attr_email), field(t('directory.attr_name'), f.attr_name),
      field(t('directory.attr_username'), f.attr_username, { help: t('directory.username_help') }),
      field(t('directory.create_users'), f.create_users), field(t('directory.new_kind'), f.new_kind),
      field(t('directory.disable_missing'), f.disable_missing, { help: t('directory.disable_help') }),
      field(t('directory.max_disable'), f.max_disable_percent, { help: t('directory.max_disable_help') })),
    h('fieldset', {}, h('legend', {}, t('directory.groups')),
      field(t('directory.group_mode'), f.group_mode), field(t('directory.attr_groups'), f.attr_groups),
      field(t('directory.group_base_dn'), f.group_base_dn, { help: t('directory.group_base_help') }),
      field(t('directory.group_filter'), f.group_filter), field(t('directory.group_member_attr'), f.group_member_attr),
      field(t('directory.group_name_attr'), f.group_name_attr)),
    field(t('directory.interval'), f.interval_minutes, { help: t('directory.interval_help') }),
    err, h('div', { class: 'row-actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('save')),
      h('button', { class: 'btn', type: 'button', onclick: async () => { try { await save(); await run(true); } catch (e) { formError(err, e); } } }, t('directory.preview')),
      h('button', { class: 'btn', type: 'button', onclick: async () => { try { await save(); await run(false); } catch (e) { formError(err, e); } } }, t('directory.run'))),
    result);
  return [form, h('h3', {}, t('directory.runs')), runBox];
}

/** Admin: labels of the login buttons, OpenID Connect and login through a reverse proxy. */
function loginSettingsForm(ls) {
  const text = (v, o = {}) => h('input', { type: 'text', value: v || '', autocomplete: 'off', spellcheck: false, ...o });
  const check = (v) => h('input', { type: 'checkbox', checked: !!v });
  const newSel = (v) => h('select', {}, ['none', 'guest', 'user'].map(k => h('option', { value: k, selected: v === k }, t('loginset.new_' + k))));
  const matchSel = (v) => h('select', {}, ['email', 'username'].map(k => h('option', { value: k, selected: (v || 'email') === k }, t('loginset.match_' + k))));
  const f = {
    passkey_label_de: text(ls.passkey_label_de, { maxlength: '60', placeholder: t('login.passkey') }),
    passkey_label_en: text(ls.passkey_label_en, { maxlength: '60' }),
    oidc_enabled: check(ls.oidc_enabled),
    oidc_label_de: text(ls.oidc_label_de, { maxlength: '60', placeholder: t('login.oidc') }),
    oidc_label_en: text(ls.oidc_label_en, { maxlength: '60' }),
    oidc_issuer: text(ls.oidc_issuer, { type: 'url', placeholder: 'https://login.example.com/realms/firma', readonly: ls.oidc_issuer_env }),
    oidc_client_id: text(ls.oidc_client_id),
    oidc_client_secret: h('input', { type: 'password', autocomplete: 'new-password', disabled: ls.oidc_secret_env }),
    oidc_scopes: text(ls.oidc_scopes),
    oidc_claim_email: text(ls.oidc_claim_email),
    oidc_claim_name: text(ls.oidc_claim_name),
    oidc_trust_email: check(ls.oidc_trust_email),
    oidc_domains: text(ls.oidc_domains, { placeholder: 'example.com' }),
    oidc_new_accounts: newSel(ls.oidc_new_accounts),
    oidc_match: matchSel(ls.oidc_match),
    oidc_claim_username: text(ls.oidc_claim_username),
    oidc_claim_groups: text(ls.oidc_claim_groups, { placeholder: 'groups' }),
    oidc_groups_allowed: h('textarea', { rows: '3', spellcheck: false }, ls.oidc_groups_allowed || ''),
    oidc_single_logout: check(ls.oidc_single_logout),
    proxy_enabled: check(ls.proxy_enabled),
    proxy_header: text(ls.proxy_header),
    proxy_name_header: text(ls.proxy_name_header),
    proxy_email_domain: text(ls.proxy_email_domain, { placeholder: 'example.com' }),
    proxy_trusted: text(ls.proxy_trusted, { placeholder: '127.0.0.1, 172.17.0.0/16' }),
    proxy_match: matchSel(ls.proxy_match),
    proxy_email_header: text(ls.proxy_email_header),
    proxy_new_accounts: newSel(ls.proxy_new_accounts),
  };
  const secretHelp = ls.oidc_secret_env ? t('loginset.secret_env') : ls.oidc_secret_set ? t('loginset.secret_set') : t('loginset.secret_help');
  const err = errBox();
  return h('form', { novalidate: true, onsubmit: async (ev) => {
    ev.preventDefault();
    const body = {};
    for (const [k, el] of Object.entries(f)) body[k] = el.type === 'checkbox' ? el.checked : el.value;
    try {
      await put('/login-settings', body);
      f.oidc_client_secret.value = '';
      state.site = await get('/site');
      formError(err, null); announce(t('saved'));
    } catch (e) { formError(err, e); }
  } }, h('p', { class: 'help' }, t('loginset.help')),
    h('fieldset', {}, h('legend', {}, t('loginset.buttons')),
      field(t('loginset.passkey_de'), f.passkey_label_de, { help: t('loginset.label_help') }), field(t('loginset.passkey_en'), f.passkey_label_en)),
    h('fieldset', {}, h('legend', {}, t('loginset.oidc')),
      ls.oidc_issuer_missing ? h('p', { class: 'notice' }, t('loginset.issuer_missing')) : null,
      field(t('loginset.oidc_enabled'), f.oidc_enabled, { help: t('loginset.oidc_help') }),
      field(t('loginset.oidc_de'), f.oidc_label_de, { help: t('loginset.label_help') }), field(t('loginset.oidc_en'), f.oidc_label_en),
      field(t('loginset.issuer'), f.oidc_issuer, { help: t(ls.oidc_issuer_env ? 'loginset.issuer_env' : 'loginset.issuer_help') }),
      h('p', { class: 'help' }, t('loginset.redirect'), ' ', h('code', {}, ls.oidc_redirect_uri)),
      field(t('loginset.client_id'), f.oidc_client_id), field(t('loginset.secret'), f.oidc_client_secret, { help: secretHelp }),
      field(t('loginset.scopes'), f.oidc_scopes), field(t('loginset.claim_email'), f.oidc_claim_email), field(t('loginset.claim_name'), f.oidc_claim_name),
      field(t('loginset.claim_username'), f.oidc_claim_username),
      field(t('loginset.oidc_match'), f.oidc_match, { help: t('loginset.match_help') }),
      field(t('loginset.trust_email'), f.oidc_trust_email, { help: t('loginset.trust_email_help') }),
      field(t('loginset.domains'), f.oidc_domains, { help: t('loginset.domains_help') }),
      field(t('loginset.oidc_new'), f.oidc_new_accounts),
      field(t('loginset.claim_groups'), f.oidc_claim_groups, { help: t('loginset.claim_groups_help') }),
      field(t('loginset.groups_allowed'), f.oidc_groups_allowed, { help: t('loginset.groups_allowed_help') }),
      field(t('loginset.single_logout'), f.oidc_single_logout, { help: t('loginset.single_logout_help') }),
      h('p', { class: 'help' }, t('loginset.logout_uri'), ' ', h('code', {}, ls.oidc_logout_uri)),
      h('p', { class: 'help' }, t('loginset.backchannel'), ' ', h('code', {}, ls.oidc_backchannel_uri))),
    h('fieldset', {}, h('legend', {}, t('loginset.proxy')),
      field(t('loginset.proxy_enabled'), f.proxy_enabled, { help: t('loginset.proxy_help') }),
      field(t('loginset.proxy_trusted'), f.proxy_trusted, { help: t('loginset.proxy_trusted_help') }),
      field(t('loginset.proxy_header'), f.proxy_header), field(t('loginset.proxy_match'), f.proxy_match, { help: t('loginset.proxy_match_help') }),
      field(t('loginset.proxy_name_header'), f.proxy_name_header), field(t('loginset.proxy_email_header'), f.proxy_email_header, { help: t('loginset.proxy_email_header_help') }),
      field(t('loginset.proxy_email_domain'), f.proxy_email_domain, { help: t('loginset.proxy_email_domain_help') }),
      field(t('loginset.proxy_new'), f.proxy_new_accounts)),
    err, h('button', { class: 'btn primary', type: 'submit' }, t('save')));
}

// ------------------------------------------------------------ updates

// times in forms: in the person's chosen time zone (profile), otherwise the device's
const toLocalInput = toZoneInput;
const fromLocalInput = fromZoneInput;

// Install as an app: Chrome/Edge/Android offer a prompt, iPhone/iPad need "Add to Home Screen".
const standalone = () => matchMedia('(display-mode: standalone)').matches || navigator.standalone === true;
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
function setupOnline() {
  const bar = document.getElementById('offline');
  const show = () => { bar.hidden = navigator.onLine; bar.textContent = navigator.onLine ? '' : t('offline.text'); };
  window.addEventListener('online', () => { show(); announce(t('offline.back')); });
  window.addEventListener('offline', show);
  show();
}

// Updates: a new service worker takes over at once (skipWaiting + clients.claim). The page then
// loads again by itself, unless someone is typing or a dialog is open: then a dialog offers the
// update and it happens with the next page change. Nothing typed gets lost.
const update = { pending: false, dirty: false };

function hasUnsavedInput() {
  return update.dirty || leave.dirty || !!document.querySelector('dialog[open]:not(#menu)');
}

function applyUpdate() {
  sessionStorage.setItem('tt-updated', '1');
  location.reload();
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

function registerSW() {
  setupOnline();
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

start().catch(showError);
