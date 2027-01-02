// Date finding and surveys: table, list and chart of the answers.
import { state } from './state.js?v=0.11.7';
import { h, field, announce, uid } from './dom.js?v=0.11.7';
import { get, post, put, del } from './api.js?v=0.11.7';
import { t, errText } from './i18n.js?v=0.11.7';
import { page } from './page.js?v=0.11.7';
import { confirmDialog, savedView, viewSwitch } from './forms.js?v=0.11.7';
import { loginForm } from './login.js?v=0.11.7';
import { listStatus, personName, numberedTitle, numberItems } from './lists.js?v=0.11.7';
import {
  commentsBlock, dateText, isChoiceKind, isValueKind, pointDialog, dateDialog, ansLabel, answersOf, ansOf, SURVEY_KEYS, myAnswers,
  myPromise, theirAnswers,
} from './points.js?v=0.11.7';
import { listActions } from './list-actions.js?v=0.11.7';
import { entryForm, entriesTable } from './entries.js?v=0.11.7';
import { bestBall, topAnswers, answersChart } from './charts.js?v=0.11.7';
import { requiredMark, valueQuestion } from './questions.js?v=0.11.7';

export async function showDates(v, reload, focusId) {
  const list = v.list, id = list.id;
  const survey = v.model === 'survey';
  const ltDef = state.site.list_types.find(x => x.id === list.type);
  const complex = survey && !!ltDef?.item_answers;
  const pagesType = complex && !!ltDef?.pages; // questionnaire: filled in page by page
  const D = (k, vars) => t((survey && SURVEY_KEYS.includes(k) ? 'survey.' : 'dates.') + k, vars);
  const nums = numberItems(v);
  const nameOf = (it) => numberedTitle(nums, it, survey ? it.title : dateText(it));
  const editDialog = (it) => (survey ? pointDialog(list, it, reload, null, complex, pagesType) : dateDialog(list, it, reload));
  const chosen = v.items.find(it => it.chosen);
  const parts = [h('p', { class: 'muted no-print' }, listStatus(list), ' · ', t('list.by', { owner: list.owner }))];
  if (chosen) parts.push(h('p', { class: 'notice chosen', role: 'status' }, t('dates.fixed', { date: dateText(chosen) }), ' ',
    h('a', { href: `/api/v1/lists/${id}/event.ics`, download: 'termin.ics' }, t('dates.ics'))));
  if (list.description) parts.push(h('p', { class: 'description' }, list.description));
  parts.push(...listActions(list));
  if (!state.me) parts.push(h('p', {}, list.allow_guests ? t('list.guest_hint') : t('list.login_hint')), ...loginForm({ list: list.allow_guests ? id : '', next: `/l/${id}` }));
  if (pagesType && v.items.some(it => isChoiceKind(it.kind) || isValueKind(it.kind)) && v.items.some(it => it.may_check)) {
    const answered = v.items.some(it => myAnswers(it).length || it.my_value);
    parts.push(h('p', { class: 'no-print' }, h('a', { class: 'btn primary', href: `#/l/${id}/fill` }, answered ? t('fill.change') : t('fill.start'))));
  }
  if (list.can_manage || v.may_propose) parts.push(h('p', { class: 'no-print' }, h('button', { class: complex ? 'btn' : 'btn primary', onclick: () => editDialog(null) }, complex ? t('q.add') : D('add'))));
  if (v.results_hidden) parts.push(h('p', { class: 'notice' }, t('dates.results_hidden')));
  // full dates are hidden for those without a place (managers see them)
  // page breaks only matter while filling in (and in the edit form), not in the overview
  const items = v.items.filter(it => it.kind !== 'page' && (!it.full || myPromise(v, it) || list.can_manage || it.chosen));
  const hiddenFull = v.items.filter(it => it.kind !== 'page').length - items.length;
  if (hiddenFull) parts.push(h('p', { class: 'notice' }, D(hiddenFull === 1 ? 'full_hidden_1' : 'full_hidden_n', { n: hiddenFull })));
  // view: list, grid or table; the default comes from the list, everyone may switch
  const viewKey = survey ? 'tt-survey-view' : 'tt-dates-view';
  const views = ['list', 'grid', 'table', 'chart'];
  const view = savedView(viewKey, views, views.includes(v.default_view) ? v.default_view : 'list');
  if (items.length) parts.push(viewSwitch(viewKey, views, view, (fid) => showDates(v, reload, fid)));
  // answers the caller may pick for a date (full dates offer no counting answer to newcomers)
  const choices = (it) => answersOf(v, it).filter(a => !(a.counts && it.full && !myPromise(v, it))).map(a => a.id);
  const options = (it) => ['', ...choices(it)]; // '' = no answer
  const answerText = (a, it) => (a ? ansLabel(ansOf(v, a, it)) : t('dates.a_none'));
  const answersText = (list, it) => (list.length ? list.map(a => answerText(a, it)).join(', ') : t('dates.a_none'));
  // with several answers allowed each answer is set or removed on its own (checked)
  const multi = (it) => (complex ? it.kind === 'choices' : v.multiple); // questionnaire: per question
  const save = async (it, a, focus, checked) => {
    const label = nameOf(it);
    const body = multi(it) ? { answer: a, checked: !!checked } : { answer: checked === false ? '' : a };
    const msg = checked === false ? t('dates.unanswered', { date: label, answer: answerText(a, it) }) : t('dates.answered', { date: label, answer: answerText(a, it) });
    try { await put(`/lists/${id}/items/${it.id}/answer`, body); announce(msg); reload(focus); }
    catch (e) { announce(errText(e)); reload(focus); }
  };
  // the ways to answer one date: a toggle button (only one answer), check boxes (several allowed) or radio buttons
  const answerControls = (it, idp, dateLabel) => {
    const mine = myAnswers(it);
    if (answersOf(v, it).length === 1) {
      const a = answersOf(v, it)[0].id, on = mine.includes(a);
      if (!on && !choices(it).length) return null;
      return [h('button', { type: 'button', class: 'btn toggle', id: `${idp}-toggle`, 'aria-pressed': String(on), onclick: (ev) => save(it, a, ev.currentTarget.id, !on) },
        answerText(a, it), dateLabel ? h('span', { class: 'sr-only' }, ` ${dateLabel}`) : null)];
    }
    if (multi(it)) {
      const ids = [...new Set([...choices(it), ...mine])];
      return ids.map(a => {
        const c = h('input', { type: 'checkbox', id: `${idp}-${a}`, value: a, checked: mine.includes(a) });
        c.addEventListener('change', () => save(it, a, c.id, c.checked));
        return h('div', { class: 'field check' }, c, h('label', { for: c.id }, answerText(a, it), dateLabel ? h('span', { class: 'sr-only' }, ` ${dateLabel}`) : null));
      });
    }
    return null;
  };
  const facts = (it) => {
    const f = [v.results_hidden ? null : answersOf(v, it).map(a => `${ansLabel(a)} ${it.counts?.[a.id] || 0}`).join(' · ')];
    if (it.capacity) f.push(it.full ? t('dates.full') : v.results_hidden ? t('dates.places_n', { n: it.capacity }) : t('dates.places_free', { free: it.capacity - it.yes, n: it.capacity }));
    if (it.chosen) f.push(t('dates.chosen'));
    else if (it.best) f.push(t('dates.best'));
    const top = complex && !v.results_hidden ? topAnswers(v, it) : [];
    if (top.length) f.push(t('survey.top', { answer: top.map(a => ansLabel(a)).join(', ') }));
    return f.filter(Boolean).join(' · ');
  };
  // questionnaire: table and chart show the choice questions; free answers are in the list view
  const choiceItems = complex ? items.filter(it => isChoiceKind(it.kind)) : items;
  if ((view === 'chart' || view === 'table') && choiceItems.length < items.length) parts.push(h('p', { class: 'notice' }, t('q.free_in_list')));
  if (!items.length) parts.push(h('p', { class: 'notice' }, D('empty')));
  else if (view === 'chart') parts.push(answersChart(v, choiceItems, nameOf, complex));
  else if (view === 'table') parts.push(datesTable(v, choiceItems, { options, answersText, answerControls, save, facts, nameOf, D }));
  else {
    const manage = (it, label) => list.can_manage ? h('div', { class: 'row-actions' },
      h('button', { class: 'btn small', onclick: () => editDialog(it) }, t('edit'), h('span', { class: 'sr-only' }, ` ${label}`)),
      h('button', { class: 'btn small danger', onclick: () => confirmDialog(D('delete_title'), D('delete_text', { date: label }), t('delete'), async () => { await del(`/lists/${id}/items/${it.id}`); announce(t('items.deleted')); reload(); }) },
        t('delete'), h('span', { class: 'sr-only' }, ` ${label}`))) : null;
    const li = items.map(it => {
      if (complex && (it.kind === 'section')) { // structure of the questionnaire
        const label = it.title || t('q.kind.page');
        return h('li', { class: 'q-section' }, h('h2', {}, it.title),
          it.description ? h('p', { class: 'description' }, it.description) : null, manage(it, label));
      }
      if (complex && isValueKind(it.kind)) return valueQuestion(v, it, { manage, commentsBlock: (lbl) => commentsBlock(list, it, lbl, reload) });
      const label = nameOf(it);
      const stateId = `date-${it.id}-state`;
      const special = it.may_check ? answerControls(it, `date-${it.id}`, '') : null;
      const group = !it.may_check ? (myAnswers(it).length ? h('p', {}, t('dates.your_answer_is', { answer: answersText(myAnswers(it), it) })) : null)
        : answersOf(v, it).length === 1 ? (special ? h('div', { class: 'answers', role: 'group', 'aria-label': t('dates.your_answer'), 'aria-describedby': stateId }, special) : null)
          : h('fieldset', { class: 'inline answers', 'aria-describedby': stateId }, h('legend', {}, t('dates.your_answer')),
            special || options(it).map(a => {
              const r = h('input', { type: 'radio', name: `date-${it.id}`, id: `date-${it.id}-${a || 'none'}`, value: a, checked: it.my_answer === a });
              r.addEventListener('change', () => save(it, a, r.id));
              return field(answerText(a, it), r);
            }));
      return h('li', { class: 'item card' + (it.chosen ? ' done' : '') },
        h('h2', { class: 'h3' }, it.best && !it.chosen ? bestBall() : null, label, complex && it.required ? requiredMark() : null),
        h('p', { id: stateId, class: 'muted' }, facts(it)),
        it.description ? h('p', { class: 'description' }, it.description) : null,
        group,
        it.checkers.length && !v.results_hidden ? h('p', { class: 'muted' }, t('dates.who', { names: it.checkers.map(c => `${personName(c)}: ${answersText(theirAnswers(c), it)}`).join('; ') })) : null,
        list.can_manage ? h('div', { class: 'row-actions' },
          survey ? null : it.chosen ? h('button', { class: 'btn small', onclick: async () => { await post(`/lists/${id}/choose`, { item: 0 }); announce(t('dates.unfixed')); reload(); } }, t('dates.unfix'))
            : h('button', { class: 'btn small', onclick: () => confirmDialog(t('dates.fix_title'), t('dates.fix_text', { date: label }), t('dates.fix'), async () => { await post(`/lists/${id}/choose`, { item: it.id }); announce(t('dates.fixed', { date: label })); reload(); }) },
              t('dates.fix'), h('span', { class: 'sr-only' }, ` ${label}`)),
          h('button', { class: 'btn small', onclick: () => editDialog(it) }, t('edit'), h('span', { class: 'sr-only' }, ` ${label}`)),
          h('button', { class: 'btn small danger', onclick: () => confirmDialog(D('delete_title'), D('delete_text', { date: label }), t('delete'), async () => { await del(`/lists/${id}/items/${it.id}`); announce(t('items.deleted')); reload(); }) },
            t('delete'), h('span', { class: 'sr-only' }, ` ${label}`)))
          : it.own ? h('div', { class: 'row-actions' }, // own proposal (others may propose)
            h('button', { class: 'btn small', onclick: () => editDialog(it) }, t('edit'), h('span', { class: 'sr-only' }, ` ${label}`)),
            h('button', { class: 'btn small danger', onclick: () => confirmDialog(D('delete_title'), D('delete_text', { date: label }), t('delete'), async () => { await del(`/lists/${id}/items/${it.id}`); announce(t('items.deleted')); reload(); }) },
              t('delete'), h('span', { class: 'sr-only' }, ` ${label}`))) : null,
        commentsBlock(list, it, label, reload));
    });
    parts.push(h('ul', { class: view === 'grid' ? 'items grid' : 'items', 'aria-label': D('list') }, li));
  }
  if (!survey && list.columns?.length) parts.push(await extraQuestions(list, () => reload()));
  page(list.title, ...parts);
  if (focusId) document.getElementById(focusId)?.focus();
}

