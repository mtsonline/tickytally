// Entries of a list: form, table, cards, summary.
import { main } from './state.js?v=0.11.2';
import { h, field, setFieldError, announce, uid } from './dom.js?v=0.11.2';
import { post, put, del } from './api.js?v=0.11.2';
import { t, lang, errText } from './i18n.js?v=0.11.2';
import { showError, formError, errBox } from './page.js?v=0.11.2';
import { confirmDialog } from './forms.js?v=0.11.2';
import { fmtDuration, valueText, inputFor, readValues } from './lists.js?v=0.11.2';

export function entryForm(list, entry, onDone, opts = {}) {
  const inputs = list.columns.map(c => inputFor(c, entry ? entry.values[c.id] : undefined));
  const err = errBox();
  return h('form', { class: 'card', novalidate: true, onsubmit: async (ev) => {
    ev.preventDefault();
    inputs.forEach(i => setFieldError(i, ''));
    try {
      const values = readValues(inputs, list.columns);
      if (entry) await put(`/lists/${list.id}/entries/${entry.id}`, { values });
      const r = entry ? null : await post(`/lists/${list.id}/entries`, { values });
      announce(entry ? t('entry.saved') : r?.waiting ? t('waitlist.added', { n: r.waiting }) : t('entry.added'));
      onDone();
    } catch (e) {
      formError(err, e, list.columns);
      const col = String(e.message || '').split(':')[1];
      const bad = inputs.find(i => i.dataset.col === col);
      if (bad) { setFieldError(bad, errText(e, list.columns)); (bad.localName === 'fieldset' ? bad.querySelector('input') : bad).focus(); } else err.focus?.();
    }
  } },
  h(opts.level || 'h2', {}, opts.title || (entry ? t('entry.edit') : t('entry.add'))),
  list.columns.map((c, i) => inputs[i].localName === 'fieldset' ? inputs[i] : field(c.label, inputs[i], { required: c.required, help: c.type === 'duration' ? t('duration.help') : undefined })),
  err, h('div', { class: 'actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('save')),
    entry && !opts.noCancel ? h('button', { class: 'btn', type: 'button', onclick: onDone }, t('cancel')) : null));
}

export function entriesTable(list, entries, reload, opts = {}) {
  const showWho = list.can_read || list.entries_public;
  const heading = h(opts.level || 'h2', {}, opts.heading || (showWho ? t('entries.all') : t('entries.mine')));
  if (!entries.length) return h('section', {}, heading, h('p', { class: 'muted' }, t('entries.none')));
  const capId = uid('cap');
  heading.id = capId;
  // view settings per list stay on this device
  const key = `tt-view-${list.id}`;
  let saved = {};
  try { saved = JSON.parse(localStorage.getItem(key)) || {}; } catch { /* ignore */ }
  const st = { q: '', sort: saved.sort || '', dir: saved.dir === 'desc' ? 'desc' : 'asc', view: ['table', 'cards'].includes(saved.view) ? saved.view : list.settings?.default_view === 'cards' ? 'cards' : 'table' };
  const save = () => { try { localStorage.setItem(key, JSON.stringify({ sort: st.sort, dir: st.dir, view: st.view })); } catch { /* ignore */ } };
  // the order of the managers (sign-up lists): as a choice, or fixed (setting); numbers belong to the entry
  const ordered = !!opts.order && entries.every(e => e.nr > 0);
  const fixed = ordered && !!list.settings?.sort_fixed;
  const numbered = ordered && !!list.settings?.numbered;
  if (fixed) Object.assign(st, { sort: 'manual', dir: 'asc' });
  else if (st.sort === 'manual' && !ordered) st.sort = '';
  const lastNr = Math.max(0, ...entries.map(e => e.nr || 0));
  const rows = entries.map((e, i) => ({ e, n: numbered ? e.nr : i + 1 }));
  // how people are shown (setting): name, name and e-mail or only e-mail; e-mails only for readers
  const display = list.settings?.person_display || 'name';
  const mail = (e) => (list.can_read && !e.hidden && !e.deleted && e.email) || '';
  const who = (e) => e.hidden ? t('anon.someone') : e.deleted ? t('entries.deleted_person')
    : (display === 'email' && mail(e)) || e.name || mail(e) || t('entries.no_name');
  const mailBelow = (e) => display === 'name_email' && e.name && mail(e) ? mail(e) : '';
  const coll = new Intl.Collator(lang === 'en' ? 'en' : 'de', { numeric: true, sensitivity: 'base' });
  const sortVal = (e, id) => (id === '_who' ? who(e) : Array.isArray(e.values[id]) ? e.values[id].join(', ') : e.values[id]);
  const cmp = (a, b) => {
    const x = sortVal(a.e, st.sort), y = sortVal(b.e, st.sort);
    const ex = x === undefined || x === null || x === '', ey = y === undefined || y === null || y === '';
    if (st.sort === 'manual') return st.dir === 'desc' ? b.e.nr - a.e.nr : a.e.nr - b.e.nr;
    if (ex || ey) return ex === ey ? a.n - b.n : (ex ? 1 : -1); // empty values always last
    const r = typeof x === 'number' && typeof y === 'number' ? x - y : typeof x === 'boolean' ? Number(x) - Number(y) : coll.compare(String(x), String(y));
    return (st.dir === 'desc' ? -r : r) || a.n - b.n;
  };
  const text = (e) => [showWho ? who(e) : '', list.can_read ? e.email || '' : '', ...list.columns.map(c => valueText(c, e.values[c.id]))].join(' ').toLowerCase();
  const actions = (e, n) => (e.mine && list.can_enter) || list.can_edit_all ? h('div', { class: 'row-actions' },
    opts.edit ? h('button', { class: 'btn small', 'aria-label': t('entry.edit_n', { n }), onclick: () => opts.edit(e) }, t('edit')) : null,
    h('button', { class: 'btn small danger', 'aria-label': t('entry.delete_n', { n }), onclick: () => deleteEntry(list, e, reload) }, t('delete'))) : null;
  const cols = [...(showWho ? [{ id: '_who', label: t('entries.who') }] : []), ...list.columns];
  // managers move entries in their order (only shown while sorted that way, top to bottom)
  const moves = (e, n) => ordered && list.can_manage && st.sort === 'manual' && st.dir === 'asc' ? h('div', { class: 'row-actions' },
    [[-1, 'up'], [1, 'down']].filter(([d]) => (d < 0 ? e.nr > 1 : e.nr < lastNr)).map(([d, k]) =>
      h('button', { type: 'button', class: 'btn small', dataset: { move: `${e.id}:${k}` }, onclick: async () => {
        try {
          await post(`/lists/${list.id}/entries/${e.id}/move`, { dir: d });
          await reload();
          announce(t('entries.moved'));
          const at = main().querySelector(`[data-move="${e.id}:${k}"]`) || main().querySelector(`[data-move^="${e.id}:"]`);
          at?.focus();
        } catch (err) { showError(err); }
      } }, t('items.' + k), h('span', { class: 'sr-only' }, ` ${t('entries.entry_n', { n })}`)))) : null;

  const search = h('input', { type: 'search', autocomplete: 'off' });
  const count = h('p', { role: 'status', class: 'muted no-print' });
  const viewName = uid('view');
  const views = ['table', 'cards'].map(v => h('input', { type: 'radio', name: viewName, value: v, checked: st.view === v }));
  const box = h('div', {});
  const sortSel = h('select', {}, h('option', { value: '' }, t('sort.entered')),
    ordered ? h('option', { value: 'manual', selected: st.sort === 'manual' }, t('sort.manual')) : null,
    cols.map(c => h('option', { value: c.id, selected: st.sort === c.id }, c.label)));
  const dirSel = h('select', {}, ['asc', 'desc'].map(d => h('option', { value: d, selected: st.dir === d }, t('sort.' + d))));
  const setSort = () => { st.sort = sortSel.value; st.dir = dirSel.value; save(); draw(true); };
  sortSel.addEventListener('change', setSort);
  dirSel.addEventListener('change', setSort);

  const sortButton = (c) => {
    if (fixed) return c.label; // fixed order: nothing to sort
    const on = st.sort === c.id;
    return h('button', { type: 'button', class: 'sort', onclick: () => {
      if (st.sort === c.id) st.dir = st.dir === 'asc' ? 'desc' : 'asc'; else { st.sort = c.id; st.dir = 'asc'; }
      sortSel.value = st.sort; dirSel.value = st.dir;
      save(); draw(true);
      box.querySelector(`button.sort[data-col="${CSS.escape(c.id)}"]`)?.focus();
      announce(t(st.dir === 'asc' ? 'sort.done_asc' : 'sort.done_desc', { col: c.label }));
    }, dataset: { col: c.id } }, c.label, h('span', { 'aria-hidden': 'true' }, on ? (st.dir === 'asc' ? ' ▲' : ' ▼') : ''));
  };

  function draw(quiet) {
    const shown = rows.filter(r => !st.q || text(r.e).includes(st.q));
    if (st.sort === 'manual' || (st.sort && cols.some(c => c.id === st.sort))) shown.sort(cmp);
    count.textContent = quiet && shown.length === rows.length ? '' : t('entries.shown', { n: shown.length, of: rows.length });
    if (!shown.length) return box.replaceChildren(h('p', { class: 'muted' }, t('entries.none_match')));
    if (st.view === 'cards') {
      return box.replaceChildren(h('ul', { class: 'cards entries', 'aria-labelledby': capId }, shown.map(({ e, n }) => h('li', {},
        h('h3', {}, showWho ? (numbered ? `${n}. ${who(e)}` : who(e)) : t('entries.entry_n', { n })),
        showWho && mailBelow(e) ? h('p', { class: 'muted' }, mailBelow(e)) : null,
        h('dl', {}, list.columns.map(c => [h('dt', {}, c.label), h('dd', {}, valueText(c, e.values[c.id]) || '–')])),
        actions(e, n), moves(e, n)))));
    }
    box.replaceChildren(h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': capId }, h('table', { 'aria-labelledby': capId },
      h('thead', {}, h('tr', {}, numbered ? h('th', { scope: 'col' }, t('entries.nr')) : null,
        cols.map(c => h('th', { scope: 'col', 'aria-sort': st.sort === c.id ? (st.dir === 'asc' ? 'ascending' : 'descending') : null }, sortButton(c))),
        h('th', { scope: 'col', class: 'no-print' }, t('entries.actions')))),
      h('tbody', {}, shown.map(({ e, n }) => h('tr', {},
        numbered ? h('td', {}, `${n}.`) : null,
        showWho ? h('th', { scope: 'row' }, who(e), mailBelow(e) ? h('span', { class: 'muted block' }, mailBelow(e)) : null) : null,
        list.columns.map(c => h('td', {}, valueText(c, e.values[c.id]))),
        h('td', { class: 'no-print' }, actions(e, n) || '', moves(e, n) || '')))))));
  }

  let timer;
  search.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(() => { st.q = search.value.trim().toLowerCase(); draw(); }, 200); });
  views.forEach(r => r.addEventListener('change', () => { st.view = r.value; save(); draw(true); }));
  draw(true);
  const tools = rows.length > 1 ? h('div', { class: 'entry-tools' }, field(t('entries.filter'), search, { help: t('entries.filter_help') }),
    h('fieldset', { class: 'inline' }, h('legend', {}, t('view.legend')), views.map(r => field(t('view.' + r.value), r))),
    fixed ? null : h('div', { class: 'inline-fields' }, field(t('sort.by'), sortSel), field(t('sort.dir'), dirSel))) : null;
  return h('section', {}, heading, tools, count, box);
}

