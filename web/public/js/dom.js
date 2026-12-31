// DOM helpers: elements are built with DOM APIs only (no innerHTML), so
// text from the server can never become markup (XSS-safe).

/** A click or a submit that is still at work (its request is on the way) does not start again: a double
 *  click saves only once. */
function once(fn) {
  let busy = false;
  return (ev) => {
    if (busy) return ev.preventDefault();
    const work = fn(ev);
    if (work instanceof Promise) { busy = true; work.finally(() => { busy = false; }); }
  };
}

/** h('button', {class: 'btn', onclick: fn}, 'Text', child…) */
export function h(tag, attrs = {}, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith('on') && typeof v === 'function') el.addEventListener(k.slice(2), k === 'onclick' || k === 'onsubmit' ? once(v) : v);
    else if (k === 'class') el.className = v;
    else if (k === 'dataset') Object.assign(el.dataset, v);
    else if (k in el && typeof v !== 'string' && k !== 'list') el[k] = v;
    else el.setAttribute(k, v === true ? '' : String(v));
  }
  append(el, children);
  return el;
}

function append(el, children) {
  for (const c of children.flat(Infinity)) {
    if (c === undefined || c === null || c === false) continue;
    el.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
}

let idSeq = 0;
export const uid = (p = 'f') => `${p}-${++idSeq}`;

/** Labelled form field with optional help and error text (WCAG 1.3.1, 3.3.1, 3.3.2). */
export function field(label, input, { help, required } = {}) {
  const id = input.id || (input.id = uid());
  const helpId = help ? id + '-help' : null;
  const errId = id + '-err';
  input.setAttribute('aria-describedby', [helpId, errId].filter(Boolean).join(' '));
  if (required) input.required = true;
  const isCheck = input.type === 'checkbox' || input.type === 'radio';
  const lab = h('label', { for: id }, label, required ? h('span', { 'aria-hidden': 'true' }, ' *') : null);
  const wrap = h('div', { class: isCheck ? 'field check' : 'field' },
    isCheck ? [input, lab] : [lab, input],
    help ? h('p', { id: helpId, class: 'help' }, help) : null,
    h('p', { id: errId, class: 'error', hidden: true }));
  return wrap;
}

/** Shows an error at a field and marks it invalid. */
export function setFieldError(input, msg) {
  const err = document.getElementById(input.id + '-err');
  if (msg) input.setAttribute('aria-invalid', 'true'); else input.removeAttribute('aria-invalid');
  if (err) { err.textContent = msg || ''; err.hidden = !msg; }
}

let liveTimers = [];
let liveAt = 0;

/** Polite announcement for screen readers. It is removed again after a
 *  while and on a page change, so old messages are not found later. */
export function announce(text) {
  clearAnnouncement();
  liveAt = Date.now();
  const live = document.getElementById('live');
  liveTimers = [setTimeout(() => { live.textContent = text; }, 50), setTimeout(() => { live.textContent = ''; }, 15000)];
}

/** Removes the last announcement. With minAge, only one older than that
 *  (a page change right after an action keeps its message). */
export function clearAnnouncement(minAge = 0) {
  if (minAge && Date.now() - liveAt < minAge) return;
  liveTimers.forEach(clearTimeout);
  liveTimers = [];
  const live = document.getElementById('live');
  if (live) live.textContent = '';
}

/** Modal dialog with native <dialog> (focus trap and Escape built in). */
export function dialog(title, body, actions) {
  const titleId = uid('dlg');
  const dlg = h('dialog', { 'aria-labelledby': titleId },
    h('h2', { id: titleId }, title), body, h('div', { class: 'actions' }, actions));
  dlg.addEventListener('close', () => dlg.remove());
  document.body.append(dlg);
  const opener = document.activeElement;
  dlg.addEventListener('close', () => opener && opener.focus && opener.focus());
  dlg.showModal();
  return dlg;
}
