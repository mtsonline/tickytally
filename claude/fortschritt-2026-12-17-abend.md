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

Offen: Backup; Martin testet mit NVDA/VoiceOver.
