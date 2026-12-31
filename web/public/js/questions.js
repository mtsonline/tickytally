// Questions with a free answer: scale, slider, number, date, text.
import { h, field, setFieldError, announce } from './dom.js?v=0.10.0';
import { put } from './api.js?v=0.10.0';
import { t, lang, errText } from './i18n.js?v=0.10.0';
import { personName, shownTitle } from './lists.js?v=0.10.0';

/** Marks a required question: a star for the eye, the word for screen readers. */
export const requiredMark = () => h('span', { class: 'req' }, h('span', { 'aria-hidden': 'true' }, ' *'), h('span', { class: 'sr-only' }, ` (${t('q.required_sr')})`));

/** A free answer for display: dates in the local format, numbers with the local decimal sign. */
function freeText(it, value) {
  if (it.kind === 'date') return new Date(value + 'T12:00:00').toLocaleDateString(lang === 'en' ? 'en-GB' : 'de-AT', { dateStyle: 'long' });
  if (it.kind === 'number' || it.kind === 'scale' || it.kind === 'slider') return Number(value).toLocaleString(lang === 'en' ? 'en-GB' : 'de-AT');
  return value;
}

/** Slider question: a value from min to max in steps. It is saved a moment after the last move;
 *  "Take this value" saves the starting value, "Remove answer" clears it. save(value, input) stores. */
export function sliderControl(it, idp, label, { save, help, required }) {
  const cfg = it.config || {};
  const lo = cfg.min ?? 0, hi = cfg.max ?? 100, st = cfg.step ?? 1;
  const has = () => it.my_value !== '' && it.my_value != null;
  const start = lo + Math.round((hi - lo) / st / 2) * st;
  const input = h('input', { type: 'range', id: `${idp}-in`, min: String(lo), max: String(hi), step: String(st), value: String(has() ? Number(it.my_value) : start) });
  const say = (x) => {
    const n = Number(x);
    return freeText(it, n) + (n === lo && cfg.low ? ` (${cfg.low})` : n === hi && cfg.high ? ` (${cfg.high})` : '');
  };
  const out = h('output', { for: input.id, class: 'slider-value', 'aria-hidden': 'true' });
  const status = h('p', { class: 'muted' });
  let timer = 0;
  const commit = async () => { clearTimeout(timer); await save(input.value, input); show(); };
  const take = h('button', { type: 'button', class: 'btn small', onclick: commit }, t('q.slider_take'), h('span', { class: 'sr-only' }, ` (${label})`));
  const remove = h('button', { type: 'button', class: 'btn small', onclick: async () => {
    clearTimeout(timer); await save('', input);
    if (!has()) { input.value = String(start); take.focus(); }
    show();
  } }, t('q.slider_remove'), h('span', { class: 'sr-only' }, ` (${label})`));
  const show = () => {
    input.setAttribute('aria-valuetext', say(input.value));
    out.textContent = say(input.value);
    status.textContent = has() ? t('q.slider_saved', { value: say(it.my_value) }) : t('q.slider_unset');
    take.hidden = has(); remove.hidden = !has();
  };
  input.addEventListener('input', () => { show(); clearTimeout(timer); timer = setTimeout(commit, 800); });
  show();
  const ends = t('q.scale_ends', { min: freeText(it, lo), low: cfg.low || '–', max: freeText(it, hi), high: cfg.high || '–' });
  return h('div', { class: 'slider' }, field(label, input, { help: [help, ends, t('q.slider_help')].filter(Boolean).join(' '), required }),
    out, status, h('div', { class: 'actions' }, take, remove));
}

/** Average of numbers in the local format, with min to max decimals. */
const avgText = (nums, min, max) => (nums.reduce((a, b) => a + b, 0) / nums.length)
  .toLocaleString(lang === 'en' ? 'en-GB' : 'de-AT', { minimumFractionDigits: min, maximumFractionDigits: max });

