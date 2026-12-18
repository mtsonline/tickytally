-- Fragebogen (Umfrage komplex): Art, Pflicht und Einstellungen pro Frage; freie Antworten.
ALTER TABLE list_items ADD COLUMN kind text NOT NULL DEFAULT 'choice'
  CHECK (kind IN ('choice', 'choices', 'yesno', 'scale', 'number', 'date', 'text', 'textarea', 'section', 'page'));
ALTER TABLE list_items ADD COLUMN required boolean NOT NULL DEFAULT false;
ALTER TABLE list_items ADD COLUMN config jsonb;
-- Antworten auf Skala, Zahl, Datum und Text: je Person eine pro Frage.
CREATE TABLE item_responses (
  item_id bigint NOT NULL REFERENCES list_items ON DELETE CASCADE,
  user_id bigint NOT NULL REFERENCES users,
  value   text NOT NULL CHECK (length(value) BETWEEN 1 AND 5000),
  at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (item_id, user_id)
);
CREATE INDEX item_responses_user ON item_responses (user_id);
-- Mehrfachauswahl gilt im Fragebogen pro Frage: bisherige Listen mit Mehrfachauswahl behalten sie.
UPDATE list_items i SET kind = 'choices' FROM lists l
WHERE l.id = i.list_id AND l.type = 'survey_complex' AND l.settings->>'multiple_answers' = 'true';
