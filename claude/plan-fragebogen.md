# Plan: Fragebogen (Umfrage komplex)

Freigabe: Martin 2026-12-18 10:31 (Paket 5, `entscheidungen-2026-12-18-vormittag.md`).

## Ziel
Die „Umfrage (komplex)“ wird ein Fragebogen: jede Frage hat eine Art, es gibt Abschnitte und
Seitenumbrüche, Pflichtfragen, einen Dankestext und eine Seitenansicht mit „Seite x von y“.
Bestehende komplexe Umfragen bleiben unverändert nutzbar (ihre Punkte sind Auswahlfragen).

## Fragearten
| Art | Speicherung | Auswertung |
|---|---|---|
| Auswahl, eine Antwort (Standard, wie bisher) | `item_marks` | Balken, Tabelle |
| Auswahl, mehrere Antworten | `item_marks` (mehrere Zeilen) | Balken, Tabelle |
| Ja/Nein | `item_marks` mit festen Antworten Ja, Nein | Balken |
| Skala (z. B. 1–5, Beschriftung links/rechts) | `item_responses` | Verteilung, Mittelwert |
| Zahl (optional min/max) | `item_responses` | Anzahl, Mittelwert, Min, Max |
| Datum | `item_responses` | Liste |
| Text kurz / Text lang (max. 5000 Zeichen) | `item_responses` | Liste der Antworten |
| Abschnitt (Überschrift + Text, keine Antwort) | – | – |
| Neue Seite (Seitenumbruch) | – | – |

## Datenbank (Migration 0016)
- `list_items.kind` (Standard `choice`), `list_items.required` (bool), `list_items.config` (jsonb:
  Skala min/max/Beschriftungen, Zahl min/max).
- Neue Tabelle `item_responses (item_id, user_id, value, at)`, Schlüssel (item_id, user_id).
  In Datenauskunft und Kontolöschung aufnehmen.
- Listen-Einstellungen: `one_per_page` („Jede Frage auf eigener Seite“), `auto_advance`
  („Nach Antwort automatisch weiter“, Standard an), `thanks` (Dankestext, neuer Einstellungstyp
  `text`, max. 1000 Zeichen).

## Ausfüllen
- Seiten entstehen durch „Neue Seite“ oder, mit `one_per_page`, eine Frage pro Seite.
  Oben „Seite x von y“ (auch als Fortschrittsbalken mit Text), unten „Zurück“ und „Weiter“,
  auf der letzten Seite „Fertig“; danach Dankestext.
- Jede Antwort wird sofort gespeichert (kein Datenverlust beim Schließen).
- Pflichtfragen: „Weiter“/„Fertig“ prüft die Seite, Fehlermeldung an der Frage und
  Zusammenfassung oben (WCAG 3.3.1, 3.3.3).
- Automatisch weiter nur nach Tipp/Klick bei Einzelauswahl, Ja/Nein und Skala, nie bei
  Tastaturbedienung (WCAG 3.2.2); Hinweis oben; bei Mehrfachauswahl und Text immer „Weiter“.
- Verwaltung sieht weiterhin die ganze Liste (Ergebnisse, Tabelle, Diagramm, Export).
- Anonym/Geheim gelten auch für Textantworten.

## Pakete
1. Datenmodell, Fragearten im Editor, Beantworten in der bestehenden Ansicht, Auswertung, Export.
2. Seitenansicht (Seiten, Zurück/Weiter, Pflichtprüfung, Auto-weiter, Dankestext).
