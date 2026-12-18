-- Questionnaire: the question kind "slider" (a value between min and max in steps).
ALTER TABLE list_items DROP CONSTRAINT list_items_kind_check;
ALTER TABLE list_items ADD CONSTRAINT list_items_kind_check
  CHECK (kind IN ('choice', 'choices', 'yesno', 'scale', 'slider', 'number', 'date', 'text', 'textarea', 'section', 'page'));
