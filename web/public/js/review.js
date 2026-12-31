// Checking the own entries through the link in the mail.
import { main } from './state.js?v=0.11.6';
import { h, field, setFieldError, announce, uid } from './dom.js?v=0.11.6';
import { get, post, put } from './api.js?v=0.11.6';
import { t, errText, fmtDate } from './i18n.js?v=0.11.6';
import { page, formError, errBox } from './page.js?v=0.11.6';
import { listStatus, valueText, inputFor, readValues } from './lists.js?v=0.11.6';

/** Review link: one person checks, changes and confirms the own entries. No login needed. */
export async function reviewView(token, editEntry) {
  const v = await get(`/reviews/${token}`);
  const { list, entries } = v;
  const reload = () => reviewView(token);
  const parts = [h('p', { class: 'muted no-print' }, listStatus(list), ' · ', t('list.by', { owner: list.owner }))];
  if (list.description) parts.push(h('p', { class: 'description' }, list.description));
  parts.push(h('p', {}, t('review.intro', { name: v.name })));
  if (editEntry) {
    const inputs = list.columns.map(c => inputFor(c, editEntry.values[c.id]));
    const err = errBox();
    parts.push(h('form', { class: 'card', novalidate: true, onsubmit: async (ev) => {
      ev.preventDefault();
      inputs.forEach(i => setFieldError(i, ''));
      try {
        await put(`/reviews/${token}/entries/${editEntry.id}`, { values: readValues(inputs, list.columns) });
        announce(t('entry.saved'));
        reload();
      } catch (e) {
        formError(err, e, list.columns);
        const col = String(e.message || '').split(':')[1];
        const bad = inputs.find(i => i.dataset.col === col);
        if (bad) { setFieldError(bad, errText(e, list.columns)); bad.focus(); }
      }
    } }, h('h2', {}, t('entry.edit')), list.columns.map((c, i) => inputs[i].localName === 'fieldset' ? inputs[i] : field(c.label, inputs[i], { required: c.required })),
    err, h('div', { class: 'actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('save')), h('button', { class: 'btn', type: 'button', onclick: reload }, t('cancel')))));
  }
  const capId = uid('cap');
  parts.push(h('section', {}, h('h2', { id: capId }, t('entries.mine')), entries.length
    ? h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': capId }, h('table', { 'aria-labelledby': capId },
      h('thead', {}, h('tr', {}, list.columns.map(c => h('th', { scope: 'col' }, c.label)), h('th', { scope: 'col' }, t('entries.actions')))),
      h('tbody', {}, entries.map((e, i) => h('tr', {}, list.columns.map(c => h('td', {}, valueText(c, e.values[c.id]))),
        h('td', {}, h('button', { class: 'btn small', 'aria-label': t('entry.edit_n', { n: i + 1 }), onclick: () => reviewView(token, e) }, t('edit'))))))))
    : h('p', { class: 'muted' }, t('entries.none'))));
  const result = h('p', { role: 'status' });
  if (v.confirmed_at) result.append(h('span', { class: 'badge ok' }, t('review.confirmed_at', { date: fmtDate(v.confirmed_at) })));
  else if (!editEntry) {
    const err = errBox();
    parts.push(h('div', { class: 'actions' }, h('button', { class: 'btn primary', onclick: async () => {
      try { await post(`/reviews/${token}/confirm`); announce(t('review.thanks')); reload(); } catch (e) { formError(err, e); }
    } }, t('review.confirm'))), err);
  }
  parts.push(result);
  page(t('review.page_title', { title: list.title }), ...parts);
  if (editEntry) main().querySelector('form input, form select')?.focus();
}
