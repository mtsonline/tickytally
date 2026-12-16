# Fortschritt Version 1, Teil 1 (Stand 17.12.2026 früh)

Kern-MVP gemergt (PR #1), Zeitplan/Erinnerungen/Review gemergt (PR #2):
- Zeitplan je Liste: „Veröffentlichen ab“ (bis dahin nur für Verwaltende sichtbar) und „Läuft ab am“ (danach keine Einträge/Änderungen).
- Bis zu 3 Erinnerungsmails vor dem Ablauf (Minuten/Stunden/Tage, max. 60 Tage) an Eingetragene und Gruppenmitglieder. Jeder Zeitpunkt wird genau einmal gesendet; Zeitpunkte, die beim Speichern schon vorbei sind, werden nicht nachgeholt. Hintergrundprüfung jede Minute.
- Review-Link per Mail (an alle mit Einträgen oder an eine Person, 30 Tage gültig, ohne Anmeldung): eigene Einträge prüfen, ändern, „Alles korrekt“. Eine Änderung hebt die Bestätigung auf. Neuer Link ersetzt den alten.
- Übersicht markiert Listen, in denen alle bestätigt haben („alles bestätigt“, als Text).
- Tests: Go (Zeitplan, Erinnerungen, Review), Browser-Test mit axe (Editor, Review-Dialog, Review-Seite, Dunkelmodus). OpenAPI ergänzt.

Rollen pro Liste (PR #3, gemergt, wird umgebaut, siehe unten):
- Gruppen bekommen je Liste die Rolle „verwalten“ (Liste und alle Einträge ändern, Überprüfung senden) oder „einsehen“ (alle Einträge mit Mail sehen, exportieren, Überprüfungsstand sehen).
- Löschen der Liste und Ändern der Rollen nur Eigentümer oder Admin. Ohne `roles` im PUT bleiben die Rollen.
- Wer nicht verwaltet, sieht `group_ids` und `roles` nicht mehr (auch nicht über den Review-Link).

Branch `v1-ansichten` (PR #4): Einträge durchsuchen, sortieren, Tabelle/Karten (Einstellung pro Liste im localStorage), Status-Filter in der Übersicht. Alles im Browser, keine API-Änderung.

## Entscheidung Martin 16.12.2026 23:36 (Rollen)
Rollen frei anlegbar mit flexiblen Rechten, global und pro Liste. Personen und Gruppen werden pro Liste einer Rolle zugeordnet. Keine Einzelrechte mehr: auch globale Rechte (Admin, Listen anlegen) laufen nur über Rollen. Plan: fester Rechte-Katalog, Vorlagen „Mitverwaltung“ und „Einsicht“, Personen per Mail-Adresse zuordnen (keine Benutzerliste für Nicht-Admins).

## Offen / nächste Schritte (Version 1)
- Rollen-Umbau nach obiger Entscheidung (nächster PR).
- Wiederherstellen entfernter Spalten in der Oberfläche (API kann es).
- DSGVO: Datenauskunft/Löschen eigener Daten, Aufbewahrungsfristen.
- PDF-Export.
- Lizenz festlegen (Vorschlag Apache-2.0). CLAUDE.md für das Repo vorschlagen (braucht Martins Freigabe).
- Branches `kern-mvp` und `v1-zeitplan-review` auf GitHub löschen (Proxy verbietet es hier, Martin macht es).
