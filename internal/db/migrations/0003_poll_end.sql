-- Wann die Teilnehmenden über das Ende einer Umfrage benachrichtigt wurden (einmal pro Umfrage).
ALTER TABLE lists ADD COLUMN ended_notified_at timestamptz;
-- Schon beendete Umfragen nicht nachträglich melden.
UPDATE lists SET ended_notified_at = now() WHERE type = 'poll' AND (closed OR closes_at <= now());
