// Administration: look, mails, notifications, logins, trash and retention.
import { h, field, announce } from './dom.js?v=0.11.7';
import { post, put, del, ApiError } from './api.js?v=0.11.7';
import { t, fmtDate } from './i18n.js?v=0.11.7';
import { leave, markDirty, showError, formError, errBox } from './page.js?v=0.11.7';
import { formDialog, confirmDialog, settingsForm, dataTable } from './forms.js?v=0.11.7';
import { reloadSite } from './chrome.js?v=0.11.7';

/** Admin: deleted lists, to restore until they are deleted for good. */
export function trashPart(again, trash) {
  const tTable = trash.length ? dataTable(t('trash.title'), [t('trash.list'), t('trash.owner'), t('trash.entries'), t('trash.deleted_at'), t('trash.purge_at'), t('entries.actions')], 
    trash.map(l => h('tr', {}, h('th', { scope: 'row' }, l.title), h('td', {}, l.owner || t('entries.deleted_person')), h('td', {}, String(l.entries)),
      h('td', {}, fmtDate(l.deleted_at)), h('td', {}, fmtDate(l.purge_at)),
      h('td', {}, h('button', { class: 'btn small', onclick: async () => {
        try { await post(`/trash/${l.id}/restore`); announce(t('trash.restored', { title: l.title })); again(); } catch (e) { showError(e); }
      } }, t('trash.restore'), h('span', { class: 'sr-only' }, ` ${l.title}`)))))) : h('p', { class: 'muted' }, t('trash.empty'));
  return [h('p', { class: 'help' }, t('trash.help')), tTable];
}

const langName = (l) => (l === 'en' ? 'English' : 'Deutsch');
const mailName = (m) => `${t('mailtpl.' + m.key)} (${langName(m.lang)})`;

/** Admin: subject and text of every mail, per language. */
export function mailPart(again, mails) {
  const mailDialog = (m) => {
    const subject = h('input', { type: 'text', maxlength: '200', value: m.text.subject, lang: m.lang, spellcheck: true });
    const body = h('textarea', { rows: '12', maxlength: '5000', lang: m.lang, spellcheck: true }, m.text.body);
    const vars = m.vars.map(v => `{{${v}}} ${t('mailtpl.var.' + v)}`).join(', ');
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
    formDialog(t('mailtpl.edit_title', { name: mailName(m) }), [
      h('p', { class: 'help' }, t('mailtpl.help')),
      field(t('mailtpl.subject'), subject, { required: true }),
      field(t('mailtpl.body'), body, { required: true, help: t('mailtpl.vars', { vars }) }),
      h('div', { class: 'inline-fields' }, field(t('mailtpl.var_choose'), varSel, { help: t('mailtpl.insert_help') }), h('p', {}, insert))],
    () => put(`/mail-templates/${m.key}/${m.lang}`, { subject: subject.value, body: body.value }), { then: again, more:
      h('button', { type: 'button', class: 'btn', onclick: () => { subject.value = m.default.subject; body.value = m.default.body; announce(t('mailtpl.default_filled')); } }, t('mailtpl.fill_default')) });
  };
  const mTable = dataTable(t('mailtpl.title'), [t('mailtpl.mail'), t('mailtpl.subject'), t('mailtpl.state'), t('entries.actions')], 
    mails.map(m => h('tr', {}, h('th', { scope: 'row' }, mailName(m)), h('td', {}, m.text.subject),
      h('td', {}, m.custom ? t('mailtpl.custom') : t('mailtpl.builtin')),
      h('td', {}, h('div', { class: 'row-actions' },
        h('button', { class: 'btn small', onclick: () => mailDialog(m) }, t('edit'), h('span', { class: 'sr-only' }, ` ${mailName(m)}`)),
        m.custom ? h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('mailtpl.reset_title'), t('mailtpl.reset_text', { name: mailName(m) }), t('mailtpl.reset'),
          async () => { await del(`/mail-templates/${m.key}/${m.lang}`); announce(t('mailtpl.reset_done')); again(); }) },
          t('mailtpl.reset'), h('span', { class: 'sr-only' }, ` ${mailName(m)}`)) : null)))));
  return [h('p', { class: 'help' }, t('mailtpl.intro')), mTable];
}

const days = (v, min) => h('input', { type: 'number', min: String(min), max: '3650', step: '1', required: true, value: String(v), inputmode: 'numeric' });

