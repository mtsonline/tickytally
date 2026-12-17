-- Vorschläge beim Eintippen von Mail-Adressen: jede Person kann im Profil abschalten,
-- dass sie anderen vorgeschlagen wird.
ALTER TABLE users ADD COLUMN suggest boolean NOT NULL DEFAULT true;
