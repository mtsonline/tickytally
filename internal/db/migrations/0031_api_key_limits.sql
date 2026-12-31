-- API-Schlüssel mit Ablauf (NULL = unbegrenzt) und nur zum Lesen. Vorhandene Schlüssel gelten weiter wie bisher.
ALTER TABLE api_keys
  ADD COLUMN expires_at timestamptz,
  ADD COLUMN read_only  boolean NOT NULL DEFAULT false;
