// Roles of a list and its QR code.
import { state, permLabel } from './state.js?v=0.11.0';
import { h, field, setFieldError, announce, uid } from './dom.js?v=0.11.0';
import { get, post, put, del } from './api.js?v=0.11.0';
import { t } from './i18n.js?v=0.11.0';
import { page, formError, errBox } from './page.js?v=0.11.0';
import { formDialog, confirmDialog, suggest } from './forms.js?v=0.11.0';
import { loginView } from './login.js?v=0.11.0';
import { groupLabel, roleName, joinURL } from './lists.js?v=0.11.0';

// QR code of a list with sharing, mail, print and download (for those who manage it)
export async function listQR(id) {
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

export async function listRoles(id) {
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
  const roleDialog = (r) => {
    const name = h('input', { type: 'text', maxlength: '100', value: r?.name || '' });
    const boxes = v.perms.map(k => h('input', { type: 'checkbox', value: k, checked: r?.perms.includes(k) }));
    formDialog(r ? t('roles.edit_title', { name: r.name }) : t('roles.new'), [field(t('roles.name'), name, { required: true }),
      h('fieldset', {}, h('legend', {}, t('roles.perms')), v.perms.map((k, i) => field(permLabel(k), boxes[i])))], async () => {
      const body = { name: name.value, perms: boxes.filter(b => b.checked).map(b => b.value) };
      if (r) await put(`/lists/${id}/roles/${r.id}`, body); else await post(`/lists/${id}/roles`, body);
    }, { then: reload });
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
