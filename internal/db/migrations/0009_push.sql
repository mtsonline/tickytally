-- Mitteilungen aufs Gerät (Web Push, RFC 8030/8291/8292).
-- Wie benachrichtigt wird: per Mail, als Mitteilung oder beides (Profil).
ALTER TABLE users ADD COLUMN notify_mail boolean NOT NULL DEFAULT true;
ALTER TABLE users ADD COLUMN notify_push boolean NOT NULL DEFAULT true;
-- Nach dem Erlauben von Mitteilungen wird nur ein einziges Mal gefragt (danach nur im Profil).
ALTER TABLE users ADD COLUMN push_asked boolean NOT NULL DEFAULT false;

-- VAPID-Schlüssel des Servers (einmal erzeugt, nie geändert, sonst gelten alle Geräte nicht mehr).
CREATE TABLE push_keys (
  id          boolean PRIMARY KEY DEFAULT true CHECK (id),
  private_key bytea NOT NULL, -- P-256, 32 Bytes
  public_key  bytea NOT NULL, -- unkomprimiert, 65 Bytes
  created_at  timestamptz NOT NULL DEFAULT now()
);

-- Geräte, die Mitteilungen erlaubt haben. Der Endpunkt gehört einem bekannten Push-Dienst.
CREATE TABLE push_subscriptions (
  id         bigserial PRIMARY KEY,
  user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  endpoint   text NOT NULL UNIQUE CHECK (length(endpoint) <= 2000),
  p256dh     bytea NOT NULL,
  auth       bytea NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_ok    timestamptz
);
CREATE INDEX push_subscriptions_user ON push_subscriptions (user_id);

-- Warteschlange: wird nach dem Versand gelöscht (der Link kann ein Zugangs-Token enthalten).
-- mail_body/mail_ics: nur gesetzt, wenn keine Mail ging; kommt die Mitteilung auf keinem Gerät an,
-- geht stattdessen diese Mail hinaus, damit nichts verloren geht.
CREATE TABLE push_outbox (
  id         bigserial PRIMARY KEY,
  user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  to_addr    text NOT NULL,
  subject    text NOT NULL,
  url        text NOT NULL,
  mail_body  text NOT NULL DEFAULT '',
  mail_ics   text NOT NULL DEFAULT '',
  attempts   integer NOT NULL DEFAULT 0,
  next_try   timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX push_outbox_due ON push_outbox (next_try);
