-- Optionaler Benutzername (z. B. aus REMOTE_USER, OIDC preferred_username oder LDAP uid).
-- Nicht verpflichtend: Konten mit Mail-Link, Passkey oder von Hand angelegt brauchen keinen.
ALTER TABLE users ADD COLUMN username text CHECK (username IS NULL OR length(username) BETWEEN 1 AND 100);
CREATE UNIQUE INDEX users_username ON users (lower(username)) WHERE username IS NOT NULL;

-- Zuordnung bei OIDC und Proxy: über die Mail-Adresse oder den Benutzernamen
ALTER TABLE login_settings
  ADD COLUMN oidc_match          text NOT NULL DEFAULT 'email' CHECK (oidc_match IN ('email', 'username')),
  ADD COLUMN oidc_claim_username text NOT NULL DEFAULT 'preferred_username' CHECK (length(oidc_claim_username) <= 100),
  ADD COLUMN proxy_match         text NOT NULL DEFAULT 'email' CHECK (proxy_match IN ('email', 'username')),
  ADD COLUMN proxy_email_header  text NOT NULL DEFAULT '' CHECK (length(proxy_email_header) <= 100);

-- LDAP: Attribut für den Benutzernamen (leer = keiner)
ALTER TABLE directory_settings ADD COLUMN attr_username text NOT NULL DEFAULT '' CHECK (length(attr_username) <= 100);
