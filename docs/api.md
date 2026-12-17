# Tickytally-API (`/api/v1`)

Für andere Programme, zum Beispiel ein Plugin für enterpriseWiki. Die vollständige Beschreibung aller
Routen steht maschinenlesbar unter `/api/v1/openapi.json` (OpenAPI 3.1). Innerhalb von v1 kommt nur
Neues dazu; nichts wird umbenannt oder entfernt.

## Anmeldung mit API-Schlüssel

1. Im Profil unter „API-Schlüssel“ einen Schlüssel anlegen (er wird nur einmal angezeigt, beginnt mit `tt_`).
2. Bei jeder Anfrage mitschicken: `Authorization: Bearer tt_…`.

Der Schlüssel handelt mit den Rechten der Person, der er gehört (Rollen, Gruppen, Listen). Für ein
Wiki-Plugin heißt das: entweder ein Schlüssel pro Wiki-Person oder ein eigenes technisches Konto mit
passenden Rollen. Schlüssel im Wiki nur serverseitig speichern, nie im Browser. Mit Schlüssel ist kein
CSRF-Header nötig; Anfragen aus dem Browser mit Sitzung brauchen `X-Requested-With: tickytally`.

## Antworten und Fehler

- JSON, Zeiten in RFC 3339 (UTC), Listen-IDs sind öffentliche Kennungen (`/lists/{id}`).
- Fehler: HTTP-Status und `{"error": {"code": "bad_request", "message": "err.…"}}`; `message` ist ein
  Übersetzungsschlüssel aus `web/public/i18n/de.json` bzw. `en.json`.
- Begrenzungen: Anfragen mit Mail-Versand und Abfragen von Mail-Adressen sind pro Konto bzw. IP begrenzt
  (Status 429 mit `Retry-After`).

## Beispiele

```sh
H='Authorization: Bearer tt_EXAMPLE'
B=https://listen.example.com/api/v1
```

Listentypen und Rechte (ohne Anmeldung): `curl $B/site`. Eigene und sichtbare Listen: `curl -H "$H" $B/lists`.
Personen vorschlagen (ab 3 Zeichen, höchstens 10, nur wer Listen oder Gruppen verwaltet): `curl -H "$H" "$B/people?q=ann"`.
Mitteilungen aufs Gerät (Web Push) laufen nur über den Browser (`/push/key`, `/me/push`); per API stellst du mit `PUT /me` und `notify_mail`/`notify_push` ein, wie du benachrichtigt wirst.

### Anmeldeliste

```sh
curl -H "$H" -X POST $B/lists -d '{"type":"signup","title":"Sommerfest","visibility":"authenticated",
  "columns":[{"label":"Name","type":"text","required":true},{"label":"Essen","type":"select","options":["Fleisch","Vegetarisch"]}],
  "settings":{"per_user_max":2,"capacity":40}}'
curl -H "$H" $B/lists/ID                       # Spalten mit ihren IDs (columns[].id)
curl -H "$H" -X POST $B/lists/ID/entries -d '{"values":{"SPALTEN_ID":"Anna"}}'
curl -H "$H" $B/lists/ID/entries               # Einträge (eigene, oder alle mit Recht)
curl -H "$H" "$B/lists/ID/export.csv"          # CSV-Export
```

Spaltenarten: `text`, `number`, `duration` (Dauer, Wert in ganzen Sekunden, z. B. `5400` für 1:30), `email`, `date`
(`JJJJ-MM-TT`), `checkbox` (`true`/`false`), `select` (einer der `options`).

### Checkliste

```sh
curl -H "$H" -X POST $B/lists -d '{"type":"checklist","title":"Aufgaben","visibility":"authenticated","columns":[],
  "settings":{"checks_needed":1}}'
curl -H "$H" -X POST $B/lists/ID/items -d '{"title":"Beamer","assignees":["anna@example.com"],"due_at":"2030-05-06T17:00:00Z"}'
curl -H "$H" -X PUT $B/lists/ID/items/PUNKT_ID/check -d '{"checked":true}'
curl -H "$H" -X POST $B/lists/ID/items/PUNKT_ID/comments -d '{"body":"Erledigt"}'
```

### Terminfindung

```sh
curl -H "$H" -X POST $B/lists -d '{"type":"dates","title":"Probe","visibility":"authenticated","columns":[]}'
curl -H "$H" -X POST $B/lists/ID/items -d '{"starts_at":"2030-05-06T17:00:00Z","ends_at":"2030-05-06T19:00:00Z","title":"Saal 2"}'
curl -H "$H" -X PUT $B/lists/ID/items/TERMIN_ID/answer -d '{"answer":"yes"}'   # yes, maybe, no
curl -H "$H" -X POST $B/lists/ID/choose -d '{"item":TERMIN_ID}'                # festlegen (0 = zurücknehmen)
curl -H "$H" $B/lists/ID/event.ics                                             # Kalenderdatei
```

### Umfrage

```sh
curl -H "$H" -X POST $B/lists -d '{"type":"survey","title":"Sommerfest","visibility":"authenticated","columns":[]}'
curl -H "$H" -X POST $B/lists/ID/items -d '{"title":"Grillen"}'
curl -H "$H" -X PUT $B/lists/ID/items/POINT_ID/answer -d '{"answer":"yes"}'   # antworten
# komplex: jeder Punkt mit eigenen Antworten
curl -H "$H" -X POST $B/lists -d '{"type":"survey_complex","title":"Ausflug","visibility":"authenticated","columns":[]}'
curl -H "$H" -X POST $B/lists/ID/items -d '{"title":"Ziel","answers":[{"label":"Berg","counts":true},{"label":"See","counts":true}]}'
```

### Abstimmung

```sh
curl -H "$H" -X POST $B/lists -d '{"type":"poll","title":"Ausflug","visibility":"authenticated","columns":[],
  "settings":{"multiple":false,"anonymous":false,"results_after_close":false}}'
curl -H "$H" -X POST $B/lists/ID/items -d '{"title":"Wien"}'
curl -H "$H" -X PUT $B/lists/ID/items/OPTION_ID/check -d '{"checked":true}'   # abstimmen
curl -H "$H" $B/lists/ID/items                                                 # Optionen mit Ergebnis
```

### Weiteres

- Liste ändern oder schließen: `PUT /lists/{id}` (ganzer Datensatz wie beim Anlegen, plus z. B. `"closed": true`).
- Teilen: `visibility` `public`, `authenticated` oder `groups` mit `group_ids` (aus `GET /groups`).
- Einladungslink: `POST /lists/{id}/invite`, Erinnerung an Nicht-Reagierende: `POST /lists/{id}/remind`.
- Eigene Daten: `GET /me/export`.
