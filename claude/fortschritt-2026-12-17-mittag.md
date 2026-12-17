# Fortschritt 2026-12-17 Mittag

Gemergt seit dem Fortschritt „früh“:
- PR 17–19: setup-server.sh fragt alles ab (Port 127.0.0.1:8087, Reverse Proxy), Mailserver am selben Host
  (TT_SMTP_ON_HOST, host-gateway), SMTP-Zeitlimit, Port 465 immer TLS.
- PR 20: Menü links eingeklappt (wie Notenscanner). PR 21: Einladungslink pro Liste (Konten sehen nur ihre Listen).
- PR 22: Erinnerung jetzt senden. PR 23: Lizenz Apache-2.0, CLAUDE.md, Mail-Benachrichtigungen (Migration 0003).
- PR 24: Mailvorlagen im Admin (Migration 0004, `internal/mailtpl`). PR 25: Aussehen (Migration 0005, `internal/branding`).

In Arbeit: private Gruppen (Martin 2026-12-17 10:29 freigegeben), Branch `private-gruppen`, Migration 0006:
- Recht `core.groups.own`; Gruppe mit `owner_id`, nur für Ersteller und Admins sichtbar, keine Rollen.
- Mitglieder per Mail und Name; Unbekannte bekommen ein eingeschränktes Konto (guest) und eine Mail (Vorlage `group_added`).
- Grenzen: 50 Gruppen pro Person, 200 Mitglieder, 100 neue Mitglieder pro Tag, 20 Speichervorgänge pro Minute.
- Mitglieder sehen einander nicht und können austreten (`DELETE /memberships/{id}`).
- Teilen mit einer privaten Gruppe nur durch ihren Ersteller (oder Admins); bestehende Zuordnungen bleiben beim Bearbeiten.
- Konto löschen entfernt eigene private Gruppen; Datenauskunft enthält sie.

Danach offen: nächstes Paket mit Martin klären.
