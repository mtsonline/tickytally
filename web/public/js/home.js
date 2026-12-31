// Overview, all lists and the own templates.
import { APP_VERSION, state } from './state.js?v=0.11.6';
import { h, field, announce, uid } from './dom.js?v=0.11.6';
import { get, getPage, del } from './api.js?v=0.11.6';
import { t, tx, errText } from './i18n.js?v=0.11.6';
import { page, formError, errBox } from './page.js?v=0.11.6';
import { confirmDialog } from './forms.js?v=0.11.6';
import { loginView } from './login.js?v=0.11.6';
import { listStatus, roleName, confirmedBadge, creatableTypes, canCreate, newLabel } from './lists.js?v=0.11.6';

const todoText = (d) => d.kind === 'items' ? t(d.n === 1 ? 'todo.items_1' : 'todo.items_n', { n: d.n }) : t(`todo.${d.kind}`);

const PAGE = 50;

/**
 * Lists in pages of 50, with a button for more. row: content of one list, empty: what to show without any.
 * load(query) shows the first page and returns the number of all matches (undefined: a newer query is on its way).
 */
function pagedLists(title, base, row, empty) {
  const count = h('span', { class: 'muted' }), ul = h('ul', { class: 'cards' }), box = h('div', {}), more = h('p', { class: 'no-print' });
  let turn = 0, query = {}, pageNo = 1, shown = new Set(), known = 0, moved = false;
  const fetchPage = (q, n) => getPage(`/lists?${new URLSearchParams({ ...base, ...q, page: String(n), size: String(PAGE) })}`);
  const button = () => more.replaceChildren(...(pageNo * PAGE < known || moved ? [h('button', { type: 'button', class: 'btn', onclick: next }, t('home.more', { n: shown.size, total: known }),
    h('span', { class: 'sr-only' }, ` – ${title}`))] : []));
  const add = ({ items, total }) => {
    const fresh = items.filter(l => !shown.has(l.id)); // a list changed meanwhile moves the others
    if (fresh.length < items.length || (known && known !== total)) moved = true;
    known = total;
    fresh.forEach(l => shown.add(l.id));
    const rows = fresh.map(l => h('li', {}, h('a', { href: `#/l/${l.id}` }, l.title), row(l)));
    ul.append(...rows);
    count.textContent = `(${total})`;
    button();
    return rows;
  };
  const next = async () => {
    const mine = turn, rows = [];
    try {
      if (pageNo * PAGE < known) {
        const r = await fetchPage(query, pageNo + 1);
        if (mine !== turn) return;
        pageNo++;
        rows.push(...add(r));
      }
      if (moved && pageNo * PAGE >= known) { // the end: fetch what has moved to pages already read
        const seen = new Set();
        for (let n = 1; (n - 1) * PAGE < known; n++) {
          const again = await fetchPage(query, n);
          if (mine !== turn) return;
          pageNo = Math.max(pageNo, n);
          again.items.forEach(l => seen.add(l.id));
          rows.push(...add(again));
        }
        moved = seen.size < known; // something moved again meanwhile: "more" stays
        button();
      }
      announce(t('home.more_loaded', { n: shown.size, total: known }));
    } catch (e) { announce(errText(e)); }
    // the button was drawn anew: keep the place, on the first new list
    if (mine === turn && document.activeElement === document.body) (rows[0]?.querySelector('a') || more.querySelector('button'))?.focus();
  };
  const load = async (q = {}) => {
    const mine = ++turn;
    const r = await fetchPage(q, 1);
    if (mine !== turn) return undefined;
    turn++; // a "more" of the old query that is still on its way is dropped
    query = q; pageNo = 1; shown = new Set(); known = 0; moved = false; ul.replaceChildren();
    add(r);
    box.replaceChildren(r.total ? ul : empty(Object.keys(q).length > 0));
    return r.total;
  };
  return { el: [h('h2', {}, title, ' ', count), box, more], load };
}

/** Start page: what is open for me (lists without my reaction, points assigned to me). */
export async function overview() {
  if (!state.me) return loginView();
  const todo = pagedLists(t('todo.title'), { todo: 'true' }, l => h('p', {}, todoText(l.todo), l.closes_at ? [' · ', listStatus(l)] : ''), emptyOverview);
  await todo.load();
  page(t('overview.title'), h('section', { class: 'todo' }, todo.el), h('p', {}, h('a', { href: '#/lists' }, t('overview.all_lists'))));
}

/** Nothing open: the big logo (decoration only, empty alt text), a short sentence and "New list". */
function emptyOverview() {
  const b = state.site?.brand || {};
  return h('div', { class: 'todo-empty' },
    h('img', { class: 'empty-logo', src: b.logo ? `logo.png?v=${b.logo}` : `icons/logo.svg?v=${APP_VERSION}`, alt: '', width: '200', height: '200' }),
    h('p', {}, t('todo.empty')), newListBox());
}

