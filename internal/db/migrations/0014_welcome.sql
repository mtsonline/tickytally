-- Willkommensmail: Konten gelten als bestätigt, sobald sich die Person einmal angemeldet hat.
ALTER TABLE users ADD COLUMN confirmed_at timestamptz;
-- Bestehende Konten: bestätigt, wenn es Spuren einer Anmeldung gibt.
UPDATE users u SET confirmed_at = u.created_at
WHERE EXISTS (SELECT 1 FROM passkeys p WHERE p.user_id = u.id)
   OR EXISTS (SELECT 1 FROM sessions s WHERE s.user_id = u.id)
   OR EXISTS (SELECT 1 FROM api_keys k WHERE k.user_id = u.id)
   OR EXISTS (SELECT 1 FROM login_links l WHERE l.email = u.email AND l.used_at IS NOT NULL)
   OR EXISTS (SELECT 1 FROM audit_log a WHERE a.actor_id = u.id);
-- Willkommens-Links gelten länger; beim erneuten Senden wird der alte ungültig.
ALTER TABLE login_links ADD COLUMN welcome boolean NOT NULL DEFAULT false;
CREATE INDEX login_links_expires ON login_links (expires_at);