/** Admin: how long deleted lists, the log and sent mails are kept. */
export function retentionPart(again, ret) {
  const trash = days(ret.trash_days, 1), audit = days(ret.audit_days, 30), mail = days(ret.mail_days, 1);
  return [settingsForm([h('p', { class: 'help' }, t('retention.help')),
    field(t('retention.trash'), trash, { required: true }), field(t('retention.audit'), audit, { required: true, help: t('retention.audit_help') }),
    field(t('retention.mail'), mail, { required: true })],
  () => put('/retention', { trash_days: Number(trash.value), audit_days: Number(audit.value), mail_days: Number(mail.value) }))];
}

/** Admin: how long a login lasts. */
export function sessionPart(again, sess) {
  const passkey = days(sess.passkey_days, 0), link = days(sess.link_days, 0);
  return [settingsForm([h('p', { class: 'help' }, t('session.help')),
    field(t('session.passkey'), passkey, { required: true }), field(t('session.link'), link, { required: true })],
  () => put('/session-days', { passkey_days: Number(passkey.value), link_days: Number(link.value) }))];
}

/** Admin: default urgency of notifications. */
export function pushPart(again, cur) {
  const urgency = h('select', {}, ['high', 'normal'].map(u => h('option', { value: u, selected: cur.urgency === u }, t('push.urgency_' + u))));
  return [settingsForm(field(t('push.admin_urgency'), urgency, { help: t('push.admin_help') }), () => put('/push-urgency', { urgency: urgency.value }))];
}

/** Admin: name, colours and logo of the site. */
export function brandPart(again, site) {
  const brand = site.brand || {};
  const name = h('input', { type: 'text', maxlength: '60', value: brand.name || '', placeholder: 'Tickytally', autocomplete: 'off' });
  const colorIn = (v, example) => h('input', { type: 'text', value: v || '', placeholder: example, pattern: '#[0-9a-fA-F]{6}', maxlength: '7', autocomplete: 'off', spellcheck: false });
  const accent = colorIn(brand.accent, '#2f2a8f'), dark = colorIn(brand.accent_dark, '#a9a3ff');
  // a logo that is chosen but not uploaded is an unsaved change, too: "Save" takes it along
  let edits = 0, stored = 0, chosen = null, uploading = null, hasLogo = !!brand.logo;
  const mark = () => { if (form.isConnected) leave.dirty = edits !== stored || !!chosen; }; // what is still to be saved
  const upload = () => uploading ||= send().finally(() => { uploading = null; }); // a second "Save" waits for the same one
  const send = async () => {
    const file = chosen;
    file.disabled = true; // no other choice until this one is saved and shown
    try {
      const data = await new Promise((res, rej) => { const r = new FileReader(); r.onload = () => res(String(r.result).split(',')[1] || ''); r.onerror = rej; r.readAsDataURL(file.files[0]); });
      await put('/branding/logo', { data });
      hasLogo = true;
      await reloadSite();
    } finally { file.disabled = false; }
  };
  const form = settingsForm([h('p', { class: 'help' }, t('brand.help')),
    field(t('brand.name'), name, { help: t('brand.name_help') }),
    field(t('brand.accent'), accent, { help: t('brand.accent_help') }),
    field(t('brand.accent_dark'), dark, { help: t('brand.accent_dark_help') })],
  async () => {
    const now = edits;
    await put('/branding', { name: name.value, accent: accent.value, accent_dark: dark.value });
    stored = now;
    await reloadSite();
    if (chosen) { await upload(); draw(); }
  });
  form.addEventListener('input', () => { edits++; });
  // the logo is saved on its own; only its part is drawn anew, so that nothing typed above gets lost
  const logo = h('div', {});
  const draw = (focus) => {
    chosen = null; // the new field is empty
    const file = h('input', { type: 'file', accept: 'image/png,image/jpeg', onchange: () => {
      chosen = file.files.length ? file : null;
      if (chosen) markDirty(); else mark();
    } });
    const err = errBox();
    logo.replaceChildren(h('form', { novalidate: true, onsubmit: async (ev) => {
      ev.preventDefault();
      if (!chosen) { formError(err, new ApiError(400, 'bad_request', 'err.logo_format')); return; }
      try {
        await upload(); announce(t('brand.logo_saved'));
        draw(true);
      } catch (e) { formError(err, e); }
      mark();
    } }, field(t('brand.logo'), file, { help: t('brand.logo_help') }), err,
      h('div', { class: 'row-actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('brand.logo_upload')),
        hasLogo ? h('button', { class: 'btn danger', type: 'button', onclick: () => confirmDialog(t('brand.logo_delete_title'), t('brand.logo_delete_text'), t('delete'),
          async () => { await uploading?.catch(() => {}); await del('/branding/logo'); hasLogo = false; await reloadSite(); announce(t('brand.logo_deleted')); draw(true); mark(); }) }, t('brand.logo_delete')) : null)));
    if (focus) file.focus();
  };
  draw();
  return [form, logo];
}