/** "New list" on the Lists page: a button that shows the types. */
function newListBox() {
  const types = creatableTypes();
  if (!types.length) return null;
  const sub = h('ul', { class: 'type-choice', id: uid('types') }, types.map(lt => h('li', {}, h('a', { class: 'btn', href: `#/new/${lt.id}`, 'aria-label': newLabel(lt) }, tx(lt.label)))));
  sub.hidden = true;
  const btn = h('button', { type: 'button', class: 'btn primary disclosure', 'aria-expanded': 'false', 'aria-controls': sub.id, onclick: () => {
    const open = btn.getAttribute('aria-expanded') !== 'true';
    btn.setAttribute('aria-expanded', String(open)); sub.hidden = !open;
  } }, t('nav.new_list'));
  return h('div', { class: 'new-list no-print' }, btn, sub);
}

export async function home() {
  if (!state.me) return loginView();
  const row = (l) => [h('p', { class: 'muted' }, [
    listStatus(l), ' · ', l.progress ? t('items.progress', l.progress) : t('list.entries_n', { n: l.entry_count }),
    l.my_entries ? [' · ', t('list.mine_n', { n: l.my_entries })] : '', l.mine ? '' : [' · ', t('list.by', { owner: l.owner })],
    l.my_roles.length ? [' · ', t('role.yours', { roles: l.my_roles.map(roleName).join(', ') })] : '']),
  l.confirmed ? confirmedBadge() : null];
  const none = (key) => (filtered) => h('p', { class: 'muted' }, t(filtered ? 'filter.none' : key));
  const parts = [state.me.kind !== 'guest' ? pagedLists(t('home.mine'), { part: 'mine' }, row, none('home.mine_empty')) : null,
    pagedLists(t('home.other'), { part: 'other' }, row, none('home.other_empty'))].filter(Boolean);

  // the server searches: also in lists that are not on the page yet
  const filter = h('input', { type: 'search', autocomplete: 'off', maxlength: '200' });
  const stateSel = h('select', {}, ['', 'open', 'closed', 'scheduled', 'confirmed'].map(v => h('option', { value: v }, t('filter.state_' + (v || 'all')))));
  const status = h('p', { role: 'status', class: 'sr-only' });
  const err = errBox();
  let wait, turn = 0;
  const apply = async () => {
    const mine = ++turn;
    const q = Object.fromEntries(Object.entries({ q: filter.value.trim(), state: stateSel.value }).filter(([, v]) => v));
    try {
      const found = await Promise.all(parts.map(p => p.load(q)));
      if (mine !== turn || found.includes(undefined)) return;
      formError(err, null);
      status.textContent = t('filter.count', { n: found.reduce((a, b) => a + b, 0) });
    } catch (e) { if (mine === turn) formError(err, e); } // not the error of a search that a newer one has replaced
  };
  filter.addEventListener('input', () => { clearTimeout(wait); wait = setTimeout(apply, 250); });
  stateSel.addEventListener('change', () => { clearTimeout(wait); apply(); });
  const [templates] = await Promise.all([templatesSection(), ...parts.map(p => p.load())]);
  page(t('home.title'), newListBox(), h('div', { class: 'inline-fields' }, field(t('filter.label'), filter), field(t('filter.state'), stateSel)), err, status,
    ...parts.map(p => h('section', {}, p.el)), templates);
}

/** Own templates on the Lists page: start a new list from one, or delete it. */
async function templatesSection() {
  if (!creatableTypes().length) return null;
  const tpls = (await get('/templates')).filter(x => canCreate(x.type));
  if (!tpls.length) return null;
  const typeName = (type) => tx(state.site.list_types.find(x => x.id === type)?.label);
  return h('section', { class: 'templates no-print' }, h('h2', {}, t('template.title'), ' ', h('span', { class: 'muted' }, `(${tpls.length})`)),
    h('p', { class: 'help' }, t('template.list_help')),
    h('ul', { class: 'plain' }, tpls.map(x => h('li', {}, h('span', {}, x.name, h('span', { class: 'muted' }, ` (${typeName(x.type)})`)), ' ',
      h('a', { class: 'btn small', href: `#/new/${x.type}/template/${x.id}` }, t('template.use'), h('span', { class: 'sr-only' }, ` (${x.name})`)), ' ',
      h('button', { type: 'button', class: 'btn small danger', onclick: () =>
        confirmDialog(t('template.delete_title'), t('template.delete_text', { name: x.name }), t('delete'), async () => {
          await del(`/templates/${x.id}`); announce(t('template.deleted', { name: x.name })); home();
        }) }, t('delete'), h('span', { class: 'sr-only' }, ` (${x.name})`))))));
}
