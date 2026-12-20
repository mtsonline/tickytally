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
  PUT items/order) -> vorerst als „nur API“ geführt, Martin gefragt, ob entfernen.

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

## Als Nächstes
- LDAP-Sync (Vorlage enterpriseWiki plugins/auth_ldap/sync.go).
- ui-missing.txt schrittweise abbauen (Browser-Test ergänzen).
- OIDC + Proxy-Login (Vorlage enterpriseWiki plugins/auth_oidc, plugins/auth_shib), dann LDAP-Sync
  (plugins/auth_ldap/sync.go).
