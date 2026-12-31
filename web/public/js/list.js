// One list: sign-up lists here, the other kinds in files of their own. Also the invitation link.
import { state, main } from './state.js?v=0.11.4';
import { h, announce, uid } from './dom.js?v=0.11.4';
import { get, post } from './api.js?v=0.11.4';
import { t, fmtDate } from './i18n.js?v=0.11.4';
import { page } from './page.js?v=0.11.4';
import { confirmDialog } from './forms.js?v=0.11.4';
import { loginForm } from './login.js?v=0.11.4';
import { listStatus, confirmedBadge, valueText, isItems } from './lists.js?v=0.11.4';
import { listActions } from './list-actions.js?v=0.11.4';
import { entryForm, entriesTable, summarySection, deleteEntry } from './entries.js?v=0.11.4';
import { showDates } from './dates.js?v=0.11.4';
import { showPoll } from './poll.js?v=0.11.4';
import { showChecklist } from './checklist.js?v=0.11.4';

export async function showList(id, editEntry) {
  const { list, entries, missing } = await get(`/lists/${id}/entries`);
  if (isItems(list.type)) return showItems(id);
  const info = h('p', { class: 'muted no-print' }, [
    listStatus(list), ' · ', t('list.by', { owner: list.owner }),
    ' · ', t('list.entries_n', { n: list.entry_count }),
    list.settings.capacity ? [' · ', t('list.capacity', { free: Math.max(0, list.settings.capacity - list.entry_count), n: list.settings.capacity })] : '',
    list.waiting_count ? [' · ', t('waitlist.count', { n: list.waiting_count })] : '']);
  const parts = [info];
  if (list.description) parts.push(h('p', { class: 'description' }, list.description));
  parts.push(...listActions(list));
  const reload = () => showList(id);
  const max = list.settings.per_user_max || 0;
  const full = !!list.settings.capacity && list.entry_count >= list.settings.capacity;
  const placed = entries.filter(e => !e.waiting), waiting = entries.filter(e => e.waiting);
  if (!state.me) {
    parts.push(h('p', { class: 'no-print' }, list.allow_guests ? t('list.guest_hint') : t('list.login_hint')), ...loginForm({ list: list.allow_guests ? id : '', next: `/l/${id}` }));
  } else if (editEntry) {
    parts.push(entryForm(list, editEntry, reload));
  } else if (list.can_enter && (!max || list.my_entries < max) && (!full || list.settings.waitlist)) {
    if (full) parts.push(h('p', { class: 'notice no-print' }, t('waitlist.full_hint')));
    parts.push(entryForm(list, null, reload));
  } else if (list.can_enter) {
    parts.push(h('p', { class: 'notice no-print' }, list.my_entries >= max && max ? t('entry.max_reached', { n: max }) : t('err.full')));
  }
  parts.push(entriesTable(list, placed, reload, { order: true, edit: (e) => showList(id, e) }));
  if (waiting.length) parts.push(waitlistSection(list, waiting, reload));
  if (list.settings.summary && placed.length) parts.push(summarySection(list, placed));
  if (missing && missing.length) {
    parts.push(h('section', { class: 'no-print' }, h('h2', {}, t('list.missing_title')), h('ul', {}, missing.map(m => h('li', {}, t('list.missing_item', { name: m.name, email: m.email, n: m.missing }))))));
  }
  if (list.can_read) parts.push(await reviewSection(list, entries));
  page(list.title, ...parts);
  // editing an entry: the focus goes to its first field, not to the heading
  if (editEntry) main().querySelector('form input, form select')?.focus();
}

