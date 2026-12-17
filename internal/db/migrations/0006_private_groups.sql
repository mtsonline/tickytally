-- Private Gruppen: von Personen mit dem Recht „Eigene Gruppen anlegen“ für sich selbst angelegt,
-- nur für sie und Admins sichtbar. owner_id NULL = gemeinsame Gruppe der Verwaltung.
ALTER TABLE groups ADD COLUMN owner_id bigint REFERENCES users ON DELETE CASCADE;
DROP INDEX groups_name;
CREATE UNIQUE INDEX groups_name_owner ON groups (coalesce(owner_id, 0), lower(name));
CREATE INDEX groups_owner ON groups (owner_id) WHERE owner_id IS NOT NULL;
CREATE INDEX audit_actor_action ON audit_log (actor_id, action, at);
