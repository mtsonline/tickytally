-- Time zone of a person (IANA name, e.g. Europe/Vienna); '' = automatic:
-- the device's zone in the app, the server's default zone in mails.
ALTER TABLE users ADD COLUMN time_zone text NOT NULL DEFAULT '' CHECK (length(time_zone) <= 64);
