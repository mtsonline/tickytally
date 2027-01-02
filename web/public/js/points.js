// Points of a list (tasks, dates, questions, options): answer options, texts and the dialogs to add and change them.
import { state } from './state.js?v=0.11.7';
import { h, field, setFieldError, announce } from './dom.js?v=0.11.7';
import { post, put, del, ApiError } from './api.js?v=0.11.7';
import { t, fmtDate, fmtDay, toDayInput, fromDayInput } from './i18n.js?v=0.11.7';
import { formError, errBox } from './page.js?v=0.11.7';
import { formDialog, confirmDialog, suggest, optionList, toLocalInput, fromLocalInput } from './forms.js?v=0.11.7';
import { personName } from './lists.js?v=0.11.7';

/** The main button of a point dialog: in the list form nothing is saved yet, so it says "Add" or "Apply". */
const stagedLabel = (onSave, it) => (onSave ? t(it ? 'dialog.apply' : 'dialog.add') : t('save'));

/**
 * Dialog for a point of a list; read gives what was entered. With onSave the list itself is not saved yet:
 * it takes the point instead of the server.
 */
const stagedDialog = (title, body, read, { list, it, reload, onSave }) => formDialog(title, body, async () => {
  const point = read();
  if (onSave) return point;
  if (it) await put(`/lists/${list.id}/items/${it.id}`, point); else await post(`/lists/${list.id}/items`, point);
  return point;
}, { label: stagedLabel(onSave, it), said: onSave ? null : t('saved'), then: onSave || reload });

/** Dialog for a checklist point; onSave (new list, not saved yet) takes the point instead of the server. */
export function itemDialog(list, it, reload, onSave) {
  const mayAssign = !list || list.can_manage; // only managers assign people
  const title = h('input', { type: 'text', maxlength: '200', value: it?.title || '' });
  const desc = h('textarea', { maxlength: '2000', rows: '3' }, it?.description || '');
  const due = h('input', { type: 'datetime-local', value: toLocalInput(it?.due_at) });
  const who = h('textarea', { rows: '2', autocomplete: 'off', spellcheck: false }, (it?.assignees || []).map(a => a.email).filter(Boolean).join('\n'));
  // a search field adds a suggested person as a new line
  const whoAdd = mayAssign && state.canSuggest ? suggest(h('input', { type: 'email', autocomplete: 'off', spellcheck: false }), { onPick: (p) => {
    if (!who.value.split(/[\s,;]+/).includes(p.email)) who.value = `${who.value.replace(/\s+$/, '')}${who.value.trim() ? '\n' : ''}${p.email}`;
    whoAdd.value = '';
    announce(t('suggest.added', { who: p.email }));
  } }) : null;
  stagedDialog(it ? t('items.edit_title', { title: it.title }) : t('items.add'), [
    field(t('items.title'), title, { required: true }), field(t('items.description'), desc),
    field(t('items.due'), due), mayAssign ? field(t('items.assignees'), who, { help: t('items.assignees_help') }) : null,
    whoAdd ? field(t('suggest.add_person'), whoAdd, { help: t('suggest.add_help') }) : null], () => {
    const body = { title: title.value.trim(), description: desc.value.trim(), due_at: fromLocalInput(due.value),
      assignees: mayAssign ? who.value.split(/[\s,;]+/).map(x => x.trim()).filter(Boolean) : [] };
    if (onSave && !body.title) throw new ApiError(400, 'bad_request', 'err.item_title');
    return body;
  }, { list, it, reload, onSave });
  title.focus();
}

