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
