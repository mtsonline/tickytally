# Fortschritt 2026-12-17 Abend

Kleinigkeiten von Martin (17:34 Wien), ein Sammel-PR `kleinigkeiten`:

- Druckansicht: nur Titel, Beschreibung, Einträge (aktuelle Ansicht) und Zusammenfassung; Statuszeile,
  Suche, Hinweise, Überprüfung und fehlende Personen werden nicht gedruckt. Spaltenköpfe werden jetzt
  gedruckt (vorher versteckte `button { display:none }` auch die Sortier-Knöpfe in den Köpfen).
- Spaltenart `duration` (Dauer): Eingabe h:mm oder h:mm:ss, gespeichert in ganzen Sekunden
  (höchstens 99999:59:59), CSV-Export als h:mm:ss.
- Einstellung `summary` der Anmeldeliste: Zusammenfassung unter der Liste (Einträge insgesamt, Summen
  von Zahl und Dauer, Anzahl je Auswahl und Ja/Nein), wird im Browser berechnet.
- Mailvorlagen: gemeinsame Platzhalter `{{name}}`, `{{email}}`, `{{site}}` für alle Mails,
  `{{expires}}` bei Anmelde-Link und Überprüfung; Knopf „Platzhalter einfügen“ im Dialog.
  `mailtpl.Render` bekommt dafür die Empfänger-Adresse.
- `TT_MAIL_NAME` (optional): Name des Absenders; setup-server.sh fragt ihn ab.
- Meldungen im Live-Bereich verschwinden nach 15 s und beim Seitenwechsel (außer direkt nach der Aktion).

Vorschläge beim Eintippen (Martin 17:47 freigegeben, Branch `vorschlaege`):

- `GET /api/v1/people?q=` (ab 3 Zeichen, höchstens 10, 60 Abfragen/Minute pro Konto).
- Nur wer Listen oder Gruppen verwaltet (Admin, `*.create`, `core.groups.own`, Verwaltung einer Liste), nie Gäste.
- Admins finden alle; andere nur Personen aus Listen, die sie verwalten (Einträge, Einladungen, Rollen,
  Gruppen der Liste), Mitglieder gemeinsamer geteilter Gruppen und der eigenen privaten Gruppen.
  Mitglieder fremder privater Gruppen sehen sich gegenseitig nicht.
- Migration 0008: `users.suggest` (Profil: „Anderen beim Eintippen vorschlagen“), in der Datenauskunft.
- Oberfläche: Combobox (APG) an Rollen-Zuweisung und Mitgliedern eigener Gruppen; bei Checklisten ein
  eigenes Suchfeld „Person suchen und hinzufügen“ (Textarea darf keine Combobox-Rolle haben).

Mitteilungen aufs Gerät (Web Push, Martin 17:54/17:55 freigegeben, Branch `mitteilungen`):

- Paket `internal/push`: Verschlüsselung RFC 8291 (aes128gcm) und VAPID RFC 8292 nur mit der Go-Standardbibliothek;
  lokal unabhängig mit Python `http_ece` + `cryptography` gegengeprüft (entschlüsselt, JWT-Signatur gültig).
- VAPID-Schlüssel wird beim ersten Gebrauch erzeugt und in `push_keys` gespeichert (nie ändern).
- Endpunkte nur von bekannten Push-Diensten (Google, Mozilla, Apple, Microsoft), keine Weiterleitungen (SSRF).
- `push.Notify` ersetzt `imail.Enqueue` für alle Mails außer dem Anmelde-Link: Mail und/oder Mitteilung je
  Profil (`notify_mail`, `notify_push`, beide Standard an). Ohne Gerät oder wenn keine Mitteilung ankommt,
  geht immer die Mail (nichts geht verloren). `push_outbox` wird nach dem Versand gelöscht.
- Angebot „Mitteilungen erlauben?“ nur ein einziges Mal pro Konto (`users.push_asked`), danach nur im Profil.
- Browser-Tests: Config erlaubt Mitteilungen (kein Angebot); der Login-Link-Test setzt die Erlaubnis zurück und
  prüft das Angebot.

Offen: Backup; Martin testet mit NVDA/VoiceOver.
