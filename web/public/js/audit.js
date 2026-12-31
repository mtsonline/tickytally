// Change log and sent mails.
import { state } from './state.js?v=0.8.1';
import { h, field, announce, uid } from './dom.js?v=0.8.1';
import { get, ApiError } from './api.js?v=0.8.1';
import { t, lang, fmtDate, fromZoneInput } from './i18n.js?v=0.8.1';
import { page, formError, errBox } from './page.js?v=0.8.1';
import { loginView } from './login.js?v=0.8.1';

/** Areas of the filter: the first part of the action keys (texts audit.area.*). */
const AUDIT_AREAS = ['apikey', 'audit', 'branding', 'comment', 'date', 'directory', 'entry', 'group', 'item', 'list', 'login_settings', 'mail_log', 'mailtpl', 'mygroup', 'passkey', 'push_urgency', 'retention', 'role', 'session_days', 'template', 'user'];

/** The day of an <input type=date> as the start of that day in the chosen zone (ISO), next = the day after. */
function dayStart(v, next) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(v)) return '';
  const d = new Date(`${v}T00:00:00Z`);
  if (next) d.setUTCDate(d.getUTCDate() + 1);
  return fromZoneInput(d.toISOString().slice(0, 16));
}

/** Short text of a stored value (before/after of the log). */
function auditValue(v) {
  if (v === undefined || v === null || v === '') return t('audit.empty');
  if (typeof v === 'boolean') return v ? t('yes') : t('no');
  if (typeof v === 'object') return JSON.stringify(v);
  return String(v);
}

/** Only what changed: one row per field with the value before and after. */
function auditDiff(before, after) {
  const obj = (x) => x !== null && typeof x === 'object' && !Array.isArray(x);
  if (!obj(before) && !obj(after)) {
    return before === null && after === null ? [] : [['', before, after]];
  }
  const b = obj(before) ? before : {}, a = obj(after) ? after : {};
  return [...new Set([...Object.keys(b), ...Object.keys(a)])].sort()
    .filter(k => JSON.stringify(b[k]) !== JSON.stringify(a[k]))
    .map(k => [k, b[k], a[k]]);
}

/** Download of the change log as CSV with the filter in q. */
async function auditCSV(q, err) {
  try {
    const res = await fetch(`/api/v1/audit/export.csv?${q}`, { credentials: 'same-origin' });
    if (!res.ok) throw new ApiError(res.status, 'error', (await res.json()).error.message);
    const url = URL.createObjectURL(await res.blob());
    const a = h('a', { href: url, download: 'tickytally-protokoll.csv' });
    document.body.append(a); a.click(); a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 10000);
    announce(t('export.done'));
  } catch (e) { formError(err, e); }
}

/**
 * The change log and the sent mails (permission core.audit.read). Nothing is loaded before
 * "Show", because every look into the log is recorded. hl: level of the two sub-headings.
 */