// totals under a list (setting "summary"): count, sums, answers per choice
export function summarySection(list, entries) {
  const nf = (n) => n.toLocaleString(lang === 'en' ? 'en-GB' : 'de-AT');
  const rows = [[t('summary.entries'), nf(entries.length)]];
  for (const c of list.columns) {
    const vals = entries.map(e => e.values[c.id]).filter(v => v !== undefined && v !== null && v !== '');
    if (c.type === 'number' || c.type === 'duration') {
      const nums = vals.filter(v => typeof v === 'number');
      const sum = nums.reduce((a, b) => a + b, 0);
      rows.push([t('summary.sum', { col: c.label }), c.type === 'duration' ? fmtDuration(sum) : nf(Math.round(sum * 1e6) / 1e6)]);
    } else if (c.type === 'select') {
      rows.push([c.label, c.options.map(o => t('summary.n', { what: o, n: nf(vals.filter(v => v === o || (Array.isArray(v) && v.includes(o))).length) })).join(', ')]);
    } else if (c.type === 'checkbox') {
      rows.push([c.label, [true, false].map(b => t('summary.n', { what: t(b ? 'yes' : 'no'), n: nf(vals.filter(v => v === b).length) })).join(', ')]);
    }
  }
  return h('section', { class: 'summary' }, h('h2', {}, t('summary.title')),
    h('dl', {}, rows.map(([k, v]) => [h('dt', {}, k), h('dd', {}, v)])));
}

export function deleteEntry(list, e, reload) {
  confirmDialog(t('entry.delete_title'), t('entry.delete_text'), t('delete'), async () => {
    await del(`/lists/${list.id}/entries/${e.id}`);
    announce(t('entry.deleted'));
    reload();
  });
}
