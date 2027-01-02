// Charts of the answers.
import { h } from './dom.js?v=0.11.7';
import { t } from './i18n.js?v=0.11.7';
import { shownTitle } from './lists.js?v=0.11.7';
import { ansLabel, answersOf } from './points.js?v=0.11.7';

/** Green ball for the best option; the text next to it says it (never colour alone). */
export const bestBall = () => h('span', { class: 'ball', 'aria-hidden': 'true' });

/** Complex survey: the answers given most often for a point (all of them on a tie). */
export function topAnswers(v, it) {
  const opts = answersOf(v, it);
  const max = Math.max(0, ...opts.map(a => it.counts?.[a.id] || 0));
  return max ? opts.filter(a => (it.counts?.[a.id] || 0) === max) : [];
}

/** Colour of an answer in the chart: built-in ones fixed, own ones by position. */
function answerColor(a, i) {
  return { yes: 1, maybe: 2, no: 3 }[a.id] || 4 + (i % 4);
}

/** One part of a bar; the width is set through the CSSOM (the content security policy forbids style attributes). */
function segment(cls, n, max, title) {
  const el = h('span', { class: cls, title: title || undefined }, h('span', { class: 'seg-n' }, String(n)));
  el.style.inlineSize = `${(n * 100 / max).toFixed(2)}%`;
  return el;
}

/** Chart view: one stacked bar per date or point; numbers in text for screen readers. */
export function answersChart(v, items, nameOf, complex) {
  if (v.results_hidden) return h('p', { class: 'notice' }, t('chart.hidden'));
  const total = (it) => answersOf(v, it).reduce((n, a) => n + (it.counts?.[a.id] || 0), 0);
  const max = Math.max(1, ...items.map(total));
  const shared = !complex;
  const legend = shared ? h('ul', { class: 'chart-legend', 'aria-hidden': 'true' },
    v.answers.map((a, i) => h('li', {}, h('span', { class: `swatch c${answerColor(a, i)}` }), ansLabel(a)))) : null;
  const rows = items.map(it => {
    const opts = answersOf(v, it), top = complex ? topAnswers(v, it) : [];
    const summary = opts.map(a => `${ansLabel(a)} ${it.counts?.[a.id] || 0}`).join(', ');
    const segs = opts.map((a, i) => {
      const n = it.counts?.[a.id] || 0;
      if (!n) return null;
      return segment(`seg c${answerColor(a, i)}`, n, max, `${ansLabel(a)}: ${n}`);
    });
    return h('li', { class: 'chart-row' },
      h('p', { class: 'chart-label' }, it.best ? bestBall() : null, h('strong', {}, nameOf(it)),
        it.best ? h('span', { class: 'muted' }, ` · ${t('dates.best')}`) : null),
      h('div', { class: 'bar', 'aria-hidden': 'true' }, segs),
      complex ? h('ul', { class: 'chart-legend', 'aria-hidden': 'true' }, opts.map((a, i) => h('li', {},
        h('span', { class: `swatch c${answerColor(a, i)}` }), ansLabel(a), ` ${it.counts?.[a.id] || 0}`, top.includes(a) ? bestBall() : null))) : null,
      h('p', { class: 'sr-only' }, summary, top.length ? `. ${t('survey.top', { answer: top.map(a => ansLabel(a)).join(', ') })}` : ''));
  });
  return h('section', { class: 'chart', 'aria-labelledby': 'chart-title' },
    h('h2', { id: 'chart-title', class: 'h3' }, t('chart.title')), legend, h('ul', { class: 'chart-rows' }, rows),
    h('p', { class: 'help no-print' }, t('chart.help')));
}

/** Poll results as bars (share of the people who voted). */
export function pollChart(v) {
  if (v.results_hidden) return h('p', { class: 'notice' }, t('chart.hidden'));
  const max = Math.max(1, ...v.items.map(it => it.yes));
  const rows = v.items.map(it => {
    const text = pollResult(v, it);
    return h('li', { class: 'chart-row' },
      h('p', { class: 'chart-label' }, it.best ? bestBall() : null, h('strong', {}, shownTitle(it)), ` · ${text}`,
        it.best ? h('span', { class: 'muted' }, ` · ${t('poll.best')}`) : null),
      h('div', { class: 'bar', 'aria-hidden': 'true' }, it.yes ? segment('seg c4', it.yes, max, '') : null));
  });
  return h('section', { class: 'chart', 'aria-labelledby': 'chart-title' },
    h('h2', { id: 'chart-title', class: 'h3' }, t('chart.title')), h('ul', { class: 'chart-rows' }, rows),
    h('p', { class: 'help no-print' }, t('chart.help_poll')));
}

/** Result of one answer: votes with share, Borda points of a ranking or the sum of points. */
export function pollResult(v, it) {
  if (v.method === 'rank' || v.method === 'points') {
    const key = v.method === 'rank' ? 'poll.rank_score' : 'poll.points_sum';
    return it.marks === 1 ? t(key + '_one', { n: it.yes }) : t(key, { n: it.yes, people: it.marks });
  }
  const pct = v.voters ? Math.round(it.yes * 100 / v.voters) : 0;
  return it.yes === 1 ? t('poll.votes_one', { pct }) : t('poll.votes', { n: it.yes, pct });
}
