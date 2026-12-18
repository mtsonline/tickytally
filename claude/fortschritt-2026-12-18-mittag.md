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

## Hinweise
- Nächste Migration: 0018.
- Fehler in Formularen nicht beim `change` ausblenden: das Layout springt, der Klick auf
  „Weiter“ geht sonst verloren (Fehler erst bei der nächsten Prüfung neu setzen).
- Wird die Schlusszeit entfernt, gibt es keine Nachricht; das Abo zeigt den Termin dann nicht mehr.
- Reverse Proxy: Zugriffs-Logs enthalten sonst den geheimen Kalender-Link (Caddy loggt
  standardmäßig nicht).

## Offen (freigegeben, in dieser Reihenfolge)
6. Extras: Warteliste, Liste kopieren/Vorlage, Zusatzfragen bei Terminfindung, Rangfolge- und
   Punkte-Abstimmung.
