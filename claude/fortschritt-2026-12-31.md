# Fortschritt 2026-12-31 (Instanz serverinventory)

Martin 12:15: Fehler aus dem Vergleich mit dem Serverinventar als Pull Request; prüfen und mergen macht die
TickyTally-Instanz. Martin 12:18: die Vorschläge 1 bis 6 (unten) auch bauen, je ein Pull Request.

Version 0.7.3, Fehler aus dem Vergleich:

- Start ohne Verbindung: Fehlerseite mit „Erneut versuchen“, Menü und Offline-Hinweis gehen, die App macht von
  selbst weiter, sobald das Gerät wieder online ist. Vorher blieb sie bei „wird geladen …“ stehen.
- Doppelklick: `h()` in `dom.js` startet einen Klick oder ein Absenden nicht neu, solange die Arbeit davor läuft.
- Alle Dialoge mit Speichern sind `formDialog` in `app.js`, Punkte von Listen `stagedDialog`: Enter speichert
  (nicht beim Löschen), Fehler bleiben im Dialog.
- App-Ansicht: die Leisten verdecken den Fokus nicht mehr (`--bar`, `--tabs` messen ihre Höhe; WCAG 2.4.11).
- Felder für Datum und Uhrzeit so hoch wie die anderen und mit sichtbarem Fokus; starke Kontraste: Leisten deckend.
- `internal/lists/items.go`: Beim Ändern eines Punkts ging der eigentliche Fehler der Datenbank verloren (`err`
  überdeckt). Gespeichert oder als gespeichert gemeldet wurde dabei nichts, weil PostgreSQL die Transaktion abbricht;
  im Protokoll des Servers stand nur die falsche Ursache.
- Tests: `tests/e2e/webapp.spec.js`, dazu `loginAgain` (eine Anmeldung je Adresse für mehrere Tests).

Version 0.8.0, Punkt 1, Geheimnisse verschlüsseln (Migration 0030, aus dem Serverinventar übernommen):

- `internal/secret`: AES-256-GCM, je Spalte gebunden, Liste der Spalten in `Columns`. Neue Spalten mit Geheimnissen
  dort eintragen, mit `Seal` schreiben und `Open` lesen.
- **Neue Pflicht-Einstellung `TT_SECRET_KEY`** (oder `TT_SECRET_KEY_FILE`): `scripts/setup-server.sh` erzeugt sie. Ohne
  sie startet die App nicht, mit einem falschen Schlüssel auch nicht. Bestehende Server vor dem Update: Skript ausführen.
- Verschlüsselt sind auch Texte wartender Mails und Mitteilungen (Anmelde-Links) und deren Links, der PKCE-Wert und das
  ID-Token von OpenID Connect. Vorhandene Werte markiert die Migration mit `plain:`, `secret.Renew` verschlüsselt sie
  beim Start.
- Schlüssel wechseln oder verloren: README. Tests `TestSecrets…`, Fallen `secret.*`.

Version 0.8.1, Punkt 2, `app.js` aufgeteilt (am Verhalten ändert sich nichts):

- 26 neue Dateien in `web/public/js/`, je Ansicht eine; die erste Zeile jeder Datei sagt, was darin steht. Gemeinsames:
  `state.js` (Zustand, Version), `page.js` (Router, Seite, Fehler, Verlassen-Frage), `forms.js` (Dialoge, Bausteine),
  `chrome.js` (Menü, App-Ansicht, Updates), `lists.js` und `points.js` (Texte und Dialoge der Listen).
- Die Dateien importieren einander nie im Kreis. `page.js` kennt keine Ansicht: `app.js` trägt Adressen und
  Anmeldeseite in `views` ein.
- `tools/release.mjs` trägt neue Dateien selbst in `sw.js` (offline) und `index.html` (Vorabladen) ein, `--check` prüft das.
- Ladezeit gemessen (80 ms je Anfrage): mit HTTP/2 gleich schnell wie vorher (rund 0,4 s), mit HTTP/1.1 0,7 statt
  0,5 s. Caddy spricht HTTP/2 von selbst; ein eigener Reverse Proxy soll es eingeschaltet haben (README).

Version 0.9.0, Punkt 3, Verwaltung in eigenen Seiten (keine Funktion entfällt):

- `#/admin` ist eine Übersicht in vier Gruppen, jeder Bereich hat eine Seite `#/admin/<bereich>` und lädt nur, was er
  braucht. Neuer Bereich: Eintrag in `AREAS` und `PARTS` (`admin.js`), Texte `admin.area.*`, Inhalt als `…Part()`.
