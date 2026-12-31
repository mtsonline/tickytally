// Administration: people, groups and roles.
import { state, permLabel } from './state.js?v=0.11.5';
import { h, field, announce, uid } from './dom.js?v=0.11.5';
import { post, put, del } from './api.js?v=0.11.5';
import { t, tx, errText } from './i18n.js?v=0.11.5';
import { formDialog, confirmDialog, dataTable } from './forms.js?v=0.11.5';
import { roleName } from './lists.js?v=0.11.5';

/** The roles a person or a group can get, as checkboxes. */
function roleChoice(roles, have) {
  const list = roles.filter(r => r.scope === 'global' && r.builtin !== 'everyone');
  const boxes = list.map(r => h('input', { type: 'checkbox', value: String(r.id), checked: !!have?.includes(r.id) }));
  return { el: h('fieldset', {}, h('legend', {}, t('admin.roles')), list.map((r, i) => field(roleName(r), boxes[i]))),
    ids: () => boxes.filter(b => b.checked).map(b => Number(b.value)) };
}

/** Admin: everyone with an account. again: draws the page anew after a change. */
export function usersPart(again, users, groups, roles) {
  const welcomeOpen = (u) => u.kind === 'user' && !u.confirmed && !u.disabled;
  const userDialog = (u) => {
    const email = h('input', { type: 'email', value: u?.email || '', disabled: !!u, autocomplete: 'off' });
    const name = h('input', { type: 'text', value: u?.name || '' });
    const uname = h('input', { type: 'text', value: u?.username || '', maxlength: '100', autocomplete: 'off', spellcheck: false });
    const lng = h('select', {}, ['de', 'en'].map(l => h('option', { value: l, selected: (u?.lang || 'de') === l }, l === 'de' ? 'Deutsch' : 'English')));
    const dis = h('input', { type: 'checkbox', checked: !!u?.disabled });
    const shared = groups.filter(g => !g.private);
    const gb = shared.map(g => h('input', { type: 'checkbox', value: String(g.id), checked: u?.groups.includes(g.id), disabled: g.synced }));
    const pb = roleChoice(roles, u?.roles);
    formDialog(u ? t('admin.user_edit', { email: u.email }) : t('admin.user_new'), [
      field(t('login.email'), email, { required: true, help: u ? undefined : t('admin.welcome_help') }), field(t('profile.name'), name),
      field(t('admin.username'), uname, { help: t('admin.username_help') }), field(t('profile.lang'), lng),
      u ? field(t('admin.disabled'), dis, { help: t('admin.disabled_help') }) : null,
      shared.length ? h('fieldset', {}, h('legend', {}, t('admin.groups')), shared.some(g => g.synced) ? h('p', { class: 'help' }, t('synced.groups_help')) : null,
        shared.map((g, i) => field(g.synced ? `${g.name} (${t('synced.' + g.source)})` : g.name, gb[i]))) : null,
      pb.el], async () => {
      const body = { email: email.value.trim(), name: name.value, username: uname.value.trim(), lang: lng.value, disabled: dis.checked,
        groups: gb.filter(b => b.checked && !b.disabled).map(b => Number(b.value)), roles: pb.ids() };
      if (u) await put(`/users/${u.id}`, body); else await post('/users', body);
    }, { said: () => (u ? t('saved') : t('admin.welcome_sent', { email: email.value.trim() })), then: again });
  };

  const uFilter = h('input', { type: 'search', autocomplete: 'off' });
  const uStatus = h('p', { role: 'status', class: 'sr-only' });
  const uTable = dataTable(t('admin.users'), [t('login.email'), t('profile.name'), t('admin.kind'), t('admin.groups'), t('entries.actions')], 
    users.map(u => h('tr', { dataset: { q: (u.email + ' ' + u.name + ' ' + (u.username || '')).toLowerCase() } },
      h('th', { scope: 'row' }, u.email), h('td', {}, u.name, u.username ? h('span', { class: 'muted block' }, t('admin.username_is', { name: u.username })) : null), h('td', {}, u.kind === 'deleted' ? t('admin.kind.deleted') : u.disabled ? t('admin.is_disabled') : t('admin.kind.' + u.kind),
        welcomeOpen(u) ? [h('br'), h('span', { class: 'muted' }, t('admin.unconfirmed'))] : null),
      h('td', {}, u.groups.map(id => groups.find(g => g.id === id)?.name).filter(Boolean).join(', ')),
      h('td', {}, h('div', { class: 'row-actions' }, h('button', { class: 'btn small', onclick: () => userDialog(u) }, t('edit'), h('span', { class: 'sr-only' }, ` ${u.email}`)),
        welcomeOpen(u) ? h('button', { class: 'btn small', onclick: async (ev) => {
          try { await post(`/users/${u.id}/welcome`); announce(t('admin.welcome_sent', { email: u.email })); } catch (e) { announce(errText(e)); ev.target.focus(); }
        } }, t('admin.welcome_again'), h('span', { class: 'sr-only' }, ` ${u.email}`)) : null)))));
  uFilter.addEventListener('input', () => {
    const q = uFilter.value.trim().toLowerCase(); let n = 0;
    for (const tr of uTable.querySelector('tbody').rows) { const s = tr.dataset.q.includes(q); tr.hidden = !s; n += s; }
    uStatus.textContent = t('filter.count', { n });
  });
  return [h('button', { class: 'btn', onclick: () => userDialog(null) }, t('admin.user_new')), field(t('filter.users'), uFilter), uStatus, uTable];
}

