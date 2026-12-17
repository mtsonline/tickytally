-- Einladungslink pro Liste: Personen ohne Konto können sich über Link oder QR-Code registrieren.
-- So registrierte Konten (Gäste) sehen nur die Listen, zu denen sie eingeladen wurden, und öffentliche Listen.
ALTER TABLE lists ADD COLUMN invite_token text UNIQUE; -- NULL: kein Einladungslink
ALTER TABLE login_links ADD COLUMN invite_list bigint REFERENCES lists ON DELETE CASCADE;

CREATE TABLE list_invitees (
  list_id    bigint NOT NULL REFERENCES lists ON DELETE CASCADE,
  user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (list_id, user_id)
);
CREATE INDEX list_invitees_user ON list_invitees (user_id);
