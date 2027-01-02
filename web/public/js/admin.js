// Administration: the overview and one page per area.
import { state } from './state.js?v=0.11.7';
import { h, uid } from './dom.js?v=0.11.7';
import { get } from './api.js?v=0.11.7';
import { t } from './i18n.js?v=0.11.7';
import { page, notFound, visiting, typedMeanwhile } from './page.js?v=0.11.7';
import { guardSettings } from './forms.js?v=0.11.7';
import { usersPart, groupsPart, rolesPart } from './admin-people.js?v=0.11.7';
import { loginPart, directoryPart } from './admin-login.js?v=0.11.7';
import { brandPart, mailPart, pushPart, sessionPart, trashPart, retentionPart } from './admin-settings.js?v=0.11.7';
import { auditPanel } from './audit.js?v=0.11.7';

/** The areas: title, what the page loads, and its content (again draws it anew, then the loaded data). */
const AREAS = {
  users: { title: 'admin.users', load: ['/users', '/groups', '/roles'], part: usersPart },
  groups: { title: 'admin.groups', load: ['/groups', '/roles'], part: groupsPart },
  roles: { title: 'admin.roles', load: ['/roles'], part: rolesPart },
  login: { title: 'loginset.title', load: ['/login-settings'], part: loginPart },
  session: { title: 'session.title', load: ['/session-days'], part: sessionPart },
  directory: { title: 'directory.title', load: ['/directory', '/directory/runs'], part: directoryPart },
  brand: { title: 'brand.title', load: ['/site'], part: brandPart },
  mail: { title: 'mailtpl.title', load: ['/mail-templates'], part: mailPart },
  push: { title: 'push.admin_title', load: ['/push-urgency'], part: pushPart },
  trash: { title: 'trash.title', load: ['/trash'], part: trashPart },
  retention: { title: 'retention.title', load: ['/retention'], part: retentionPart },
  audit: { title: 'audit.title', load: [], part: auditPanel },
};

/** The overview: the areas in these groups (texts admin.part.*, admin.area.*). */
const PARTS = {
  people: ['users', 'groups', 'roles'],
  access: ['login', 'session', 'directory'],
  look: ['brand', 'mail', 'push'],
  data: ['trash', 'retention', 'audit'],
};

const forbidden = () => page(t('error.title'), h('p', { role: 'alert' }, t('err.forbidden')));

export function adminView() {
  if (!state.admin) return forbidden();
  page(t('admin.title'), ...Object.entries(PARTS).map(([part, areas]) => {
    const id = uid('part');
    return h('section', { 'aria-labelledby': id }, h('h2', { id }, t('admin.part.' + part)),
      h('ul', { class: 'cards' }, areas.map(a => h('li', {}, h('a', { href: `#/admin/${a}` }, t(AREAS[a].title)), h('p', {}, t('admin.area.' + a))))));
  }));
}

export async function adminArea(key) {
  if (!Object.hasOwn(AREAS, key)) return notFound();
  if (!state.admin) return forbidden();
  const { title, load, part } = AREAS[key];
  const here = visiting();
  let turn = 0;
  const draw = async () => {
    const mine = ++turn;
    const data = await Promise.all(load.map(get));
    if (!here() || mine !== turn) return; // meanwhile on another page (or back again), or asked for once more
    if (typedMeanwhile()) return;
    const content = part(draw, ...data);
    page(t(title), h('p', { class: 'no-print' }, h('a', { href: '#/admin' }, t('admin.back'))), ...content);
    guardSettings(content);
  };
  await draw();
}
