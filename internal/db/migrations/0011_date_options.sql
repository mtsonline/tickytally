-- Terminfindung: eigene Antwortmöglichkeiten pro Liste (NULL = Ja, Vielleicht, Nein)
-- und Plätze pro Termin (0 = unbegrenzt).
ALTER TABLE lists ADD COLUMN answers jsonb;
ALTER TABLE list_items ADD COLUMN capacity int NOT NULL DEFAULT 0 CHECK (capacity BETWEEN 0 AND 10000);

-- Antworten sind jetzt Kennungen der Antwortmöglichkeiten statt fest yes/maybe/no.
DO $$
DECLARE c text;
BEGIN
  FOR c IN SELECT conname FROM pg_constraint
    WHERE conrelid = 'item_marks'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%answer%'
  LOOP
    EXECUTE format('ALTER TABLE item_marks DROP CONSTRAINT %I', c);
  END LOOP;
END $$;
ALTER TABLE item_marks ADD CONSTRAINT item_marks_answer_id CHECK (answer ~ '^[a-z0-9]{1,12}$');
