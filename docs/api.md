# Tickytally-API (`/api/v1`)

Für andere Programme, zum Beispiel ein Plugin für enterpriseWiki. Die vollständige Beschreibung aller
Routen mit allen Feldern steht maschinenlesbar unter `/api/v1/openapi.json` (OpenAPI 3.1). Diese
Anleitung zeigt, wie man damit arbeitet, mit Beispielen für jeden Listentyp und für die Verwaltung.

Alle Beispiele in den `sh`-Blöcken laufen bei jedem Test der Reihe nach gegen einen echten Server
(Test `TestAPIDocs`); sie stimmen also mit dem Stand des Codes überein.

## Anmeldung mit API-Schlüssel

1. Im Profil unter „API-Schlüssel“ einen Schlüssel anlegen (er wird nur einmal angezeigt, beginnt mit `tt_`).
   Per API geht das mit `POST /me/apikeys` und `{"name":"Wiki"}`, wenn man schon angemeldet ist. Freiwillig dazu:
   `"expires_at":"2028-01-01T00:00:00Z"` (danach 401 mit `err.api_key_expired`; ohne Angabe kein Ablauf) und
   `"read_only":true` (nur `GET`, alles andere 403 mit `err.api_key_read_only`).
2. Bei jeder Anfrage mitschicken: `Authorization: Bearer tt_…`.

Der Schlüssel handelt mit den Rechten der Person, der er gehört (Rollen, Gruppen, Listen). Für ein
Wiki-Plugin heißt das: entweder ein Schlüssel pro Wiki-Person oder ein eigenes technisches Konto mit
passenden Rollen. Schlüssel im Wiki nur serverseitig speichern, nie im Browser. Mit Schlüssel ist kein
CSRF-Header nötig; Anfragen aus dem Browser mit Sitzung brauchen `X-Requested-With: tickytally`.
Schlüssel löschen: `DELETE /me/apikeys/{id}` (die IDs liefert `GET /me/apikeys`).

Für Auswertungen und Anzeigen reicht ein Schlüssel „Nur lesen“. Ein Schlüssel mit Ablauf darf keine Zugänge anlegen, die
ihn überdauern: neue Schlüssel, Passkeys, Kalender-Adresse, Geräte für Mitteilungen, Einladungs-Links, Konten und neue
Mitglieder eigener Gruppen; auch die Einstellungen zu Anmeldung und Verzeichnis bleiben ihm verschlossen (403,
`err.api_key_lasting`).

## Antworten und Fehler

- JSON, Zeiten in RFC 3339 (UTC), Listen-IDs sind öffentliche Kennungen (Text), alle anderen IDs Zahlen.
- Neu angelegte Dinge kommen mit ihrer ID zurück, zum Beispiel `{"id":"k3h…"}` für eine Liste oder
  `{"id":12}` für einen Punkt.
- Fehler: HTTP-Status und `{"error": {"code": "bad_request", "message": "err.…"}}`; `message` ist ein
  Übersetzungsschlüssel aus `web/public/i18n/de.json` bzw. `en.json`. Häufig: 400 (Eingabe falsch),
  401 (nicht angemeldet oder Schlüssel ungültig), 403 (kein Recht), 404 (gibt es nicht oder nicht sichtbar),
  409 (Zustand passt nicht, z. B. Liste geschlossen), 429 (zu viele Anfragen, mit `Retry-After`).
- Begrenzungen: Anfragen mit Mail-Versand und Abfragen von Mail-Adressen sind pro Konto bzw. IP begrenzt.

## Vorbereitung

Die Beispiele nutzen `curl` und `jq`. `-f` lässt `curl` bei einem Fehler abbrechen, `-s` macht es leise.

```sh
H='Authorization: Bearer tt_EXAMPLE'
B=https://listen.example.com/api/v1
curl -sf $B/site                              # Version, Listentypen mit ihren Einstellungen, Rechte
curl -sf -H "$H" $B/me                        # wer bin ich
curl -sf -H "$H" $B/lists                     # eigene und sichtbare Listen, zuletzt geänderte zuerst
curl -sf -H "$H" "$B/lists?q=fest&state=open&page=1&size=50"  # suchen, seitenweise
```

`GET /lists` liefert höchstens 500 Listen auf einmal; wie viele es insgesamt sind, steht in der Kopfzeile
`X-Total-Count`, weitere Seiten kommen mit `page`. Filter: `q` (Teil des Titels), `state` (`open`, `closed`,
`scheduled`, `confirmed`), `part` (`mine`, `other`) und `todo=true` (nur Listen, in denen man noch etwas zu tun hat).

