-- Persönlicher Kalender-Abo-Link: nur der Hash des geheimen Teils wird gespeichert.
ALTER TABLE users ADD COLUMN calendar_hash bytea UNIQUE;
ALTER TABLE users ADD COLUMN calendar_created timestamptz;
