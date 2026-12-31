// Administration: people, groups, roles, texts of the mails, settings.
import { state, permLabel } from './state.js?v=0.8.1';
import { h, field, announce, uid } from './dom.js?v=0.8.1';
import { get, post, put, del, ApiError } from './api.js?v=0.8.1';
import { t, tx, errText, fmtDate } from './i18n.js?v=0.8.1';
import { page, showError, formError, errBox } from './page.js?v=0.8.1';
import { formDialog, confirmDialog, fold } from './forms.js?v=0.8.1';
import { reloadBrand } from './chrome.js?v=0.8.1';
import { roleName } from './lists.js?v=0.8.1';
import { auditPanel } from './audit.js?v=0.8.1';
import { directoryPart, loginSettingsForm } from './admin-login.js?v=0.8.1';

export async function adminView() {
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
    formDialog(r ? t('roles.edit_title', { name: roleName(r) }) : t('roles.new'), [
      r?.builtin ? h('p', {}, t('roles.builtin_help', { name: roleName(r) })) : field(t('roles.name'), name, { required: true }),
      h('fieldset', {}, h('legend', {}, t('roles.scope')), scopes.map(x => field(t('roles.scope_' + x.value), x, { help: t('roles.scope_' + x.value + '_help') }))),
      box], async () => {
      const body = { name: name.value, scope: scopes.find(x => x.checked).value, perms: boxes.filter(b => b.checked).map(b => b.value) };
      if (r) await put(`/roles/${r.id}`, body); else await post('/roles', body);
    }, { then: adminView });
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
    formDialog(u ? t('admin.user_edit', { email: u.email }) : t('admin.user_new'), [
      field(t('login.email'), email, { required: true, help: u ? undefined : t('admin.welcome_help') }), field(t('profile.name'), name),
      field(t('admin.username'), uname, { help: t('admin.username_help') }), field(t('profile.lang'), lng),
      u ? field(t('admin.disabled'), dis, { help: t('admin.disabled_help') }) : null,
      shared.length ? h('fieldset', {}, h('legend', {}, t('admin.groups')), shared.some(g => g.synced) ? h('p', { class: 'help' }, t('synced.groups_help')) : null,
        shared.map((g, i) => field(g.synced ? `${g.name} (${t('synced.' + g.source)})` : g.name, gb[i]))) : null,
      roleFs(pb)], async () => {
      const body = { email: email.value.trim(), name: name.value, username: uname.value.trim(), lang: lng.value, disabled: dis.checked,
        groups: gb.filter(b => b.checked && !b.disabled).map(b => Number(b.value)), roles: pb.filter(b => b.checked).map(b => Number(b.value)) };
      if (u) await put(`/users/${u.id}`, body); else await post('/users', body);
    }, { said: () => (u ? t('saved') : t('admin.welcome_sent', { email: email.value.trim() })), then: adminView });
  };

  const groupDialog = (g) => {
    const name = h('input', { type: 'text', maxlength: '200', value: g?.name || '', readonly: !!g?.synced });
    const pb = roleBoxes(g?.roles);
    formDialog(g ? t('admin.group_edit', { name: g.name }) : t('admin.group_new'), [
      field(t('admin.group_name'), name, { required: true, help: g?.synced ? t('synced.' + g.source + '_help') : undefined }), g?.private ? h('p', { class: 'help' }, t('groups.private_admin', { owner: g.owner })) : roleFs(pb)], async () => {
      const body = { name: name.value, roles: pb.filter(b => b.checked).map(b => Number(b.value)) };
      if (g) await put(`/groups/${g.id}`, body); else await post('/groups', body);
    }, { then: adminView });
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
    () => put(`/mail-templates/${m.key}/${m.lang}`, { subject: subject.value, body: body.value }), { then: adminView, more:
      h('button', { type: 'button', class: 'btn', onclick: () => { subject.value = m.default.subject; body.value = m.default.body; announce(t('mailtpl.default_filled')); } }, t('mailtpl.fill_default')) });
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
