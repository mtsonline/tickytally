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

## Als Nächstes
- ui-missing.txt schrittweise abbauen (Browser-Test ergänzen).
- OIDC + Proxy-Login (Vorlage enterpriseWiki plugins/auth_oidc, plugins/auth_shib), dann LDAP-Sync
  (plugins/auth_ldap/sync.go).
