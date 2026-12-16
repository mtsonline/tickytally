// Neue Version setzen: node tools/release.mjs [Nummer]
// Schreibt die Nummer in index.html, app.js und sw.js und hängt sie als ?v=… an die eigenen
// Dateiadressen, damit kein Zwischenspeicher alte und neue Dateien mischt (wie im Notenscanner).
import { readFileSync, writeFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';

const pub = new URL('../web/public/', import.meta.url).pathname;
const current = /APP_VERSION = '(\d+)'/.exec(readFileSync(join(pub, 'js/app.js'), 'utf8'))[1];
const v = process.argv[2] || String(Number(current) + 1);
if (!/^\d+$/.test(v)) throw new Error('Version must be a number');

function edit(file, fn) {
  const p = join(pub, file);
  const before = readFileSync(p, 'utf8');
  const after = fn(before);
  if (after !== before) { writeFileSync(p, after); console.log('✓', file); }
}

edit('index.html', s => s.replace(/\?v=\d+/g, `?v=${v}`).replace(/<meta name="app-version" content="\d+">/, `<meta name="app-version" content="${v}">`));
for (const f of readdirSync(join(pub, 'js'))) {
  edit('js/' + f, s => {
    s = s.replace(/(from\s+['"]\.\/[\w.-]+\.js)(\?v=\d+)?(['"])/g, `$1?v=${v}$3`);
    if (f === 'app.js') s = s.replace(/APP_VERSION = '\d+'/, `APP_VERSION = '${v}'`);
    return s;
  });
}
edit('sw.js', s => s.replace(/const VERSION = 'tickytally-v\d+'/, `const VERSION = 'tickytally-v${v}'`));
console.log(`Version ${v} gesetzt.`);
