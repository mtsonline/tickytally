// What the whole app knows: the person, their rights, the site.
import { tx } from './i18n.js?v=0.11.3';

export const APP_VERSION = '0.11.3';
export const state = { me: null, perms: [], admin: false, site: null };
export const main = () => document.getElementById('main');
export const permLabel = (k) => tx(state.site.permissions.find(p => p.key === k)?.label) || k;
