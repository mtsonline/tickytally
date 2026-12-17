# Fortschritt 17.12.2026 spätabends: Stand für die Testphase

Gemergt seit `fortschritt-2026-12-17-abend.md` (PR 35 bis 45):

- 35 „Über“, automatisches Update, eingeklappte Profil-Bereiche. 36 Mitteilungs-Titel, Klick führt zum Eintrag.
- 37 „Für dich offen“ auf der Startseite.
- 38 bis 41 Terminfindung: Termine beim Anlegen, Vorschläge anderer (Migration 0010), Antworten frei wählbar,
  Plätze, Ergebnis erst nach dem Ende (0011), Mehrfachauswahl (0012), Umschalt-Knopf bei einer Antwort.
- 40 Checklisten: Punkte beim Anlegen, Punkte von anderen, Sortierung, Raster.
- 41 Einstellungsart `choice` in Manifesten; „Standardansicht“ bei allen Listentypen.
- 42 „Umfrage“ heißt „Abstimmung“ (nur Bezeichnungen, Kennung `poll` bleibt).
- 43 Plugin `survey`: „Umfrage (einfach)“ und „Umfrage (komplex)“ (Modell `survey`, Manifest `item_answers`,
  Migration 0013 `list_items.answers`).
- 44 Ansicht „Diagramm“ und grüne Kugel. 45 Modernes Aussehen (nur angemeldet, `html.fancy`; Anmeldeseite unverändert).

Technik-Hinweise:
- Nächste Migration: 0014. Gemergte Migrationen nie ändern.
- Breiten und andere Stile per CSSOM setzen: die CSP verbietet `style`-Attribute.
- Keine Animationen mit `opacity` auf Text und keine Farb-Übergänge: axe misst sonst mitten in der Animation.
- `defaultAnswers` nie als Ziel von `json.Unmarshal` verwenden (gemeinsames Slice), immer kopieren.

- 47 „Anonym“ bei allen Listentypen (Martin 21:53: Namen sehen nur die Verwaltenden; Kommentare aus;
  Zugewiesene und Einträge anderer ohne Namen) und „Geheim“ bei Umfragen und Abstimmung (niemand sieht Namen,
  auch Export und API nicht). Beides lässt sich nicht ausschalten, sobald jemand mitgemacht hat
  (`err.anonymity_kept`). Ehrlich beschrieben: die Zuordnung bleibt in der Datenbank gespeichert
  (Ändern der Antwort, keine doppelten Stimmen), wer Datenbankzugriff hat, könnte sie sehen.

Offen:
- Backup; Einbettung ins Wiki (nur nach Absprache); Martin testet mit NVDA/VoiceOver.
