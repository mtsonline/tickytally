-- Kern-Schema. Bis zum ersten Release werden Änderungen direkt hier eingetragen.

CREATE TABLE users (
  id          bigserial PRIMARY KEY,
  email       text NOT NULL CHECK (email = lower(email) AND length(email) BETWEEN 3 AND 254),
  name        text NOT NULL DEFAULT '' CHECK (length(name) <= 200),
  kind        text NOT NULL DEFAULT 'user' CHECK (kind IN ('user', 'guest', 'deleted')), -- deleted: anonymisiert, Einträge bleiben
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
  last_error text NOT NULL DEFAULT '',
  ics        text NOT NULL DEFAULT '' -- Kalenderdatei als Anhang (wird mit dem Text gelöscht)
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
  removed_columns jsonb NOT NULL DEFAULT '[]', -- entfernte Spalten (Werte bleiben), zum Wiederherstellen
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

-- Rollen: Rechte (Schlüssel aus den Manifesten) gibt es nur über Rollen.
-- scope global: für die ganze App; scope list: Vorlage für alle Listen
-- (list_id leer) oder eigene Rolle einer Liste.
-- builtin: admin (core.admin), everyone (gilt für alle vollen Konten),
-- co_manage und view (Vorlagen). Eingebaute Rollen lassen sich nicht löschen.
CREATE TABLE roles (
  id      bigserial PRIMARY KEY,
  builtin text UNIQUE CHECK (builtin IN ('admin','everyone','co_manage','view')),
  name    text NOT NULL DEFAULT '',
  scope   text NOT NULL CHECK (scope IN ('global','list')),
  list_id bigint REFERENCES lists ON DELETE CASCADE,
  perms   text[] NOT NULL DEFAULT '{}',
  CHECK (scope = 'list' OR list_id IS NULL),
  CHECK (builtin IS NOT NULL OR name <> '')
);

-- Wer eine Rolle hat: eine Person oder eine Gruppe, global (list_id leer)
-- oder in einer Liste.
CREATE TABLE role_members (
  id       bigserial PRIMARY KEY,
  role_id  bigint NOT NULL REFERENCES roles ON DELETE CASCADE,
  list_id  bigint REFERENCES lists ON DELETE CASCADE,
  user_id  bigint REFERENCES users ON DELETE CASCADE,
  group_id bigint REFERENCES groups ON DELETE CASCADE,
  CHECK ((user_id IS NULL) <> (group_id IS NULL))
);
CREATE UNIQUE INDEX role_members_user ON role_members (role_id, coalesce(list_id, 0), user_id) WHERE user_id IS NOT NULL;
CREATE UNIQUE INDEX role_members_group ON role_members (role_id, coalesce(list_id, 0), group_id) WHERE group_id IS NOT NULL;
CREATE INDEX role_members_list ON role_members (list_id);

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
-- Punkte einer Liste (Checklisten; allgemein für Listentypen mit model=items)
CREATE TABLE list_items (
  id          bigserial PRIMARY KEY,
  list_id     bigint NOT NULL REFERENCES lists ON DELETE CASCADE,
  pos         int NOT NULL DEFAULT 0,
  title       text NOT NULL CHECK (length(title) <= 200), -- Pflicht bei Checklisten, bei Terminen optional
  description text NOT NULL DEFAULT '' CHECK (length(description) <= 2000),
  due_at      timestamptz,
  starts_at   timestamptz, -- Terminvorschlag
  ends_at     timestamptz CHECK (ends_at > starts_at),
  chosen      boolean NOT NULL DEFAULT false, -- festgelegter Termin
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX list_items_list ON list_items (list_id, pos);
CREATE UNIQUE INDEX list_items_chosen ON list_items (list_id) WHERE chosen;
CREATE TABLE item_assignees (
  item_id bigint NOT NULL REFERENCES list_items ON DELETE CASCADE,
  user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  PRIMARY KEY (item_id, user_id)
);
CREATE TABLE item_marks ( -- Häkchen oder Antwort: je Person höchstens eins pro Punkt
  item_id bigint NOT NULL REFERENCES list_items ON DELETE CASCADE,
  user_id bigint NOT NULL REFERENCES users,
  answer  text NOT NULL DEFAULT 'yes' CHECK (answer IN ('yes', 'maybe', 'no')),
  at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (item_id, user_id)
);
CREATE TABLE item_comments (
  id         bigserial PRIMARY KEY,
  item_id    bigint NOT NULL REFERENCES list_items ON DELETE CASCADE,
  user_id    bigint NOT NULL REFERENCES users,
  body       text NOT NULL CHECK (length(body) BETWEEN 1 AND 2000),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX item_comments_item ON item_comments (item_id, id);

-- Aufbewahrungsfristen (eine Zeile, in der Verwaltung einstellbar)
CREATE TABLE retention (
  id         boolean PRIMARY KEY DEFAULT true CHECK (id),
  trash_days int NOT NULL DEFAULT 30 CHECK (trash_days BETWEEN 1 AND 3650),   -- gelöschte Listen im Papierkorb
  audit_days int NOT NULL DEFAULT 365 CHECK (audit_days BETWEEN 30 AND 3650), -- Änderungsprotokoll
  mail_days  int NOT NULL DEFAULT 90 CHECK (mail_days BETWEEN 1 AND 3650)     -- Empfänger/Betreff gesendeter Mails
);
INSERT INTO retention DEFAULT VALUES;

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
