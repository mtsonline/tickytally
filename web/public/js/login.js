// Logging in: mail link, passkey, OpenID Connect, and the offers after it.
import { APP_VERSION, state, main } from './state.js?v=0.11.0';
import { h, field, setFieldError, announce } from './dom.js?v=0.11.0';
import { get, post, ApiError } from './api.js?v=0.11.0';
import { t, lang } from './i18n.js?v=0.11.0';
import * as passkey from './passkey.js?v=0.11.0';
import * as notify from './notify.js?v=0.11.0';
import { route, page, formError, errBox } from './page.js?v=0.11.0';
import { formDialog } from './forms.js?v=0.11.0';
import { refreshMe } from './chrome.js?v=0.11.0';

export function loginForm({ list, invite, next } = {}) {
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

export function loginView() {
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

export async function loginLink(token) {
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
  let done;
  const closed = new Promise(r => { done = r; });
  const dlg = formDialog(t('passkey.offer_title'), [h('p', {}, t('passkey.text')), h('p', { class: 'help' }, t('passkey.offer_later'))], async () => {
    try { await passkey.register(''); } catch (e) { throw e instanceof ApiError ? e : new ApiError(0, 'passkey', 'err.passkey'); }
  }, { label: t('passkey.add'), cancel: t('passkey.offer_no'), said: t('passkey.added') });
  dlg.addEventListener('close', () => done());
  return closed;
}

/** The one offer to allow notifications on this device: only once per
 *  account, never again (afterwards only in the profile). */
export async function offerPush() {
  const me = state.me;
  if (!me || me.push_asked || !me.notify_push || !notify.supported() || Notification.permission !== 'default' || document.querySelector('dialog[open]')) return;
  me.push_asked = true;
  try { await post('/me/push-asked'); } catch { return; }
  formDialog(t('push.offer_title'), [h('p', {}, t('push.offer_text')), h('p', { class: 'help' }, t('push.offer_later'))], async () => {
    try { await notify.enable(state.me.email); } catch (e) { throw e instanceof ApiError ? e : new ApiError(0, 'push', Notification.permission === 'denied' ? 'push.denied' : 'err.push'); }
  }, { label: t('push.allow'), cancel: t('push.offer_no'), said: t('push.on_done') });
}
