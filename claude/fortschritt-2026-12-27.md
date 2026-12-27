# Fortschritt 2026-12-27

Martin 09:51: fünf Fehler beheben, die beim Übernehmen von Tickytally in ein anderes Projekt aufgefallen sind.
Pull Request prüft und mergt die Tickytally-Instanz.

## Erledigt (Branch `claude/project-thread-kck3w9`, Version 0.7.1, Migration 0029)
- Letzte Administration: Eine Gruppe lässt sich nicht mehr löschen, wenn nur noch sie jemanden zur Administration macht
  (`409 err.last_admin`). Test `TestLastAdminGroup`.
- Gespeichertes LDAP-Passwort und OIDC-Client-Secret gehen nie an einen anderen Server: Ändert sich `url`/`start_tls` bzw.
  `oidc_issuer`, muss man sie neu eingeben (`400 err.ldap_password_again`, `400 err.oidc_secret_again`). Gilt das Geheimnis
  aus der Umgebung (`TT_LDAP_BIND_PASSWORD`, `TT_OIDC_CLIENT_SECRET`), wird das unbenutzte gespeicherte beim Wechsel entfernt.
- Kontolöschung entfernt auch den Benutzernamen; Migration 0029 holt das für schon gelöschte Konten nach.
- Verwaltung bei 320 px ohne waagrechtes Scrollen (WCAG 1.4.10). Adress- und Passwortfelder sehen jetzt aus wie die
  übrigen Felder. Browser-Test prüft alle geöffneten Abschnitte und drei Dialoge, mit axe.
- Fehlende Texte `err.bad_request` und `err.no_dates` ergänzt; `TestErrorTexts` prüft alle Fehlerschlüssel des Servers.
- Gelöschter API-Schlüssel steht als `apikey.delete` im Protokoll. Frühere Einträge bleiben unverändert („Gruppe gelöscht“).
- 4 neue Fallen.

## Danach (PR 84 gemergt)
- CI auf main einmal rot: Der Browser-Test „admin creates a group and a user“ öffnete die Anmeldeseite, bevor die
  Anmelde-Einstellungen gespeichert waren (Wettlauf im Test, schon seit PR 74). Der Test wartet jetzt auf die Antwort des Servers.

## 0.7.2 (Branch `claude/project-thread-7asgoc`, keine Migration)
Freigabe und Einzelheiten: `entscheidungen-2026-12-27-vormittag.md`.
- `internal/auth/lastadmin.go`: Sperre `LockAdmins` und `adminTx` für alle Änderungen, die mit `hasAdmin` enden. Der Fehler
  war echt: Ohne Sperre blieb im Test keine Administration übrig (`TestLastAdminAtOnce`).
- Abgleich (`applyKeepingAdmin`) und `oidcGroups`: erst in einem Savepoint anwenden; bliebe niemand übrig, zurück und mit
  Ausnahme noch einmal. `user.admin_kept` steht höchstens einmal am Tag je Person im Protokoll.
- `TT_LDAP_URL`, `TT_OIDC_ISSUER`; ungültige Adressen verhindern den Start, fehlende stehen im Server-Log.
- Dabei gefunden und behoben: Wer beim Anbieter gar keine (erlaubte) Gruppe mehr hatte, behielt hier alle alten
  Gruppen (NULL statt leerer Liste im DELETE).
- 6 neue Fallen.

Nichts offen. Nächste Migration 0030.
