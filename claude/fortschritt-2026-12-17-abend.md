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

Offen: Backup; Martin testet mit NVDA/VoiceOver.
