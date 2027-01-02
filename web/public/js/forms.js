// Building blocks for forms and dialogs that several views use.
import { state } from './state.js?v=0.11.7';
import { h, field, announce, dialog, uid } from './dom.js?v=0.11.7';
import { get } from './api.js?v=0.11.7';
import { t, toZoneInput, fromZoneInput } from './i18n.js?v=0.11.7';
import { guardForm, leave, markDirty, saved, showError, formError, errBox } from './page.js?v=0.11.7';

/**
 * A dialog with one thing to do. When action has worked, the dialog closes, said (text or function of the
 * result) is announced and then is called with the result; when it fails, the dialog stays open and says why,
 * and when it gives false, a field has said so already. more: further buttons. It is a form, so Enter in a
 * field saves, too; not when something is deleted (danger).
 */
export function formDialog(title, body, action, { label = t('save'), cancel = t('cancel'), danger = false, said = t('saved'), then, more = [] } = {}) {
  const err = errBox();
  const run = async (ev) => {
    ev.preventDefault();
    let result;
    try { result = await action(); } catch (e) { return formError(err, e); }
    if (result === false) return;
    dlg.close();
    if (said) announce(typeof said === 'function' ? said(result) : said);
    try { await then?.(result); } catch (e) { showError(e); }
  };
  const id = uid('form'), content = [body, err];
  const dlg = dialog(title, danger ? content : h('form', { id, novalidate: true, onsubmit: run }, content), [
    danger ? h('button', { type: 'button', class: 'btn danger', onclick: run }, label) : h('button', { type: 'submit', form: id, class: 'btn primary' }, label), more,
    h('button', { type: 'button', class: 'btn', onclick: () => dlg.close() }, cancel)]);
  return dlg;
}

export const confirmDialog = (title, text, label, action) => formDialog(title, h('p', {}, text), async () => { await action(); }, { label, danger: true, said: null });

/** Suggestions while typing an address (combobox with a list box, WCAG/ARIA APG
 *  pattern). Only for people who manage lists or groups; the server limits who is
 *  found. onPick(person) runs after a choice. */
export function suggest(input, { onPick } = {}) {
  if (!state.canSuggest) return input;
  const listId = uid('sug');
  const box = h('ul', { id: listId, role: 'listbox', class: 'suggest-list', hidden: true, 'aria-label': t('suggest.label') });
  const status = h('p', { role: 'status', class: 'sr-only' });
  input.setAttribute('role', 'combobox');
  input.setAttribute('aria-autocomplete', 'list');
  input.setAttribute('aria-expanded', 'false');
  input.setAttribute('aria-controls', listId);
  let people = [], active = -1, timer, seq = 0;
  const close = () => {
    box.hidden = true; box.replaceChildren(); people = []; active = -1;
    input.setAttribute('aria-expanded', 'false'); input.removeAttribute('aria-activedescendant');
  };
  const mark = (i) => {
    active = i;
    [...box.children].forEach((li, j) => li.setAttribute('aria-selected', String(j === i)));
    if (i >= 0) { input.setAttribute('aria-activedescendant', box.children[i].id); box.children[i].scrollIntoView({ block: 'nearest' }); } else input.removeAttribute('aria-activedescendant');
  };
  const pick = (i) => {
    const p = people[i];
    if (!p) return;
    input.value = p.email;
    close();
    input.focus();
    status.textContent = t('suggest.picked', { who: p.name ? `${p.name}, ${p.email}` : p.email });
    onPick?.(p);
  };
  const show = (list) => {
    people = list;
    box.replaceChildren(...list.map((p, i) => h('li', { id: `${listId}-${i}`, role: 'option', 'aria-selected': 'false',
      onmousedown: (ev) => { ev.preventDefault(); pick(i); } }, p.name ? [h('span', { class: 'sug-name' }, p.name), ' ', h('span', { class: 'muted' }, p.email)] : p.email)));
    box.hidden = !list.length;
    input.setAttribute('aria-expanded', String(!!list.length));
    active = -1;
    status.textContent = list.length ? (list.length === 1 ? t('suggest.one') : t('suggest.n', { n: list.length })) : '';
  };
  input.addEventListener('input', () => {
    clearTimeout(timer);
    const q = input.value.trim();
    if (q.length < 3) { close(); status.textContent = ''; return; }
    timer = setTimeout(async () => {
      const my = ++seq;
      try {
        const list = await get('/people?q=' + encodeURIComponent(q));
        if (my === seq && document.activeElement === input) show(list);
      } catch { close(); }
    }, 250);
  });
  input.addEventListener('keydown', (ev) => {
    if (box.hidden || !people.length) return;
    if (ev.key === 'ArrowDown') { ev.preventDefault(); mark((active + 1) % people.length); }
    else if (ev.key === 'ArrowUp') { ev.preventDefault(); mark(active <= 0 ? people.length - 1 : active - 1); }
    else if (ev.key === 'Enter' && active >= 0) { ev.preventDefault(); pick(active); }
    else if (ev.key === 'Escape') { ev.preventDefault(); ev.stopPropagation(); close(); }
    else if (ev.key === 'Tab') close();
  });
  input.addEventListener('blur', () => setTimeout(close, 150));
  queueMicrotask(() => input.after(box, status));
  return input;
}

