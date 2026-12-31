// Questionnaire: answering page by page.
import { state } from './state.js?v=0.11.6';
import { h, field, setFieldError, announce } from './dom.js?v=0.11.6';
import { get, put } from './api.js?v=0.11.6';
import { t, errText } from './i18n.js?v=0.11.6';
import { page } from './page.js?v=0.11.6';
import { numberItems, shownTitle } from './lists.js?v=0.11.6';
import { isChoiceKind, isValueKind, ansLabel, answersOf, myAnswers } from './points.js?v=0.11.6';
import { requiredMark, sliderControl } from './questions.js?v=0.11.6';

/** The pages of a questionnaire: "New page" starts a page; with one_per_page every question is a page
 *  (a section goes with the question after it). */
function questionPages(v) {
  const per = !!v.list.settings.one_per_page;
  const pages = [];
  let cur = { title: '', items: [] }, intro = [];
  const close = () => { if (cur.items.length) pages.push(cur); cur = { title: '', items: [] }; };
  for (const it of v.items) {
    if (it.kind === 'page') { close(); cur.title = it.title; continue; }
    if (it.kind === 'section') { if (per) intro.push(it); else cur.items.push(it); continue; }
    if (per) { close(); cur.items.push(...intro, it); intro = []; close(); } else cur.items.push(it);
  }
  cur.items.push(...intro);
  close();
  return pages.filter(pg => pg.items.some(it => it.kind !== 'section'));
}

const answeredQ = (it) => (isValueKind(it.kind) ? !!it.my_value : myAnswers(it).length > 0);

