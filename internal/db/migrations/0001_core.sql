-- Kern-Schema. Bis zum ersten Release werden Änderungen direkt hier eingetragen.

CREATE TABLE users (
  id          bigserial PRIMARY KEY,
  email       text NOT NULL CHECK (email = lower(email) AND length(email) BETWEEN 3 AND 254),
  name        text NOT NULL DEFAULT '' CHECK (length(name) <= 200),
  kind        text NOT NULL DEFAULT 'user' CHECK (kind IN ('user', 'guest')),
  lang        text NOT NULL DEFAULT 'de' CHECK (lang IN ('de', 'en')),
  webauthn_id bytea NOT NULL DEFAULT decode(replace(gen_random_uuid()::text || gen_random_uuid()::text, '-', ''), 'hex'),
  created_at  timestamptz NOT NULL DEFAULT now(),
  disabled_at timestamptz
);
CREATE UNIQUE INDEX users_email ON users (email);

CREATE TABLE groups (
  id         bigserial PRIMARY KEY,
  name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX groups_name ON groups (lower(name));

CREATE TABLE user_groups (
  user_id  bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  group_id bigint NOT NULL REFERENCES groups ON DELETE CASCADE,
  PRIMARY KEY (user_id, group_id)
);

-- Globale Rechte (Schlüssel aus den Manifesten) für Benutzer oder Gruppen.
CREATE TABLE grants (
  perm     text NOT NULL,
  user_id  bigint REFERENCES users ON DELETE CASCADE,
  group_id bigint REFERENCES groups ON DELETE CASCADE,
  CHECK ((user_id IS NULL) <> (group_id IS NULL))
);
CREATE UNIQUE INDEX grants_user ON grants (perm, user_id) WHERE user_id IS NOT NULL;
CREATE UNIQUE INDEX grants_group ON grants (perm, group_id) WHERE group_id IS NOT NULL;

CREATE TABLE sessions (
  token_hash bytea PRIMARY KEY,
  user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL
);
CREATE INDEX sessions_user ON sessions (user_id);

CREATE TABLE login_links (
  token_hash bytea PRIMARY KEY,
  email      text NOT NULL,
  guest      boolean NOT NULL DEFAULT false,
  next       text NOT NULL DEFAULT '/',
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  used_at    timestamptz
);
CREATE INDEX login_links_email ON login_links (email, created_at);

CREATE TABLE passkeys (
  id         bytea PRIMARY KEY,
  user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  name       text NOT NULL DEFAULT '' CHECK (length(name) <= 100),
  credential jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_used  timestamptz
);
CREATE INDEX passkeys_user ON passkeys (user_id);

CREATE TABLE webauthn_challenges (
  id         bytea PRIMARY KEY,
  user_id    bigint REFERENCES users ON DELETE CASCADE,
  data       jsonb NOT NULL,
  expires_at timestamptz NOT NULL
);

CREATE TABLE api_keys (
  id         bigserial PRIMARY KEY,
  user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
  token_hash bytea NOT NULL UNIQUE,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_used  timestamptz
);

-- Postausgang: wird in derselben Transaktion wie die auslösende Änderung geschrieben.
CREATE TABLE mail_outbox (
  id         bigserial PRIMARY KEY,
  to_addr    text NOT NULL,
  subject    text NOT NULL,
  body       text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  next_try   timestamptz NOT NULL DEFAULT now(),
  attempts   int NOT NULL DEFAULT 0,
  sent_at    timestamptz,
  last_error text NOT NULL DEFAULT ''
);
CREATE INDEX mail_outbox_due ON mail_outbox (next_try) WHERE sent_at IS NULL;

CREATE TABLE lists (
  id           bigserial PRIMARY KEY,
  public_id    text NOT NULL UNIQUE,
  type         text NOT NULL,
  owner_id     bigint NOT NULL REFERENCES users,
  title        text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  description  text NOT NULL DEFAULT '' CHECK (length(description) <= 5000),
  columns      jsonb NOT NULL DEFAULT '[]',
  settings     jsonb NOT NULL DEFAULT '{}',
  visibility   text NOT NULL DEFAULT 'authenticated' CHECK (visibility IN ('public', 'authenticated', 'groups')),
  allow_guests boolean NOT NULL DEFAULT false,
  entries_public boolean NOT NULL DEFAULT false, -- Teilnehmende sehen die Einträge anderer
  closed       boolean NOT NULL DEFAULT false,
  publish_at   timestamptz,               -- vorher nur für Ersteller und Verwaltung sichtbar
  closes_at    timestamptz,               -- danach keine Einträge oder Änderungen mehr
  reminders    jsonb NOT NULL DEFAULT '[]', -- Minuten vor closes_at, zu denen erinnert wird
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  deleted_at   timestamptz
);
CREATE INDEX lists_owner ON lists (owner_id) WHERE deleted_at IS NULL;

CREATE TABLE list_groups (
  list_id  bigint NOT NULL REFERENCES lists ON DELETE CASCADE,
  group_id bigint NOT NULL REFERENCES groups ON DELETE CASCADE,
  PRIMARY KEY (list_id, group_id)
);

-- roles per list: members of a group manage the list or may see all entries
CREATE TABLE list_roles (
  list_id  bigint NOT NULL REFERENCES lists ON DELETE CASCADE,
  group_id bigint NOT NULL REFERENCES groups ON DELETE CASCADE,
  role     text NOT NULL CHECK (role IN ('manage','read')),
  PRIMARY KEY (list_id, group_id)
);

CREATE TABLE entries (
  id         bigserial PRIMARY KEY,
  list_id    bigint NOT NULL REFERENCES lists ON DELETE CASCADE,
  user_id    bigint NOT NULL REFERENCES users,
  "values"   jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX entries_list ON entries (list_id, id);
CREATE INDEX entries_user ON entries (user_id);

-- Welche Erinnerungen schon verschickt (oder beim Speichern schon vorbei) sind.
CREATE TABLE list_reminders_sent (
  list_id bigint NOT NULL REFERENCES lists ON DELETE CASCADE,
  minutes int NOT NULL,
  sent_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (list_id, minutes)
);

-- Review: die Person bestätigt ihre Einträge über einen Link („alles korrekt“).
CREATE TABLE reviews (
  id           bigserial PRIMARY KEY,
  list_id      bigint NOT NULL REFERENCES lists ON DELETE CASCADE,
  user_id      bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  token_hash   bytea NOT NULL UNIQUE,
  requested_by bigint NOT NULL REFERENCES users,
  requested_at timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL,
  confirmed_at timestamptz,
  UNIQUE (list_id, user_id)
);

-- Unveränderliches Änderungsprotokoll.
CREATE TABLE audit_log (
  id        bigserial PRIMARY KEY,
  at        timestamptz NOT NULL DEFAULT now(),
  actor_id  bigint,
  action    text NOT NULL,
  entity    text NOT NULL,
  entity_id bigint,
  before    jsonb,
  after     jsonb
);
