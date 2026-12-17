-- Aussehen der Seite (eine Zeile): Name, Akzentfarben hell/dunkel, Logo.
CREATE TABLE branding (
  id           boolean PRIMARY KEY DEFAULT true CHECK (id),
  name         text NOT NULL DEFAULT '',
  accent       text NOT NULL DEFAULT '',
  accent_dark  text NOT NULL DEFAULT '',
  logo         bytea,
  logo_version integer NOT NULL DEFAULT 0,
  updated_at   timestamptz NOT NULL DEFAULT now()
);
INSERT INTO branding DEFAULT VALUES;