export function commentsBlock(list, it, name, reload) {
  const id = list.id;
  const body = h('textarea', { rows: '2', maxlength: '2000' });
  const cErr = errBox();
  return h('details', { class: 'comments no-print' }, h('summary', {}, t('items.comments', { n: it.comments.length })),
    it.comments.length ? h('ul', {}, it.comments.map(c => h('li', {}, h('p', {}, h('strong', {}, personName(c.author)), ' · ', h('span', { class: 'muted' }, fmtDate(c.created_at))), h('p', { class: 'comment-body' }, c.body),
      c.can_delete ? h('button', { class: 'btn small danger', onclick: () => confirmDialog(t('items.comment_delete_title'), t('items.comment_delete_text'), t('delete'), async () => { await del(`/lists/${id}/comments/${c.id}`); announce(t('items.comment_deleted')); reload(); }) },
        t('delete'), h('span', { class: 'sr-only' }, ` ${t('items.comment_of', { name: personName(c.author) })}`)) : null))) : null,
    state.me && (list.can_enter || list.can_manage) && !list.settings?.anonymous && !list.settings?.secret ? [field(t('items.comment_new', { title: name }), body), cErr,
      h('button', { class: 'btn small', onclick: async () => {
        try { await post(`/lists/${id}/items/${it.id}/comments`, { body: body.value }); announce(t('items.comment_added')); reload(); } catch (e) { formError(cErr, e); }
      } }, t('items.comment_send'))] : null);
}

export const dateText = (it) => {
  const f = it.all_day ? fmtDay : fmtDate; // whole days: without time and time zone
  return (it.ends_at ? t('dates.range', { from: f(it.starts_at), to: f(it.ends_at) }) : f(it.starts_at)) + (it.title ? ` – ${it.title}` : '');
};

/** Editor for answer options; collect() gives them for the API. */
export function answersEditor(initial, level, help) {
  const toItem = (a) => ({ id: a.id, counts: !!a.counts, label: a.label || '', builtin: a.label === '' && a.id ? t('dates.a_' + a.id) : null });
  const ed = optionList({
    title: t('answers.title'), level, help, keys: 'answers', min: 1, max: 6,
    items: (initial?.length ? initial : DEFAULT_ANSWERS).map(toItem),
    nameOf: (a) => a.label || a.builtin || '',
    text: (a) => (a.label || a.builtin) + (a.counts ? ` (${t('answers.counts_short')})` : ''),
    form: (a) => {
      const label = h('input', { type: 'text', maxlength: '40', value: a ? a.label || a.builtin || '' : '' });
      const counts = h('input', { type: 'checkbox', checked: !!a?.counts });
      return { nodes: [field(t('answers.label'), label, { required: true }), field(t('answers.counts'), counts, { help: t('answers.counts_help') })],
        read: (others) => {
          const name = label.value.trim();
          const twice = others.some(o => (o.label || o.builtin || '').toLowerCase() === name.toLowerCase());
          setFieldError(label, !name ? t('answers.empty') : twice ? t('answers.twice') : '');
          if (!name || twice) { label.focus(); return null; }
          const builtin = a?.builtin ?? null;
          return { id: a?.id, counts: counts.checked, builtin, label: builtin !== null && name === builtin ? '' : name };
        } };
    },
  });
  const collect = () => ed.items.map(a => ({ id: a.id, counts: a.counts, label: a.label }));
  return { box: ed.box, collect };
}

/** Add or change a point of a survey; complex surveys also set the point's answer options. */
const QUESTION_KINDS = ['choice', 'choices', 'yesno', 'scale', 'slider', 'number', 'date', 'text', 'textarea', 'section', 'page'];

export const isChoiceKind = (k) => !k || k === 'choice' || k === 'choices' || k === 'yesno';
export const isValueKind = (k) => ['scale', 'slider', 'number', 'date', 'text', 'textarea'].includes(k);

