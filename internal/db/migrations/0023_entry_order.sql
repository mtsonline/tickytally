-- Sign-up lists: the order chosen by the managers. NULL = not moved: the entry keeps its place by id,
-- so new entries come at the end. Moving swaps the order keys of two entries.
ALTER TABLE entries ADD COLUMN position bigint;
