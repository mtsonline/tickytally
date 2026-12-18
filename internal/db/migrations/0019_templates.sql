-- Own list templates: a snapshot of a list (settings, columns, points) to
-- start new lists from. Only the owner sees them.
CREATE TABLE list_templates (
  id         bigserial PRIMARY KEY,
  owner_id   bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  type       text NOT NULL,
  data       jsonb NOT NULL CHECK (jsonb_typeof(data) = 'object'),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX list_templates_owner ON list_templates (owner_id, name);