`GET /site` nennt für jeden Listentyp (`list_types`) seine Einstellungen (`settings`) mit Art und
Standardwert. Diese gehören beim Anlegen in `settings`; fehlende bekommen den Standardwert.

## Listen allgemein

Jede Liste hat `type`, `title`, `visibility` und `columns`. Anmeldelisten brauchen mindestens eine
Spalte; bei der Terminfindung sind Spalten Zusatzfragen, die jede Person einmal beantwortet; alle anderen
Typen bekommen eine leere Liste `[]`. Wichtige Felder beim Anlegen und Ändern:

- `visibility`: `public` (alle mit Link, auch ohne Konto; mit `allow_guests` dürfen Gäste sich per Mail
  eintragen), `authenticated` (alle Angemeldeten) oder `groups` mit `group_ids` (aus `GET /groups`).
- `publish_at` (vorher unsichtbar für Teilnehmende), `closes_at` (danach keine Änderungen),
  `reminders` (bis zu 3 Erinnerungen, Minuten vor `closes_at`), `closed` (sofort schließen).
- `notify`: neu zugeordnete Gruppen bekommen eine Nachricht mit dem Link (Standard: ja).
- Einstellungen für alle Typen: `numbered` (feste Nummer je Eintrag), `anonymous` (Namen sieht nur die
  Verwaltung), `default_view` (Standardansicht). Abstimmung und Umfragen zusätzlich `secret` (niemand
  sieht Namen; nach der ersten Antwort nicht mehr abschaltbar).

Ändern mit `PUT /lists/{id}`: immer den ganzen Datensatz wie beim Anlegen schicken (ohne `type`).
Spalten behalten ihre `id`; Werte entfernter Spalten bleiben gespeichert.

```sh
L=$(curl -sf -H "$H" -X POST $B/lists -d '{"type":"signup","title":"Helfer","visibility":"authenticated",
  "columns":[{"label":"Aufgabe","type":"text","required":true}]}' | jq -r .id)
curl -sf -H "$H" $B/lists/$L                  # die Liste mit Spalten-IDs, Einstellungen, Rechten
curl -sf -H "$H" -X PUT $B/lists/$L -d '{"title":"Helferinnen und Helfer","visibility":"authenticated",
  "columns":[{"label":"Aufgabe","type":"text","required":true}],"closed":true}'
curl -sf -H "$H" -X DELETE $B/lists/$L        # in den Papierkorb (die Verwaltung kann wiederherstellen)
```

## Anmeldeliste

```sh
L=$(curl -sf -H "$H" -X POST $B/lists -d '{"type":"signup","title":"Sommerfest","visibility":"authenticated",
  "columns":[{"label":"Name","type":"text","required":true},
    {"label":"Essen","type":"select","options":["Fleisch","Vegetarisch"]},
    {"label":"Mithilfe","type":"select","options":["Aufbau","Abbau","Kuchen"],"multiple":true}],
  "settings":{"per_user_max":2,"capacity":40,"waitlist":true,"numbered":true}}' | jq -r .id)
NAME=$(curl -sf -H "$H" $B/lists/$L | jq -r '.columns[0].id')
HILFE=$(curl -sf -H "$H" $B/lists/$L | jq -r '.columns[2].id')
E=$(curl -sf -H "$H" -X POST $B/lists/$L/entries -d '{"values":{"'$NAME'":"Anna","'$HILFE'":["Aufbau","Kuchen"]}}' | jq -r .id)
curl -sf -H "$H" -X PUT $B/lists/$L/entries/$E -d '{"values":{"'$NAME'":"Anna Berger"}}'
curl -sf -H "$H" $B/lists/$L/entries          # eigene Einträge, mit Leserecht alle (mit Mail-Adresse)
curl -sf -H "$H" $B/lists/$L/export.csv       # CSV für die Verwaltung (UTF-8, Excel-tauglich)
curl -sf -H "$H" -X DELETE $B/lists/$L/entries/$E
```

- `PUT /lists/{id}/entries/{eid}` ersetzt alle Werte des Eintrags; nicht genannte Spalten sind danach leer.
- Spaltenarten: `text`, `number`, `duration` (Dauer in ganzen Sekunden, z. B. `5400` für 1:30), `email`,
  `date` (`JJJJ-MM-TT`), `checkbox` (`true`/`false`), `select` (einer der `options`; mit `multiple` eine
  Liste von Optionen).
