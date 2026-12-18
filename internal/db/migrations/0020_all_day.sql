-- Date finding: whole days without a time. starts_at (and ends_at, the last day of
-- several) then hold the day at 00:00 UTC; shown without time and time zone.
ALTER TABLE list_items ADD COLUMN all_day boolean NOT NULL DEFAULT false;
