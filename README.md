# Tickytally

Barrierefreie Web-App für Anmeldelisten, Checklisten, Terminfindung, Umfragen und Abstimmungen.
Klein, sicher, erweiterbar über Plugins. Oberfläche auf Deutsch und Englisch, WCAG 2.2 AA.

## Funktionen

- **Anmeldung ohne Passwort:** Anmelde-Link per Mail (gilt einmal und 15 Minuten, wird erst
  durch einen Klick auf der Seite eingelöst, damit Mail-Scanner ihn nicht verbrauchen) und
  **Passkeys** (Fingerabdruck, Gesicht, Geräte-PIN). Den Mail-Link braucht man dann nur auf neuen Geräten.
- **Single Sign-on (optional, in der Verwaltung unter „Anmeldung“):** OpenID Connect (Keycloak, Microsoft Entra ID,
  Authentik …; Code-Flow mit PKCE, Nonce, an den Browser gebundener State) und Anmeldung über einen vorgeschalteten
  Proxy (Kopfzeile wie `Remote-User`, nur von eingetragenen Proxy-Adressen). Vorhandene Konten werden wahlweise über die
  bestätigte Mail-Adresse oder über den (freiwilligen) Benutzernamen verknüpft; ob Unbekannte ein Konto bekommen (keins, eingeschränkt, voll) und welche
  Mail-Domänen erlaubt sind, ist einstellbar. Der OIDC-Knopf erscheint nur, wenn OIDC eingeschaltet ist; die Texte
  des OIDC- und des Passkey-Knopfs sind frei wählbar. Redirect-URI beim Anbieter: `<TT_BASE_URL>/api/v1/auth/oidc/callback`.
  Gruppen aus einem Claim (z. B. `groups`, optional nur bestimmte) werden bei jeder Anmeldung übernommen und sind dann
  schreibgeschützt; gleichnamige Gruppen aus Tickytally werden nie übernommen. Abmelden beim Anbieter (RP-Initiated
  Logout, Rückkehr-Adresse `<TT_BASE_URL>/`) ist einschaltbar; Abmelden durch den Anbieter (Back-Channel Logout) unter
  `<TT_BASE_URL>/api/v1/auth/oidc/backchannel-logout`.
