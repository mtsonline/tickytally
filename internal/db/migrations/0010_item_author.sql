-- Wer einen Punkt bzw. Terminvorschlag angelegt hat (für „andere dürfen Termine vorschlagen“:
-- eigene Vorschläge darf man selbst ändern und löschen). Bei Kontolöschung wird es geleert.
ALTER TABLE list_items ADD COLUMN created_by bigint REFERENCES users ON DELETE SET NULL;
