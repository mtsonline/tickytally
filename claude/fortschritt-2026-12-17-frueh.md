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

Rollen-Umbau (PR #5, gemergt): Rechte nur über Rollen, siehe `entscheidungen-2026-12-17-nacht.md`.
- Tabellen `roles` und `role_members` ersetzen `grants` und `list_roles` (direkt in 0001, noch kein Release).
- Admin: Abschnitt „Rollen“ (global und Listen-Vorlagen), Benutzer und Gruppen bekommen globale Rollen.
- Liste: Seite „Rollen“ (`#/l/<id>/roles`): Rolle an Person (Mail) oder Gruppe vergeben, eigene Rollen der Liste.
- Hinweis Umgebung: nach Neustart der Cloud-Umgebung Docker so starten: `containerd &`, dann `dockerd --containerd=/run/containerd/containerd.sock &`; Postgres-Image über `mirror.gcr.io/library/postgres:19` (Docker Hub limitiert).

Entfernte Spalten (PR #6, gemergt): entfernte Spalten merkt sich die Liste (`removed_columns`), im Editor „Entfernte Spalten“ mit „Wiederherstellen“; die Werte kommen zurück.

Datenauskunft (PR #7, gemergt): „Meine Daten herunterladen“ im Profil (`GET /api/v1/me/export`, JSON, ohne Geheimnisse, wird protokolliert).
Martin entschied 17.12. 01:05: Beim Löschen eines Kontos werden die Einträge anonymisiert (bleiben ohne Name/Mail), Konto, Passkeys und Schlüssel werden gelöscht. Danach Aufbewahrungsfristen (Papierkorb, Protokoll) klären.

Branch `v1-drucken` (PR #8): Druckansicht „Drucken (auch als PDF)“ statt eigener PDF-Erzeugung: der Browser erzeugt ein barrierearmes PDF, gedruckt wird die aktuelle Ansicht ohne Bedienelemente, mit Stand-Datum.

## Offen / nächste Schritte (Version 1)
- DSGVO: Konto löschen (nach Martins Entscheidung), Aufbewahrungsfristen.
- Lizenz festlegen (Vorschlag Apache-2.0). CLAUDE.md für das Repo vorschlagen (braucht Martins Freigabe).
- Branches `kern-mvp` und `v1-zeitplan-review` auf GitHub löschen (Proxy verbietet es hier, Martin macht es).
