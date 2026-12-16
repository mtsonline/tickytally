# Entscheidungen von Martin, 16.12.2026 abends

Quelle: Besprechung im Projekt-Chat „Tickytally“.

1. Tickytally ist eine eigene App. Ein enterpriseWiki-Plugin baut bei Bedarf der Wiki-Entwickler; die allgemeine API `/api/v1` macht das möglich.
2. Code aus enterpriseWiki darf frei übernommen werden (gehört uns). Lizenz von Tickytally noch offen, vermutlich Open Source (Vorschlag: Apache-2.0), Entscheidung vor dem ersten öffentlichen Release.
3. Anmeldung ohne Passwörter: Passkey und Anmelde-Link per Mail.
4. Eintragen ohne Konto ist pro Liste einschaltbar.
5. Betrieb auf einem Linux-Server mit Docker. Datenbank: PostgreSQL (wie enterpriseWiki, auch für große Installationen).
6. Mail: kein eigener Postfix; die App hat einen Postausgang in der Datenbank und sendet per SMTP-Submission an einen vorhandenen Mailserver.
7. Deutsch und Englisch von Anfang an.
8. Klein und flexibel beginnen (Kern-MVP), Funktionen als Plugins nach und nach. Effizient arbeiten.
9. Grundsätze: Sicherheit zuerst, WCAG 2.2 AA, alles getestet, keine Attrappen, neueste Versionen, Manifeste und Register.
