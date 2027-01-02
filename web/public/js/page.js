// Pages: the router, the main area, errors, and the question before leaving a form with changes.
import { state, main } from './state.js?v=0.11.7';
import { h, clearAnnouncement, dialog } from './dom.js?v=0.11.7';
import { ApiError } from './api.js?v=0.11.7';
import { t, errText } from './i18n.js?v=0.11.7';

/** Filled in by app.js: the addresses with their views, and the view that asks to log in. */
export const views = { routes: [], login: null };

export const setTitle = () => {
  const name = state.site?.brand_name || 'Tickytally'; // started without connection: not known yet
  document.title = state.title ? `${state.title} – ${name}` : name;
};

export function markCurrent() {
  const cur = location.hash || '#/';
  for (const a of document.querySelectorAll('#nav a, #tabbar a')) {
    const href = a.getAttribute('href');
    if (href === cur) a.setAttribute('aria-current', 'page');
    else if (href === '#/admin' && cur.startsWith('#/admin/')) a.setAttribute('aria-current', 'true'); // one of its areas
    else a.removeAttribute('aria-current');
  }
  // the current page is a new list: its type stays visible in the open "New list"
  const sub = document.getElementById('nav-new');
  if (sub?.querySelector('[aria-current]')) { sub.hidden = false; document.querySelector('[aria-controls="nav-new"]')?.setAttribute('aria-expanded', 'true'); }
}

let started = 0, shown = 0; // pages asked for, and the newest one that is complete
let mixed = false; // an older page was drawn while the newest one was still loading

/** Thrown instead of drawing a page that nobody waits for any more; route() and showError() ignore it. */
export class Left extends Error {}

/** Says later whether the person is still on the page that is open now (also after leaving and coming back: no). */
export const visiting = () => { const now = started; return () => now === started; };

export async function route() {
  if (location.hash === '#main') { history.replaceState(null, '', '#/'); } // old skip-link address
  if (!state.site) return location.reload(); // started without connection: start again on the new page
  if (update.pending && !document.querySelector('dialog[open]:not(#menu)')) return applyUpdate(); // a new version waits: load it with the new page
  clearAnnouncement(1500); // old messages go with the page; one from the action that led here stays
  markCurrent();
  const hash = location.hash || '#/', mine = ++started;
  const [re, fn] = views.routes.find(([x]) => x.test(hash)) || [/^/, notFound];
  try { await fn(...hash.match(re).slice(1)); } catch (e) {
    if (e instanceof Left || mine < started || typedMeanwhile()) return; // what is shown stays
    showError(e);
  }
  if (mine < shown) return route(); // a slow page came after the one opened since: draw the current one again
  if (mine < started) { mixed = true; return; } // it may have replaced the start of the newest one
  shown = mine;
  if (!mixed) return;
  mixed = false;
  return route();
}

export const notFound = () => page(t('notfound.title'), h('p', {}, t('notfound.text')));

// Leaving a form with changes not saved yet: first a question (save, discard or stay). Closing the
// tab or the app gets the browser's own question. A page registers its form with guardForm().
export const leave = { form: null, save: null, dirty: false, edits: 0, from: location.hash || '#/', next: null, asking: null };

export function guardForm(form, save) {
  Object.assign(leave, { form, save, dirty: false });
}

/** Something in the guarded form (or in its dialogs, which change it) was changed. */
export const markDirty = () => { if (leave.form?.isConnected) { leave.dirty = true; leave.edits++; } };

/** After a successful save: go on to where the person wanted to go, else to target. */
export function saved(target) {
  leave.dirty = false;
  const to = leave.next || target;
  leave.next = null;
  if (location.hash === to) route(); else location.hash = to;
}

export function onHashChange() {
  if (leave.dirty && leave.form?.isConnected) {
    const to = location.hash || '#/';
    history.replaceState(null, '', leave.from); // stay until the person decides
    if (!leave.asking?.open) askLeave(to);
    return;
  }
  route();
}

/** A page has arrived, but meanwhile something was typed in the one shown: that stays, and the person is asked (not for an older page). */
function typedMeanwhile() {
  if (!leave.dirty || !leave.form?.isConnected) return false;
  const to = location.hash || '#/';
  history.replaceState(null, '', leave.from);
  markCurrent();
  if (to !== leave.from && !leave.asking?.open) askLeave(to);
  return true;
}

function askLeave(to) {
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
  leave.asking = dlg; // not the event "close": it can come so late that the next question is due already
}

/** Replaces the main area, sets the title and moves the focus to the heading. */
export function page(title, ...content) {
  if (typedMeanwhile()) throw new Left();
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

/** An error instead of the page; again: what "Try again" does when the server was not reached or failed. */
export function showError(e, again = route) {
  if (e instanceof Left) return;
  leave.dirty = false;
  if (e instanceof ApiError && e.status === 401) return views.login();
  const msg = e instanceof ApiError ? errText(e) : t('err.internal');
  if (!(e instanceof ApiError)) console.error(e);
  const retry = e.code === 'offline' || e.status >= 500 ? h('button', { type: 'button', class: 'btn primary', onclick: () => again() }, t('error.retry')) : null;
  page(t('error.title'), h('p', { role: 'alert' }, msg), retry && h('p', {}, retry));
  // it goes on by itself as soon as the device is online again
  if (retry) window.addEventListener('online', () => { if (retry.isConnected) again(); }, { once: true });
}

/** Error box in a form (role=alert is read at once). */
export function formError(box, e, columns) {
  box.textContent = e ? (e instanceof ApiError ? errText(e, columns) : t('err.internal')) : '';
  box.hidden = !e;
  if (e && !(e instanceof ApiError)) console.error(e);
}

export const errBox = () => h('p', { class: 'form-error', role: 'alert', hidden: true });

// Updates: a new service worker takes over at once (skipWaiting + clients.claim). The page then
// loads again by itself, unless someone is typing or a dialog is open: then a dialog offers the
// update and it happens with the next page change. Nothing typed gets lost.
export const update = { pending: false, dirty: false };

export function hasUnsavedInput() {
  return update.dirty || leave.dirty || !!document.querySelector('dialog[open]:not(#menu)');
}

export function applyUpdate() {
  sessionStorage.setItem('tt-updated', '1');
  location.reload();
}