/** Dialog for a proposed date; onSave (new list, not saved yet) takes the date instead of the server. */
/** A list of options, each added and changed in a small dialog, removed and moved with buttons:
 *  the same for answer options and for the choices of a column. Nothing counts as added before
 *  its dialog is saved. cfg: title, level, help, items, min, max, nameOf(item), text(item),
 *  form(item) -> { nodes, read(others) } (read marks a wrong field and gives null), keys: i18n prefix
 *  (add, add_title, edit_title, added, changed, removed, none), onChange(items). */
export function optionList(cfg) {
  const items = [...cfg.items];
  const K = (k, vars) => t(`${cfg.keys}.${k}`, vars);
  const titleId = uid('opts');
  const ul = h('ul', { class: 'option-list', 'aria-labelledby': titleId });
  const none = h('p', { class: 'muted' }, K('none'));
  const addBtn = h('button', { type: 'button', class: 'btn', onclick: () => edit(-1) }, K('add'));
  const changed = () => { markDirty(); cfg.onChange?.(items); };
  const small = (label, name, onclick, cls = '') => h('button', { type: 'button', class: `btn small ${cls}`, onclick }, label, h('span', { class: 'sr-only' }, ` ${name}`));
  const focusRow = (i, which = 'edit') => {
    const li = ul.children[Math.min(i, items.length - 1)];
    (li?.querySelector(`[data-act="${which}"]`) || li?.querySelector('[data-act="edit"]') || addBtn).focus();
  };
  const draw = () => {
    ul.replaceChildren(...items.map((it, i) => {
      const name = cfg.nameOf(it);
      const act = (b, a) => { b.dataset.act = a; return b; };
      return h('li', {}, h('span', { class: 'option-text' }, cfg.text(it)), h('span', { class: 'row-actions' },
        act(small(t('edit'), name, () => edit(i)), 'edit'),
        i > 0 ? act(small(t('items.up'), name, () => move(i, -1)), 'up') : null,
        i < items.length - 1 ? act(small(t('items.down'), name, () => move(i, 1)), 'down') : null,
        items.length > (cfg.min || 0) ? act(small(t('delete'), name, () => remove(i), 'danger'), 'remove') : null));
    }));
    none.hidden = items.length > 0;
    addBtn.hidden = items.length >= cfg.max;
  };
  const move = (i, d) => {
    [items[i], items[i + d]] = [items[i + d], items[i]];
    draw(); changed(); announce(t('items.moved')); focusRow(i + d, d < 0 ? 'up' : 'down');
  };
  const remove = (i) => {
    const [gone] = items.splice(i, 1);
    draw(); changed(); announce(K('removed', { name: cfg.nameOf(gone) }));
    if (items.length) focusRow(i); else addBtn.focus();
  };
  function edit(i) {
    const it = i >= 0 ? items[i] : null;
    const f = cfg.form(it);
    formDialog(it ? K('edit_title', { name: cfg.nameOf(it) }) : K('add_title'), f.nodes, () => f.read(items.filter(x => x !== it)) ?? false, {
      label: t(it ? 'dialog.apply' : 'dialog.add'), said: null, then: (next) => {
        if (it) items[i] = next; else items.push(next);
        draw(); changed();
        announce(K(it ? 'changed' : 'added', { name: cfg.nameOf(next) }));
        if (it) focusRow(i); else if (addBtn.hidden) focusRow(items.length - 1); else addBtn.focus();
      } });
  }
  draw();
  const box = h('section', { class: 'option-box' }, h(cfg.level, { id: titleId }, cfg.title), cfg.help ? h('p', { class: 'help' }, cfg.help) : null, none, ul, addBtn);
  return { box, items };
}

