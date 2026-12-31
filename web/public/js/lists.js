// What several list views share: states and texts of a list, input fields and values of columns.
import { state } from './state.js?v=0.10.0';
import { h, field, uid } from './dom.js?v=0.10.0';
import { t, tx, lang, fmtDate } from './i18n.js?v=0.10.0';

export const groupLabel = (g) => g.private ? `${g.name} (${t('groups.private')})` : g.name;

/** Status of a list as text (never by colour alone). */
export function listStatus(l) {
  if (!l.published && l.publish_at) return t('list.scheduled', { date: fmtDate(l.publish_at) });
  if (l.closed || l.expired) return t('list.closed');
  return l.closes_at ? t('list.open_until', { date: fmtDate(l.closes_at) }) : t('list.open');
}

/** Name of a role: built-in roles are translated. */
export const roleName = (r) => (r.builtin ? t('role.builtin.' + r.builtin) : r.name);

export const listState = (l) => (!l.published && l.publish_at ? 'scheduled' : l.closed || l.expired ? 'closed' : 'open');
export const confirmedBadge = () => h('span', { class: 'badge ok' }, t('review.all_confirmed'));

/** All lists I can see, with search and filter. */
/** The list types this person may create, in alphabetical order. */
export function creatableTypes() {
  if (!state.me || state.me.kind === 'guest') return [];
  const coll = new Intl.Collator(lang === 'en' ? 'en' : 'de');
  return state.site.list_types.filter(lt => state.perms.includes(lt.create_perm)).sort((a, b) => coll.compare(tx(a.label), tx(b.label)));
}

// durations are whole seconds, written as h:mm (h:mm:ss with seconds)
export function fmtDuration(sec) {
  const hh = Math.floor(sec / 3600), mm = Math.floor(sec / 60) % 60, ss = sec % 60;
  return `${hh}:${String(mm).padStart(2, '0')}` + (ss ? `:${String(ss).padStart(2, '0')}` : '');
}

function parseDuration(s) {
  const m = s.trim().match(/^(\d{1,5}):([0-5]?\d)(?::([0-5]?\d))?$/);
  return m ? Number(m[1]) * 3600 + Number(m[2]) * 60 + Number(m[3] || 0) : null;
}

export function valueText(c, v) {
  if (v === undefined || v === null || v === '') return '';
  if (c.type === 'checkbox') return v ? t('yes') : t('no');
  if (c.type === 'duration' && typeof v === 'number') return fmtDuration(v);
  if (c.type === 'number') return Number(v).toLocaleString(lang === 'en' ? 'en-GB' : 'de-AT');
  if (c.type === 'date') return new Date(v + 'T00:00').toLocaleDateString(lang === 'en' ? 'en-GB' : 'de-AT', { dateStyle: 'medium' });
  if (Array.isArray(v)) return v.join(', '); // several choices
  return String(v);
}

export function inputFor(c, value) {
  let el;
  switch (c.type) {
    case 'checkbox': el = h('input', { type: 'checkbox', checked: !!value }); break;
    case 'select':
      if (c.multiple) { // several choices: a group of check boxes (its own label as legend)
        const picked = Array.isArray(value) ? value : value ? [value] : [];
        el = h('fieldset', { class: 'choices', id: uid('choices') },
          h('legend', {}, c.label, c.required ? h('span', { 'aria-hidden': 'true' }, ' *') : null),
          c.options.map(o => field(o, h('input', { type: 'checkbox', value: o, checked: picked.includes(o) }))));
        el.setAttribute('aria-describedby', el.id + '-err');
        el.append(h('p', { id: el.id + '-err', class: 'error', hidden: true }));
        break;
      }
      el = h('select', {}, h('option', { value: '' }, t('select.choose')), c.options.map(o => h('option', { value: o, selected: o === value }, o))); break;
    case 'number': el = h('input', { type: 'number', step: 'any', inputmode: 'decimal', value: value ?? '' }); break;
    case 'duration': el = h('input', { type: 'text', maxlength: '12', autocomplete: 'off', spellcheck: 'false', value: typeof value === 'number' ? fmtDuration(value) : value ?? '' }); break;
    case 'date': el = h('input', { type: 'date', value: value ?? '' }); break;
    case 'email': el = h('input', { type: 'email', autocomplete: 'email', value: value ?? '' }); break;
    default: el = h('input', { type: 'text', maxlength: '1000', value: value ?? '' });
  }
  el.dataset.col = c.id;
  return el;
}

export function readValues(inputs, columns) {
  const v = {};
  for (const el of inputs) {
    const c = columns.find(x => x.id === el.dataset.col);
    if (el.localName === 'fieldset') v[c.id] = [...el.querySelectorAll('input:checked')].map(i => i.value);
    else if (c.type === 'checkbox') v[c.id] = el.checked;
    else if (c.type === 'number') { if (el.value !== '') v[c.id] = Number(el.value); }
    else if (c.type === 'duration') { if (el.value.trim() !== '') v[c.id] = parseDuration(el.value) ?? el.value.trim(); } // the server rejects text
    else if (el.value.trim() !== '') v[c.id] = el.value.trim();
  }
  return v;
}

export const isItems = (type) => ['items', 'dates', 'poll', 'survey'].includes(state.site.list_types.find(x => x.id === type)?.model);

// buttons above a list (both list models)
export const canCreate = (type) => creatableTypes().some(lt => lt.id === type);

/** What a new list takes over from an existing one: settings, columns and points,
 *  never entries, answers, people or the invitation link. Times only for a copy and only in the future. */
/** "New questionnaire": from the type when it has its own wording (grammatical gender), else "New {type}". */
export const newLabel = (lt) => (lt.new_label ? tx(lt.new_label) : t('nav.new', { type: tx(lt.label) }));

export const personName = (p) => p.hidden ? t('anon.someone') : p.deleted ? t('entries.deleted_person') : p.name || p.email || t('entries.no_name');

// numbered list (setting): each point keeps its number from the order of the managers;
// sections and page breaks of a questionnaire get none
export const itemNumbers = (list, items) => (list.settings?.numbered
  ? new Map(items.filter(it => it.kind !== 'section' && it.kind !== 'page').map((it, i) => [it.id, i + 1])) : null);

export const numberedTitle = (nums, it, text) => (nums?.has(it.id) ? `${nums.get(it.id)}. ${text}` : text);

/** Sets it.shown (the title as shown, with its number) on the points of a list view. */
export function numberItems(v) {
  const nums = itemNumbers(v.list, v.items);
  for (const it of v.items) it.shown = numberedTitle(nums, it, it.title);
  return nums;
}

export const shownTitle = (it) => it.shown || it.title;
export const joinURL = (id, token) => `${location.origin}/#/join/${encodeURIComponent(id)}/${encodeURIComponent(token)}`;