export function pointDialog(list, it, reload, onSave, complex, pages) {
  const title = h('input', { type: 'text', maxlength: '200', value: it?.title || '' });
  const desc = h('textarea', { maxlength: '2000', rows: '2' }, it?.description || '');
  const cap = h('input', { type: 'number', min: '0', max: '10000', step: '1', inputmode: 'numeric', value: it?.capacity || '' });
  const ed = complex ? answersEditor(it && isChoiceKind(it.kind) && it.kind !== 'yesno' ? it.answers : null, 'h3', t('survey.answers_help')) : null;
  // questionnaire: kind of question, required, limits of scale, slider and number; page breaks only with pages
  const kinds = QUESTION_KINDS.filter(k => k !== 'page' || pages || it?.kind === 'page');
  const kind = h('select', {}, kinds.map(k => h('option', { value: k, selected: (it?.kind || 'choice') === k }, t('q.kind.' + k))));
  const required = h('input', { type: 'checkbox', checked: !!it?.required });
  const cfg = it?.config || {};
  const sMin = h('select', {}, ['0', '1'].map(x => h('option', { value: x, selected: String(cfg.min ?? 1) === x }, x)));
  const sMax = h('input', { type: 'number', min: '2', max: '10', step: '1', inputmode: 'numeric', value: String(it?.kind === 'scale' ? cfg.max ?? 5 : 5) });
  const sLow = h('input', { type: 'text', maxlength: '50', value: it?.kind === 'scale' ? cfg.low || '' : '' });
  const sHigh = h('input', { type: 'text', maxlength: '50', value: it?.kind === 'scale' ? cfg.high || '' : '' });
  const isSlider = it?.kind === 'slider';
  const rMin = h('input', { type: 'number', step: 'any', inputmode: 'decimal', value: String(isSlider ? cfg.min ?? 0 : 0) });
  const rMax = h('input', { type: 'number', step: 'any', inputmode: 'decimal', value: String(isSlider ? cfg.max ?? 100 : 100) });
  const rStep = h('input', { type: 'number', step: 'any', min: '0', inputmode: 'decimal', value: String(isSlider ? cfg.step ?? 1 : 1) });
  const rLow = h('input', { type: 'text', maxlength: '50', value: isSlider ? cfg.low || '' : '' });
  const rHigh = h('input', { type: 'text', maxlength: '50', value: isSlider ? cfg.high || '' : '' });
  const nMin = h('input', { type: 'number', step: 'any', inputmode: 'decimal', value: it?.kind === 'number' ? cfg.min ?? '' : '' });
  const nMax = h('input', { type: 'number', step: 'any', inputmode: 'decimal', value: it?.kind === 'number' ? cfg.max ?? '' : '' });
  const titleField = field(t('survey.point'), title, { required: true });
  const descField = field(t('items.description'), desc);
  const capField = field(t('dates.capacity'), cap, { help: t('survey.capacity_help') });
  const reqField = field(t('q.required'), required, { help: t('q.required_help') });
  const pageNote = h('p', { class: 'help' }, t('q.page_help'));
  const scaleBox = h('fieldset', {}, h('legend', {}, t('q.scale_legend')), h('div', { class: 'inline-fields' }, field(t('q.scale_min'), sMin), field(t('q.scale_max'), sMax)),
    field(t('q.scale_low'), sLow, { help: t('q.scale_low_help') }), field(t('q.scale_high'), sHigh));
  const sliderBox = h('fieldset', {}, h('legend', {}, t('q.slider_legend')),
    h('div', { class: 'inline-fields' }, field(t('q.slider_min'), rMin), field(t('q.slider_max'), rMax), field(t('q.slider_step'), rStep)),
    field(t('q.slider_low'), rLow, { help: t('q.scale_low_help') }), field(t('q.slider_high'), rHigh));
  const numberBox = h('fieldset', {}, h('legend', {}, t('q.number_legend')), h('div', { class: 'inline-fields' }, field(t('q.number_min'), nMin), field(t('q.number_max'), nMax)));
  const sync = () => {
    const k = kind.value;
    const brk = k === 'page'; // a page break has nothing to fill in: the next question brings title and text
    titleField.querySelector('label').firstChild.textContent = t(k === 'section' ? 'q.heading' : complex ? 'q.question' : 'survey.point');
    titleField.hidden = descField.hidden = brk;
    title.required = !brk;
    pageNote.hidden = !brk;
    if (ed) ed.box.hidden = !(isChoiceKind(k) && k !== 'yesno');
    capField.hidden = !isChoiceKind(k);
    reqField.hidden = k === 'section' || brk;
    scaleBox.hidden = k !== 'scale';
    sliderBox.hidden = k !== 'slider';
    numberBox.hidden = k !== 'number';
  };
  kind.addEventListener('change', sync);
  stagedDialog(it ? (it.kind === 'page' ? t('q.page_edit') : t('survey.edit_title', { title: it.title })) : complex ? t('q.add') : t('survey.add'), [
    complex ? field(t('q.kind'), kind, { help: t(pages ? 'q.kind_help' : 'q.kind_help_nopages') }) : null, pageNote,
    titleField, descField,
    complex ? reqField : null, capField, ed?.box, complex ? scaleBox : null, complex ? sliderBox : null, complex ? numberBox : null], () => {
    const k = complex ? kind.value : 'choice';
    const brk = k === 'page';
    const body = { title: brk ? '' : title.value.trim(), description: brk ? '' : desc.value.trim(), capacity: isChoiceKind(k) && cap.value !== '' ? Number(cap.value) : 0 };
    if (complex) {
      body.kind = k;
      body.required = required.checked && !['section', 'page'].includes(k);
      if (k === 'scale') body.config = { min: Number(sMin.value), max: Number(sMax.value), low: sLow.value.trim(), high: sHigh.value.trim() };
      if (k === 'slider') body.config = { min: Number(rMin.value), max: Number(rMax.value), step: Number(rStep.value), low: rLow.value.trim(), high: rHigh.value.trim() };
      if (k === 'number') body.config = { min: nMin.value === '' ? undefined : Number(nMin.value), max: nMax.value === '' ? undefined : Number(nMax.value) };
    }
    if (ed && isChoiceKind(k) && k !== 'yesno') body.answers = ed.collect();
    if (!body.title && !brk) throw new ApiError(400, 'bad_request', 'err.item_title');
    if (!Number.isInteger(body.capacity) || body.capacity < 0 || body.capacity > 10000) throw new ApiError(400, 'bad_request', 'err.capacity');
    if (k === 'slider') {
      const { min, max, step } = body.config, n = (max - min) / step;
      if ([min, max, step].some(x => !Number.isFinite(x)) || max <= min || step <= 0 || n > 10000 || Math.abs(n - Math.round(n)) > 1e-9) throw new ApiError(400, 'bad_request', 'err.question_slider');
    }
    return body;
  }, { list, it, reload, onSave });
  sync();
  (complex ? kind : title).focus();
}

