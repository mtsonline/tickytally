# Fortschritt 2026-12-18 (Mittag)

Grundlage: `entscheidungen-2026-12-18-vormittag.md` (Freigabe Martin 10:31 UTC).

## Erledigt
- PR 52: Antworten-Baustein (Dialog, Reihenfolge, Löschen), Auswahl-Spalten mit Mehrfachauswahl.
- PR 53: Menü „Neue Liste“ mit Typen (alphabetisch), Übersicht (`#/`) und Listen (`#/lists`) getrennt.
- PR 54: Willkommensmail (Link 7 Tage, einmal; „Noch nicht bestätigt“, erneut senden;
  Migration 0014 `users.confirmed_at`, `login_links.welcome`); Info-Nachricht beim Zuordnen
  von Personen/Gruppen (`notify`, Standard an, mit Kalenderdatei bei Schlusszeit).
- Branch `kalender`: Kalender-Abo-Link im Profil (Migration 0015, nur Hash, `/cal/<token>.ics`,
  vom Service Worker nie zwischengespeichert), Knopf „In Kalender eintragen“
  (`/lists/{id}/calendar.ics`), Nachricht „Neue Schlusszeit“ an alle Beteiligten
  (gleiche UID `<liste>-closes@host`, SEQUENCE = Minuten seit 1970).
- PR 56: App-Ansicht (Tab-Leiste unten, Abbrechen/Speichern oben; im Profil Auto/App/Web pro Gerät).
- PR 57: Fragebogen-Fragearten (Migration 0016 `list_items.kind/required/config`, `item_responses`).
- PR 58: Fragebogen Seite für Seite (`#/l/{id}/fill`, „Seite x von y“, automatisch weiter nur nach
  Tippen/Klicken, Fehlerübersicht, Dankestext; Einstellungstyp `text`).
- Branch `zeitzone`: Zeitzone im Profil (Migration 0017 `users.time_zone`, '' = automatisch:
  App in Gerätezeit, Mails in Europe/Vienna). Formulare rechnen `datetime-local` in die gewählte
  Zone um (`toZoneInput`/`fromZoneInput` in `i18n.js`); CSV-Export in der gewählten Zone.
- Branch `warteliste`: Einstellung `waitlist` bei Anmeldelisten (Migration 0018 `entries.waiting`).
  Volle Liste: neuer Eintrag kommt auf die Warteliste (`plugin.ErrWaitlist`), Antwort `waiting` = Platz.
  `moveUp` (internal/lists/waitlist.go) vergibt freie Plätze der Reihe nach nach Löschen eines
  Eintrags und nach Speichern der Liste; Mail „waitlist_up“. Weniger Plätze nehmen niemandem den Platz.
  `entry_count` zählt nur Einträge mit Platz, `waiting_count` die Warteliste.
- Branch `vorlagen`: „Liste kopieren“ (`#/new/<typ>/copy/<id>`) füllt das Formular einer neuen
  Liste vor (Spalten, Einstellungen, Freigaben, Punkte; Zeiten nur in der Zukunft; keine Einträge,
  Antworten, Zuweisungen); gespeichert wird erst mit „Speichern“. „Vorlage daraus machen“ speichert
  denselben Stand als eigene Vorlage (Migration 0019 `list_templates`, nur für die Person selbst,
  höchstens 100, ohne Zeiten); Seite „Listen“ → „Meine Vorlagen“. Knopftext absichtlich ohne
  „speichern“ (sonst trifft `getByRole('button', { name: 'Speichern' })` in Tests doppelt).
- Branch `zusatzfragen`: Terminfindung darf Spalten haben (0 bis max) = Zusatzfragen, je Person ein
  Eintrag (dates-Plugin `BeforeAdd` mit `EntryCheck.Columns`). Abschnitt „Zusatzfragen“ unter den
  Terminen; Export mit `part=answers`. Export-Dialog für Listen mit Punkten repariert (vorher Fehler
  „Spalten“, weil die Liste keine Spalten hat).
- Branch `abstimmungsarten`: Abstimmung mit Einstellung „Art der Abstimmung“ (Auswählen, Rangfolge,
  Punkte verteilen; `points_total` 1–100). Rangfolge und Punkte werden als ein Formular abgegeben
  (`PUT /lists/{id}/ballot`, `internal/lists/ballot.go`), gespeichert in `item_responses`
  (keine Migration). Rangfolge: Plätze lückenlos ab 1, Borda-Punkte (n − Platz + 1, n = Zahl der
  Antworten). Art und Punkte bleiben fest, sobald jemand abgestimmt hat.

## Hinweise
- Nächste Migration: 0020.
- Fehler in Formularen nicht beim `change` ausblenden: das Layout springt, der Klick auf
  „Weiter“ geht sonst verloren (Fehler erst bei der nächsten Prüfung neu setzen).
- Wird die Schlusszeit entfernt, gibt es keine Nachricht; das Abo zeigt den Termin dann nicht mehr.
- Reverse Proxy: Zugriffs-Logs enthalten sonst den geheimen Kalender-Link (Caddy loggt
  standardmäßig nicht).

## Offen
- Paket 6 und damit alle Punkte der Freigabe vom 18.12. 10:31 UTC sind erledigt. Nächstes mit
  Martin klären.
