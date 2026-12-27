# Entscheidungen 2026-12-27, Vormittag

Martin hat am 27.12. (11:28 Wiener Zeit) alle drei vorgeschlagenen Punkte für 0.7.2 freigegeben:

1. **Geheimnisse aus der Server-Umgebung:** Zu `TT_LDAP_BIND_PASSWORD` gehört `TT_LDAP_URL`, zu `TT_OIDC_CLIENT_SECRET`
   gehört `TT_OIDC_ISSUER`. Das Geheimnis geht nur an diese Adresse, das Feld in der Verwaltung ist gesperrt. Fehlt die
   Adresse, ruht der Abgleich bzw. diese Anmeldung, und die Verwaltung nennt den Grund. In der Verwaltung gespeicherte
   Geheimnisse bleiben, wie sie sind.
2. **Letzte Administration:** Nehmen Abgleich oder Gruppen aus OpenID Connect der letzten Administration Konto oder
   Rechte, behält sie beides; alles andere wird normal übernommen. Es steht im Protokoll, beim Abgleich auch in Vorschau
   und Ergebnis. Gibt es eine weitere Administration, wird die Änderung beim nächsten Lauf oder Anmelden nachgeholt.
   Bewusst in Kauf genommen: Eine im Verzeichnis gesperrte Person bleibt so lange Administration.
3. **Gleichzeitige Änderungen:** Alle Prüfungen der letzten Administration laufen nacheinander (Sperre in PostgreSQL).