export function dateDialog(list, it, reload, onSave) {
  // whole days (without time) or a time of day; a new date starts like the last one
  const allDay = h('input', { type: 'checkbox', checked: it ? !!it.all_day : !!state.lastAllDay });
  const start = h('input', { type: 'datetime-local' });
  const end = h('input', { type: 'datetime-local' });
  const title = h('input', { type: 'text', maxlength: '200', value: it?.title || '' });
  const desc = h('textarea', { maxlength: '2000', rows: '2' }, it?.description || '');
  const cap = h('input', { type: 'number', min: '0', max: '10000', step: '1', inputmode: 'numeric', value: it ? (it.capacity || '') : (state.lastCapacity || '') });
  const startField = field(t('dates.start'), start, { required: true });
  const endField = field(t('dates.end'), end, { help: t('dates.end_help') });
  const setLabel = (f, text) => { f.querySelector('label').firstChild.textContent = text; };
  const setHelp = (f, text) => { const p = f.querySelector('.help'); if (p) p.textContent = text; };
  let days = allDay.checked;
  if (days) { start.type = end.type = 'date'; start.value = toDayInput(it?.starts_at); end.value = toDayInput(it?.ends_at); }
  else { start.value = toLocalInput(it?.starts_at); end.value = toLocalInput(it?.ends_at); }
  const sync = () => {
    if (allDay.checked !== days) { // keep the day when switching
      days = allDay.checked;
      for (const el of [start, end]) {
        const v = el.value;
        el.type = days ? 'date' : 'datetime-local';
        el.value = !v ? '' : days ? v.slice(0, 10) : `${v}T${el === start ? '09:00' : '10:00'}`;
      }
    }
    setLabel(startField, t(days ? 'dates.day' : 'dates.start'));
    setLabel(endField, t(days ? 'dates.last_day' : 'dates.end'));
    setHelp(endField, t(days ? 'dates.last_day_help' : 'dates.end_help'));
  };
  allDay.addEventListener('change', sync);
  stagedDialog(it ? t('dates.edit_title') : t('dates.add'), [
    field(t('dates.all_day'), allDay, { help: t('dates.all_day_help') }), startField, endField,
    field(t('dates.note'), title, { help: t('dates.note_help') }), field(t('dates.capacity'), cap, { help: t('dates.capacity_help') }),
    field(t('items.description'), desc)], () => {
    const from = days ? fromDayInput : fromLocalInput;
    const body = { title: title.value.trim(), description: desc.value.trim(), all_day: days, starts_at: from(start.value), ends_at: from(end.value),
      capacity: cap.value === '' ? 0 : Number(cap.value) };
    if (days && body.ends_at === body.starts_at) body.ends_at = null; // one day
    if (!Number.isInteger(body.capacity) || body.capacity < 0 || body.capacity > 10000) throw new ApiError(400, 'bad_request', 'err.capacity');
    state.lastCapacity = body.capacity || ''; // the next date gets the same number of places
    state.lastAllDay = days;
    if (onSave && (!body.starts_at || (body.ends_at && new Date(body.ends_at) <= new Date(body.starts_at)))) throw new ApiError(400, 'bad_request', 'err.date_times');
    return body;
  }, { list, it, reload, onSave });
  sync();
  start.focus();
}

