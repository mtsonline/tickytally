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

## Als Nächstes
- CI Teil 2: Traps (absichtliche Fehler an Sicherheitsstellen müssen Tests rot machen) und
  UI-Abdeckung (jede API-Route wird von der Oberfläche im Browser-Test erfolgreich benutzt).
- OIDC + Proxy-Login (Vorlage enterpriseWiki plugins/auth_oidc, plugins/auth_shib), dann LDAP-Sync
  (plugins/auth_ldap/sync.go).