/** Date finding: extra questions (the columns of the list), answered once per person. */
async function extraQuestions(list, reload) {
  const { entries } = await get(`/lists/${list.id}/entries`);
  const mine = entries.find(e => e.mine) || null;
  return h('section', { class: 'extra-questions' }, h('h2', {}, t('xq.title')),
    state.me && list.can_enter ? entryForm(list, mine, reload, { level: 'h3', title: t('xq.yours'), noCancel: true }) : null,
    entriesTable(list, entries, reload, { level: 'h3', heading: t('xq.answers') }));
}

/** Table view: people as rows, dates as columns, the own row to answer, totals below. */
function datesTable(v, items, { options, answersText, answerControls, save, facts, nameOf, D }) {
  const capId = uid('cap');
  const none = () => [h('span', { 'aria-hidden': 'true' }, '–'), h('span', { class: 'sr-only' }, t('dates.a_none'))];
  const people = new Map(); // other people by ref, in the order of their first answer
  for (const it of items) for (const c of it.checkers) {
    if (c.me) continue;
    if (!people.has(c.ref)) people.set(c.ref, { name: personName(c), answers: {} });
    people.get(c.ref).answers[it.id] = theirAnswers(c);
  }
  const head = h('tr', {}, h('th', { scope: 'col' }, t('dates.person')), items.map(it => h('th', { scope: 'col' }, nameOf(it),
    it.chosen ? h('span', { class: 'badge ok' }, ' ', t('dates.chosen')) : it.best ? h('span', { class: 'muted' }, ' ', bestBall(), t('dates.best')) : null)));
  const mine = state.me ? h('tr', { class: 'mine' }, h('th', { scope: 'row' }, t('dates.you')), items.map(it => {
    if (!it.may_check) return h('td', {}, myAnswers(it).length ? answersText(myAnswers(it), it) : none());
    const special = answerControls(it, `date-${it.id}-cell`, nameOf(it));
    if (special || answersOf(v, it).length === 1) return h('td', {}, special || none());
    const sel = h('select', { id: `date-${it.id}-select`, 'aria-label': t('dates.your_answer_for', { date: nameOf(it) }) },
      options(it).map(a => h('option', { value: a, selected: it.my_answer === a }, answersText(a ? [a] : [], it))));
    sel.addEventListener('change', () => save(it, sel.value, sel.id));
    return h('td', {}, sel);
  })) : null;
  const rows = [...people.values()].map(p => h('tr', {}, h('th', { scope: 'row' }, p.name),
    items.map(it => h('td', {}, p.answers[it.id]?.length ? answersText(p.answers[it.id], it) : none()))));
  const foot = h('tr', {}, h('th', { scope: 'row' }, t('dates.total')), items.map(it => h('td', {}, facts(it))));
  return h('div', {}, h('div', { class: 'table-wrap', role: 'region', 'aria-labelledby': capId, tabindex: '0' },
    h('table', { class: 'dates-table' }, h('caption', { id: capId }, D('table_caption')),
      h('thead', {}, head), h('tbody', {}, mine, rows), h('tfoot', {}, foot))),
    h('p', { class: 'help no-print' }, D('table_help')));
}