// date finding: answer options (own labels or the built-in yes, maybe, no)
const DEFAULT_ANSWERS = [{ id: 'yes', label: '', counts: true }, { id: 'maybe', label: '', counts: false }, { id: 'no', label: '', counts: false }];

export const ansLabel = (a) => (a ? a.label || t('dates.a_' + a.id) : '');
export const answersOf = (v, it) => (it?.answers?.length ? it.answers : v.answers); // complex surveys: own answers per point
export const ansOf = (v, id, it) => answersOf(v, it).find(a => a.id === id);

// texts that differ between date finding and surveys
export const SURVEY_KEYS = ['add', 'delete_text', 'delete_title', 'empty', 'full_hidden_1', 'full_hidden_n', 'list', 'table_caption', 'table_help'];

export const myAnswers = (it) => it.my_answers || (it.my_answer ? [it.my_answer] : []);
export const myPromise = (v, it) => myAnswers(it).some(a => ansOf(v, a, it)?.counts);
export const theirAnswers = (c) => c.answers || (c.answer ? [c.answer] : []);

/** Add or change an answer option of a poll; onSave (new poll, not saved yet) takes it instead of the server. */
export function pollDialog(list, it, reload, onSave) {
  const title = h('input', { type: 'text', maxlength: '200', value: it?.title || '' });
  const desc = h('textarea', { maxlength: '2000', rows: '2' }, it?.description || '');
  stagedDialog(it ? t('poll.edit_title', { title: it.title }) : t('poll.add'), [
    field(t('poll.answer'), title, { required: true }), field(t('items.description'), desc)], () => {
    const body = { title: title.value.trim(), description: desc.value.trim() };
    if (onSave && !body.title) throw new ApiError(400, 'bad_request', 'err.item_title');
    return body;
  }, { list, it, reload, onSave });
  title.focus();
}
