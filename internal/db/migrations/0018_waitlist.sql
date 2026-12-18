-- Waiting list of sign-up lists: entries beyond the places wait and move up
-- in order (oldest first) as soon as a place is free.
ALTER TABLE entries ADD COLUMN waiting boolean NOT NULL DEFAULT false;
CREATE INDEX entries_waiting ON entries (list_id, id) WHERE waiting;
