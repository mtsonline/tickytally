// Overview, all lists and the own templates.
import { APP_VERSION, state, main } from './state.js?v=0.10.0';
import { h, field, announce, uid } from './dom.js?v=0.10.0';
import { get, del } from './api.js?v=0.10.0';
import { t, tx } from './i18n.js?v=0.10.0';
import { page } from './page.js?v=0.10.0';
import { confirmDialog } from './forms.js?v=0.10.0';
import { loginView } from './login.js?v=0.10.0';
import { listStatus, roleName, listState, confirmedBadge, creatableTypes, canCreate, newLabel } from './lists.js?v=0.10.0';

const todoText = (d) => d.kind === 'items' ? t(d.n === 1 ? 'todo.items_1' : 'todo.items_n', { n: d.n }) : t(`todo.${d.kind}`);

/** Start page: what is open for me (lists without my reaction, points assigned to me). */
export async function overview() {
  if (!state.me) return loginView();
  const lists = await get('/lists');
  const todo = lists.filter(l => l.todo);
  page(t('overview.title'), h('section', { class: 'todo' },
    h('h2', {}, t('todo.title'), ' ', h('span', { class: 'muted' }, `(${todo.length})`)),
    todo.length ? h('ul', { class: 'cards' }, todo.map(l => h('li', {}, h('a', { href: `#/l/${l.id}` }, l.title),
      h('p', {}, todoText(l.todo), l.closes_at ? [' · ', listStatus(l)] : ''))))
      : emptyOverview()),
    h('p', {}, h('a', { href: '#/lists' }, t('overview.all_lists'))));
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
  const lists = await get('/lists');
  const filter = h('input', { type: 'search', autocomplete: 'off' });
  const isMine = (l) => l.mine || l.my_roles.length > 0;
  const mine = lists.filter(isMine), other = lists.filter(l => !isMine(l));
  const section = (title, items, empty) => {
    const ul = h('ul', { class: 'cards' }, items.map(l => h('li', { dataset: { title: l.title.toLowerCase(), state: listState(l), confirmed: l.confirmed ? '1' : '' } },
      h('a', { href: `#/l/${l.id}` }, l.title),
      h('p', { class: 'muted' }, [
        listStatus(l), ' · ', l.progress ? t('items.progress', l.progress) : t('list.entries_n', { n: l.entry_count }),
        l.my_entries ? [' · ', t('list.mine_n', { n: l.my_entries })] : '', l.mine ? '' : [' · ', t('list.by', { owner: l.owner })],
        l.my_roles.length ? [' · ', t('role.yours', { roles: l.my_roles.map(roleName).join(', ') })] : '']),
      l.confirmed ? confirmedBadge() : null)));
    return h('section', {}, h('h2', {}, title, ' ', h('span', { class: 'muted' }, `(${items.length})`)),
      items.length ? ul : h('p', { class: 'muted' }, empty));
  };
  const status = h('p', { role: 'status', class: 'sr-only' });
  const stateSel = h('select', {}, ['', 'open', 'closed', 'scheduled', 'confirmed'].map(v => h('option', { value: v }, t('filter.state_' + (v || 'all')))));
  const apply = () => {
    const q = filter.value.trim().toLowerCase(), want = stateSel.value;
    let n = 0;
    for (const li of main().querySelectorAll('section > .cards > li')) {
      const show = li.dataset.title.includes(q) && (!want || (want === 'confirmed' ? li.dataset.confirmed === '1' : li.dataset.state === want));
      li.hidden = !show; n += show;
    }
    status.textContent = t('filter.count', { n });
  };
  filter.addEventListener('input', apply);
  stateSel.addEventListener('change', apply);
  page(t('home.title'), newListBox(), h('div', { class: 'inline-fields' }, field(t('filter.label'), filter), field(t('filter.state'), stateSel)), status,
    state.me.kind !== 'guest' ? section(t('home.mine'), mine, t('home.mine_empty')) : null,
    section(t('home.other'), other, t('home.other_empty')),
    await templatesSection());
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