export async function fillView(id, n) {
  const v = await get(`/lists/${id}/items`);
  const list = v.list;
  if (v.model !== 'survey' || !state.site.list_types.find(x => x.id === list.type)?.pages) return page(t('notfound.title'), h('p', {}, t('notfound.text')));
  numberItems(v);
  const pages = questionPages(v);
  if (!pages.length || !v.items.some(it => it.may_check)) return page(list.title, h('p', { class: 'notice' }, t('fill.nothing')), h('p', {}, h('a', { href: `#/l/${id}` }, t('fill.back_to_list'))));
  n = Math.min(Math.max(1, n), pages.length);
  const pg = pages[n - 1];
  const questions = pg.items.filter(it => it.kind !== 'section');
  const pending = new Set();
  const failed = new Set(); // questions whose last save failed: the page does not go on until fixed
  let pointerAt = 0; // last tap or click: only then the page may go on by itself
  const auto = list.settings.auto_advance !== false && questions.length === 1 && ['choice', 'yesno', 'scale'].includes(questions[0].kind) && n < pages.length;
  const go = (to) => { location.hash = to; };
  const track = (promise) => { pending.add(promise); promise.finally(() => pending.delete(promise)); return promise; };
  const errFor = (it) => document.getElementById(`fq-${it.id}-err`);
  const showErr = (it, msg) => { const e = errFor(it); if (e) { e.textContent = msg; e.hidden = !msg; } };
  const answered = async (it, ev) => {
    showErr(it, '');
    if (auto && ev && Date.now() - pointerAt < 1500 && answeredQ(it)) {
      await Promise.allSettled([...pending]);
      announce(t('fill.auto_next', { n: n + 1, total: pages.length }));
      go(`#/l/${id}/fill/${n + 1}`);
    }
  };
  const saveChoice = (it, a, checked, ev) => track((async () => {
    const multi = it.kind === 'choices';
    const before = myAnswers(it);
    it.my_answers = multi ? (checked ? [...new Set([...before, a])] : before.filter(x => x !== a)) : (a ? [a] : []);
    try {
      await put(`/lists/${id}/items/${it.id}/answer`, multi ? { answer: a, checked } : { answer: a });
      announce(t('q.saved', { q: it.title }));
      failed.delete(it);
      return true;
    } catch (e) {
      it.my_answers = before;
      for (const inp of document.querySelectorAll(`[name="fq-${it.id}"]`)) inp.checked = before.includes(inp.value); // show what is saved
      failed.add(it); showErr(it, errText(e)); announce(errText(e)); return false;
    }
  })()).then(ok => ok && answered(it, ev)); // after the save left the pending set
  const saveValue = (it, value, input, ev) => track((async () => {
    const before = it.my_value || '';
    it.my_value = value;
    try {
      await put(`/lists/${id}/items/${it.id}/response`, { value });
      announce(value === '' ? t('q.removed', { q: it.title }) : t('q.saved', { q: it.title }));
      // a save error goes away now; "please answer" stays until the next check, so nothing jumps under the pointer
      if (failed.delete(it) && input) setFieldError(input, '');
      return true;
    } catch (e) {
      it.my_value = before;
      failed.add(it);
      if (input) setFieldError(input, errText(e)); else showErr(it, errText(e));
      announce(errText(e)); return false;
    }
  })()).then(ok => ok && answered(it, ev));
  const block = (it) => {
    if (it.kind === 'section') return h('section', { class: 'q-intro' }, h('h2', {}, it.title), it.description ? h('p', { class: 'description' }, it.description) : null);
    const idp = `fq-${it.id}`;
    const err = h('p', { class: 'error', id: `${idp}-err`, hidden: true });
    const desc = it.description ? h('p', { class: 'help', id: `${idp}-desc` }, it.description) : null;
    const described = [desc ? `${idp}-desc` : null, `${idp}-err`].filter(Boolean).join(' ');
    const legend = h('legend', {}, shownTitle(it), it.required ? requiredMark() : null);
    const cfg = it.config || {};
    if (!it.may_check) return h('div', { class: 'card q-fill' }, h('h2', { class: 'h3' }, shownTitle(it)), h('p', {}, answeredQ(it) ? t('fill.closed_answered') : t('fill.closed')));
    if (it.kind === 'slider') return h('div', { class: 'card q-fill' }, sliderControl(it, idp, shownTitle(it), { save: (x, input) => saveValue(it, x, input, null), help: it.description, required: it.required }));
    if (isChoiceKind(it.kind) || it.kind === 'scale') {
      const multi = it.kind === 'choices';
      let opts;
      if (it.kind === 'scale') { opts = []; for (let x = cfg.min ?? 1; x <= (cfg.max ?? 5); x++) opts.push({ id: String(x), text: String(x) }); }
      else opts = answersOf(v, it).map(a => ({ id: a.id, text: ansLabel(a) }));
      const mine = it.kind === 'scale' ? [it.my_value || ''] : myAnswers(it);
      const inputs = opts.map(o => {
        const inp = h('input', { type: multi ? 'checkbox' : 'radio', name: idp, id: `${idp}-${o.id}`, value: o.id, checked: mine.includes(o.id) });
        inp.addEventListener('change', (ev) => {
          if (it.kind === 'scale') saveValue(it, o.id, null, ev); else saveChoice(it, o.id, multi ? inp.checked : true, ev);
        });
        return field(o.text, inp);
      });
      return h('fieldset', { class: 'card q-fill answers' + (it.kind === 'scale' ? ' scale' : ''), 'aria-describedby': described },
        legend, desc, it.kind === 'scale' && (cfg.low || cfg.high) ? h('p', { class: 'help' }, t('q.scale_ends', { min: cfg.min ?? 1, low: cfg.low || '–', max: cfg.max ?? 5, high: cfg.high || '–' })) : null,
        multi ? h('p', { class: 'help' }, t('fill.several')) : null, inputs, err);
    }
    const attrs = { id: `${idp}-in`, autocomplete: 'off', required: it.required || undefined };
    const input = it.kind === 'textarea' ? h('textarea', { ...attrs, maxlength: '5000', rows: '5' }, it.my_value || '')
      : it.kind === 'text' ? h('input', { ...attrs, type: 'text', maxlength: '500', value: it.my_value || '' })
        : it.kind === 'date' ? h('input', { ...attrs, type: 'date', value: it.my_value || '' })
          : h('input', { ...attrs, type: 'number', step: 'any', inputmode: 'decimal', min: cfg.min ?? undefined, max: cfg.max ?? undefined, value: it.my_value || '' });
    input.addEventListener('change', () => {
      if (input.validity?.badInput) { failed.add(it); setFieldError(input, t('err.value_number')); return; }
      saveValue(it, input.value, input, null);
    });
    const help = [it.description, it.kind === 'number' && (cfg.min != null || cfg.max != null) ? t('q.number_range', { min: cfg.min ?? '–', max: cfg.max ?? '–' }) : null].filter(Boolean).join(' ');
    return h('div', { class: 'card q-fill' }, field(shownTitle(it), input, { help: help || undefined, required: it.required }));
  };
  const summary = h('div', { class: 'error-summary', role: 'alert', tabindex: '-1', hidden: true });
  const check = async () => {
    // text fields save when they lose the focus: wait for that, then for every save
    document.activeElement?.blur?.();
    await new Promise(r => setTimeout(r));
    await Promise.allSettled([...pending]);
    const missing = questions.filter(it => it.required && it.may_check && !answeredQ(it) && !failed.has(it));
    for (const it of questions) {
      const inp = document.getElementById(`fq-${it.id}-in`);
      const msg = missing.includes(it) ? t('fill.required_missing') : '';
      if (failed.has(it)) continue; // its own error stays
      if (inp) setFieldError(inp, msg); else if (msg) showErr(it, msg);
    }
    const open = questions.filter(it => missing.includes(it) || failed.has(it));
    if (!open.length) { summary.hidden = true; return true; }
    summary.replaceChildren(h('h2', {}, t('fill.missing_title')), h('ul', {}, open.map(it => h('li', {},
      h('a', { href: '#', onclick: (ev) => { ev.preventDefault(); (document.getElementById(`fq-${it.id}-in`) || document.querySelector(`[name="fq-${it.id}"]`))?.focus(); } }, shownTitle(it))))));
    summary.hidden = false;
    summary.focus();
    return false;
  };
  const nav = h('div', { class: 'actions fill-nav' },
    n > 1 ? h('button', { type: 'button', class: 'btn', onclick: async () => { await Promise.allSettled([...pending]); go(`#/l/${id}/fill/${n - 1}`); } }, t('fill.back')) : null,
    h('button', { type: 'button', class: 'btn primary', onclick: async () => {
      if (!(await check())) return;
      go(n < pages.length ? `#/l/${id}/fill/${n + 1}` : `#/l/${id}/done`);
    } }, n < pages.length ? t('fill.next') : t('fill.done')));
  const bar = h('progress', { max: String(pages.length), value: String(n), 'aria-hidden': 'true' });
  const content = h('div', { class: 'q-page-body' }, pg.items.map(block));
  content.addEventListener('pointerdown', () => { pointerAt = Date.now(); });
  content.addEventListener('keydown', () => { pointerAt = 0; }); // keyboard: never go on by itself (WCAG 3.2.2)
  page(list.title,
    h('p', { class: 'fill-step' }, t('fill.step', { n, total: pages.length })), bar,
    auto ? h('p', { class: 'help' }, t('fill.auto_hint')) : null,
    summary,
    pg.title ? h('h2', {}, pg.title) : null,
    content, nav,
    h('p', { class: 'no-print' }, h('a', { href: `#/l/${id}` }, t('fill.back_to_list'))));
  announce(t('fill.step', { n, total: pages.length }));
}

export async function doneView(id) {
  const { list } = await get(`/lists/${id}/items`);
  const text = (list.settings.thanks || '').trim() || t('fill.thanks_default');
  page(t('fill.thanks_title'), h('p', { class: 'thanks' }, text),
    h('div', { class: 'actions' }, h('a', { class: 'btn primary', href: `#/l/${id}` }, t('fill.see_answers')), h('a', { class: 'btn', href: '#/' }, t('nav.overview'))));
}
