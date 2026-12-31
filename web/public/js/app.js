// Tickytally: start and the pages of the app.
import { state, main } from './state.js?v=0.10.0';
import { get } from './api.js?v=0.10.0';
import { loadLang } from './i18n.js?v=0.10.0';
import * as notify from './notify.js?v=0.10.0';
import { views, route, leave, markDirty, onHashChange, showError } from './page.js?v=0.10.0';
import { applyBrand, refreshMe, renderChrome, setupMenu, setupOnline, registerSW } from './chrome.js?v=0.10.0';
import { loginView, loginLink, offerPush } from './login.js?v=0.10.0';
import { overview, home } from './home.js?v=0.10.0';
import { showList, joinView } from './list.js?v=0.10.0';
import { reviewView } from './review.js?v=0.10.0';
import { fillView, doneView } from './fill.js?v=0.10.0';
import { listQR, listRoles } from './list-roles.js?v=0.10.0';
import { editList } from './list-form.js?v=0.10.0';
import { helpView, aboutView } from './help.js?v=0.10.0';
import { groupsView } from './groups.js?v=0.10.0';
import { profile } from './profile.js?v=0.10.0';
import { auditView } from './audit.js?v=0.10.0';
import { adminView, adminArea } from './admin.js?v=0.10.0';

async function start() {
  Object.assign(views, { routes, login: loginView });
  const pref = (navigator.language || 'de').startsWith('de') ? 'de' : 'en';
  await loadLang(localStorage.getItem('tt-lang') || pref);
  // all that works without the server comes first: the menu and the hint that there is no connection
  setupOnline();
  setupMenu();
  // sizes for app.css: window width without the scroll bar (tables wider than the content) and the
  // heights of the bars, which must not cover the element with the focus (WCAG 2.4.11)
  const root = document.documentElement;
  const measure = (el, name, size) => new ResizeObserver(() => root.style.setProperty(name, `${size(el)}px`)).observe(el);
  measure(root, '--vw', el => el.clientWidth);
  measure(document.querySelector('.topbar'), '--bar', el => el.offsetHeight);
  measure(document.getElementById('tabbar'), '--tabs', el => el.offsetHeight);
  // the skip link jumps to the content without changing the address (the address is the page)
  document.querySelector('.skip-link')?.addEventListener('click', (ev) => { ev.preventDefault(); main().focus(); main().scrollIntoView(); });
  window.addEventListener('hashchange', onHashChange);
  window.addEventListener('beforeunload', (ev) => { if (leave.dirty && leave.form?.isConnected) ev.preventDefault(); });
  document.addEventListener('input', (ev) => { if (leave.form && ev.target.closest?.('form') === leave.form) markDirty(); });
  state.site = await get('/site');
  applyBrand();
  await refreshMe();
  registerSW();
  await route();
  offerPush(); // people who were already logged in get the one offer too
  // notifications switched on here are renewed by themselves (also when the app comes back)
  const heal = () => { if (state.me) notify.heal(state.me.email).catch(() => {}); };
  heal();
  document.addEventListener('visibilitychange', () => { if (!document.hidden) heal(); });
}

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
  [/^#\/admin\/([a-z]+)$/, adminArea],
  [/^#\/audit$/, auditView],
];

start().catch(e => { renderChrome(); showError(e, () => location.reload()); });