- Einstellungen: `per_user_min`, `per_user_max`, `capacity` (Plätze, 0 = unbegrenzt), `waitlist` (wenn
  voll: Warteliste; die Antwort beim Eintragen nennt dann den Platz in `waiting`), `summary`
  (Zusammenfassung), `person_display` (`name`, `name_email`, `email`), `sort_fixed` (Reihenfolge der
  Verwaltung für alle), `default_view` (`table`, `cards`).
- Reihenfolge der Verwaltung: `POST /lists/{id}/entries/{eid}/move` mit `{"dir":-1}` (nach oben) oder `{"dir":1}`.

## Checkliste

```sh
L=$(curl -sf -H "$H" -X POST $B/lists -d '{"type":"checklist","title":"Aufgaben","visibility":"authenticated",
  "columns":[],"settings":{"checks_needed":1,"others_add":true}}' | jq -r .id)
P=$(curl -sf -H "$H" -X POST $B/lists/$L/items -d '{"title":"Beamer","due_at":"2030-05-06T17:00:00Z"}' | jq -r .id)
Q=$(curl -sf -H "$H" -X POST $B/lists/$L/items -d '{"title":"Kabel"}' | jq -r .id)
curl -sf -H "$H" -X PUT $B/lists/$L/items/order -d '{"ids":['$Q','$P']}'   # Reihenfolge setzen
curl -sf -H "$H" -X PUT $B/lists/$L/items/$P/check -d '{"checked":true}'
C=$(curl -sf -H "$H" -X POST $B/lists/$L/items/$P/comments -d '{"body":"Erledigt"}' | jq -r .id)
curl -sf -H "$H" -X DELETE $B/lists/$L/comments/$C
curl -sf -H "$H" $B/lists/$L/items            # Punkte mit eigenem Stand und Fortschritt
```

- Zuweisen: `"assignees":["anna@example.com"]` beim Punkt (bestehende Konten; die Personen bekommen
  eine Nachricht). Beim Ändern ersetzt die Liste die bisherige.
- Einstellungen: `checks_needed` (wie viele Haken einen Punkt erledigen; 0 = jede Person für sich),
  `others_add` (andere dürfen Punkte hinzufügen), `sort_fixed`, `default_view` (`list`, `grid`).
- `PUT /lists/{id}/items/order`: Punkte, die nicht genannt sind, bleiben in ihrer Reihenfolge dahinter.

## Terminfindung

```sh
L=$(curl -sf -H "$H" -X POST $B/lists -d '{"type":"dates","title":"Probe","visibility":"authenticated","columns":[],
  "settings":{"others_propose":true}}' | jq -r .id)
T=$(curl -sf -H "$H" -X POST $B/lists/$L/items -d '{"starts_at":"2030-05-06T17:00:00Z","ends_at":"2030-05-06T19:00:00Z","title":"Saal 2","capacity":12}' | jq -r .id)
curl -sf -H "$H" -X POST $B/lists/$L/items -d '{"starts_at":"2030-05-08T00:00:00Z","all_day":true}'
curl -sf -H "$H" -X PUT $B/lists/$L/items/$T/answer -d '{"answer":"yes"}'   # yes, maybe, no
curl -sf -H "$H" -X POST $B/lists/$L/choose -d '{"item":'$T'}'              # festlegen (0 = zurücknehmen)
curl -sf -H "$H" $B/lists/$L/event.ics        # Kalenderdatei des festgelegten Termins
```

- Eigene Antwortmöglichkeiten statt Ja/Vielleicht/Nein: beim Anlegen `"answers":[{"label":"Passt","counts":true},
  {"label":"Geht nicht","counts":false}]`; geantwortet wird dann mit der `id` der Möglichkeit (aus `GET /lists/{id}`).
- Mit der Einstellung `multiple_answers` mehrere Antworten je Termin: `{"answer":"…","checked":true}` setzt,
  `"checked":false` nimmt eine zurück. Leere Antwort `""` entfernt alle eigenen.
- Ganze Tage: `"all_day":true`, `starts_at` (und `ends_at` für den letzten Tag) um 00:00 UTC.
- Einstellungen: `others_propose` (andere schlagen Termine vor), `results_after_close`, `default_view`
  (`list`, `grid`, `table`, `chart`).

