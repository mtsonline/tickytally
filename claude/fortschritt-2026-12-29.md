# Fortschritt 2026-12-29

Martin 16:28: Fehler-PR der anderen Instanz geprüft? Warum schlägt Renovate fehl?

- Fehler-PR 84 war schon gemergt (0.7.1), die dort offenen Lücken schloss PR 86 (0.7.2).
- „Outdated components“ war seit 25.12. rot: Playwright 1.66.1 fehlte länger als 7 Tage. Renovate hatte bis dahin
  nie einen Pull Request geöffnet; alle Updates standen im Dashboard (Issue 71) auf „Awaiting Schedule“.
- Ursache, sehr wahrscheinlich: `renovate.json` erlaubt Updates nur vor 6 Uhr. Laut Mend-Doku läuft Renovate nur
  täglich, solange kein Renovate-Pull-Request gemergt ist, danach alle 4 Stunden. Der tägliche Lauf traf das
  Zeitfenster nicht (die Uhrzeit der Läufe ist nicht direkt belegt).
- Behoben: wartende Updates im Dashboard angestoßen. PR 87 (Images auf Digests, npm-Versionen exakt) und PR 88
  (Playwright 1.66.1) automatisch gemergt. `renovate.json` ist unverändert.
- Folge davon: PR 87 (package.json exakt 1.66.0) und PR 88 (Lockfile 1.66.1) waren einzeln grün, zusammen brach
  `npm ci` ab, die Browser-Tests auf main waren rot. Behoben: beide Dateien auf 1.66.1. Seit die Versionen exakt
  festgelegt sind, kann die Lockfile-Pflege direkte Pakete nicht mehr einzeln anheben.

Beobachten: Das Update von pgx auf 5.14.1 muss von selbst kommen, sobald es 3 Tage alt ist. Bleibt es hängen, das
Zeitfenster in `renovate.json` entfernen (vorher mit Martin besprechen).
Nächste Migration 0030.
