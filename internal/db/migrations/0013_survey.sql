-- Komplexe Umfrage: eigene Antwortmöglichkeiten pro Punkt (NULL = Ja, Vielleicht, Nein).
ALTER TABLE list_items ADD COLUMN answers jsonb;
