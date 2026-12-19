# Fortschritt 2026-12-19 Mittag

Auftrag Martin 2026-12-19 11:55 (Dialoge, Verlassen-Warnung, Meldungen, Push-Frage).

## Gebaut (Branch `dialoge`, UI-Version 52)
- Dialoge im noch nicht gespeicherten Listen-Formular (Punkte, Termine, Fragen, Antworten,
  Auswahlmöglichkeiten, Antwortoptionen): Knöpfe „Abbrechen“ + „Hinzufügen“ (neu) bzw.
  „Übernehmen“ (ändern). Dialoge in der fertigen Liste speichern sofort und heißen weiter „Speichern“.
- Verlassen mit ungespeicherten Änderungen im Listen-Formular: Dialog „Änderungen speichern?“
  (Speichern / Verwerfen / Weiter bearbeiten). Beim Schließen des Tabs/der App die Browser-Warnung
  (beforeunload; eigener Text dort technisch nicht möglich).
- Update-Hinweise sind modale Dialoge mit Überschrift („Neue Version verfügbar“, „Tickytally
  aktualisiert“), Fokus auf dem Knopf, Fokusfalle durch showModal. Leiste #update entfernt.
- Push: Abo heilt sich selbst (notify.heal beim Start und wenn die App sichtbar wird, höchstens alle
  10 Minuten); Hintergrund: iOS verwirft Push-Abos teils nach Service-Worker-Updates.
- Meldungen: Fehler role=alert, Hinweise über #live (polite) – war schon überall so.

## Offen / Ideen
- Verlassen-Warnung auch für Profil/Admin-Formulare (bisher nur Listen-Formular).

## Nachmittag (Martin 13:16 / 13:21)
- PR 68 gemergt: Push-Dringlichkeit je Gerät (Profil) + Standard im Admin (Migration 0022, Standard „high“).
- Branch `sortierung` (Migration 0023 entries.position, UI 55):
  - Anmeldelisten: Sortierung „Reihenfolge der Verwaltung“; Verwaltung schiebt mit „Nach oben/Nach unten
    Eintrag n“ (nur bei dieser Sortierung, aufsteigend). `POST /lists/{id}/entries/{eid}/move` tauscht die
    Schlüssel (coalesce(position, id)), neue Einträge kommen ans Ende; Warteliste unverändert.
  - `Entry.nr`: Platz in dieser Reihenfolge, nur für Personen, die alle Einträge sehen.
  - Einstellung `sort_fixed` (Anmelde-, Checklisten): keine Sortierauswahl, Spaltenköpfe ohne Sortierknopf.
  - Einstellung `numbered` (alle Typen): Spalte „Nr.“ bzw. „1. Titel“; Abschnitte/Seitenumbrüche ohne Nummer.
- CSV-Export (Martin 15:36): bei „Nummerierte Liste“ Spalte „Nr.“ zuerst, bei Nummer oder fester Reihenfolge in Reihenfolge der Verwaltung (Warteliste am Ende); Checklisten/Umfragen: „Nr.“ zuerst. Admin-Test wartet nach „Logo entfernen“ auf das Neuzeichnen (Wackler).
