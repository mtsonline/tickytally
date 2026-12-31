// Guide and "About".
import { APP_VERSION, state } from './state.js?v=0.11.1';
import { h } from './dom.js?v=0.11.1';
import { t } from './i18n.js?v=0.11.1';
import { page } from './page.js?v=0.11.1';
import { standalone } from './chrome.js?v=0.11.1';

/**
 * Guide text as blocks: a line "### …" is a sub-heading (h3), lines "- …" in a row form a list,
 * every other line is a paragraph. The text comes from the translation files only.
 */
function helpBlocks(text) {
  const out = [];
  let list = null;
  for (const line of text.split('\n')) {
    if (line.startsWith('- ')) {
      if (!list) out.push(list = h('ul', {}));
      list.append(h('li', {}, line.slice(2)));
      continue;
    }
    list = null;
    out.push(line.startsWith('### ') ? h('h3', {}, line.slice(4)) : h('p', {}, line));
  }
  return out;
}

export function helpView() {
  const n = Number(t('help.count'));
  const secs = Array.from({ length: n }, (_, i) => String(i + 1).padStart(2, '0'));
  // accordion: each heading opens its text right below it; opening one closes the others
  const store = 'tt-help-open';
  const parts = secs.map(k => {
    const panel = h('div', { id: `help-text-${k}`, class: 'fold-body', hidden: true }, ...helpBlocks(t(`help.s${k}.text`)));
    const btn = h('button', { type: 'button', class: 'fold', 'aria-expanded': 'false', 'aria-controls': panel.id }, t(`help.s${k}.title`));
    return { k, panel, btn, el: h('section', { class: 'card' }, h('h2', { id: `help-${k}` }, btn), panel) };
  });
  const show = (key) => {
    for (const x of parts) {
      x.btn.setAttribute('aria-expanded', String(x.k === key));
      x.panel.hidden = x.k !== key;
    }
    sessionStorage.setItem(store, key || '');
  };
  for (const x of parts) {
    x.btn.addEventListener('click', () => {
      const open = x.btn.getAttribute('aria-expanded') === 'true';
      show(open ? '' : x.k);
      // a section above may have closed: keep the heading in view
      if (!open) x.el.scrollIntoView({ block: 'nearest' });
    });
  }
  page(t('help.title'), h('p', { class: 'help' }, t('help.intro')), ...parts.map(x => x.el));
  show(sessionStorage.getItem(store) || '');
}

/** Short facts about the app: versions, licence, source. */
export function aboutView() {
  // X.Y.Z+commit from the image; older images only had the commit
  const sv = state.site.version || '';
  const server = (sv.includes('.') ? sv : sv.slice(0, 7)) || t('about.unknown');
  page(t('about.title'), h('p', {}, t('about.text')),
    h('dl', { class: 'about' },
      h('dt', {}, t('about.version')), h('dd', {}, APP_VERSION),
      h('dt', {}, t('about.server')), h('dd', {}, server),
      h('dt', {}, t('about.mode')), h('dd', {}, t(standalone() ? 'about.mode_app' : 'about.mode_browser')),
      h('dt', {}, t('about.license')), h('dd', {}, 'Apache-2.0'),
      h('dt', {}, t('about.source')), h('dd', {}, h('a', { href: 'https://github.com/mtsonline/tickytally' }, 'github.com/mtsonline/tickytally'))),
    h('p', {}, t('about.a11y')),
    h('p', {}, t('about.update')));
}
