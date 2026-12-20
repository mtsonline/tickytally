-- OpenID Connect: Gruppen aus einem Claim, Abmelden beim Anbieter (RP-initiated Logout) und
-- Abmelden durch den Anbieter (Back-Channel Logout).

-- Gruppen: claim leer = aus; allowed = nur diese Gruppennamen (Komma oder Zeilen), leer = alle
ALTER TABLE login_settings
  ADD COLUMN oidc_claim_groups   text NOT NULL DEFAULT '' CHECK (length(oidc_claim_groups) <= 100),
  ADD COLUMN oidc_groups_allowed text NOT NULL DEFAULT '' CHECK (length(oidc_groups_allowed) <= 5000),
  ADD COLUMN oidc_single_logout  boolean NOT NULL DEFAULT false; -- beim Abmelden auch beim Anbieter abmelden

-- woher eine übernommene Gruppe kommt; external_id ist bei LDAP der DN, bei OIDC der Gruppenname
ALTER TABLE groups ADD COLUMN external_source text CHECK (external_source IN ('ldap', 'oidc'));
UPDATE groups SET external_source = 'ldap' WHERE external_id IS NOT NULL;
ALTER TABLE groups ADD CONSTRAINT groups_external_source CHECK ((external_id IS NULL) = (external_source IS NULL));
DROP INDEX groups_external;
CREATE UNIQUE INDEX groups_external ON groups (external_source, external_id) WHERE external_id IS NOT NULL;

-- Sitzungen aus einer OIDC-Anmeldung: Anbieter, dessen Sitzung (sid) und das ID-Token als Hinweis
-- fürs Abmelden beim Anbieter; alles fällt mit der Sitzung weg
ALTER TABLE sessions
  ADD COLUMN oidc_issuer   text,
  ADD COLUMN oidc_subject  text,
  ADD COLUMN oidc_sid      text,
  ADD COLUMN oidc_id_token text;
CREATE INDEX sessions_oidc ON sessions (oidc_issuer, oidc_sid) WHERE oidc_issuer IS NOT NULL;

-- schon benutzte Logout-Tokens (jti), gegen Wiederholung
CREATE TABLE oidc_logout_tokens (
  key        text PRIMARY KEY, -- issuer|jti
  expires_at timestamptz NOT NULL
);
