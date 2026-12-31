// What can be done with a whole list: template, print, export, delete.
import { state } from './state.js?v=0.11.2';
import { h, field, setFieldError, announce, uid } from './dom.js?v=0.11.2';
import { get, post, del, ApiError } from './api.js?v=0.11.2';
import { t, lang, fmtDate } from './i18n.js?v=0.11.2';
import { formDialog, confirmDialog } from './forms.js?v=0.11.2';
import { isItems, canCreate } from './lists.js?v=0.11.2';

export async function listSnapshot(id, withTimes) {
  const l = await get(`/lists/${id}`);
  const lt = state.site.list_types.find(x => x.id === l.type);
  const future = (s) => (withTimes && s && Date.parse(s) > Date.now() ? s : null);
  const snap = { type: l.type, title: l.title, description: l.description || '',
    columns: (l.columns || []).map(c => ({ ...c, id: '' })), settings: { ...l.settings }, visibility: l.visibility,
    group_ids: l.group_ids || [], allow_guests: !!l.allow_guests, entries_public: !!l.entries_public,
    publish_at: future(l.publish_at), closes_at: future(l.closes_at), reminders: l.reminders || [], answers: l.answers || null, items: [] };
  if (['dates', 'items', 'survey', 'poll'].includes(lt?.model)) {
    const v = await get(`/lists/${id}/items`);
    snap.items = v.items.map(it => {
      const b = { title: it.title || '', description: it.description || '' };
      if (it.starts_at) { b.starts_at = it.starts_at; b.ends_at = it.ends_at || null; if (it.all_day) b.all_day = true; }
      if (it.due_at) b.due_at = it.due_at;
      if (it.capacity) b.capacity = it.capacity;
      if (lt.item_answers) {
        b.kind = it.kind || 'choice'; b.required = !!it.required;
        if (it.config && Object.keys(it.config).length) b.config = it.config;
        if (['choice', 'choices'].includes(b.kind) && it.answers?.length) b.answers = it.answers.map(a => ({ ...a }));
      }
      return b;
    });
  }
  return snap;
}

/** Keeps a list as an own template (name, then saved; the list itself stays as it is). */
function templateDialog(list) {
  const name = h('input', { type: 'text', maxlength: '200', value: list.title, autocomplete: 'off' });
  formDialog(t('template.save'), [h('p', { class: 'help' }, t('template.help')), field(t('template.name'), name, { required: true })], async () => {
    setFieldError(name, name.value.trim() ? '' : t('err.name'));
    if (!name.value.trim()) { name.focus(); return false; }
    await post('/templates', { name: name.value, type: list.type, data: await listSnapshot(list.id, false) });
  }, { said: () => t('template.saved', { name: name.value.trim() }) });
  name.select();
}

export function listActions(list) {
  const id = list.id;
  const printHelp = h('p', { class: 'help no-print', id: uid('help') }, t('print.help'));
  const anon = list.settings?.secret ? t('anon.secret_notice') : list.settings?.anonymous ? t('anon.notice') : '';
  return [anon ? h('p', { class: 'notice' }, anon) : null, h('p', { class: 'print-only' }, t('print.stand', { date: fmtDate(new Date().toISOString()) })), printHelp, h('div', { class: 'actions' },
    list.can_manage ? h('a', { class: 'btn', href: `#/l/${id}/edit` }, t('list.edit')) : null,
    list.can_roles ? h('a', { class: 'btn', href: `#/l/${id}/roles` }, t('roles.manage')) : null,
    list.can_manage ? h('a', { class: 'btn', href: `#/l/${id}/qr` }, t('qr.button')) : null,
    list.can_manage && canCreate(list.type) ? h('a', { class: 'btn', href: `#/new/${list.type}/copy/${id}` }, t('copy.button')) : null,
    list.can_manage && canCreate(list.type) ? h('button', { class: 'btn', onclick: () => templateDialog(list) }, t('template.save')) : null,
    list.can_manage && !list.closed && !list.expired && state.site.list_types.find(x => x.id === list.type)?.model !== 'items'
      ? h('button', { class: 'btn', onclick: () => confirmDialog(t('remind.title'), t('remind.text'), t('remind.button'), async () => {
        const r = await post(`/lists/${id}/remind`);
        announce(r.sent === 0 ? t('remind.none') : r.sent === 1 ? t('remind.sent_one') : t('remind.sent', { n: r.sent }));
      }) }, t('remind.button')) : null,
    list.can_read ? h('button', { class: 'btn', onclick: () => exportDialog(list) }, t('export.button')) : null,
    list.closes_at && !list.closed && !list.expired ? h('a', { class: 'btn', href: `/api/v1/lists/${id}/calendar.ics`, download: 'liste.ics' }, t('cal.add_list')) : null,
    h('button', { class: 'btn', onclick: () => window.print(), 'aria-describedby': printHelp.id }, t('print.button')),
    list.can_delete ? h('button', { class: 'btn danger', onclick: () => deleteList(list) }, t('list.delete')) : null)];
}

function deleteList(list) {
  confirmDialog(t('list.delete_title'), t('list.delete_text', { title: list.title }), t('delete'), async () => {
    await del(`/lists/${list.id}`);
    announce(t('list.deleted'));
    location.hash = '#/lists';
  });
}

function exportDialog(list) {
  // lists with points export their points; a date finding may export the answers to its extra questions instead
  const points = isItems(list.type);
  const partName = uid('part');
  const parts = points && list.columns.length ? ['items', 'answers'].map((v, i) => h('input', { type: 'radio', name: partName, value: v, checked: i === 0 })) : [];
  const boxes = list.columns.map(c => h('input', { type: 'checkbox', checked: true, value: c.id }));
  const meta = h('input', { type: 'checkbox', checked: true });
  const sep = h('select', {}, h('option', { value: 'semicolon' }, t('export.semicolon')), h('option', { value: 'comma' }, t('export.comma')));
  const fs = list.columns.length ? h('fieldset', {}, h('legend', {}, t('export.columns')), list.columns.map((c, i) => field(c.label, boxes[i]))) : null;
  const metaField = field(t('export.meta'), meta);
  const answersPart = () => !points || parts[1]?.checked;
  const sync = () => { if (fs) fs.hidden = !answersPart(); metaField.hidden = !answersPart(); };
  parts.forEach(r => r.addEventListener('change', sync));
  sync();
  const partFs = parts.length ? h('fieldset', {}, h('legend', {}, t('export.part')), field(t('export.part_items'), parts[0]), field(t('xq.answers'), parts[1])) : null;
  formDialog(t('export.title'), [partFs, fs, metaField, field(t('export.sep'), sep)], async () => {
    const cols = answersPart() ? boxes.filter(b => b.checked).map(b => b.value) : [];
    if (answersPart() && !cols.length) throw new ApiError(400, 'bad_request', 'err.columns');
    const q = new URLSearchParams({ columns: cols.join(','), meta: meta.checked ? '1' : '0', sep: sep.value, lang });
    if (points && answersPart()) q.set('part', 'answers');
    const res = await fetch(`/api/v1/lists/${list.id}/export.csv?${q}`, { credentials: 'same-origin' });
    if (!res.ok) throw new ApiError(res.status, 'error', (await res.json()).error.message);
    const url = URL.createObjectURL(await res.blob());
    const a = h('a', { href: url, download: `${list.title.replace(/[^\p{L}\p{N} _-]/gu, '').trim() || 'liste'}.csv` });
    document.body.append(a); a.click(); a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 10000);
  }, { label: t('export.download'), said: t('export.done') });
}