## Umfrage (einfach und komplex)

```sh
L=$(curl -sf -H "$H" -X POST $B/lists -d '{"type":"survey","title":"Sommerfest","visibility":"authenticated","columns":[],
  "answers":[{"label":"Gern","counts":true},{"label":"Lieber nicht","counts":false}]}' | jq -r .id)
P=$(curl -sf -H "$H" -X POST $B/lists/$L/items -d '{"title":"Grillen"}' | jq -r .id)
A=$(curl -sf -H "$H" $B/lists/$L | jq -r '.answers[0].id')
curl -sf -H "$H" -X PUT $B/lists/$L/items/$P/answer -d '{"answer":"'$A'"}'
# komplex: jeder Punkt hat eigene Antwortmöglichkeiten
L=$(curl -sf -H "$H" -X POST $B/lists -d '{"type":"survey_complex","title":"Ausflug","visibility":"authenticated","columns":[]}' | jq -r .id)
P=$(curl -sf -H "$H" -X POST $B/lists/$L/items -d '{"title":"Ziel","answers":[{"label":"Berg","counts":true},{"label":"See","counts":true}]}' | jq -r .id)
A=$(curl -sf -H "$H" $B/lists/$L/items | jq -r '.items[0].answers[1].id')
curl -sf -H "$H" -X PUT $B/lists/$L/items/$P/answer -d '{"answer":"'$A'"}'
```

## Fragebogen

Ein Fragebogen (`questionnaire`) besteht aus Punkten mit einer Frageart `kind`: `choice` (eine Antwort),
`choices` (mehrere), `yesno`, `scale`, `slider`, `number`, `date`, `text`, `textarea`, dazu `section`
(Zwischenüberschrift) und `page` (neue Seite, Titel freiwillig). Auswahlfragen bekommen `answers`; alle
anderen werden mit `PUT …/items/{iid}/response` und einem Text in `value` beantwortet.

```sh
L=$(curl -sf -H "$H" -X POST $B/lists -d '{"type":"questionnaire","title":"Rückmeldung","visibility":"authenticated","columns":[],
  "settings":{"one_per_page":false,"thanks":"Danke fürs Mitmachen!"}}' | jq -r .id)
F=$(curl -sf -H "$H" -X POST $B/lists/$L/items -d '{"title":"Wie war es?","kind":"scale","required":true,
  "config":{"min":1,"max":5,"low":"schlecht","high":"sehr gut"}}' | jq -r .id)
curl -sf -H "$H" -X POST $B/lists/$L/items -d '{"kind":"page"}'
G=$(curl -sf -H "$H" -X POST $B/lists/$L/items -d '{"title":"Was nehmen wir mit?","kind":"textarea"}' | jq -r .id)
W=$(curl -sf -H "$H" -X POST $B/lists/$L/items -d '{"title":"Wieder dabei?","kind":"choice",
  "answers":[{"label":"Ja","counts":true},{"label":"Nein","counts":false}]}' | jq -r .id)
curl -sf -H "$H" -X PUT $B/lists/$L/items/$F/response -d '{"value":"4"}'
curl -sf -H "$H" -X PUT $B/lists/$L/items/$G/response -d '{"value":"Mehr Pausen."}'
J=$(curl -sf -H "$H" $B/lists/$L/items | jq -r '.items[3].answers[0].id')
curl -sf -H "$H" -X PUT $B/lists/$L/items/$W/answer -d '{"answer":"'$J'"}'
```

Werte: Skala eine ganze Zahl von `min` bis `max`, Schieberegler ein Schritt (`step`) von `min` bis `max`,
Zahl innerhalb der Grenzen, Datum `JJJJ-MM-TT`, kurzer Text bis 500 Zeichen, langer bis 5000. Ein leerer
Wert entfernt die eigene Antwort. Einstellungen: `one_per_page` (jede Frage eine Seite), `auto_advance`
(nach Klick weiter), `thanks` (Text am Ende).

## Abstimmung

