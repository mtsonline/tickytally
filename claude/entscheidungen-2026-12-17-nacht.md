# Entscheidungen 17.12.2026 nachts (Martin)

## Rollen und Rechte
- Rechte gibt es nur über Rollen, keine Einzelrechte für Personen oder Gruppen.
- Rollen sind frei anlegbar und mit Rechten flexibel versehbar, auch pro Liste.
- Personen (und Gruppen) werden pro Liste einer Rolle zugeordnet.
- Auch die globalen Rechte (Administration, Listen anlegen) laufen über Rollen.

## Umsetzung (Vorschlag von Claude, so gebaut)
- Fester Katalog aus den Manifesten: globale Rechte (`core.admin`, `signup.create`) und Listenrechte
  (`core.list.edit`, `core.list.delete`, `core.list.roles`, `core.entries.read`, `core.entries.edit`, `core.review.send`).
- Eingebaute Rollen: Administration, Alle mit Konto (gilt automatisch), Vorlagen Mitverwaltung und Einsicht.
- Eigentümer und Administration haben in einer Liste immer alle Rechte.
- Wer Rollen vergibt, kann nur Rechte weitergeben oder entziehen, die er in der Liste selbst hat.
- Personen werden per Mail-Adresse zugeordnet (keine Benutzerliste für Nicht-Admins), höchstens 20 Abfragen pro Minute und Konto.

## Arbeitszeit
- Verbrauch 00:45: 25 %. Spätestens 02:45 pausieren und Stand dokumentieren; Martin entscheidet morgen übers Weitermachen.

## Konto löschen (17.12.2026)
- Einträge bleiben, werden anonymisiert: Konto ohne Name und Mail, Passkeys, Schlüssel und Sitzungen gelöscht.
- Werte von Freitext- und Mail-Spalten werden mit entfernt (können Namen enthalten).
