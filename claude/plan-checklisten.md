# Plan Checklisten (17.12.2026)

Martins Antworten 17.12. früh: Umfang wie vorgeschlagen, zusätzlich „n Personen müssen abhaken“, Zuweisung an Personen und Kommentare ja. Erinnerungen an Fälligkeiten später.

## Modell (allgemein, später auch für Umfragen/Terminfindung nutzbar)
- `list_items`: Punkte einer Liste (Titel, Beschreibung, Fälligkeit, Reihenfolge).
- `item_assignees`: zugewiesene Personen (per Mail-Adresse, nur vorhandene Konten).
- `item_marks`: Häkchen (wer, wann), je Person höchstens eins pro Punkt.
- `item_comments`: Kommentare (wer, wann, Text bis 2000 Zeichen).

## Regeln
- Listentyp `checklist` (Plugin `checklist`, Recht `checklist.create`), Einstellung `checks_needed`:
  1 = einmal für alle (Standard), n = n verschiedene Personen, 0 = jede Person für sich.
- Abhaken darf, wer die Liste sehen darf und angemeldet ist (Gäste, wenn die Liste Gäste erlaubt). Hat ein Punkt Zugewiesene, dürfen nur sie (und Verwaltende) abhaken; bei 0 gilt der Punkt nur für die Zugewiesenen.
- Namen der Abhakenden sehen Verwaltende/Einsehende, bei öffentlichen Einträgen alle.
- Punkte anlegen, ändern, sortieren, löschen: Verwaltende (core.list.edit). Löschen fragt nach.
- Kommentare: wer abhaken darf; eigene löschen, Verwaltende alle.
- Fortschritt „x von y erledigt“ in Liste und Übersicht. Export CSV, Drucken, QR wie bei Anmeldelisten.
- DSGVO: Auskunft enthält eigene Häkchen und Kommentare; Konto löschen entfernt eigene Kommentartexte, Häkchen bleiben anonym.
