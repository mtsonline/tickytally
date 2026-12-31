// Polls: votes, ballot papers, result.
import { state } from './state.js?v=0.10.0';
import { h, field, setFieldError, announce } from './dom.js?v=0.10.0';
import { put, del, ApiError } from './api.js?v=0.10.0';
import { t, errText } from './i18n.js?v=0.10.0';
import { page, formError, errBox } from './page.js?v=0.10.0';
import { confirmDialog, savedView, viewSwitch } from './forms.js?v=0.10.0';
import { loginForm } from './login.js?v=0.10.0';
import { listStatus, personName, numberItems, shownTitle } from './lists.js?v=0.10.0';
import { pollDialog } from './points.js?v=0.10.0';
import { listActions } from './list-actions.js?v=0.10.0';
import { bestBall, pollChart, pollResult } from './charts.js?v=0.10.0';

/** Ranking or points: the own vote as one form, sent at once. */
function ballotForm(v, reload) {
  const list = v.list, id = list.id, rank = v.method === 'rank', total = v.points_total || 0;
  const n = v.items.length;
  const inputs = v.items.map(it => {
    const el = rank
      ? h('select', { id: `ballot-${it.id}` }, h('option', { value: '' }, t('poll.rank_none')),
        Array.from({ length: n }, (_, i) => h('option', { value: String(i + 1), selected: it.my_value === String(i + 1) }, t('poll.rank_place', { n: i + 1 }))))
      : h('input', { id: `ballot-${it.id}`, type: 'number', min: '0', max: String(total), step: '1', inputmode: 'numeric', value: it.my_value || '0' });
    el.dataset.item = String(it.id);
    return el;
  });
  const left = rank ? null : h('p', { class: 'muted', role: 'status' });
  const sum = () => inputs.reduce((a, el) => a + (Number.isInteger(Number(el.value)) ? Number(el.value) : 0), 0);
  const showLeft = () => {
    if (!left) return;
    const rest = total - sum();
    left.textContent = rest < 0 ? t('poll.points_over', { over: -rest, total }) : t('poll.points_left', { left: rest, total });
  };
  inputs.forEach(el => el.addEventListener(rank ? 'change' : 'input', showLeft));
  showLeft();
  const err = errBox();
  const voted = v.items.some(it => it.my_value);
  const send = async (values) => {
    try {
      await put(`/lists/${id}/ballot`, { values });
      announce(Object.keys(values).length ? t('poll.ballot_saved') : t('poll.ballot_removed'));
      reload();
    } catch (e) { formError(err, e); }
  };
  return h('form', { class: 'card ballot', novalidate: true, onsubmit: (ev) => {
    ev.preventDefault();
    inputs.forEach(el => setFieldError(el, ''));
    const values = {};
    const used = new Set();
    for (const el of inputs) {
      if (el.value === '' || (!rank && Number(el.value) === 0)) continue;
      const x = Number(el.value);
      if (!Number.isInteger(x) || x < 0 || (!rank && x > total) || (rank && used.has(x))) {
        setFieldError(el, t(rank ? 'err.vote_rank' : 'err.vote_points')); el.focus(); return;
      }
      used.add(x); values[el.dataset.item] = x;
    }
    if (!rank && sum() > total) { formError(err, new ApiError(400, 'bad_request', 'err.vote_points')); return; }
    send(values);
  } },
  h('h2', { class: 'h3' }, rank ? t('poll.rank_title') : t('poll.points_title', { n: total })),
  h('p', { class: 'help' }, rank ? t('poll.rank_help') : t('poll.points_help', { n: total })),
  v.items.map((it, i) => field(shownTitle(it), inputs[i])), left, err,
  h('div', { class: 'actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('poll.ballot_send')),
    voted ? h('button', { class: 'btn', type: 'button', onclick: () => send({}) }, t('poll.ballot_remove')) : null));
}

export function showPoll(v, reload, focusId) {
  const list = v.list, id = list.id;
  numberItems(v);
  const mode = v.method === 'rank' ? t('poll.mode_rank') : v.method === 'points' ? t('poll.mode_points', { n: v.points_total })
    : v.multiple ? t('poll.mode_multi') : t('poll.mode_one');
  const info = [listStatus(list), t('list.by', { owner: list.owner }), mode];
  const parts = [h('p', { class: 'muted no-print' }, info.join(' · '))];
  if (v.results_hidden) parts.push(h('p', { class: 'notice' }, t('poll.hidden')));
  else parts.push(h('p', { class: 'progress' }, v.voters === 1 ? t('poll.voters_one') : t('poll.voters', { n: v.voters })));
  if (list.description) parts.push(h('p', { class: 'description' }, list.description));
  parts.push(...listActions(list));
  if (!state.me) parts.push(h('p', {}, list.allow_guests ? t('list.guest_hint') : t('list.login_hint')), ...loginForm({ list: list.allow_guests ? id : '', next: `/l/${id}` }));
  if (list.can_manage || v.may_propose) parts.push(h('p', { class: 'no-print' }, h('button', { class: 'btn primary', onclick: () => pollDialog(list, null, reload) }, t('poll.add'))));
  const ballot = v.method === 'rank' || v.method === 'points';
  const canVote = v.items.some(it => it.may_check) && !ballot;
  const group = `poll-${id}`;
  const vote = async (it, on, el) => {
    try {
      await put(`/lists/${id}/items/${it.id}/check`, { checked: on });
      announce(on ? t('poll.voted', { title: it.title }) : t('poll.unvoted', { title: it.title })); reload(el.id);
    } catch (e) { announce(errText(e)); reload(); }
  };
  const li = v.items.map((it) => {
    const stateId = `poll-${it.id}-state`;
    const facts = [];
    if (!v.results_hidden) {
      facts.push(pollResult(v, it));
      if (it.best) facts.push(t('poll.best'));
    }
    if (ballot && it.my_value) facts.push(t(v.method === 'rank' ? 'poll.my_place' : 'poll.my_points', { n: it.my_value }));
    else if (it.mine) facts.push(t('poll.mine'));
    let input = null;
    if (canVote) {
      input = h('input', { type: v.multiple ? 'checkbox' : 'radio', name: group, id: `poll-${it.id}`, checked: it.mine, disabled: !it.may_check, 'aria-describedby': stateId });
      input.addEventListener('change', () => vote(it, v.multiple ? input.checked : true, input));
    }
    return h('li', { class: 'item card' + (it.best ? ' done' : '') },
      input ? h('div', { class: 'field check' }, input, h('label', { for: input.id }, it.best ? bestBall() : null, shownTitle(it)))
        : h('h2', { class: 'h3' }, it.best ? bestBall() : null, shownTitle(it)),
      facts.length ? h('p', { id: stateId, class: 'muted' }, facts.join(' · ')) : h('span', { id: stateId, hidden: true }),
      it.description ? h('p', { class: 'description' }, it.description) : null,
      !v.results_hidden && it.checkers.length ? h('p', { class: 'muted' }, t('poll.who', { names: it.checkers.map(personName).join(', ') })) : null,
      !v.results_hidden && ballot && it.values?.length ? h('p', { class: 'muted' }, t('poll.who', { names: it.values.map(r => `${personName(r.who)}: ${r.value}`).join(', ') })) : null,
      list.can_manage ? h('div', { class: 'row-actions' },
        h('button', { class: 'btn small', onclick: () => pollDialog(list, it, reload) }, t('edit'), h('span', { class: 'sr-only' }, ` ${it.title}`)),
        h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('poll.delete_title'), t('poll.delete_text', { title: it.title }), t('delete'), async () => { await del(`/lists/${id}/items/${it.id}`); announce(t('items.deleted')); reload(); }) },
          t('delete'), h('span', { class: 'sr-only' }, ` ${it.title}`)))
        : it.own ? h('div', { class: 'row-actions' }, // own answer option (others may add)
          h('button', { class: 'btn small', onclick: () => pollDialog(list, it, reload) }, t('edit'), h('span', { class: 'sr-only' }, ` ${it.title}`)),
          h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('poll.delete_title'), t('poll.delete_text', { title: it.title }), t('delete'), async () => { await del(`/lists/${id}/items/${it.id}`); announce(t('items.deleted')); reload(); }) },
            t('delete'), h('span', { class: 'sr-only' }, ` ${it.title}`))) : null);
  });
  const mine = v.items.find(it => it.mine);
  const views = ['list', 'chart'];
  const view = savedView('tt-poll-view', views, list.settings?.default_view === 'chart' ? 'chart' : 'list');
  if (v.items.length) parts.push(viewSwitch('tt-poll-view', views, view, (fid) => showPoll(v, reload, fid)));
  if (!v.items.length) parts.push(h('p', { class: 'notice' }, t('poll.empty')));
  else if (view === 'chart') parts.push(pollChart(v));
  else if (ballot) {
    if (v.items.some(it => it.may_check)) parts.push(ballotForm(v, reload));
    parts.push(h('ul', { class: 'items', 'aria-label': t('poll.list') }, li));
  } else if (canVote) {
    const none = !v.multiple ? h('input', { type: 'radio', name: group, id: `poll-${id}-none`, checked: !mine }) : null;
    if (none) none.addEventListener('change', () => mine && vote(mine, false, none));
    parts.push(h('fieldset', { class: 'poll' }, h('legend', {}, v.multiple ? t('poll.your_votes') : t('poll.your_vote')),
      h('ul', { class: 'items', 'aria-label': t('poll.list') }, li),
      none ? h('div', { class: 'field check' }, none, h('label', { for: none.id }, t('poll.none'))) : null));
  } else parts.push(h('ul', { class: 'items', 'aria-label': t('poll.list') }, li));
  page(list.title, ...parts);
  if (focusId) document.getElementById(focusId)?.focus();
}
