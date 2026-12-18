# Entscheidungen 2026-12-18 Vormittag (Martin)

Besprochen im Projekt-Chat, freigegeben am 2026-12-18 um 10:31 UTC („alles so wie vorgeschlagen,
inkl. Kalender-Vorschlag und Kästchen für Benachrichtigung per Default an“).

## Reihenfolge der Pakete
1. **Antworten-Baustein:** Antworten und Auswahlmöglichkeiten werden einzeln in einem Dialog
   hinzugefügt bzw. geändert, mit Entfernen und Nach oben/unten. Erst nach dem Speichern zählt
   etwas als hinzugefügt (Screenreader-Fehler „Antwort hinzugefügt“ bei leerer Zeile).
   Auswahl-Spalten bei Anmeldelisten bekommen „Mehrfachauswahl erlauben“.
2. **Menü und Seiten:** „Neue Liste“ aufklappbar mit den Typen alphabetisch (nur erlaubte);
   Startseite „Übersicht“ mit „Für dich offen“ (leer: Hinweis + Link); eigene Seite „Listen“.
3. **Mails und Kalender:**
   - Willkommensmail beim Anlegen von Personen: Anmelde-Link 7 Tage gültig, einmalig; „noch nicht
     bestätigt“ bis zur ersten Anmeldung, „Erneut senden“; Text in der Verwaltung anpassbar.
   - Info-Mail beim Zuordnen von Personen/Gruppen zu einer Liste; Kästchen „Personen
     benachrichtigen“ standardmäßig an; Push statt Mail wie bei anderen Benachrichtigungen.
   - Kalender: persönlicher, geheimer Abo-Link (Fristen und festgelegte Termine; neu erzeugbar),
     Knopf „In Kalender eintragen“ (.ics), Anhang bei der ersten Mail zu einer Liste und bei
     Datumsänderung. Eine Web-App kann nicht selbst in den Gerätekalender schreiben.
4. **App-Ansicht:** Leiste unten (Übersicht, Listen, Gruppen, Profil), Rest im Menü; oben Abbrechen
   links und Speichern rechts, unten trotzdem Speichern; im Profil pro Gerät „Automatisch“
   (App-Ansicht in der installierten App und am Handy), „Immer App“, „Immer Web“.
5. **Fragebogen (komplexe Umfrage):** Fragearten (Auswahl eine/mehrere, Text kurz/lang, Zahl,
   Datum, Ja/Nein, Skala), Abschnitt, Neue Seite, Pflichtfrage, Dankestext, „Jede Frage auf eigener
   Seite“, Seite x von y, Zurück; jede Antwort sofort gespeichert. Automatisch weiter nur nach
   Tippen/Klicken, nicht bei Tastatur-Auswahl (WCAG 3.2.2), mit Hinweis oben; bei Mehrfachauswahl
   immer „Weiter“. Vorher kurzer Plan.
6. **Extras (alle):** Warteliste, Liste kopieren / als Vorlage, Zusatzfragen bei Terminfindung,
   Rangfolge und Punkte verteilen als Abstimmungsart, Zeitzone im Profil.

Bewusst nicht: Kalender-Abgleich frei/belegt (Doodle Booking), Passwort pro Liste (Framadate).