- `settingsForm` in `forms.js`: Formular, das an Ort und Stelle speichert. Wer mit ungespeicherten Änderungen weggeht,
  wird gefragt (wie bei Listen); vorher gingen sie still verloren.
- Logo hochladen oder entfernen verwirft getippte Namen und Farben nicht mehr.
- `dataTable` in `forms.js` für Tabellen der Verwaltung. Tests: Helfer `adminArea()`.

Version 0.10.0, Punkt 4, API-Schlüssel beschränken (Migration 0031; vorhandene Schlüssel gelten weiter wie bisher):

- Freiwillig mit Ablauf (`expires_at`, im Profil auf ein Jahr vorbelegt) und „Nur lesen“ (`read_only`: nur GET und HEAD,
  geprüft an einer Stelle in `wrap`, der Test geht alle schreibenden Routen aus `openapi.json` durch).
- Ein Schlüssel mit Ablauf darf keine Zugänge anlegen, die ihn überdauern: neue solche Routen mit `s.lasting` statt
  `s.user` anmelden. Fallen `apikey.*`.
- Das Profil zeigt je Schlüssel Ablauf, „Nur lesen“ und die letzte Benutzung.

Version 0.11.0, Punkt 5, Übersicht über 500 Listen hinaus:

- `GET /lists` hat Seiten (`page`, `size`) und Filter (`part`, `q`, `state`, `todo`), die Zahl aller Treffer steht in
  `X-Total-Count`. Ohne Angaben wie bisher die 500 zuletzt geänderten.
- `internal/lists/overview.go`: Zuerst wird für jede Liste entschieden, ob die Person sie sehen darf, dann gefiltert und
  geteilt; Teures (Punkte, Zähler) nur für die Seite. Gemessen mit 5000 Listen: rund 0,08 s je Anfrage.
- „Listen“ und „Für dich offen“ zeigen je 50 mit „Mehr anzeigen“; gesucht wird auf dem Server in allen Listen.
- Fehler dabei behoben: In der Übersicht standen geplante Listen als „offen“, der Filter „geplant“ fand nie etwas.

Version 0.11.1, Punkt 6, Serverteil geordnet:

- `internal/server/`: `server.go` hat nur noch die Routen, Sicherheits-Header und Anmeldung der Anfragen; die Handler
  stehen nach Themen in `site`, `login`, `account`, `admin`, `lists`, `entries`, `items`, die Helfer in `http.go`.
  Verschoben ist der Code Zeile für Zeile unverändert. Neue Routen weiter in `server.go` eintragen (Prüfwerkzeuge lesen sie dort).
- `internal/lists/itemsview.go` (vorher eine Funktion mit 365 Zeilen): `viewBuilder` liest in Schritten. Ob ein Name zu
  sehen ist, entscheiden nur `privacy`, `mayName` und `author`. Beim Umbau lieferten alte und neue Fassung in allen
  Servertests dieselben Daten (nur die laufende Nummer `ref` zählt in anonymen Listen verborgene Personen nicht mehr mit).
- Lücke dabei geschlossen: Freie Antworten geheimer Fragebögen standen in der Reihenfolge der Abgabe. An der Stelle in
  jeder Frage ließ sich ablesen, welche Antworten zusammengehören. Ohne Namen sind sie jetzt nach Text sortiert.
- Lesefehler mitten in Zuteilungen oder Häkchen führen jetzt zu einem Fehler statt zu einer unvollständigen Ansicht.
- Test `TestItemsPrivacy`, Fallen `items.*`.
- Nachtrag zur Übersicht (PR 96): Fortschritt und offene Punkte aller Checklisten kommen mit einer Abfrage (`points` in
  `overview.go`), die Regel dazu steht nur in `pointState`. „Für dich offen“ mit 5000 Listen: 0,1 statt 2,7 s. „Mehr
  anzeigen“ holt am Ende nach, was inzwischen auf schon gelesene Seiten gerutscht ist.

Version 0.11.2, LDAP-Abgleich und Sperren (Martin 13:27, Fehler aus dem Serverinventar, dort PR 30):

- Der Abgleich hebt nur Sperren auf, die er selbst gesetzt hat. Zwei Wege führten daran vorbei: Er hatte das Konto früher
  gesperrt, Admins gaben es frei und sperrten es später selbst. Oder das Konto war schon gesperrt, als er es verknüpfte.
