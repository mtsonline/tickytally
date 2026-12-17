# Tickytally – Hinweise für Claude

Barrierefreie Web-App für Anmeldelisten, Checklisten, Terminfindung und Umfragen. Go-Server mit
PostgreSQL, Oberfläche als PWA ohne Framework, Plugins über Manifeste. Details: `README.md`.

## Grundsätze
- Sicherheit zuerst, keine Lücken; nichts darf verloren gehen; alles muss korrekt sein.
- Barrierefreiheit: WCAG in der neuesten Version, mindestens AA (Tastatur, Screenreader, Fokus,
  Kontrast, 320 px Breite, Dunkelmodus). Jede neue Ansicht bekommt einen axe-Check im Browser-Test.
- Immer die neuesten Versionen von Go, PostgreSQL, Node und Bibliotheken.
- Oberfläche und Mails auf Deutsch und Englisch (`web/public/i18n/de.json` und `en.json`,
  Schlüssel alphabetisch sortiert, beide Dateien mit denselben Schlüsseln).
- Keine Geheimnisse, Tokens oder persönlichen Daten im Repository; Beispiele mit `example.com`.
- Entscheidungen, Pläne und Fortschritt stehen in `claude/` (`entscheidungen-…`, `plan-…`,
  `fortschritt-…`); vor der Arbeit lesen, eigenen Stand dort dokumentieren.
- Eigene Umbau-Vorschläge vor dem Bau mit dem Projektinhaber besprechen; nichts Gebautes still entfernen.

## Datenbank
- Migrationen in `internal/db/migrations/` laufen beim Start, nur vorwärts, mit Prüfsumme.
  **Eine einmal gemergte Migration nie ändern** (Produktivbetrieb startet sonst nicht);
  Änderungen immer als neue Datei `000N_….sql`.
- Mailtexte mit Anmelde-Links werden nach dem Versand aus `mail_outbox` gelöscht.
- Neue Tabellen mit Personenbezug: in Datenauskunft (`internal/lists/mydata.go`) und
  Kontolöschung (`internal/auth/delete.go`) berücksichtigen.

## Prüfen
- `scripts/precheck.sh`: gofmt, go vet, Go-Tests mit echtem PostgreSQL
  (`TT_TEST_DATABASE_URL`), Browser-Tests (Playwright + axe). Gemergt wird nur mit grünem
  Precheck und grüner CI.
- Browser-Tests: pro Mail-Adresse höchstens 5 Anmelde-Links pro Stunde; neue Schritte möglichst
  in bestehende Tests mit schon angemeldeter Person einbauen. Das Hauptmenü öffnet der Helfer `menu()`.
- Neue API-Routen immer in `web/openapi.json` beschreiben (Test `TestOpenAPICoversRoutes`).
- Nach Änderungen an der Oberfläche `node tools/release.mjs` (neue Versionsnummer für Caches).

## Git
- Ein Branch pro Aufgabe, nur ein offener Pull Request; Squash-Merge.
- `git fetch origin +main:refs/remotes/origin/main` (die Fetch-Refspec fehlt in manchen Klonen).
- Nie `git commit -a`, nie Force-Push.