```sh
L=$(curl -sf -H "$H" -X POST $B/lists -d '{"type":"poll","title":"Ausflug","visibility":"authenticated","columns":[],
  "settings":{"multiple":false,"anonymous":false,"results_after_close":false}}' | jq -r .id)
O=$(curl -sf -H "$H" -X POST $B/lists/$L/items -d '{"title":"Wien"}' | jq -r .id)
curl -sf -H "$H" -X POST $B/lists/$L/items -d '{"title":"Graz"}'
curl -sf -H "$H" -X PUT $B/lists/$L/items/$O/check -d '{"checked":true}'   # abstimmen
curl -sf -H "$H" $B/lists/$L/items            # Antworten mit Ergebnis
# Rangfolge: Platz 1, 2, … ohne Lücke; Punkte: "method":"points" und "points_total"
L=$(curl -sf -H "$H" -X POST $B/lists -d '{"type":"poll","title":"Reihenfolge","visibility":"authenticated","columns":[],
  "settings":{"method":"rank"}}' | jq -r .id)
X=$(curl -sf -H "$H" -X POST $B/lists/$L/items -d '{"title":"Linz"}' | jq -r .id)
Y=$(curl -sf -H "$H" -X POST $B/lists/$L/items -d '{"title":"Salzburg"}' | jq -r .id)
curl -sf -H "$H" -X PUT $B/lists/$L/ballot -d '{"values":{"'$Y'":1,"'$X'":2}}'
```

Einstellungen: `method` (`choose`, `rank`, `points`), `points_total`, `multiple` (mehrere Antworten
wählbar), `others_add`, `results_after_close`, `secret`, `default_view` (`list`, `chart`).

## Teilen, einladen, erinnern

```sh
L=$(curl -sf -H "$H" -X POST $B/lists -d '{"type":"signup","title":"Kurs","visibility":"authenticated",
  "columns":[{"label":"Name","type":"text"}]}' | jq -r .id)
curl -sf -H "$H" -X POST $B/lists/$L/invite   # Einladungslink an (Antwort: invite = Token)
curl -sf -H "$H" -X DELETE $B/lists/$L/invite # wieder aus
curl -sf -H "$H" -X POST $B/lists/$L/remind   # Erinnerung an alle, die noch nicht reagiert haben
curl -sf -H "$H" "$B/lists/$L/qr.svg"         # QR-Code mit dem Link
curl -sf -H "$H" $B/lists/$L/roles            # Rollen der Liste und wer sie hat
```

- Einladungslink: `https://listen.example.com/#/join/{id}/{token}`. Wer ihn öffnet, kann ein
  eingeschränktes Konto anlegen und sieht nur seine Listen. Beitreten per API: `POST /lists/{id}/join`
  mit `{"token":"…"}`.
- Person oder Gruppe mit einer Rolle zur Liste: `POST /lists/{id}/members` mit `{"role_id":…,
  "email":"anna@example.com"}` oder `{"role_id":…,"group_id":…}`; `notify` (Standard ja) schickt den Link.
  Die Rollen-IDs liefert `GET /lists/{id}/roles` (Vorlagen „Mitverwaltung“ und „Einsicht“).
- Eintragungen prüfen lassen: `POST /lists/{id}/reviews` schickt allen mit Einträgen einen Link zum Prüfen.
- Die Erinnerung geht höchstens einmal pro Stunde (sonst 409 `err.remind_wait`), nicht bei Checklisten.

## Vorlagen

```sh
V=$(curl -sf -H "$H" -X POST $B/templates -d '{"name":"Sommerfest","type":"signup",
  "data":{"type":"signup","title":"Sommerfest","visibility":"authenticated","columns":[{"label":"Name","type":"text"}]}}' | jq -r .id)
curl -sf -H "$H" $B/templates                 # eigene Vorlagen
curl -sf -H "$H" $B/templates/$V | jq .data   # Inhalt: wie beim Anlegen, an POST /lists schicken
curl -sf -H "$H" -X DELETE $B/templates/$V
```

Eine Liste kopieren: `GET /lists/{id}` lesen, die Felder wie beim Anlegen an `POST /lists` schicken
(ohne Spalten-IDs), dann die Punkte mit `POST /lists/{neu}/items` anlegen.

## Kalender, Benachrichtigungen, eigene Daten

```sh
curl -sf -H "$H" -X POST $B/calendar          # persönlicher Abo-Link (nur einmal angezeigt)
curl -sf -H "$H" -X DELETE $B/calendar        # Link ungültig machen
curl -sf -H "$H" -X PUT $B/me -d '{"name":"Anna Berger","lang":"de","notify_mail":true,"notify_push":true}'
curl -sf -H "$H" $B/me/export                 # alle eigenen Daten als JSON
```