- Bekannte Grenze: Hat der Abgleich ein Konto gesperrt, und Admins speichern es unverändert gesperrt, bleibt es seine Sperre.
- Test `TestDirectoryKeepsAdminLock`, Fallen `ldap.admin-lock` und `ldap.older-lock`.

Version 0.11.3, LDAP-Abgleich bei ersetzten Einträgen (Hinweis aus der Durchsicht von PR 99):

- Eine Person kann mehrere Einträge im Verzeichnis haben (alter ersetzt durch neuen). Der Abgleich entscheidet einmal je
  Konto (`standing` in `sync.go`), nach dem Verknüpfen: Ein im Verzeichnis gesperrter Eintrag sperrt immer, ein fehlender
  nur, wenn kein anderer da ist. Vorher wurde so ein Konto abwechselnd gesperrt und freigegeben. Test
  `TestDirectoryReplacedEntry`, Fallen `ldap.replaced` und `ldap.off-wins`.

Version 0.11.4, Prozentgrenze des LDAP-Abgleichs (Hinweis aus der Durchsicht von PR 100):

- „Höchstens so viel Prozent auf einmal sperren“ wird erst nach dem Verknüpfen geprüft und zählt Konten, auch solche, die
  der Lauf gerade erst verknüpft. Ein abgelehnter Lauf ändert nichts. Test `TestDirectoryLimit`.

Version 0.11.5, LDAP-Abgleich und neu vergebene Adressen (CodeRabbit zu PR 33 im Serverinventar; seit 0.11.3 auch hier):

- Ein neuer Eintrag mit der Adresse oder dem Benutzernamen eines Kontos, das der Abgleich gesperrt hat, bekommt dieses
  Konto nicht mehr: Es könnte jemand anderes sein, dem die Adresse neu gegeben wurde. Der Lauf zählt ihn unter „nicht
  übernommen, Konto gesperrt“. Ist es dieselbe Person, entsperrt ein Admin das Konto, der nächste Lauf verknüpft es.
- Test `TestDirectoryReplacedEntry`, Falle `ldap.handover`.
- Nachtrag 0.11.6: Der Hinweis im Ergebnis nennt jetzt auch, dass ein noch vorhandener gesperrter alter Eintrag zuerst aus dem
  Verzeichnis muss; sonst sperrt der nächste Lauf das Konto wieder.
- Offen: Für jemand anderen mit derselben Adresse legt der Abgleich kein Konto an, solange das alte sie hat; ein Admin
  kann die Adresse eines Kontos bisher nicht ändern.

Version 0.11.7, übrige Funde von CodeRabbit (Martin 2.1.2027: „ja gerne“, alle beheben):

- `sw.js`: Eine neue Version wird ganz installiert oder gar nicht (fehlende Datei, Seite einer anderen Version). Bisher wurde
  eine unvollständige übernommen und die alte gelöscht, die App startete dann ohne Verbindung nicht. Die installierten Dateien
  werden auch nicht mehr einzeln überschrieben.
- `settingsForm`: Speichern läuft nacheinander. Vorher konnte „Speichern“ beim Verlassen von einem älteren, langsameren
  überholt werden. Im Listenformular entstand so eine neue Liste doppelt; jetzt läuft immer nur ein Speichern (`list-form.js`).
- Verspätete Seiten: `page()` ersetzt nie ein Formular mit ungespeicherten Änderungen. Wer noch tippt, während die nächste Seite
  lädt, wird gefragt (`typedMeanwhile`, `Left`). Kommt eine ältere Seite nach der neueren, zeichnet `route()` die aktuelle neu
  (wie im Serverinventar). Bereiche der Verwaltung prüfen das schon vor dem Zeichnen (`visiting`). „Aussehen“ lädt frisch.
- Gespeichert bleibt gespeichert, auch wenn danach nur das Neuladen von Name und Aussehen scheitert (`reloadSite`).
- API-Schlüssel mit Ablauf: auch keine Einladungs-Links, Konten, neuen Mitglieder eigener Gruppen (unbekannte Adressen bekommen ein
  Konto; die Antwort ist für alle Adressen gleich) und keine Einstellungen zu Anmeldung und Verzeichnis. Weiter erlaubt:
  Rollen und Sperren vorhandener Konten ändern und den eingerichteten LDAP-Abgleich starten. Falle `apikey.group-member`.
- Offen: Formulare ohne Verlassen-Frage (Eintrag in eine Liste, Profil) schützt das nicht.

Damit sind die Vorschläge 1 bis 6 gebaut. Automatische Sicherungen entfallen, die Server werden extern gesichert.
Nächste Migration 0032.