export function auditPanel(hl) {
  const tag = `h${hl}`;
  // changes
  const from = h('input', { type: 'date' }), to = h('input', { type: 'date' });
  const email = h('input', { type: 'email', autocomplete: 'off', maxlength: '320' });
  const listQ = h('input', { type: 'text', autocomplete: 'off', maxlength: '200' });
  const area = h('select', {}, h('option', { value: '' }, t('audit.area_any')),
    AUDIT_AREAS.map(a => [a, t('audit.area.' + a)]).sort((x, y) => x[1].localeCompare(y[1], lang)).map(([a, l]) => h('option', { value: a }, l)));
  const err = errBox();
  const out = h('div', {});
  const status = h('p', { role: 'status', class: 'sr-only' });
  const capId = uid('audit-cap');
  let pageNo = 1, query = null, body = null;
  const filter = () => {
    const q = new URLSearchParams();
    const f = dayStart(from.value, false), e = dayStart(to.value, true);
    if (f) q.set('from', f);
    if (e) q.set('to', e);
    if (email.value.trim()) q.set('email', email.value.trim());
    if (listQ.value.trim()) q.set('list_title', listQ.value.trim());
    if (area.value) q.set('area', area.value);
    return q;
  };
  const object = (x) => {
    const parts = [];
    if (x.list_id) parts.push(x.list_title || t('audit.deleted_list', { id: x.list_id }));
    if (x.entity === 'user' && (x.target_name || x.target_email)) parts.push(x.target_email ? `${x.target_name} <${x.target_email}>`.trim() : x.target_name);
    if (!parts.length) parts.push(t('audit.area.' + x.action.split('.')[0]));
    return parts.join(', ');
  };
  const rows = (entries) => entries.flatMap(x => {
    const action = t('audit.action.' + x.action);
    const time = fmtDate(x.at);
    const diff = auditDiff(x.before, x.after);
    const det = h('tr', { id: uid('audit-det'), hidden: true }, h('td', { colspan: '5' }, diff.length
      ? h('table', { class: 'audit-diff' }, h('caption', { class: 'sr-only' }, t('audit.details', { action, time })),
        h('thead', {}, h('tr', {}, [t('audit.field'), t('audit.before'), t('audit.after')].map(c => h('th', { scope: 'col' }, c)))),
        h('tbody', {}, diff.map(([k, b, a]) => h('tr', {}, h('th', { scope: 'row' }, k || '–'), h('td', {}, auditValue(b)), h('td', {}, auditValue(a))))))
      : h('p', { class: 'muted' }, t(x.before === null && x.after === null ? 'audit.no_fields' : 'audit.no_change'))));
    const btn = h('button', { type: 'button', class: 'btn small', 'aria-expanded': 'false', 'aria-controls': det.id, 'aria-label': t('audit.details', { action, time }), onclick: () => {
      const open = btn.getAttribute('aria-expanded') !== 'true';
      btn.setAttribute('aria-expanded', String(open)); det.hidden = !open;
    } }, t('audit.col_details'));
    const who = x.actor_id ? `${x.actor_name}${x.actor_email ? ` <${x.actor_email}>` : ''}`.trim() : t('audit.system');
    return [h('tr', { class: 'audit-row' }, h('td', {}, h('time', { datetime: x.at }, time)), h('td', {}, who), h('th', { scope: 'row' }, action), h('td', {}, object(x)), h('td', {}, btn)), det];
  });
  const load = async (more) => {
    try {
      if (!more) { query = filter(); pageNo = 1; } else pageNo++;
      const q = new URLSearchParams(query); if (pageNo > 1) q.set('page', String(pageNo));
      const res = await get(`/audit?${q}`);
      formError(err, null);
      if (!more) {
        body = h('tbody', {});
        out.replaceChildren(res.entries.length ? h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': capId },
          h('table', {}, h('caption', { id: capId }, t('audit.caption')),
            h('thead', {}, h('tr', {}, [t('audit.col_time'), t('audit.col_person'), t('audit.col_action'), t('audit.col_object'), t('audit.col_details')].map(c => h('th', { scope: 'col' }, c)))), body))
          : h('p', { class: 'muted' }, t('audit.none')));
      }
      const first = rows(res.entries);
      body?.append(...first);
      const n = body ? body.querySelectorAll(':scope > tr.audit-row').length : 0;
      out.querySelector('.audit-more')?.remove();
      if (res.more) out.append(h('button', { type: 'button', class: 'btn audit-more', onclick: async (ev) => { ev.currentTarget.disabled = true; await load(true); } }, t('audit.more')));
      status.textContent = res.entries.length ? t('audit.loaded', { n }) : t('audit.none');
      if (more && first.length) first[0].querySelector('button')?.focus(); // keep the place: on the first new row
    } catch (e) { formError(err, e); }
  };
  const changes = h('section', {}, h(tag, {}, t('audit.changes')), h('p', { class: 'help' }, t('audit.help')),
    h('form', { class: 'audit-filter', novalidate: true, onsubmit: (ev) => { ev.preventDefault(); load(false); } },
      field(t('audit.from'), from), field(t('audit.to'), to), field(t('audit.person'), email), field(t('audit.list'), listQ), field(t('audit.area'), area), err,
      h('div', { class: 'actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('audit.show')),
        h('button', { class: 'btn', type: 'button', onclick: () => auditCSV(filter(), err) }, t('audit.export')))),
    status, out);

  // sent mails
  const mFrom = h('input', { type: 'date' }), mTo = h('input', { type: 'date' });
  const mq = h('input', { type: 'search', autocomplete: 'off', maxlength: '200' });
  const mErr = errBox(), mOut = h('div', {}), mStatus = h('p', { role: 'status', class: 'sr-only' });
  const mCap = uid('mail-cap');
  let mPage = 1, mQuery = null, mBody = null;
  const mRows = (mails) => mails.map(m => h('tr', {}, h('td', {}, h('time', { datetime: m.created_at }, fmtDate(m.created_at))), h('td', {}, m.to), h('th', { scope: 'row' }, m.subject),
    h('td', {}, t('audit.status_' + m.status), m.status !== 'sent' && m.error ? h('span', { class: 'help' }, ' ' + t('audit.attempts', { n: m.attempts, error: m.error })) : null)));
  const mLoad = async (more) => {
    try {
      if (!more) {
        mQuery = new URLSearchParams(); mPage = 1;
        const f = dayStart(mFrom.value, false), e = dayStart(mTo.value, true);
        if (f) mQuery.set('from', f);
        if (e) mQuery.set('to', e);
        if (mq.value.trim()) mQuery.set('q', mq.value.trim());
      } else mPage++;
      const q = new URLSearchParams(mQuery); if (mPage > 1) q.set('page', String(mPage));
      const res = await get(`/mail-log?${q}`);
      formError(mErr, null);
      if (!more) {
        mBody = h('tbody', {});
        mOut.replaceChildren(res.mails.length ? h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': mCap },
          h('table', {}, h('caption', { id: mCap }, t('audit.mails_caption')),
            h('thead', {}, h('tr', {}, [t('audit.col_time'), t('audit.col_to'), t('audit.col_subject'), t('audit.col_status')].map(c => h('th', { scope: 'col' }, c)))), mBody))
          : h('p', { class: 'muted' }, t('audit.none')));
      }
      const added = mRows(res.mails);
      mBody?.append(...added);
      mOut.querySelector('.audit-more')?.remove();
      if (res.more) mOut.append(h('button', { type: 'button', class: 'btn audit-more', onclick: async (ev) => { ev.currentTarget.disabled = true; await mLoad(true); } }, t('audit.more')));
      mStatus.textContent = res.mails.length ? t('audit.loaded', { n: mBody.children.length }) : t('audit.none');
      if (more && added.length) { added[0].tabIndex = -1; added[0].focus(); }
    } catch (e) { formError(mErr, e); }
  };
  const mails = h('section', {}, h(tag, {}, t('audit.mails')), h('p', { class: 'help' }, t('audit.mails_help')),
    h('form', { class: 'audit-filter', novalidate: true, onsubmit: (ev) => { ev.preventDefault(); mLoad(false); } },
      field(t('audit.from'), mFrom), field(t('audit.to'), mTo), field(t('audit.search'), mq), mErr,
      h('div', { class: 'actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('audit.show')))),
    mStatus, mOut);
  return [changes, mails];
}

/** Own page for people who may read the log without being admins. */
export function auditView() {
  if (!state.me) return loginView();
  if (!state.perms.includes('core.audit.read')) return page(t('error.title'), h('p', { role: 'alert' }, t('err.forbidden')));
  page(t('audit.title'), ...auditPanel(2));
}
