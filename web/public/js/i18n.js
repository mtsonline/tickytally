// UI texts in German and English (i18n/de.json, i18n/en.json).
let dict = {};
export let lang = 'de';

export async function loadLang(l) {
  lang = l === 'en' ? 'en' : 'de';
  const res = await fetch(`i18n/${lang}.json`, { cache: 'no-cache' });
  dict = await res.json();
  document.documentElement.lang = lang;
}

/** t('key', {n: 3}) – unknown keys show the key, so a gap is visible in tests. */
export function t(key, vars = {}) {
  let s = dict[key] ?? key;
  for (const [k, v] of Object.entries(vars)) s = s.replaceAll(`{${k}}`, String(v));
  return s;
}

/** Text of a server error ("err.required:c1" → message with column name). */
export function errText(e, columns = []) {
  const [key, col] = String(e.message || '').split(':');
  const c = columns.find(x => x.id === col);
  return t(key, { column: c ? c.label : '' });
}

/** Text in the person's language from a manifest {de, en}. */
export const tx = (o) => (o ? o[lang] || o.de : '');

export const fmtDate = (s) => new Date(s).toLocaleString(lang === 'en' ? 'en-GB' : 'de-AT', { dateStyle: 'medium', timeStyle: 'short' });