/** Admin: shared, private and synced groups. */
export function groupsPart(again, groups, roles) {
  const groupDialog = (g) => {
    const name = h('input', { type: 'text', maxlength: '200', value: g?.name || '', readonly: !!g?.synced });
    const pb = roleChoice(roles, g?.roles);
    formDialog(g ? t('admin.group_edit', { name: g.name }) : t('admin.group_new'), [
      field(t('admin.group_name'), name, { required: true, help: g?.synced ? t('synced.' + g.source + '_help') : undefined }), g?.private ? h('p', { class: 'help' }, t('groups.private_admin', { owner: g.owner })) : pb.el], async () => {
      const body = { name: name.value, roles: pb.ids() };
      if (g) await put(`/groups/${g.id}`, body); else await post('/groups', body);
    }, { then: again });
  };

  const gTable = groups.length ? dataTable(t('admin.groups'), [t('admin.group_name'), t('admin.members'), t('admin.roles'), t('entries.actions')], 
    groups.map(g => h('tr', {}, h('th', { scope: 'row' }, g.private ? t('groups.private_of', { name: g.name, owner: g.owner }) : g.synced ? `${g.name} (${t('synced.' + g.source)})` : g.name), h('td', {}, String(g.members)),
      h('td', {}, (g.roles || []).map(id => roles.find(r => r.id === id)).filter(Boolean).map(roleName).join(', ')),
      h('td', {}, h('div', { class: 'row-actions' },
        h('button', { class: 'btn small', onclick: () => groupDialog(g) }, t('edit'), h('span', { class: 'sr-only' }, ` ${g.name}`)),
        g.synced ? null : h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('admin.group_delete_title'), t('admin.group_delete_text', { name: g.name }), t('delete'), async () => { await del(`/groups/${g.id}`); again(); }) },
          t('delete'), h('span', { class: 'sr-only' }, ` ${g.name}`))))))) : h('p', { class: 'muted' }, t('vis.no_groups'));
  return [h('button', { class: 'btn', onclick: () => groupDialog(null) }, t('admin.group_new')), gTable];
}

/** Admin: roles with their rights. */
export function rolesPart(again, roles) {
  const roleDialog = (r) => {
    const name = h('input', { type: 'text', maxlength: '100', value: r?.name || '', disabled: !!r?.builtin });
    const scopeName = uid('scope');
    const scopes = ['global', 'list'].map(v => h('input', { type: 'radio', name: scopeName, value: v, checked: (r?.scope || 'global') === v, disabled: !!r }));
    const box = h('div', {});
    let boxes = [];
    const draw = () => {
      const sc = scopes.find(x => x.checked).value;
      const list = state.site.permissions.filter(p => (p.scope === 'list') === (sc === 'list'));
      boxes = list.map(p => h('input', { type: 'checkbox', value: p.key, checked: r?.perms.includes(p.key), disabled: r?.builtin === 'admin' }));
      box.replaceChildren(h('fieldset', {}, h('legend', {}, t('roles.perms')), list.map((p, i) => field(tx(p.label), boxes[i]))));
    };
    scopes.forEach(x => x.addEventListener('change', draw));
    draw();
    formDialog(r ? t('roles.edit_title', { name: roleName(r) }) : t('roles.new'), [
      r?.builtin ? h('p', {}, t('roles.builtin_help', { name: roleName(r) })) : field(t('roles.name'), name, { required: true }),
      h('fieldset', {}, h('legend', {}, t('roles.scope')), scopes.map(x => field(t('roles.scope_' + x.value), x, { help: t('roles.scope_' + x.value + '_help') }))),
      box], async () => {
      const body = { name: name.value, scope: scopes.find(x => x.checked).value, perms: boxes.filter(b => b.checked).map(b => b.value) };
      if (r) await put(`/roles/${r.id}`, body); else await post('/roles', body);
    }, { then: again });
  };

  const rTable = dataTable(t('admin.roles'), [t('roles.name'), t('roles.scope'), t('roles.perms'), t('admin.members'), t('entries.actions')], 
    roles.map(r => h('tr', {}, h('th', { scope: 'row' }, roleName(r)), h('td', {}, t('roles.scope_' + r.scope)),
      h('td', {}, r.perms.map(permLabel).join(', ') || t('roles.no_perms')), h('td', {}, r.builtin === 'everyone' ? t('roles.everyone_members') : String(r.members)),
      h('td', {}, h('div', { class: 'row-actions' },
        h('button', { class: 'btn small', onclick: () => roleDialog(r) }, t('edit'), h('span', { class: 'sr-only' }, ` ${roleName(r)}`)),
        r.builtin ? null : h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('roles.delete_title'), t('roles.delete_text', { name: r.name }), t('delete'), async () => { await del(`/roles/${r.id}`); again(); }) },
          t('delete'), h('span', { class: 'sr-only' }, ` ${r.name}`)))))));
  return [h('p', { class: 'help' }, t('roles.admin_help')), h('button', { class: 'btn', onclick: () => roleDialog(null) }, t('roles.new')), rTable];
}