- **Verzeichnis-Abgleich (optional, Verwaltung > „Verzeichnis (LDAP)“):** Personen und Gruppen aus LDAP oder Active
  Directory (ldaps:// oder StartTLS, eigenes CA-Zertifikat möglich; unverschlüsselt nur zum eigenen Rechner). Filter,
  Attribute (stabile ID wie `entryUUID`/`objectGUID`, Mail, Name, optional Benutzername wie `uid`/`sAMAccountName`) und Gruppen (über `memberOf` oder Gruppensuche)
  sind einstellbar, ebenso der Abstand der Läufe. Vorschau ohne Änderungen; Konten, die im Verzeichnis fehlen, werden
  auf Wunsch gesperrt (mit Obergrenze in Prozent) und kommen sie zurück, wieder freigegeben. Ein neuer Eintrag mit
  derselben Adresse bekommt ein so gesperrtes Konto erst, wenn die Verwaltung es entsperrt. Gruppen aus dem Verzeichnis
  sind in Tickytally schreibgeschützt (Name, Mitglieder), Rollen bleiben frei zuweisbar. Passwörter liest der Abgleich nie.
- **Anmeldelisten:** Spalten frei festlegen (Text, Zahl, E-Mail, Datum, Ja/Nein, Auswahl;
  Pflichtfelder), Einträge pro Person (min./max.), Plätze insgesamt, öffnen/schließen.
- **Checklisten:** Punkte mit Beschreibung, Fälligkeit und zugewiesenen Personen; abhaken einmal für alle,
  von n verschiedenen Personen oder von jeder Person für sich; Kommentare je Punkt; Fortschritt in der Übersicht.
- **Terminfindung:** Termine vorschlagen (Beginn, optional Ende und Notiz, oder ganze Tage ohne Uhrzeit), alle antworten mit Ja, Vielleicht oder Nein,
  der beste Termin ist markiert; beim Festlegen bekommen alle, die geantwortet haben, eine Mail mit Kalenderdatei.
- **Umfragen:** einfach (alle Punkte mit denselben Antworten, Standard Ja, Vielleicht, Nein) oder komplex
  (jeder Punkt mit eigenen Antworten und Fragearten wie Skala, Schieberegler, Zahl, Datum, Text); auf Wunsch
  Mehrfachauswahl, Plätze pro Punkt und Punkte von anderen.
- **Fragebogen:** Fragen mit Fragearten, Abschnitten und Seitenumbrüchen, ausgefüllt Seite für Seite mit „Zurück“
  und „Weiter“, Pflichtfragen, auf Wunsch jede Frage auf eigener Seite und automatisch weiter, Dankestext am Ende.
- **Abstimmungen:** Die Verwaltenden geben die Antworten vor; eine oder mehrere Antworten erlaubt, Rangfolge oder Punkteverteilung,
  Ergebnisse sofort oder erst nach dem Ende, auf Wunsch anonym (dann sehen nur die Verwaltenden die Namen, Kommentare gibt es nicht).
- **QR-Code** pro Liste zum Teilen, Mailen, Drucken; **Druckansicht** (auch als PDF).
- **Wer sieht was:** öffentlich (Link), alle Angemeldeten oder bestimmte Gruppen.
  **Eintragen ohne Konto** pro öffentlicher Liste einschaltbar (Bestätigung per Mail-Link).
  Teilnehmende sehen nur ihre eigenen Einträge, außer die Liste erlaubt mehr; Mail-Adressen sieht nur, wer die Liste verwaltet.
- **Übersicht** für Ersteller, wer noch zu wenige Einträge hat, **CSV-Export** mit wählbaren Spalten.
- **Benutzer, Gruppen und Rollen**, Sperren von Konten. Rechte gibt es nur über Rollen: frei anlegbar,
  global (z. B. Administration, Listen anlegen) oder für Listen. In jeder Liste bekommen Personen (per Mail-Adresse)
  und Gruppen eine Rolle; Listen können eigene Rollen haben. Niemand vergibt mehr Rechte, als er selbst hat.
- **Einträge durchsuchen, sortieren** (Spaltenköpfe oder Auswahlfeld) und als **Tabelle oder Karten** ansehen;
  die Ansicht merkt sich das Gerät pro Liste. Die Übersicht filtert nach Status (offen, geschlossen, geplant, alles bestätigt).
- **Zeitplan:** Veröffentlichen ab, Ablaufdatum und bis zu 3 Erinnerungsmails vor dem Ablauf.
- **Erinnerung jetzt senden:** an alle, die zur Liste gehören (Gruppen, Rollen ohne Verwaltung, Eingeladene), aber noch
  nicht reagiert haben (Anmeldeliste: zu wenige Einträge, Terminfindung: keine Antwort, Abstimmung: keine Stimme); höchstens einmal pro Stunde.
- **Benachrichtigungen per Mail:** bei einer Zuweisung in einer Checkliste, wenn eine Abstimmung endet (an alle, die
  abgestimmt haben), Erinnerungen vor dem Listenende passend zum Listentyp (keine Antwort, keine Stimme, zu wenige Einträge).
- **Mailvorlagen:** Admins passen in der Verwaltung Betreff und Text jeder Mail pro Sprache an (nur Text, Platzhalter
  wie `{{title}}` und `{{link}}`; `{{link}}` ist Pflicht) und können jederzeit auf den Standardtext zurücksetzen.
- **Aussehen:** Admins legen in der Verwaltung den Namen der Seite, die Akzentfarben für hell und dunkel (nur mit
  Kontrast von mindestens 4,5 zu 1) und ein Logo fest (PNG oder JPEG, wird als PNG neu gespeichert, ohne Metadaten).
- **Private Gruppen:** Personen mit dem Recht „Eigene Gruppen anlegen“ stellen sich Gruppen zusammen (Mail und Name;
  wer noch kein Konto hat, bekommt ein eingeschränktes Konto und eine Mail). Nur sie und die Verwaltung sehen die Gruppe,
  Mitglieder können austreten. Mit der Gruppe geteilte Listen gehören allen Mitgliedern (auch Erinnerungen).
- **Einladungslink** pro Liste (auch im QR-Code): Personen ohne Konto können sich darüber registrieren und sehen dann nur
  die Listen, zu denen sie eingeladen wurden, und öffentliche Listen.
- **Überprüfung per Mail-Link:** Teilnehmende prüfen ihre Einträge ohne Anmeldung, ändern sie bei Bedarf
  und bestätigen mit „Alles korrekt“. Listen, in denen alle bestätigt haben, sind in der Übersicht markiert.
- **Datenschutz (DSGVO):** im Profil „Meine Daten herunterladen“ (JSON) und „Konto löschen“ (Einträge bleiben anonym);
  Aufbewahrungsfristen und Papierkorb mit Wiederherstellen in der Verwaltung.
- **Protokoll:** Wer wann was geändert hat (vorher und nachher) und welche Mails an wen gingen (nur Empfänger und
  Betreff), in der Verwaltung unter „Protokoll“ mit Filtern und CSV-Export. Einsehen dürfen Admins und Rollen mit dem
  Recht „Änderungsprotokoll und gesendete Mails einsehen“; jedes Einsehen wird selbst protokolliert.
- **API** `/api/v1` mit API-Schlüsseln für andere Programme (Beschreibung: `/api/v1/openapi.json`, Anleitung mit
  Beispielen für alle Listentypen: `docs/api.md`). Schlüssel können ablaufen und auf „nur lesen“ beschränkt sein.
- **Nichts geht verloren:** Löschen einer Liste = Papierkorb; Werte entfernter Spalten bleiben gespeichert;
  jede Änderung steht mit Vorher/Nachher im Änderungsprotokoll.
- **Selbst-Update** auf den Geräten (PWA mit Service Worker), Abhängigkeiten über Renovate.

## Ausprobieren auf dem eigenen Rechner

Braucht nur [Docker Desktop](https://www.docker.com/products/docker-desktop/) (Windows, macOS) oder Docker
mit Compose (Linux). Keine Domain, kein Mailserver: Mails landen als Dateien im Ordner `mails`.

1. Die Datei `docker-compose.local.yml` in einen leeren Ordner legen und dort eine Eingabeaufforderung
   (Terminal) öffnen. Unter Linux vorher `mkdir -m 777 mails`.
2. Starten: `docker compose -f docker-compose.local.yml up -d`
3. Ersten Administrator anlegen:
   `docker compose -f docker-compose.local.yml run --rm app admin du@example.com "Dein Name"`
4. Im Browser **http://localhost:8087** öffnen (genau diese Adresse, nicht 127.0.0.1), die Mail-Adresse
   eingeben und „Anmelde-Link senden“ wählen.
5. Im Ordner `mails` die neueste `.eml`-Datei öffnen (Doppelklick öffnet das Mailprogramm) und den Link
   anklicken. Danach kann im Profil ein Passkey angelegt werden.

Neue Version holen: `docker compose -f docker-compose.local.yml up -d` (lädt das Image jedes Mal neu).
Beenden: `docker compose -f docker-compose.local.yml down`, alles samt Daten löschen: zusätzlich `-v`.
Weitere Personen können sich mit beliebigen Adressen anmelden; ihre Mails liegen ebenfalls in `mails`.

## Betrieb auf dem Server (Docker)

Voraussetzungen: Linux-Server mit Docker und Compose, eine Domain, deren DNS auf den Server zeigt,
ein Mail-Zugang (SMTP) beim vorhandenen Mailserver und entweder freie Ports 80 und 443 oder ein
vorhandener Reverse Proxy.

```bash
git clone https://github.com/mtsonline/tickytally.git && cd tickytally
./scripts/setup-server.sh   # fragt Domain, Administrator, Mail-Zugang, Port und Reverse Proxy ab, legt .env an
docker compose up -d
```

Das Skript lässt sich jederzeit erneut ausführen, um Werte zu ändern: die bisherigen Werte sind die
Vorgaben, die alte `.env` wird als `.env.bak-<Zeitpunkt>` gesichert, das Datenbank-Passwort bleibt gleich.

Dann `https://<TT_HOST>` öffnen und mit der Administrator-Adresse per Anmelde-Link anmelden. Diese Adresse
wird beim ersten Start Administrator (nur solange es keinen gibt).

- **Ohne eigenen Reverse Proxy:** Caddy holt das HTTPS-Zertifikat automatisch (Ports 80 und 443).
- **Mit eigenem Reverse Proxy** (nginx, Apache, Traefik …): ihn für die Domain auf `http://127.0.0.1:8087`
  weiterleiten lassen (Port im Skript wählbar, `TT_PORT`), mit den Headern `Host` und `X-Forwarded-For`.
  Passkeys brauchen HTTPS und einen Domainnamen. HTTP/2 einschalten, damit die App schnell lädt
  (nginx ab 1.25.1: `http2 on;`, davor `listen 443 ssl http2;`).

**Mailserver auf demselben Server** (z. B. Postfix): Im Container ist `localhost` der Container selbst.
Das Skript fragt deshalb, ob der Mailserver hier läuft, und lässt dann seinen Namen (der zum Zertifikat
passt, z. B. `mail.example.com`) im Container auf den Server zeigen (`TT_SMTP_ON_HOST`, Docker `host-gateway`).
Der Mailserver muss dafür auch auf der Docker-Brücke lauschen (Postfix: `inet_interfaces = all`), und eine
Firewall muss die Docker-Netze zulassen, z. B. `ufw allow from 172.16.0.0/12 to any port 587 proto tcp`.

**Sicherheit der Container:** Die App läuft als unprivilegierter Benutzer `nonroot` (UID 65532) in einem
Distroless-Image ohne Shell, mit schreibgeschütztem Dateisystem, ohne Linux-Capabilities und mit
`no-new-privileges`.

**Updates:** `git pull && docker compose up -d` (holt auch das neueste Image). Nach jedem grünen Stand auf
`main` baut GitHub das Image `ghcr.io/mtsonline/tickytally`; die Geräte laden die neue Oberfläche selbst.
Migrationen laufen beim Start automatisch.

**Updates von Version 0.7 oder älter:** Seit 0.8.0 braucht die App den Schlüssel `TT_SECRET_KEY`. Vor dem Update einmal
`./scripts/setup-server.sh` ausführen (Enter übernimmt die bisherigen Werte), das Skript erzeugt ihn. Beim nächsten Start
wird alles verschlüsselt, was bisher lesbar in der Datenbank stand. In älteren Sicherungen steht es weiter lesbar:
diese löschen oder Client-Secret und LDAP-Passwort beim Anbieter erneuern.

### Sicherung

Zwei Dinge sichern, und zwar **getrennt voneinander**:

1. **Datenbank:** `docker compose exec -T db pg_dump -U tickytally -Fc tickytally > tickytally.dump`
   (Wiederherstellen mit `pg_restore`).
2. **`.env`**, vor allem `TT_SECRET_KEY`, zum Beispiel im Passwort-Manager.

Mit dem Schlüssel sind in der Datenbank verschlüsselt (AES-256-GCM): das Client-Secret für OpenID Connect, das Passwort
für das Verzeichnis, der Schlüssel für Mitteilungen, Texte und Links wartender Mails und Mitteilungen und die Daten
laufender Anmeldungen über OpenID Connect. Eine Kopie der Datenbank allein genügt nicht, um sie zu lesen.

### Schlüssel wechseln

1. In `.env` den bisherigen Wert von `TT_SECRET_KEY` nach `TT_SECRET_KEY_OLD` kopieren und bei `TT_SECRET_KEY` einen
   neuen eintragen (`openssl rand -base64 32`).
2. `docker compose up -d`. Beim Start wird alles neu verschlüsselt; das Log meldet `secrets in the database encrypted`.
3. `TT_SECRET_KEY_OLD` wieder leeren, den neuen Schlüssel sichern, nochmals `docker compose up -d`.

**Schlüssel verloren:** Die App startet dann nicht, damit nichts unbemerkt fehlt. Listen, Konten und Einträge sind nicht
betroffen. Einen neuen Schlüssel eintragen und die unlesbaren Werte mit `docker compose exec db psql -U tickytally` löschen:

```sql
UPDATE login_settings SET oidc_client_secret = '';
UPDATE directory_settings SET bind_password = '';
UPDATE sessions SET oidc_id_token = NULL;
DELETE FROM oidc_states;
DELETE FROM mail_outbox WHERE body <> '';
DELETE FROM push_outbox;
DELETE FROM push_subscriptions;
DELETE FROM push_keys;
```

Danach Client-Secret und LDAP-Passwort in der Verwaltung neu eingeben. Mitteilungen muss jede Person im Profil neu
erlauben, wartende Mails gehen verloren.

Mails gehen per SMTP-Submission an den vorhandenen Mailserver; die App hat einen eigenen Postausgang in der
Datenbank und versucht es bei Fehlern erneut. Nach dem Versand wird der Mailtext gelöscht, damit keine
Anmelde-Links gespeichert bleiben. Die Datenbank hängt nur im internen Docker-Netz.

### Einstellungen (Umgebungsvariablen)

| Variable | Bedeutung |
|---|---|
| `TT_DATABASE_URL` | PostgreSQL-Verbindung |
| `TT_BASE_URL` | öffentliche Adresse, `https://…` (http nur für `localhost`) |
| `TT_SMTP_URL` | `smtp://user:pass@host:587` (STARTTLS Pflicht), `smtps://…:465` (Port 465 spricht immer gleich TLS); `file:///ordner` nur zum Entwickeln |
| `TT_MAIL_FROM` | Absender, z. B. `listen@example.com` oder `Tickytally <listen@example.com>` |
| `TT_MAIL_NAME` | optional: Name des Absenders, den Mailprogramme statt der Adresse zeigen (ersetzt einen Namen in `TT_MAIL_FROM`) |
| `TT_REGISTRATION` | `open`: jede Adresse kann ein Konto anlegen; sonst nur angelegte Konten |
| `TT_TRUST_PROXY` | `true` hinter einem Reverse Proxy (Adresse für Begrenzungen aus `X-Forwarded-For`) |
| `TT_SECRET_KEY` | Schlüssel für die Geheimnisse in der Datenbank, 32 Byte als base64 (Pflicht); oder `TT_SECRET_KEY_FILE` mit dem Pfad einer Datei |
| `TT_SECRET_KEY_OLD` | nur beim Wechsel: der bisherige Schlüssel; oder `TT_SECRET_KEY_OLD_FILE` |
| `TT_LISTEN` | Adresse des Servers, Standard `:8080` |
| `TT_ADMIN_EMAIL` | wird beim Start Administrator, solange es noch keinen gibt |
| `TT_OIDC_CLIENT_SECRET` | optional: Client-Secret für OpenID Connect; gilt statt des Secrets aus der Verwaltung (liegt dann nicht in der Datenbank); nur zusammen mit `TT_OIDC_ISSUER` |
| `TT_OIDC_ISSUER` | Pflicht zu `TT_OIDC_CLIENT_SECRET`: Adresse des Anbieters. Nur dorthin geht das Secret, in der Verwaltung ist sie nicht änderbar. Fehlt sie, ist die Anmeldung über OpenID Connect aus |
| `TT_LDAP_BIND_PASSWORD` | optional: Passwort des Dienstkontos für den Verzeichnis-Abgleich; gilt statt des Passworts aus der Verwaltung; nur zusammen mit `TT_LDAP_URL` |
| `TT_LDAP_URL` | Pflicht zu `TT_LDAP_BIND_PASSWORD`: Adresse des Verzeichnisses, z. B. `ldaps://ldap.example.com`. Nur dorthin geht das Passwort, in der Verwaltung ist sie nicht änderbar. Fehlt sie, ruht der Abgleich |
| `TT_HOST` | nur in `.env` für Compose: Domain ohne `https://`, daraus wird `TT_BASE_URL` |
| `TT_PORT` | nur in `.env` für Compose: Port auf 127.0.0.1, Standard `8087` |
| `TT_SMTP_ON_HOST` | nur in `.env` für Compose: Name des Mailservers, der auf demselben Server läuft |

## Entwicklung und Tests

Voraussetzungen: Go (neueste Version), Node.js LTS, PostgreSQL (neueste Version).

```bash
export TT_TEST_DATABASE_URL='postgres://tt:tt@localhost:5432/tt?sslmode=disable'  # darf Datenbanken anlegen
npm ci && npx playwright install chromium
scripts/precheck.sh        # gofmt, go vet, Go-Tests (echtes PostgreSQL), Browser-Tests mit axe
node tools/release.mjs     # nächste Version (patch); auch minor, major oder X.Y.Z
```

**Versionen:** Die Nummer folgt [SemVer](https://semver.org/lang/de/) und steht in `VERSION`.
`tools/release.mjs` erhöht sie und trägt sie in Oberfläche und Service Worker ein (neue Nummer = neuer
Zwischenspeicher, die App aktualisiert sich selbst); der Server bekommt sie beim Docker-Build als
`X.Y.Z+Commit`. `patch` für Fehlerbehebungen, `minor` für neue Funktionen, `major` für Inkompatibles.
Ein Release-Tag `vX.Y.Z` (passend zu `VERSION`) gibt dem schon veröffentlichten Image dieses Commits
zusätzlich die Kennungen `X.Y.Z`, `X.Y` und `X`; `latest` folgt weiter `main`.

Die Browser-Tests prüfen ganze Abläufe (Mail-Link, Passkey mit virtuellem Authenticator, Liste anlegen,
eintragen, bearbeiten, exportieren, Gast ohne Konto, Verwaltung) und jede Ansicht mit axe nach WCAG 2.2 AA,
auch im Dunkelmodus, auf Englisch und mit 320 px Breite.

Die CI (GitHub Actions) prüft jeden Pull Request: gofmt, go vet, Go-Tests mit Race-Detector und echtem
PostgreSQL, bekannte Schwachstellen (govulncheck, npm audit), statische Sicherheitsanalyse (gosec),
Mindestalter neuer npm-Versionen (`tools/releaseage`), Browser-Tests und den Docker-Build; `main` ist
geschützt und nimmt nur Pull Requests mit grüner CI. Renovate hält alle Abhängigkeiten aktuell (täglich,
Sicherheitsupdates sofort, automatisch gemergt bei grüner CI). Täglich prüfen außerdem
`tools/outdated` (nichts bleibt veraltet) und „Renovate watch“ (hängende Renovate-Pull-Requests als Issue).

Die Tests selbst werden geprüft:

- `tools/traps` baut nacheinander absichtlich Fehler an sicherheitskritischen Stellen ein (CSRF, Anmelde-Links,
  Sitzungen, Sichtbarkeit von Listen und Einträgen, Rechte, CSV-Export, Push-Ziele; Liste in
  `tools/traps/traps.go`) und erwartet, dass die zuständigen Tests scheitern (rund eine Minute). Die CI
  macht das bei jedem Pull Request; der Precheck prüft nur mit `-fit`, dass jede Falle noch zum Code passt
  (der volle Lauf verlangt unveränderte Dateien: `go run ./tools/traps` nach dem Commit). Jede neue
  sicherheitskritische Stelle bekommt eine Falle.
- `tools/uicoverage` prüft, dass der Browser-Test jede API-Route der Oberfläche mindestens einmal erfolgreich
  benutzt. Routen nur für andere Programme stehen mit Grund in `tools/uicoverage/api-only.txt`; noch nicht
  abgedeckte in `tools/uicoverage/ui-missing.txt`, die nur kleiner werden darf.

## Aufbau

```
cmd/tickytally/      Programm: serve, admin, version
internal/db/         PostgreSQL, Migrationen (migrations/0001_core.sql)
internal/auth/       Mail-Link, Passkeys, OIDC, Proxy-Login, Sitzungen, API-Schlüssel, Benutzer, Gruppen, Rechte
internal/directory/  Verzeichnis-Abgleich (LDAP): Einstellungen, Lesen, Abgleich nach Zeitplan
internal/lists/      Listen-Engine (allgemein für alle Listentypen), CSV-Export
internal/plugin/     Registry und Manifest-Schema (manifest.schema.json)
internal/mail/       Postausgang und SMTP-Versand
internal/server/     REST-API /api/v1: server.go (Routen, Sicherheits-Header, CSRF-Schutz), Handler nach Themen
plugins/signup/      Listentyp „Anmeldeliste“ (plugin.json + Regeln)
plugins/all/         bindet alle Plugins ein
web/public/          Oberfläche (JavaScript-Module ohne Build-Schritt, wie Notenscanner)
web/openapi.json     API-Beschreibung (ein Test prüft, dass sie zu den Routen passt)
tests/e2e/           Browser-Tests
```

### Plugins

Ein Plugin ist ein Go-Paket mit `plugin.json`. Das Manifest wird beim Start gegen
`internal/plugin/manifest.schema.json` geprüft; ein fehlerhaftes Manifest stoppt das Programm (und die Tests).
Es meldet **Rechte** (Schlüssel beginnen mit der Plugin-ID; nicht gemeldete Rechte werden immer abgelehnt) und
**Listentypen** mit ihren Einstellungen an. Die Oberfläche baut das Formular für die Einstellungen aus dem Manifest.
Ein neuer Listentyp braucht nur das Manifest und eine Funktion `BeforeAdd` für seine Regeln; Speicher,
Rechte, Sichtbarkeit, Spalten, Export und API kommen von der Listen-Engine.

## Lizenz

Apache License 2.0, siehe [LICENSE](LICENSE). Copyright 2026 mtsonline.
