# Plan Kern-MVP (freigegeben 16.12.2026)

## Umfang
- Go-Einzelprogramm, liefert Frontend aus (eingebettet), PostgreSQL, automatische Migrationen.
- Anmeldung: Anmelde-Link per Mail (einmalig, 15 Minuten, Bestätigung per Klick auf der Seite), danach Passkey.
- Benutzer und Gruppen; Administrator-Recht und Recht „Listen anlegen“.
- Plugin-Registry: jedes Plugin hat `plugin.json` (per JSON-Schema geprüft) und registriert Listentypen und Rechte. Unbekannte Rechte werden abgelehnt.
- Listen-Engine (allgemein) + Plugin „Anmeldeliste“: Spalten, Plätze pro Person (min./max.), Gesamtplätze, Sichtbarkeit (öffentlich, angemeldet, Gruppen), Eintragen ohne Konto pro Liste.
- Übersicht für Ersteller, CSV-Export mit wählbaren Spalten.
- API `/api/v1` mit API-Schlüsseln, OpenAPI-Beschreibung.
- Frontend: PWA ohne Build-Schritt (wie Notenscanner), Selbst-Update über Service Worker, Deutsch/Englisch.
- Tests: Go-Tests gegen echtes PostgreSQL, Browser-Tests mit Playwright und axe (WCAG 2.2 AA).
- CI (GitHub Actions), Renovate, Docker-Image, docker-compose.

## Später (Version 1 und danach)
Rollen und Rechte pro Liste, Zeitplan mit Veröffentlichung/Ablauf/Erinnerungen, Review-Link, Filter und Ansichten, Checklisten, Umfragen, Terminfindung, PDF-Export.
