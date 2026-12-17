-- Wie lange eine Anmeldung gilt, getrennt nach Passkey und Mail-Link (Tage, 0 = bis zum Abmelden).
ALTER TABLE retention
  ADD COLUMN session_passkey_days int NOT NULL DEFAULT 0 CHECK (session_passkey_days BETWEEN 0 AND 3650),
  ADD COLUMN session_link_days    int NOT NULL DEFAULT 7 CHECK (session_link_days BETWEEN 0 AND 3650);
