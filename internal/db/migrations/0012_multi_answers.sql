-- Terminfindung mit Mehrfachauswahl: eine Person kann pro Termin mehrere Antworten geben.
-- Der Schlüssel enthält deshalb die Antwort (Häkchen und Stimmen sind immer "yes").
ALTER TABLE item_marks DROP CONSTRAINT item_marks_pkey;
ALTER TABLE item_marks ADD PRIMARY KEY (item_id, user_id, answer);