- Kalenderdateien einzelner Listen: `GET /lists/{id}/calendar.ics` (Schlusszeit und festgelegter Termin).
- Mitteilungen aufs Gerät (Web Push) laufen nur über den Browser (`/push/key`, `/me/push`).
- Konto löschen: `DELETE /me` (Einträge bleiben ohne Namen und Mail-Adresse).

## Gruppen

```sh
G=$(curl -sf -H "$H" -X POST $B/my-groups -d '{"name":"Chor","members":[{"email":"anna@example.com","name":"Anna"}]}' | jq -r .id)
curl -sf -H "$H" $B/my-groups                 # eigene private Gruppen
curl -sf -H "$H" -X DELETE $B/my-groups/$G
```

Private Gruppen sehen nur ihre Ersteller und die Verwaltung (Recht `core.groups.own`). Neue Adressen
bekommen eine Einladung mit eingeschränktem Konto. Selbst austreten: `DELETE /memberships/{gid}`.

## Verwaltung (Recht `core.admin`)

```sh
G=$(curl -sf -H "$H" -X POST $B/groups -d '{"name":"Vorstand","roles":[]}' | jq -r .id)
U=$(curl -sf -H "$H" -X POST $B/users -d '{"email":"bea@example.com","name":"Bea","username":"bea.b","lang":"de","groups":['$G'],"roles":[]}' | jq -r .id)
curl -sf -H "$H" -X PUT $B/users/$U -d '{"name":"Bea Berger","groups":['$G'],"roles":[],"disabled":false}'   # ohne username: bleibt
curl -sf -H "$H" -X PUT $B/users/$U -d '{"name":"Bea Berger","username":"","groups":['$G'],"roles":[]}'   # "": Benutzername entfernen
R=$(curl -sf -H "$H" -X POST $B/roles -d '{"name":"Listen anlegen","scope":"global","perms":["signup.create","poll.create"]}' | jq -r .id)
curl -sf -H "$H" -X PUT $B/groups/$G -d '{"name":"Vorstand","roles":['$R']}'
curl -sf -H "$H" $B/users                     # alle Konten
curl -sf -H "$H" $B/roles                     # Rollen und Listenvorlagen mit ihren Rechten
curl -sf -H "$H" $B/trash                     # gelöschte Listen (wiederherstellen: POST /trash/{id}/restore)
curl -sf -H "$H" $B/retention                 # Aufbewahrungsfristen
curl -sf -H "$H" $B/login-settings            # Anmeldung: Knopftexte, OpenID Connect, Proxy
curl -sf -H "$H" $B/directory                 # Verzeichnis-Abgleich (LDAP)
curl -sf -H "$H" $B/directory/runs            # letzte Läufe
```

- Rechte vergibt man nur über Rollen; welche es gibt, nennt `GET /site` (`permissions`).
- Neue Konten bekommen eine Willkommensmail; erneut senden: `POST /users/{uid}/welcome`.
- Anmeldung ändern: `PUT /login-settings` mit dem ganzen Datensatz aus `GET` (Secrets leer lassen, dann
  bleiben die gespeicherten). Für OpenID Connect nennt `GET` die Adressen, die beim Anbieter einzutragen sind:
  `oidc_redirect_uri`, `oidc_logout_uri` (Rückkehr nach dem Abmelden) und `oidc_backchannel_uri`.