/** Questionnaire: a question with a free answer (scale, number, date, text), saved right away. */
export function valueQuestion(v, it, { manage, commentsBlock }) {
  const label = shownTitle(it), idp = `q-${it.id}`;
  const err = h('p', { class: 'error', id: `${idp}-err`, hidden: true }); // scale (a group of radio buttons)
  const showErr = (input, msg) => { if (input) setFieldError(input, msg); else { err.textContent = msg; err.hidden = !msg; } };
  const store = async (value, focusId, input) => {
    showErr(input, '');
    try {
      await put(`/lists/${v.list.id}/items/${it.id}/response`, { value });
      announce(value === '' ? t('q.removed', { q: label }) : t('q.saved', { q: label }));
      it.my_value = value;
    } catch (e) { showErr(input, errText(e)); announce(errText(e)); document.getElementById(focusId)?.focus(); }
  };
  let control = null;
  const cfg = it.config || {};
  if (it.may_check && it.kind === 'slider') {
    control = sliderControl(it, idp, t('dates.your_answer'), { save: (x, input) => store(x, input.id, input) });
  } else if (it.may_check && it.kind === 'scale') {
    const vals = [''];
    for (let x = cfg.min ?? 1; x <= (cfg.max ?? 5); x++) vals.push(String(x));
    control = h('fieldset', { class: 'inline answers scale', 'aria-describedby': `${idp}-err` }, h('legend', {}, t('dates.your_answer')),
      cfg.low || cfg.high ? h('p', { class: 'help' }, t('q.scale_ends', { min: cfg.min ?? 1, low: cfg.low || '–', max: cfg.max ?? 5, high: cfg.high || '–' })) : null,
      vals.map(x => {
        const r = h('input', { type: 'radio', name: idp, id: `${idp}-${x || 'none'}`, value: x, checked: (it.my_value || '') === x });
        r.addEventListener('change', () => store(x, r.id));
        return field(x || t('dates.a_none'), r);
      }));
  } else if (it.may_check) {
    const attrs = { id: `${idp}-in`, autocomplete: 'off' };
    const input = it.kind === 'textarea' ? h('textarea', { ...attrs, maxlength: '5000', rows: '4' }, it.my_value || '')
      : it.kind === 'text' ? h('input', { ...attrs, type: 'text', maxlength: '500', value: it.my_value || '' })
        : it.kind === 'date' ? h('input', { ...attrs, type: 'date', value: it.my_value || '' })
          : h('input', { ...attrs, type: 'number', step: 'any', inputmode: 'decimal', min: cfg.min ?? undefined, max: cfg.max ?? undefined, value: it.my_value || '' });
    input.addEventListener('change', () => {
      // a number field with letters gives an empty value: that must not delete the saved answer
      if (input.validity?.badInput) { showErr(input, t('err.value_number')); announce(t('err.value_number')); return; }
      store(input.value, input.id, input);
    });
    const help = it.kind === 'number' && (cfg.min != null || cfg.max != null) ? t('q.number_range', { min: cfg.min ?? '–', max: cfg.max ?? '–' }) : t('q.saved_help');
    control = field(t('dates.your_answer'), input, { help });
  } else if (it.my_value) control = h('p', {}, t('dates.your_answer_is', { answer: freeText(it, it.my_value) }));
  // the answers of everyone (unless hidden until the end)
  const vals = (it.values || []).map(r => r.value);
  let summary = null, listing = null;
  if (!v.results_hidden && vals.length) {
    const nums = vals.map(Number);
    const count = vals.length === 1 ? t('q.answers_1') : t('q.answers_n', { n: vals.length });
    if (it.kind === 'scale') {
      const counts = [];
      for (let x = cfg.min ?? 1; x <= (cfg.max ?? 5); x++) counts.push(`${x}: ${nums.filter(n => n === x).length}`);
      summary = t('q.scale_summary', { count, avg: avgText(nums, 1, 1), counts: counts.join(' · ') });
    } else if (it.kind === 'number' || it.kind === 'slider') {
      summary = t('q.number_summary', { count, avg: avgText(nums, 0, 2),
        min: freeText(it, Math.min(...nums)), max: freeText(it, Math.max(...nums)) });
    } else summary = count;
    if (it.kind !== 'scale') listing = h('ul', { class: 'q-values' }, it.values.map(r => h('li', {}, r.who.hidden ? null : h('span', { class: 'muted' }, `${personName(r.who)}: `), freeText(it, r.value))));
  }
  return h('li', { class: 'item card q-value' },
    h('h2', { class: 'h3' }, label, it.required ? requiredMark() : null),
    it.description ? h('p', { class: 'description' }, it.description) : null,
    control, it.kind === 'scale' ? err : null,
    summary ? h('p', { class: 'muted' }, summary) : null, listing,
    manage(it, label), commentsBlock(label));
}
