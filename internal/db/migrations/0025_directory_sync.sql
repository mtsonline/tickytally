-- Abgleich von Personen und Gruppen aus einem Verzeichnis (LDAP, Active Directory).
-- Keine Anmeldung mit LDAP-Passwort: angemeldet wird weiter mit Mail-Link, Passkey oder SSO.
-- group_mode: memberof = Gruppen aus einem Attribut der Person (AD: memberOf),
--             search = Gruppen suchen, in denen die Person Mitglied ist (groupOfNames: member).
CREATE TABLE directory_settings (
  id                  boolean PRIMARY KEY DEFAULT true CHECK (id),
  enabled             boolean NOT NULL DEFAULT false,
  url                 text NOT NULL DEFAULT '' CHECK (length(url) <= 500),
  start_tls           boolean NOT NULL DEFAULT false,
  ca_cert             text NOT NULL DEFAULT '' CHECK (length(ca_cert) <= 20000), -- PEM, leer = Zertifikate des Systems
  bind_dn             text NOT NULL DEFAULT '' CHECK (length(bind_dn) <= 500),
  bind_password       text NOT NULL DEFAULT '' CHECK (length(bind_password) <= 1000),
  base_dn             text NOT NULL DEFAULT '' CHECK (length(base_dn) <= 500),
  user_filter         text NOT NULL DEFAULT '(&(objectClass=person)(mail=*))' CHECK (length(user_filter) <= 1000),
  disabled_filter     text NOT NULL DEFAULT '' CHECK (length(disabled_filter) <= 1000),
  attr_subject        text NOT NULL DEFAULT 'entryUUID' CHECK (length(attr_subject) <= 100),
  attr_email          text NOT NULL DEFAULT 'mail' CHECK (length(attr_email) <= 100),
  attr_name           text NOT NULL DEFAULT 'displayName' CHECK (length(attr_name) <= 100),
  group_mode          text NOT NULL DEFAULT 'memberof' CHECK (group_mode IN ('none', 'memberof', 'search')),
  attr_groups         text NOT NULL DEFAULT 'memberOf' CHECK (length(attr_groups) <= 100),
  group_base_dn       text NOT NULL DEFAULT '' CHECK (length(group_base_dn) <= 500), -- nur Gruppen darunter, leer = alle
  group_filter        text NOT NULL DEFAULT '(objectClass=groupOfNames)' CHECK (length(group_filter) <= 1000),
  group_member_attr   text NOT NULL DEFAULT 'member' CHECK (length(group_member_attr) <= 100),
  group_name_attr     text NOT NULL DEFAULT 'cn' CHECK (length(group_name_attr) <= 100),
  interval_minutes    int NOT NULL DEFAULT 60 CHECK (interval_minutes BETWEEN 5 AND 10080),
  create_users        boolean NOT NULL DEFAULT true,
  new_kind            text NOT NULL DEFAULT 'user' CHECK (new_kind IN ('user', 'guest')),
  disable_missing     boolean NOT NULL DEFAULT true,
  max_disable_percent int NOT NULL DEFAULT 10 CHECK (max_disable_percent BETWEEN 0 AND 100),
  last_run_at         timestamptz
);
INSERT INTO directory_settings DEFAULT VALUES;

-- Läufe des Abgleichs (nur Zahlen, keine Personen)
CREATE TABLE directory_runs (
  id           bigserial PRIMARY KEY,
  started_at   timestamptz NOT NULL DEFAULT now(),
  finished_at  timestamptz,
  status       text NOT NULL CHECK (status IN ('running', 'ok', 'preview', 'refused', 'failed')),
  manual       boolean NOT NULL DEFAULT false, -- false = Zeitplan
  triggered_by bigint REFERENCES users ON DELETE SET NULL, -- NULL bei manual: Konto inzwischen gelöscht
  counts       jsonb NOT NULL DEFAULT '{}',
  message      text NOT NULL DEFAULT ''
);

-- vom Abgleich gesperrt: wird wieder entsperrt, wenn die Person zurück im Verzeichnis ist
ALTER TABLE user_identities ADD COLUMN sync_disabled boolean NOT NULL DEFAULT false;

-- Gruppen aus dem Verzeichnis (DN klein geschrieben); solange der Abgleich an ist, nur lesbar
ALTER TABLE groups ADD COLUMN external_id text;
CREATE UNIQUE INDEX groups_external ON groups (external_id) WHERE external_id IS NOT NULL;
