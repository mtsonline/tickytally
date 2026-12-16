# Fortschritt Version 1, Teil 1 (Stand 17.12.2026 früh)

Kern-MVP ist gemergt (PR #1). Branch `v1-zeitplan-review`:
- Zeitplan je Liste: „Veröffentlichen ab“ (bis dahin nur für Verwaltende sichtbar) und „Läuft ab am“ (danach keine Einträge/Änderungen).
- Bis zu 3 Erinnerungsmails vor dem Ablauf (Minuten/Stunden/Tage, max. 60 Tage) an Eingetragene und Gruppenmitglieder. Jeder Zeitpunkt wird genau einmal gesendet; Zeitpunkte, die beim Speichern schon vorbei sind, werden nicht nachgeholt. Hintergrundprüfung jede Minute.
- Review-Link per Mail (an alle mit Einträgen oder an eine Person, 30 Tage gültig, ohne Anmeldung): eigene Einträge prüfen, ändern, „Alles korrekt“. Eine Änderung hebt die Bestätigung auf. Neuer Link ersetzt den alten.
- Übersicht markiert Listen, in denen alle bestätigt haben („alles bestätigt“, als Text).
- Tests: Go (Zeitplan, Erinnerungen, Review), Browser-Test mit axe (Editor, Review-Dialog, Review-Seite, Dunkelmodus). OpenAPI ergänzt.

## Offen / nächste Schritte (Version 1)
- Rollen und Rechte pro Liste.
- Filter/Sortierung/Ansichten der Einträge; Wiederherstellen entfernter Spalten in der Oberfläche (API kann es).
- DSGVO: Datenauskunft/Löschen eigener Daten, Aufbewahrungsfristen.
- PDF-Export.
- Lizenz festlegen (Vorschlag Apache-2.0). CLAUDE.md für das Repo vorschlagen (braucht Martins Freigabe).
- Branch `kern-mvp` auf GitHub löschen (Proxy verbietet es hier, Martin macht es).
