# Fortschritt Kern-MVP (Stand 17.12.2026 nachts)

Branch `kern-mvp`. Alles aus `plan-kern-mvp.md` ist umgesetzt und getestet:
- Go-Tests gegen echtes PostgreSQL 19 (Anmeldung, CSRF, Rechte, Gruppen, Gäste, API-Schlüssel, Plätze unter Last, Spalten entfernen/wiederherstellen, CSV-Injection, OpenAPI deckt alle Routen ab, Manifest-Prüfung, Mail-Header).
- 7 Browser-Tests (Playwright) mit axe WCAG 2.2 AA in allen Ansichten, Dunkelmodus, Englisch, 320 px.
- Lokal: Docker-Laufzeitbild geprüft (read-only, nonroot). Der volle Docker-Build braucht Internet ohne Proxy (CI).

## Offen / nächste Schritte (Version 1)
- Rollen und Rechte pro Liste, Zeitplan (Veröffentlichung, Ablauf), Erinnerungsmails, Review-Link mit „alles korrekt“.
- Filter/Sortierung/Ansichten der Einträge; Wiederherstellen entfernter Spalten in der Oberfläche (API kann es).
- DSGVO: Datenauskunft/Löschen eigener Daten, Aufbewahrungsfristen.
- Lizenz festlegen (Vorschlag Apache-2.0). CLAUDE.md für das Repo vorschlagen (braucht Martins Freigabe).
- Nextcloud-Ordner: Pfad bei Martin erfragt (nicht unter Benutzerordner gefunden).
