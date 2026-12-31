// Own groups.
import { state } from './state.js?v=0.11.2';
import { h, field, announce, uid } from './dom.js?v=0.11.2';
import { get, post, put, del } from './api.js?v=0.11.2';
import { t } from './i18n.js?v=0.11.2';
import { page } from './page.js?v=0.11.2';
import { formDialog, confirmDialog, suggest } from './forms.js?v=0.11.2';
import { loginView } from './login.js?v=0.11.2';

export async function groupsView() {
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
    formDialog(g ? t('groups.edit_title', { name: g.name }) : t('groups.new'), [
      h('p', { class: 'help' }, t('groups.dialog_help')),
      field(t('groups.name'), name, { required: true }),
      h('h3', {}, t('groups.members')), rows, rowsStatus, addBtn], async () => {
      const members = [...rows.children].map(fs => { const [e, n] = fs.querySelectorAll('input'); return { email: e.value.trim(), name: n.value.trim() }; }).filter(m => m.email);
      if (g) await put(`/my-groups/${g.id}`, { name: name.value, members }); else await post('/my-groups', { name: name.value, members });
    }, { then: groupsView });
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
