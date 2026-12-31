// Administration: logging in and the directory.
import { state } from './state.js?v=0.8.1';
import { h, field, announce } from './dom.js?v=0.8.1';
import { get, post, put } from './api.js?v=0.8.1';
import { t, fmtDate } from './i18n.js?v=0.8.1';
import { formError, errBox } from './page.js?v=0.8.1';

/** Admin: sync of people and groups from a directory (LDAP), with preview, run and the newest runs. */
export function directoryPart(ds, runs) {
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
export function loginSettingsForm(ls) {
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
