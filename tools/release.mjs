// Neue Version setzen: node tools/release.mjs [patch|minor|major|X.Y.Z]   (ohne Angabe: patch)
// Die Versionsnummer (SemVer) steht in VERSION. Das Skript erhöht sie, schreibt sie in index.html,
// js/state.js und sw.js und hängt sie als ?v=… an die eigenen Dateiadressen, damit kein Zwischenspeicher
// alte und neue Dateien mischt (wie im Notenscanner). In sw.js und index.html trägt es auch die Liste der js-Dateien ein. Der Server bekommt sie beim Docker-Build.
//   patch: Fehlerbehebung und kleine Änderungen   minor: neue Funktionen   major: Inkompatibles
// node tools/release.mjs --check prüft nur, ob alle Stellen dieselbe Nummer tragen (Exit-Code 1 sonst).
import { readFileSync, writeFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';

const root = new URL('../', import.meta.url).pathname;
const pub = join(root, 'web/public');
const semver = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/;
// accepts the former plain numbers (v64) too, so the switch to SemVer rewrites them
const num = String.raw`(?:\d+\.\d+\.\d+|\d+)`;
const current = readFileSync(join(root, 'VERSION'), 'utf8').trim();
if (!semver.test(current)) throw new Error(`VERSION is not X.Y.Z: ${current}`);

const scripts = readdirSync(join(pub, 'js')).sort();

if (process.argv[2] === '--check') {
  const found = [
    ['index.html', new RegExp(`<meta name="app-version" content="(${num})">`)],
    ['js/state.js', new RegExp(`APP_VERSION = '(${num})'`)],
    ['sw.js', new RegExp(`const VERSION = 'tickytally-v(${num})'`)],
  ].map(([f, re]) => [f, (re.exec(readFileSync(join(pub, f), 'utf8')) || [])[1]]);
  const wrong = found.filter(([, v]) => v !== current);
  for (const [f, v] of wrong) console.error(`${f}: ${v ?? 'no version'} instead of ${current} (run node tools/release.mjs ${current})`);
  // every script has to be there offline, and every import has to carry the version
  const missing = scripts.filter(f => !readFileSync(join(pub, 'sw.js'), 'utf8').includes(`'js/${f}'`));
  if (missing.length) console.error(`sw.js: ${missing.join(', ')} not in SHELL (run node tools/release.mjs ${current})`);
  const later = scripts.filter(f => !readFileSync(join(pub, 'index.html'), 'utf8').includes(`"js/${f}?v=${current}"`));
  if (later.length) console.error(`index.html: ${later.join(', ')} not preloaded (run node tools/release.mjs ${current})`);
  const plain = scripts.filter(f => readFileSync(join(pub, 'js', f), 'utf8').match(/from\s+(['"])\.[^'"]*\1/g)?.some(x => !x.slice(0, -1).endsWith(`.js?v=${current}`)));
  if (plain.length) console.error(`${plain.join(', ')}: import without ?v=${current} (run node tools/release.mjs ${current})`);
  process.exit(wrong.length || missing.length || later.length || plain.length ? 1 : 0);
}

const arg = process.argv[2] || 'patch';
let v;
if (semver.test(arg)) v = arg;
else {
  let [ma, mi, pa] = current.split('.').map(Number);
  if (arg === 'major') { ma++; mi = 0; pa = 0; } else if (arg === 'minor') { mi++; pa = 0; } else if (arg === 'patch') pa++;
  else throw new Error('Usage: node tools/release.mjs [patch|minor|major|X.Y.Z|--check]');
  v = `${ma}.${mi}.${pa}`;
}

function edit(file, fn) {
  const p = join(root, file);
  const before = readFileSync(p, 'utf8');
  const after = fn(before);
  if (after !== before) { writeFileSync(p, after); console.log('✓', file); }
}

edit('VERSION', () => v + '\n');
edit('web/public/index.html', s => s.replace(new RegExp(`\\?v=${num}`, 'g'), `?v=${v}`)
  .replace(new RegExp(`<meta name="app-version" content="${num}">`), `<meta name="app-version" content="${v}">`)
  .replace(/( {2}<link rel="modulepreload"[^>]*>\n)*(?= {2}<!-- \/preload -->)/, scripts.filter(f => f !== 'app.js').map(f => `  <link rel="modulepreload" href="js/${f}?v=${v}">\n`).join('')));
for (const f of scripts) {
  edit('web/public/js/' + f, s => {
    s = s.replace(new RegExp(String.raw`(from\s+['"]\.\/[\w.-]+\.js)(\?v=${num})?(['"])`, 'g'), `$1?v=${v}$3`);
    if (f === 'state.js') s = s.replace(new RegExp(`APP_VERSION = '${num}'`), `APP_VERSION = '${v}'`);
    return s;
  });
}
edit('web/public/sw.js', s => s.replace(new RegExp(`const VERSION = 'tickytally-v${num}'`), `const VERSION = 'tickytally-v${v}'`)
  .replace(/^const SCRIPTS = \[[^\]]*\];/m, `const SCRIPTS = [${scripts.map(f => `'js/${f}'`).join(', ')}];`.replace(/(.{100,130}?,) /g, '$1\n  ')));
console.log(`Version ${v} gesetzt.`);
