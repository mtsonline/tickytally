-- Änderungsprotokoll einsehen: Zuordnung zur Liste (für den Filter) und Indizes für die Ansicht.
ALTER TABLE audit_log ADD COLUMN list_id bigint; -- keine Fremdschlüssel: gelöschte Listen bleiben im Protokoll

UPDATE audit_log SET list_id = entity_id WHERE entity = 'list';
UPDATE audit_log SET list_id = (after->>'list')::bigint
  WHERE list_id IS NULL AND jsonb_typeof(after) = 'object' AND jsonb_typeof(after->'list') = 'number';
UPDATE audit_log SET list_id = (before->>'list')::bigint
  WHERE list_id IS NULL AND jsonb_typeof(before) = 'object' AND jsonb_typeof(before->'list') = 'number';
UPDATE audit_log a SET list_id = e.list_id FROM entries e WHERE a.list_id IS NULL AND a.entity = 'entry' AND e.id = a.entity_id;

CREATE INDEX audit_at ON audit_log (at);
CREATE INDEX audit_list ON audit_log (list_id, at) WHERE list_id IS NOT NULL;
CREATE INDEX audit_entity ON audit_log (entity, entity_id);
CREATE INDEX mail_outbox_created ON mail_outbox (created_at);