// the waiting list under the entries: in order, each with its place; it moves up by itself
function waitlistSection(list, waiting, reload) {
  const showWho = list.can_read || list.entries_public;
  const who = (e) => e.hidden ? t('anon.someone') : e.deleted ? t('entries.deleted_person') : e.name || (list.can_read && e.email) || t('entries.no_name');
  return h('section', { class: 'waitlist' }, h('h2', {}, t('waitlist.title')),
    h('p', { class: 'help' }, t('waitlist.help')),
    h('ol', { class: 'cards entries', role: 'list' }, waiting.map(e => h('li', {},
      h('h3', {}, t('waitlist.place', { n: e.waiting }), ': ', showWho ? who(e) : t('waitlist.yours')),
      h('dl', {}, list.columns.map(c => [h('dt', {}, c.label), h('dd', {}, valueText(c, e.values[c.id]) || '–')])),
      (e.mine && list.can_enter) || list.can_edit_all ? h('div', { class: 'row-actions' },
        h('button', { class: 'btn small', 'aria-label': t('waitlist.edit_n', { n: e.waiting }), onclick: () => showList(list.id, e) }, t('edit')),
        h('button', { class: 'btn small danger', 'aria-label': t('waitlist.delete_n', { n: e.waiting }), onclick: () => deleteEntry(list, e, reload) }, t('delete'))) : null))));
}

/** Manager part: request reviews and see who confirmed. */
async function reviewSection(list, entries) {
  const rs = await get(`/lists/${list.id}/reviews`);
  const reload = () => showList(list.id);
  const request = (userId, title, text) => confirmDialog(title, text, t('review.send'), async () => {
    const r = await post(`/lists/${list.id}/reviews`, { user_id: userId });
    announce(t('review.sent', { n: r.requested }));
    reload();
  });
  const done = rs.filter(r => r.confirmed_at).length;
  const capId = uid('cap');
  const parts = [h('h2', { id: capId }, t('review.title')), h('p', { class: 'help' }, t('review.help'))];
  if (rs.length) {
    parts.push(h('p', {}, t('review.count', { n: done, of: rs.length }), ' ', rs.length === done ? confirmedBadge() : null),
      h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-labelledby': capId }, h('table', { 'aria-labelledby': capId },
        h('thead', {}, h('tr', {}, h('th', { scope: 'col' }, t('entries.who')), h('th', { scope: 'col' }, t('review.requested')), h('th', { scope: 'col' }, t('review.state')), list.can_review ? h('th', { scope: 'col' }, t('entries.actions')) : null)),
        h('tbody', {}, rs.map(r => h('tr', {},
          h('th', { scope: 'row' }, r.name, r.name !== r.email ? h('span', { class: 'muted block' }, r.email) : null),
          h('td', {}, fmtDate(r.requested_at)),
          h('td', {}, r.confirmed_at ? h('span', { class: 'badge ok' }, t('review.confirmed_at', { date: fmtDate(r.confirmed_at) })) : t('review.open')),
          list.can_review ? h('td', {}, h('button', { class: 'btn small', onclick: () => request(r.user_id, t('review.resend_title'), t('review.resend_text', { name: r.name })) },
            t('review.resend'), h('span', { class: 'sr-only' }, ` (${r.name})`))) : null))))));
  }
  if (!list.can_review) return h('section', { class: 'no-print' }, parts);
  if (entries.length) parts.push(h('div', { class: 'actions' }, h('button', { class: 'btn', onclick: () => request(0, t('review.all_title'), t('review.all_text')) }, t('review.all'))));
  else parts.push(h('p', { class: 'muted' }, t('review.nobody')));
  return h('section', { class: 'no-print' }, parts);
}

/** A list with points: the view of its kind. reload(id of the element to focus) loads and draws it again. */
async function showItems(id, focusId) {
  const v = await get(`/lists/${id}/items`);
  const reload = (fid) => showItems(id, fid);
  if (v.model === 'dates' || v.model === 'survey') return showDates(v, reload, focusId);
  if (v.model === 'poll') return showPoll(v, reload, focusId);
  return showChecklist(v, reload, focusId);
}

// Someone opens the invitation link of a list (also from the QR code).
export async function joinView(id, token) {
  let info;
  try { info = await post('/invite', { list: id, token }); }
  catch (e) { return page(t('invite.invalid_title'), h('p', { role: 'alert' }, t('err.invite_invalid'))); }
  if (state.me) {
    await post(`/lists/${id}/join`, { token });
    announce(t('invite.joined', { title: info.title }));
    location.replace(`#/l/${id}`);
    return;
  }
  page(t('invite.join_title', { title: info.title }), h('p', {}, t('invite.join_text')),
    ...loginForm({ list: id, invite: token, next: `/l/${id}` }));
}