/** The view someone chose for a kind of list (kept in the browser), else the default. */
export function savedView(key, views, def) {
  const v = localStorage.getItem(key);
  return views.includes(v) ? v : def;
}

/** Radio buttons to switch the view; the choice stays in the browser. */
export function viewSwitch(key, views, current, rerender) {
  return h('fieldset', { class: 'inline view-switch no-print' }, h('legend', {}, t('dates.view')),
    views.map(k => {
      const r = h('input', { type: 'radio', name: key, id: `${key}-${k}`, value: k, checked: current === k });
      r.addEventListener('change', () => { localStorage.setItem(key, k); rerender(r.id); });
      return field(t('dates.view_' + k), r);
    }));
}

/**
 * A card that opens and closes with its heading (disclosure pattern: a button in the heading with
 * aria-expanded). The open state stays for the browser tab, also when the page is drawn again.
 */
export function fold(key, title, ...content) {
  const store = `tt-open-${key}`;
  const open = sessionStorage.getItem(store) === '1';
  const panel = h('div', { id: uid('fold'), class: 'fold-body', hidden: !open }, ...content);
  const btn = h('button', { type: 'button', class: 'fold', 'aria-expanded': String(open), 'aria-controls': panel.id, onclick: () => {
    const now = btn.getAttribute('aria-expanded') !== 'true';
    btn.setAttribute('aria-expanded', String(now));
    panel.hidden = !now;
    sessionStorage.setItem(store, now ? '1' : '0');
  } }, title);
  return h('section', { class: 'card' }, h('h2', { id: `fold-${key}` }, btn), panel);
}

// times in forms: in the person's chosen time zone (profile), otherwise the device's
export const toLocalInput = toZoneInput;

export const fromLocalInput = fromZoneInput;

const guards = new WeakMap();

/**
 * A form that saves in place and stays open. more(save, err): further buttons; save(said) saves first and says
 * whether that worked. The page guards it with guardSettings(), so leaving with unsaved changes asks first.
 */
export function settingsForm(content, action, more) {
  const err = errBox();
  const store = async (said) => {
    const { edits } = leave;
    try { await action(); } catch (e) { formError(err, e); return false; }
    formError(err, null);
    if (said) announce(t('saved'));
    if (leave.form !== form) return true; // meanwhile on another page
    if (leave.edits !== edits) { // typed while it was saved: still to be saved (maybe by the save that waits)
      if (!waiting) leave.next = null;
      return true;
    }
    leave.dirty = false;
    if (leave.next) saved(); // the person was on the way to another page
    return true;
  };
  // one after the other: an older save that is still on its way must not overwrite a newer one
  let last = null, waiting = 0;
  const save = (said = true) => {
    const before = last;
    const mine = (async () => {
      if (before) {
        waiting++;
        const done = await before.finally(() => { waiting--; });
        if (done && (leave.form !== form || !leave.dirty)) return true; // that one has saved everything
      }
      return store(said);
    })();
    last = mine;
    return mine.finally(() => { if (last === mine) last = null; });
  };
  const form = h('form', { novalidate: true, onsubmit: (ev) => { ev.preventDefault(); return save(); } }, content, err,
    h('div', { class: 'row-actions' }, h('button', { class: 'btn primary', type: 'submit' }, t('save')), more?.(save, err)));
  guards.set(form, save);
  return form;
}

/** After page(): guards the settingsForm among its parts against leaving with unsaved changes. */
export function guardSettings(content) {
  const form = content.find(c => guards.has(c));
  if (form) guardForm(form, guards.get(form));
}

/** A table that scrolls sideways by itself. heads: texts of the columns, rows: <tr> elements. */
export function dataTable(label, heads, rows) {
  return h('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-label': label }, h('table', { 'aria-label': label },
    h('thead', {}, h('tr', {}, heads.map(x => h('th', { scope: 'col' }, x)))), h('tbody', {}, rows)));
}
