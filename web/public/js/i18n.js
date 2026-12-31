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

// ------------------------------------------------------------ time zone

/** The device's time zone, e.g. "Europe/Vienna". */
export const deviceZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone;
/** The person's chosen time zone; '' = the device's. */
export let zone = '';
export function setZone(z) {
  try { zone = z ? Intl.DateTimeFormat('en', { timeZone: z }).resolvedOptions().timeZone : ''; } catch { zone = ''; }
}
const zoneOpt = () => (zone && zone !== deviceZone() ? { timeZone: zone, timeZoneName: 'short' } : {});

export const fmtDate = (s) => new Date(s).toLocaleString(lang === 'en' ? 'en-GB' : 'de-AT', { dateStyle: 'medium', timeStyle: 'short', ...zoneOpt() });

/** A whole day (date finding without time): the calendar day as stored (UTC), the same in every zone. */
export const fmtDay = (s) => new Date(s).toLocaleDateString(lang === 'en' ? 'en-GB' : 'de-AT', { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' });

/** ISO day at 00:00 UTC <-> value of <input type=date>. */
export const toDayInput = (iso) => (iso ? new Date(iso).toISOString().slice(0, 10) : '');
export const fromDayInput = (v) => (/^\d{4}-\d{2}-\d{2}$/.test(v) ? `${v}T00:00:00Z` : null);

/** Wall time of a moment in the chosen zone, as milliseconds of the same wall time in UTC. */
function wallMs(ms) {
  const p = Object.fromEntries(new Intl.DateTimeFormat('en-US', { timeZone: zone, hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit' })
    .formatToParts(new Date(ms)).map(x => [x.type, x.value]));
  return Date.UTC(+p.year, +p.month - 1, +p.day, +p.hour, +p.minute, +p.second);
}

/** ISO time -> value of <input type=datetime-local> in the chosen zone (or the device's). */
export function toZoneInput(iso) {
  if (!iso) return '';
  const pad = (n) => String(n).padStart(2, '0');
  if (!zone) {
    const d = new Date(iso);
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
  }
  return new Date(wallMs(Date.parse(iso))).toISOString().slice(0, 16);
}

/** Value of <input type=datetime-local> in the chosen zone -> ISO time (null when empty). */
export function fromZoneInput(v) {
  if (!v) return null;
  if (!zone) return new Date(v).toISOString();
  const guess = Date.parse(v + ':00Z'); // the wall time read as UTC
  const first = guess - (wallMs(guess) - guess);
  const t = guess - (wallMs(first) - first); // second step: right also next to a change to or from summer time
  // a time that the change to summer time skips (in some zones midnight): forward, like Date does it
  return new Date(wallMs(t) === guess ? t : Math.max(first, t)).toISOString();
}

/** The day of an <input type=date> as the start of that day in the chosen zone (ISO), next = the day after; '' if that is no day up to the year 9999. */
export function dayStart(v, next) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(v)) return '';
  const d = new Date(`${v}T00:00:00Z`);
  if (next) d.setUTCDate(d.getUTCDate() + 1);
  return d.getUTCFullYear() > 9999 ? '' : fromZoneInput(d.toISOString().slice(0, 16));
}
