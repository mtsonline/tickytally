# Fortschritt 2026-12-20

Martin 11:25/11:34: CI wie enterpriseWiki, Renovate einrichten; danach OIDC (+ Proxy-Login REMOTE_USER),
danach LDAP-Sync. OIDC-Knopf auf der Login-Seite nur, wenn OIDC aktiv ist; die Texte des OIDC- und des
Passkey-Knopfs im Admin frei einstellbar.

## Erledigt
- GitHub (über Chrome, Passkey-Bestätigung durch Martin): Branch-Schutz main (Pull Request nötig, keine
  Freigaben, Pflicht-Prüfungen Go / Browser-Tests / Docker, kein Force-Push), Renovate-App für tickytally
  freigeschaltet, „Allow auto-merge“ und „Automatically delete head branches“ an.
- Branch `ci-haertung`: gosec (Befunde behoben bzw. begründet mit #nosec), npm audit, `tools/releaseage`
  (npm-Versionen ≥ 3 Tage, Sicherheitsfixes ausgenommen), `tools/outdated` + Workflow „Outdated components“,
  Workflow „Renovate watch“ (alle aus enterpriseWiki übernommen), precheck.sh um gosec und npm audit ergänzt.

- PR 72 (ci-haertung) gemergt.
- Branch `ci-fallen`: `tools/traps` mit 24 Fallen. Erster Lauf: 8 Fallen nicht erkannt (Testlücken) ->
  Tests ergänzt: unbekannter API-Schlüssel wird abgewiesen, höchstens 5 Links pro Stunde, Link einer
  danach gesperrten Person geht nicht, `SafeNext` (offene Weiterleitung), abgelaufene Sitzung,
  fremde Mail-Adressen (Test-Muster korrigiert). `tools/uicoverage`: Browser-Test zeichnet API-Aufrufe
  auf (`TT_E2E_UI_REQUESTS`), 74 von 105 Routen abgedeckt, Rest in `ui-missing.txt` (darf nur schrumpfen).
  Gefunden: `POST /lists/{id}/items/{iid}/move` wird von der Oberfläche nicht mehr benutzt (seit
  PUT items/order) -> vorerst als „nur API“ geführt; Martin 12:47: entfernen (Branch api-aufraeumen).

- PR 73 (ci-fallen) gemergt.
- Branch `oidc` (Migration 0024 login_settings, user_identities, oidc_states):
  - Verwaltung „Anmeldung“: Texte von Passkey- und OIDC-Knopf (de/en, leer = Standard), OIDC (Issuer,
    Client-ID, Secret nur schreibbar oder TT_OIDC_CLIENT_SECRET, Scopes, Claims, erlaubte Domänen,
    neue Personen keins/eingeschränkt/voll, Adresse ohne email_verified vertrauen), Proxy-Login
    (Kopfzeile, Namens-Kopfzeile, Mail-Domäne für Benutzernamen, vertrauenswürdige Adressen Pflicht).
  - OIDC: Code-Flow mit PKCE, Nonce, State an Browser-Cookie gebunden (SameSite=Lax, Pfad
    /api/v1/auth/oidc/), Fehler zurück auf /?login_error=err.… (nur bekannte Schlüssel angezeigt).
  - Verknüpfung: erst über Anbieter+Subject, sonst bestätigte Mail-Adresse; gesperrte/gelöschte Konten
    abgewiesen. Datenauskunft „identities“, Kontolöschung löscht Verknüpfungen.
  - Proxy: POST /auth/proxy, nur direkte Verbindung (RemoteAddr) von eingetragenen Adressen; die
    Login-Seite versucht es einmal pro Tab (nach Abmelden nicht wieder).
  - Browser-Test mit eigenem OIDC-Anbieter tests/e2e/fakeidp (127.0.0.1:8092, andere Site).
  - 9 neue Fallen (33 gesamt).
  - Nicht umgesetzt (bei Bedarf): Gruppen aus OIDC-Claims, Back-Channel-/Single-Logout.

- Branch `ldap-sync` (Migration 0025 directory_settings, directory_runs, user_identities.sync_disabled,
  groups.external_id), Paket internal/directory:
  - Verwaltung „Verzeichnis (LDAP)“: Adresse (ldaps:// oder StartTLS; unverschlüsselt nur Loopback),
    CA-Zertifikat, Dienstkonto (Passwort nur schreibbar oder TT_LDAP_BIND_PASSWORD; leeres Passwort
    abgewiesen), Basis-DN, Filter, Sperr-Filter, Attribute (ID, Mail, Name), Gruppen über memberOf oder
    Gruppensuche, Abstand 5–10080 Minuten, neue Konten anlegen (voll/eingeschränkt), Fehlende sperren
    mit Obergrenze in Prozent (Überschreitung: Lauf abgewiesen, „Trotzdem abgleichen“ möglich).
  - Vorschau (Transaktion wird zurückgerollt), Jetzt abgleichen, letzte 20 Läufe (bis 100 gespeichert),
    Zeitplan jede Minute geprüft, Advisory-Lock gegen parallele Läufe.
  - Verknüpfung über Subject (entryUUID), sonst Mail-Adresse; vom Abgleich gesperrte Konten kommen
    zurück, von der Verwaltung gesperrte nicht. Gesperrte verlieren ihre Sitzungen.
  - Gruppen aus dem Verzeichnis: Name und Mitglieder schreibgeschützt, Rollen frei, nicht löschbar;
    ausgeschaltet werden sie zu normalen Gruppen. Namensgleiche eigene Gruppen werden nicht übernommen.
  - Tests: TestDirectorySync (Fake-Leser), TestLDAPRead mit echtem slapd (CI installiert slapd),
    6 neue Fallen (39 gesamt), Browser-Test mit axe.

- Branch `api-aufraeumen`: Route items/{iid}/move entfernt (Tests nutzen PUT items/order), docs/api.md
  neu: alle Listentypen inkl. Fragebogen, Rangfolge/Punkte, Teilen/Einladen, Vorlagen, Kalender, Gruppen,
  Verwaltung, Abschnitt „Änderungen“. `TestAPIDocs` führt alle sh-Blöcke mit curl+jq gegen einen echten
  Server aus. Martin (dauerhaft): API-Doku immer aktuell mit Beispielen halten.

- Branch `oidc-gruppen` (Migration 0026: login_settings.oidc_claim_groups/oidc_groups_allowed/oidc_single_logout,
  groups.external_source ldap|oidc mit Index (external_source, external_id), sessions.oidc_issuer/subject/sid/id_token,
  oidc_logout_tokens):
  - Gruppen aus Claim (auch userinfo), nur erlaubte (Komma/Zeile, ohne Groß/Klein), höchstens 200; fehlende werden
    angelegt, gleichnamige Tickytally-Gruppen nie übernommen; bei jeder Anmeldung genau diese Mitgliedschaften.
  - RP-Initiated Logout (Einstellung, Standard aus): POST /auth/logout gibt `redirect` zum end_session_endpoint mit
    client_id, id_token_hint, post_logout_redirect_uri = TT_BASE_URL/.
  - Back-Channel Logout: POST /api/v1/auth/oidc/backchannel-logout (ohne CSRF-Kopf), Prüfung wie enterpriseWiki
    (Signatur, iss, aud, exp, Event, kein nonce, sub/sid, iat frisch, jti einmalig).
  - Test TestOIDCGroupsAndLogout, 8 neue Fallen, Browser-Test (fakeidp mit end_session_endpoint und groups).

- PR 77 und PR 78 (Update-Hinweis nach F5 über localStorage `tt-version`, großes Logo bei leerer Übersicht) gemergt.
- Branch `verwaltung-benutzername` (Martin 13:03, Migration 0027):
  - Verwaltung: alle Bereiche als eingeklappte Abschnitte (fold, Zustand in sessionStorage).
  - users.username freiwillig (1–100, Buchstaben/Ziffern/. _ - @ \\, eindeutig ohne Groß/Klein); Admin-Dialog,
    Tabelle, Profil, Datenauskunft. Weglassen behält, "" entfernt.
  - OIDC (`oidc_match`, `oidc_claim_username`) und Proxy (`proxy_match`, `proxy_email_header`): Zuordnung über Mail
    oder Benutzername; Anbieter setzt Benutzernamen nur, wenn das Konto keinen hat und niemand sonst ihn hat.
  - LDAP `attr_username`; vergebener Name -> Hinweis `username_taken`, ungültiger -> `username_invalid`.
  - Test TestUsername, 4 neue Fallen (51 insgesamt), docs/api.md, README, Anleitung s10. Nächste Migration 0028.
- PR 79 (Benutzername) gemergt. PR 80: Anleitung als Akkordeon (Martin 13:46 freigegeben), Satz zu OIDC-Gruppen.
- Branch `versionsnummer` (Martin 13:57): SemVer in `VERSION`, alte Zählung aufgeteilt (v64 = 0.6.4, v65 = 0.6.5),
  Start 0.6.6, Release v1.0.0 später (Release-Text vorher Martin zeigen). release.mjs patch|minor|major|X.Y.Z,
  `--check` in Precheck und CI; Server-Version X.Y.Z+Commit; Tag vX.Y.Z -> Image-Kennungen X.Y.Z, X.Y, X.
- PR 82 Anleitung gegliedert (0.6.7). Branch `protokoll` (Martin 16:31 freigegeben, Migration 0028 audit_log.list_id
  + Indizes): Recht core.audit.read, GET /audit (Filter from/to/person/email/area/list/list_title, je 50), /audit/export.csv,
  /mail-log; Einsehen wird protokolliert (audit.view, audit.export, mail_log.view); Verwaltung „Protokoll“ (Laden erst
  mit „Anzeigen“, weil jedes Einsehen protokolliert wird), Menü „Protokoll“ für Nicht-Admins mit dem Recht; TestAuditLog,
  TestAuditLabels (jede Aktion hat Texte de/en und steht in AUDIT_AREAS), 4 Fallen. Nächste Migration 0029.

## Als Nächstes
- ui-missing.txt schrittweise abbauen (Browser-Test ergänzen).
