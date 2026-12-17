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

Druckansicht (PR #8, gemergt): Knopf „Drucken (auch als PDF)“ in der Liste; Druck-CSS blendet Bedienelemente aus und zeigt „Stand: Datum“. PDF über den Druckdialog des Browsers.

Branch `v1-konto-loeschen`: Konto löschen (Martin 17.12.: Einträge anonymisieren). `DELETE /api/v1/me` mit `{"confirm": eigene Mail}`.
- Konto bleibt als `kind='deleted'` ohne Name, Mail `deleted-<id>@deleted.invalid`, gesperrt; Sitzungen, Passkeys, Schlüssel, Gruppen, Rollen, Reviews, Login-Links und ungesendete Mails werden gelöscht, gesendete Mails anonymisiert.
- Einträge bleiben; Werte von Text- und Mail-Spalten werden entfernt (können Namen enthalten; Martin bestätigt 17.12.), Auswahl/Zahl/Datum/Häkchen bleiben. Anzeige „Gelöschtes Konto“.
- Wer noch eigene Listen besitzt, muss sie vorher löschen. Der letzte Admin kann sich nicht löschen.
- Die Mail-Adresse ist danach frei; ein neues Konto sieht die alten Einträge nicht.

Ausprobieren auf dem eigenen Rechner (PR #10): `docker-compose.local.yml` (Image von ghcr.io, http://localhost:8080, Mails als .eml in `./mails`, Anmeldung offen) und README-Abschnitt. Lokal durchgespielt.

QR-Code (PR #11, gemergt): QR-Code pro Liste für Verwaltende (Wunsch Martin 17.12.). `GET /api/v1/lists/{id}/qr.svg` (`?download=1` als Datei), Bibliothek `github.com/boombuler/barcode` v1.2.0 (MIT, ohne Abhängigkeiten). Seite `#/l/<id>/qr`: QR-Bild mit Link als Alternativtext, Link kopieren, Teilen (Web Share, wo vorhanden), Per Mail senden (mailto), Drucken, Herunterladen (SVG).

Branch `v1-aufbewahrung`: Aufbewahrungsfristen (empfohlene Variante, Karte an Martin offen): Tabelle `retention` (Papierkorb 30, Protokoll 365, Mails 90 Tage), in der Verwaltung einstellbar (`GET/PUT /api/v1/retention`). Stündliche Bereinigung `lists.Purge`: Listen im Papierkorb samt Einträgen, Protokoll, Empfänger/Betreff gesendeter oder aufgegebener Mails, gelöschte Konten ohne Bezug. Papierkorb in der Verwaltung mit „Wiederherstellen“ (`GET /api/v1/trash`, `POST /api/v1/trash/{id}/restore`); gehört die Liste einem gelöschten Konto, wird der Admin Eigentümer.

## Offen / nächste Schritte (Version 1)
- Nächster Listentyp: Checklisten (Umfang erst mit Martin besprechen).
- Lizenz festlegen (Vorschlag Apache-2.0). CLAUDE.md für das Repo vorschlagen (braucht Martins Freigabe).
- Branches `kern-mvp` und `v1-zeitplan-review` auf GitHub löschen (Proxy verbietet es hier, Martin macht es).

## Stand bei der Pause (17.12.2026, 03:00 Wiener Zeit)
- main enthält PR #1 bis #11. PR #12 (Aufbewahrung, Papierkorb) ist grün und wartet nur auf Martins Antwort zu den Fristen (Karte, empfohlen: im Admin einstellbar). Danach mergen.
- Vorschlag Checklisten an Martin gestellt (Punkte mit Fälligkeit, Abhaken mit Wer/Wann, pro Liste gemeinsam oder pro Person, Fortschritt, Export/Druck/QR); Antwort offen, erst danach bauen.
- Hinweis Git: `git fetch origin +main:refs/remotes/origin/main` (keine fetch-Refspec im Klon).

## 17.12. Vormittag
- Server-Betrieb (PR #13, gemergt): `scripts/setup-server.sh`, `.env` mit `TT_HOST`, `TT_ADMIN_EMAIL`, SMTP; Caddy für HTTPS (Profil `https`).
- Checklisten (PR #14, gemergt): nach `claude/plan-checklisten.md`. Listentyp-Eigenschaft `model: items` im Manifest; Tabellen `list_items`, `item_assignees`, `item_marks`, `item_comments`; API unter `/lists/{id}/items`; Oberfläche `showChecklist`.
- Martin 17.12. 08:42: Umfrage und Terminfindung genau wie vorgeschlagen.
- Branch `v1-termine`: Terminfindung (Plugin `dates`, `model: dates`). `list_items.starts_at/ends_at/chosen`, `item_marks.answer` (yes/maybe/no), Antworten `PUT …/items/{iid}/answer`, Festlegen `POST …/choose` (Mail mit Kalenderdatei an alle, die geantwortet haben; `mail_outbox.ics`), `GET …/event.ics`.
- Terminfindung (PR #15) gemergt.
- Branch `v1-umfragen`: Umfragen (Plugin `poll`, `model: poll`, Einstellungen `multiple`, `results_after_close`, `anonymous`). Abstimmen über `PUT …/items/{iid}/check`; bei einer Antwort ersetzt die neue Stimme die alte. Solange Ergebnisse verborgen sind, liefert die API für Nicht-Verwaltende nur die eigene Stimme (Zahlen 0). Anonym: Namen nur für Verwaltende; Kommentare bei Umfragen abgelehnt (`err.no_comments`), weil sie Abstimmende verraten würden. Oberfläche `showPoll`.
- Danach offen: nächstes Paket mit Martin klären.
