# Fortschritt 2026-12-17 Mittag

Gemergt seit dem Fortschritt „früh“:
- PR 17–19: setup-server.sh fragt alles ab (Port 127.0.0.1:8087, Reverse Proxy), Mailserver am selben Host
  (TT_SMTP_ON_HOST, host-gateway), SMTP-Zeitlimit, Port 465 immer TLS.
- PR 20: Menü links eingeklappt (wie Notenscanner). PR 21: Einladungslink pro Liste (Konten sehen nur ihre Listen).
- PR 22: Erinnerung jetzt senden. PR 23: Lizenz Apache-2.0, CLAUDE.md, Mail-Benachrichtigungen (Migration 0003).
- PR 24: Mailvorlagen im Admin (Migration 0004, `internal/mailtpl`). PR 25: Aussehen (Migration 0005, `internal/branding`).

- PR 26: private Gruppen (Migration 0006, Recht `core.groups.own`, `internal/auth/mygroups.go`).
- PR 27: Web-App installieren (Menüpunkt, iPhone-Hinweis), Offline-Hinweis, Update-Prüfung beim Zurückkehren;
  nach Mail-Link-Anmeldung einmal pro Gerät Passkey anbieten (sonst im Profil unter „Passkeys“).

Sicherheitsprüfung 2026-12-17 (fokussiert, ohne Befund mit Handlungsbedarf):
- Anmelde-Links und Überprüfungs-Links nur als Hash gespeichert, einmalig, mit Ablauf; Einlösen nur per POST.
- Sitzungs-Cookie HttpOnly, SameSite=Strict, Secure bei https; CSRF-Header bei Schreibzugriffen; strenge CSP, HSTS.
- Oberfläche baut alles über DOM-APIs (kein innerHTML); CSV-Export neutralisiert Formeln.
- SQL nur mit Parametern; zusammengesetzte Teile sind feste Konstanten.
- Logo: nur PNG/JPEG, Größe und Pixel begrenzt, als PNG neu kodiert, eigene CSP mit sandbox.
- Mailvorlagen nur Text, Betreff einzeilig, Platzhalter geprüft. Farben per Regex und Kontrast geprüft.
- Private Gruppen: nur Ersteller/Admins, keine Rollen, Grenzen gegen Massenmails, keine Kontoauskunft.
- Bewusst so: Einladungs-Token liegt im Klartext in `lists.invite_token` (Verwaltung muss Link/QR wieder anzeigen);
  Abfragen sind begrenzt (300/min pro IP) und der Token ist lang und zufällig.

- PR 28: API-Anleitung `docs/api.md` (Schlüssel, Fehler, Beispiele für alle Listentypen). Die API deckt alle
  Listentypen schon ab (Test `TestOpenAPICoversRoutes`); offen für ein Wiki-Plugin wäre höchstens Einbetten per iframe
  (CSP frame-ancestors 'none', nur nach Absprache ändern).

- PR 29: „Weitere Einstellungen“ eingeklappt, Kontrollkästchen in einer Zeile (Prüfung in checkA11y), Anmeldedauer im
  Admin (Migration 0007: Passkey Standard 0 = bis Abmelden, Mail-Link 7 Tage), „Überall abmelden“ im Profil.
  Login-Seite bleibt unverändert (Martin).

- PR 30: Anleitung im Menü (`#/help`, Texte in i18n `help.sNN.*`, Anzahl in `help.count`). Bei neuen Funktionen
  die Anleitung ergänzen.

Offen für später (Martin): Backup; Test mit NVDA und VoiceOver durch Martin.
