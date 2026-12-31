// Profile: own data, notifications, calendar, passkeys, keys for the API, deleting the account.
import { state } from './state.js?v=0.11.6';
import { h, field, announce, dialog, uid } from './dom.js?v=0.11.6';
import { api, get, post, put, del, ApiError } from './api.js?v=0.11.6';
import { t, fmtDate, deviceZone, toDayInput, dayStart } from './i18n.js?v=0.11.6';
import * as passkey from './passkey.js?v=0.11.6';
import * as notify from './notify.js?v=0.11.6';
import { route, page, formError, errBox } from './page.js?v=0.11.6';
import { formDialog, confirmDialog, fold } from './forms.js?v=0.11.6';
import { refreshMe, VIEW_KEY, viewSetting, appView, applyView } from './chrome.js?v=0.11.6';
import { loginView } from './login.js?v=0.11.6';

export async function profile() {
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
  const akUntil = h('input', { type: 'date', min: toDayInput(Date.now()), max: '9999-12-31', value: toDayInput(Date.now() + 365 * 864e5) });
  const akRead = h('input', { type: 'checkbox' });
  const akErr = errBox();
  const keyInfo = (k) => [k.name, t('passkey.created', { date: fmtDate(k.created_at) }), k.read_only ? t('apikey.read_only') : null,
    k.expires_at ? t(k.expired ? 'apikey.expired' : 'apikey.valid', { date: fmtDate(k.expires_at) }) : t('apikey.unlimited'),
    k.last_used ? t('apikey.used', { date: fmtDate(k.last_used) }) : t('apikey.unused')].filter(Boolean).join(', ');
  const ak = fold('apikey', t('apikey.title'), h('p', {}, t('apikey.text')),
    apiKeys.length ? h('ul', {}, apiKeys.map(k => h('li', {}, `${keyInfo(k)} `,
      h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('apikey.delete_title'), t('apikey.delete_text'), t('delete'), async () => { await del(`/me/apikeys/${k.id}`); profile(); }) },
        t('delete'), h('span', { class: 'sr-only' }, ` ${k.name}`))))) : h('p', { class: 'muted' }, t('apikey.none')),
    h('form', { novalidate: true, onsubmit: async (ev) => {
      ev.preventDefault();
      const until = dayStart(akUntil.value, true);
      if (akUntil.validity.badInput || (akUntil.value && !until)) { formError(akErr, new ApiError(400, 'bad_request', 'err.api_key_until')); return; } // half a date or a wrong one must not become "no end"
      try {
        const r = await post('/me/apikeys', { name: akName.value, expires_at: until || null, read_only: akRead.checked });
        formError(akErr, null);
        const out = h('input', { type: 'text', readonly: true, value: r.token });
        const dlg = dialog(t('apikey.created_title'), [h('p', {}, t('apikey.created_text')), field(t('apikey.token'), out)],
          [h('button', { class: 'btn primary', onclick: () => dlg.close() }, t('close'))]);
        dlg.addEventListener('close', () => profile());
        out.select();
      } catch (e) { formError(akErr, e); }
    } }, field(t('apikey.name'), akName, { required: true }), field(t('apikey.expires'), akUntil, { help: t('apikey.expires_help') }),
      field(t('apikey.read_only'), akRead, { help: t('apikey.read_only_help') }), akErr,
      h('button', { class: 'btn', type: 'submit' }, t('apikey.create'))));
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
  const delAcc = fold('delete', t('account.delete_title'), h('p', {}, t('account.delete_text')),
    h('button', { class: 'btn danger', onclick: () => {
      delEmail.value = '';
      formDialog(t('account.delete_title'), [h('p', {}, t('account.delete_confirm_text')),
        field(t('account.delete_confirm', { email: state.me.email }), delEmail, { required: true })], async () => {
        await api('DELETE', '/me', { confirm: delEmail.value });
      }, { label: t('account.delete_button'), danger: true, said: null, then: async () => {
        await refreshMe();
        announce(t('account.deleted'));
        if (location.hash && location.hash !== '#/') location.hash = '#/'; else route();
      } });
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
