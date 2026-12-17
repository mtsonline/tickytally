-- Von Admins angepasste Mailtexte; ohne Eintrag gilt der eingebaute Text.
CREATE TABLE mail_templates (
  key        text NOT NULL,
  lang       text NOT NULL CHECK (lang IN ('de', 'en')),
  subject    text NOT NULL,
  body       text NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (key, lang)
);
