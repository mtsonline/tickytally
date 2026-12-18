# Fortschritt 2026-12-18 Nachmittag

Testbefunde von Martin (13:21 und 13:30 UTC), umgesetzt nach Rückmeldung im Projekt-Chat.
Vorher: `claude/fortschritt-2026-12-18-mittag.md` (Pakete 1–6 fertig).

## Erledigt
- PR 64 `bearbeiten`: Beim Bearbeiten einer Liste stehen die vorhandenen Punkte, Termine, Fragen
  und Antworten im Formular (gleich wie beim Anlegen) mit Hinzufügen, Bearbeiten, Löschen und
  Reihenfolge. Alles wird erst mit „Speichern“ übernommen (Löschen, Ändern, Neu, dann
  `PUT /lists/{id}/items/order`); bei Fehlern bleibt das Offene im Formular. „Nach oben/unten“
  gibt es nur noch im Formular (Martin).
- PR 65 `ganztags`: Terminfindung mit ganzen Tagen (Migration 0020 `list_items.all_day`); Tag als
  00:00 UTC, ohne Zeitzone angezeigt; ICS mit `VALUE=DATE`, Mail mit Wochentag.
- Branch `fragebogen-typ`: neuer Listentyp „Fragebogen“ (`questionnaire`, Manifest `pages: true`,
  `new_label` „Neuer Fragebogen“ wegen des Geschlechts). Nur er hat Ausfüllen-Ablauf, Seitenumbruch
  („Neue Seite“, ohne Titel und Beschreibung), „Jede Frage auf eigener Seite“, Auto-weiter und
  Dankestext. Die komplexe Umfrage behält Ansichten, Fragearten und Abschnitte, aber ohne Seiten.
  Seitenumbrüche erscheinen nicht mehr in der Übersicht. Neue Frageart Schieberegler (`slider`,
  Migration 0021, Von/Bis/Schrittweite/Beschriftungen; gespeichert kurz nach dem Verschieben,
  „Diesen Wert übernehmen“, „Antwort entfernen“). Bestehende komplexe Umfragen werden nicht
  umgestellt (Martin: gibt es nur am Testsystem).

## Hinweise
- Nächste Migration: 0022.
- Playwright `getByLabel` findet auch versteckte Felder: gleiche Beschriftungen in ein- und
  ausgeblendeten Bereichen eines Dialogs vermeiden oder über die Gruppe eingrenzen.
