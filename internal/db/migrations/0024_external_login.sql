-- Anmeldung über OpenID Connect und über einen vorgeschalteten Proxy (REMOTE_USER),
-- frei wählbare Texte der Anmelde-Knöpfe. Eine Zeile, in der Verwaltung einstellbar.
-- new_accounts: none = nur vorhandene Konten, guest = eingeschränktes Konto (sieht nur
-- seine Listen), user = volles Konto.
CREATE TABLE login_settings (
  id                   boolean PRIMARY KEY DEFAULT true CHECK (id),
  passkey_label_de     text NOT NULL DEFAULT '' CHECK (length(passkey_label_de) <= 60),
  passkey_label_en     text NOT NULL DEFAULT '' CHECK (length(passkey_label_en) <= 60),
  oidc_enabled         boolean NOT NULL DEFAULT false,
  oidc_label_de        text NOT NULL DEFAULT '' CHECK (length(oidc_label_de) <= 60),
  oidc_label_en        text NOT NULL DEFAULT '' CHECK (length(oidc_label_en) <= 60),
  oidc_issuer          text NOT NULL DEFAULT '' CHECK (length(oidc_issuer) <= 500),
  oidc_client_id       text NOT NULL DEFAULT '' CHECK (length(oidc_client_id) <= 500),
  oidc_client_secret   text NOT NULL DEFAULT '' CHECK (length(oidc_client_secret) <= 2000),
  oidc_scopes          text NOT NULL DEFAULT 'openid profile email' CHECK (length(oidc_scopes) <= 500),
  oidc_claim_email     text NOT NULL DEFAULT 'email' CHECK (length(oidc_claim_email) <= 100),
  oidc_claim_name      text NOT NULL DEFAULT 'name' CHECK (length(oidc_claim_name) <= 100),
  oidc_trust_email     boolean NOT NULL DEFAULT false, -- Adresse gilt ohne email_verified als bestätigt
  oidc_domains         text NOT NULL DEFAULT '' CHECK (length(oidc_domains) <= 1000), -- erlaubte Mail-Domänen, leer = alle
  oidc_new_accounts    text NOT NULL DEFAULT 'none' CHECK (oidc_new_accounts IN ('none', 'guest', 'user')),
  proxy_enabled        boolean NOT NULL DEFAULT false,
  proxy_header         text NOT NULL DEFAULT 'Remote-User' CHECK (length(proxy_header) <= 100),
  proxy_name_header    text NOT NULL DEFAULT '' CHECK (length(proxy_name_header) <= 100),
  proxy_email_domain   text NOT NULL DEFAULT '' CHECK (length(proxy_email_domain) <= 200), -- für Benutzernamen ohne @
  proxy_trusted        text NOT NULL DEFAULT '' CHECK (length(proxy_trusted) <= 1000), -- IP-Adressen/Netze des Proxys
  proxy_new_accounts   text NOT NULL DEFAULT 'none' CHECK (proxy_new_accounts IN ('none', 'guest', 'user'))
);
INSERT INTO login_settings DEFAULT VALUES;

-- Verknüpfung eines Kontos mit dem Konto beim Anbieter (OIDC: issuer + sub)
CREATE TABLE user_identities (
  provider   text NOT NULL,
  subject    text NOT NULL,
  user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_login timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (provider, subject)
);
CREATE INDEX user_identities_user ON user_identities (user_id);

-- laufende OIDC-Anmeldungen (state, nonce, PKCE), wenige Minuten gültig
CREATE TABLE oidc_states (
  state_hash text PRIMARY KEY,
  nonce      text NOT NULL,
  verifier   text NOT NULL,
  next       text NOT NULL DEFAULT '/',
  expires_at timestamptz NOT NULL
);
