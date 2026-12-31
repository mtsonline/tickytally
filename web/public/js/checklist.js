// Checklists.
import { state } from './state.js?v=0.11.4';
import { h, field, announce } from './dom.js?v=0.11.4';
import { put, del } from './api.js?v=0.11.4';
import { t, lang, errText, fmtDate } from './i18n.js?v=0.11.4';
import { page } from './page.js?v=0.11.4';
import { confirmDialog, savedView, viewSwitch } from './forms.js?v=0.11.4';
import { loginForm } from './login.js?v=0.11.4';
import { listStatus, personName, itemNumbers, numberedTitle } from './lists.js?v=0.11.4';
import { itemDialog, commentsBlock } from './points.js?v=0.11.4';
import { listActions } from './list-actions.js?v=0.11.4';

export async function showChecklist(v, reload, focusId) {
  const list = v.list, id = list.id;
  const progress = h('p', { class: 'progress' }, v.needed === 0 && state.me ? t('items.progress_mine', v) : t('items.progress', v));
  const parts = [h('p', { class: 'muted no-print' }, listStatus(list), ' · ', t('list.by', { owner: list.owner }), ' · ',
    v.needed === 0 ? t('items.mode_each') : v.needed === 1 ? t('items.mode_one') : t('items.mode_n', { n: v.needed })), progress];
  if (list.description) parts.push(h('p', { class: 'description' }, list.description));
  parts.push(...listActions(list));
  if (!state.me) parts.push(h('p', {}, list.allow_guests ? t('list.guest_hint') : t('list.login_hint')), ...loginForm({ list: list.allow_guests ? id : '', next: `/l/${id}` }));
  if (list.can_manage || v.may_propose) parts.push(h('p', { class: 'no-print' }, h('button', { class: 'btn primary', onclick: () => itemDialog(list, null, reload) }, t('items.add'))));
  const now = Date.now();
  // sorting: the order of the list (managers move points) or by a field; the choice stays
  const sortKey = 'tt-items-sort';
  const fixed = !!list.settings?.sort_fixed; // fixed order (setting): always the order of the list
  const sortBy = fixed ? 'manual' : localStorage.getItem(sortKey) || 'manual';
  const nums = itemNumbers(list, v.items);
  const cmp = new Intl.Collator(lang, { sensitivity: 'base', numeric: true }).compare;
  const last = '\uffff';
  const sorters = {
    title: (a, b) => cmp(a.title, b.title),
    description: (a, b) => cmp(a.description || last, b.description || last),
    person: (a, b) => cmp(a.assignees.map(personName).sort(cmp)[0] || last, b.assignees.map(personName).sort(cmp)[0] || last),
    due: (a, b) => (a.due_at ? Date.parse(a.due_at) : Infinity) - (b.due_at ? Date.parse(b.due_at) : Infinity),
    state: (a, b) => Number(a.done) - Number(b.done),
  };
  const items = v.items.filter(it => it.for_me || list.can_manage || v.needed > 0);
  if (sorters[sortBy]) items.sort((a, b) => sorters[sortBy](a, b) || cmp(a.title, b.title));
  if (items.length > 1 && !fixed) {
    const sel = h('select', { id: 'items-sort' }, ['manual', 'title', 'description', 'person', 'due', 'state'].map(k => h('option', { value: k, selected: sortBy === k }, t('items.sort_' + k))));
    sel.addEventListener('change', () => { localStorage.setItem(sortKey, sel.value); announce(t('items.sorted', { by: t('items.sort_' + sel.value) })); reload(sel.id); });
    parts.push(h('div', { class: 'no-print' }, field(t('items.sort'), sel)));
  }
  const view = savedView('tt-items-view', ['list', 'grid'], list.settings?.default_view === 'grid' ? 'grid' : 'list');
  if (items.length > 1) parts.push(viewSwitch('tt-items-view', ['list', 'grid'], view, reload));
  const li = items.map((it) => {
    const box = h('input', { type: 'checkbox', id: `item-${it.id}`, checked: v.needed === 0 ? it.mine : it.mine || it.done, disabled: !it.may_check });
    const stateId = `item-${it.id}-state`;
    const overdue = it.due_at && !it.done && new Date(it.due_at).getTime() < now;
    const facts = [];
    if (v.needed > 1) facts.push(t('items.marks', { n: it.marks, need: v.needed }));
    facts.push(it.done ? t('items.done') : t('items.open'));
    if (it.due_at) facts.push(overdue ? t('items.overdue', { date: fmtDate(it.due_at) }) : t('items.due_on', { date: fmtDate(it.due_at) }));
    if (it.assignees.length) facts.push(t('items.assigned_to', { names: it.assignees.map(personName).join(', ') }));
    if (!it.may_check && state.me && !it.done) facts.push(t('items.not_yours'));
    box.setAttribute('aria-describedby', stateId);
    box.addEventListener('change', async () => {
      try { await put(`/lists/${id}/items/${it.id}/check`, { checked: box.checked }); announce(box.checked ? t('items.checked', { title: it.title }) : t('items.unchecked', { title: it.title })); reload(box.id); }
      catch (e) { box.checked = !box.checked; announce(errText(e)); }
    });
    const comments = commentsBlock(list, it, it.title, reload);
    return h('li', { class: 'item card' + (it.done ? ' done' : '') },
      h('div', { class: 'field check' }, box, h('label', { for: box.id }, numberedTitle(nums, it, it.title))),
      h('p', { id: stateId, class: 'muted' }, facts.join(' · ')),
      it.description ? h('p', { class: 'description' }, it.description) : null,
      it.checkers.length ? h('p', { class: 'muted' }, t('items.checked_by', { names: it.checkers.map(c => `${personName(c)} (${fmtDate(c.at)})`).join(', ') })) : null,
      list.can_manage ? h('div', { class: 'row-actions' },
        h('button', { class: 'btn small', onclick: () => itemDialog(list, it, reload) }, t('edit'), h('span', { class: 'sr-only' }, ` ${it.title}`)),
        h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('items.delete_title'), t('items.delete_text', { title: it.title }), t('delete'), async () => { await del(`/lists/${id}/items/${it.id}`); announce(t('items.deleted')); reload(); }) },
          t('delete'), h('span', { class: 'sr-only' }, ` ${it.title}`)))
        : it.own ? h('div', { class: 'row-actions' }, // own point (others may add)
          h('button', { class: 'btn small', onclick: () => itemDialog(list, it, reload) }, t('edit'), h('span', { class: 'sr-only' }, ` ${it.title}`)),
          h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('items.delete_title'), t('items.delete_text', { title: it.title }), t('delete'), async () => { await del(`/lists/${id}/items/${it.id}`); announce(t('items.deleted')); reload(); }) },
            t('delete'), h('span', { class: 'sr-only' }, ` ${it.title}`))) : null,
      comments);
  });
  parts.push(items.length ? h('ul', { class: view === 'grid' ? 'items grid' : 'items', 'aria-label': t('items.list') }, li) : h('p', { class: 'notice' }, t('items.empty')));
  page(list.title, ...parts);
  if (focusId) document.getElementById(focusId)?.focus();
}