- Benutzername (`username`) ist freiwillig: bis 100 Zeichen, Buchstaben, Ziffern und `. _ - @ \`, eindeutig ohne
  Rücksicht auf Groß- und Kleinschreibung (sonst `409 err.username_taken`). Anmelden kann man sich damit nicht direkt;
  er dient der Zuordnung bei OpenID Connect und Proxy-Login.
- Zuordnung beim ersten Anmelden: `oidc_match` bzw. `proxy_match` ist `email` (Standard, über die bestätigte
  Mail-Adresse) oder `username` (über den Benutzernamen; bei OIDC aus dem Claim `oidc_claim_username`, Standard
  `preferred_username`; beim Proxy aus der Kopfzeile, die Mail-Adresse für neue Konten optional aus
  `proxy_email_header`). Bringt der Anbieter einen Benutzernamen mit, bekommt ihn ein Konto ohne Benutzernamen, wenn
  ihn niemand sonst hat; ein vorhandener wird nie überschrieben.
- Gruppen von OpenID Connect: `oidc_claim_groups` (z. B. `groups`) und optional `oidc_groups_allowed`. Solche
  Gruppen (in `GET /groups` mit `"synced":true,"source":"oidc"`) haben schreibgeschützte Namen und Mitglieder.
- `POST /auth/logout` antwortet bei eingeschaltetem `oidc_single_logout` und einer OIDC-Sitzung mit `redirect`:
  dorthin den Browser schicken, der Anbieter leitet danach zur Startseite zurück.
- Verzeichnis: `attr_username` (z. B. `uid` oder `sAMAccountName`, leer = keiner) übernimmt den Benutzernamen aus
  dem Verzeichnis; hat ihn schon ein anderes Konto, bleibt er weg und der Lauf nennt das in `notes`.
- Verzeichnis: `PUT /directory` (ganzer Datensatz), Vorschau ohne Änderungen mit
  `POST /directory/run` und `{"preview":true}`, sofort abgleichen mit `{"preview":false}`.
- Ändert sich `oidc_issuer` bzw. beim Verzeichnis `url` oder `start_tls`, muss das gespeicherte Secret oder Passwort
  neu mitgeschickt werden (sonst `400 err.oidc_secret_again` bzw. `400 err.ldap_password_again`): Es geht nie an
  einen anderen Server als den, für den es eingegeben wurde.
- Kommt das Geheimnis aus der Server-Umgebung, legt sie auch die Adresse fest (`oidc_issuer_env` bzw. `url_env` ist
  dann `true`, eine mitgeschickte Adresse wird ignoriert). Fehlt dort die Adresse (`oidc_issuer_missing` bzw.
  `url_missing`), ist die Anmeldung über OpenID Connect aus, und ein Abgleich endet mit `failed` und `err.ldap_env_url`.
- Weder Abgleich noch Gruppen von OpenID Connect nehmen der letzten Administration Konto oder Rechte. Der Lauf nennt
  sie in `notes` (`admin_kept:<Mail-Adresse>`) und zählt sie in `counts.admins_kept`; gibt es eine weitere
  Administration, holt der nächste Lauf oder die nächste Anmeldung die Änderung nach.
- Weitere: Mailtexte (`/mail-templates`), Aussehen (`/branding`, `/branding/logo`), Anmeldedauer
  (`/session-days`), Dringlichkeit der Mitteilungen (`/push-urgency`).

## Protokoll (Recht `core.audit.read`, Admins immer)

```sh
curl -sf -H "$H" "$B/audit?area=user"                          # Änderungen an Konten, neueste zuerst, je 50
curl -sf -H "$H" "$B/audit?email=bea@example.com&page=2"         # was Bea getan hat oder was an ihrem Konto geändert wurde
curl -sf -H "$H" "$B/audit?list_title=Ausflug&from=2026-12-01T00:00:00Z&to=2027-01-01T00:00:00Z"
curl -sf -H "$H" "$B/audit/export.csv?area=list&sep=semicolon&lang=de" -o protokoll.csv
curl -sf -H "$H" "$B/mail-log?q=bea@example.com"                 # gesendete Mails: Empfänger und Betreff
```

- Filter (alle freiwillig): `from`, `to` (RFC 3339, `to` ausschließlich), `person` (Konto-Nr.) oder `email`
  (handelnd oder betroffen), `area` (erster Teil der Aktion, z. B. `list`, `entry`, `user`, `role`, `audit`),
  `list` (Listen-Nr.) oder `list_title` (Teil des Titels), `page` (je 50, `more` sagt, ob es weitergeht).
- Jeder Eintrag hat `action` (z. B. `list.update`), `entity`, `entity_id`, die Person (`actor_*`), bei Konten
  `target_*`, bei Listen `list_id` und `list_title` sowie `before` und `after` (Geheimnisse sind nie gespeichert).
- Wer die erste Seite abruft oder exportiert, steht selbst im Protokoll (`audit.view`, `audit.export`,
  `mail_log.view`, mit dem Filter). Der CSV-Export umfasst höchstens 100.000 Zeilen.
- `GET /mail-log` nennt nie den Mailtext; `status` ist `sent`, `pending` oder `failed`.

## Änderungen

Innerhalb von v1 kommt nur Neues dazu; nichts wird umbenannt. Entfernt wurde bisher:

- 2026-12-20: `POST /lists/{id}/items/{iid}/move` (einen Punkt um eine Stelle schieben). Stattdessen die
  ganze Reihenfolge mit `PUT /lists/{id}/items/order` setzen.
