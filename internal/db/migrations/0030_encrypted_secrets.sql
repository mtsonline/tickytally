-- Geheimnisse stehen ab jetzt verschlüsselt in der Datenbank (internal/secret, TT_SECRET_KEY).
-- Vorhandene Werte bekommen hier die Kennung „plain:“ und werden gleich nach den Migrationen, noch
-- vor dem Start des Servers, verschlüsselt (secret.Renew). Verschlüsselt sind sie länger; die Länge
-- der Eingabe prüft die App.
ALTER TABLE login_settings DROP CONSTRAINT login_settings_oidc_client_secret_check;
ALTER TABLE directory_settings DROP CONSTRAINT directory_settings_bind_password_check;
UPDATE login_settings SET oidc_client_secret = 'plain:' || oidc_client_secret WHERE oidc_client_secret <> '';
UPDATE directory_settings SET bind_password = 'plain:' || bind_password WHERE bind_password <> '';
UPDATE oidc_states SET verifier = 'plain:' || verifier WHERE verifier <> '';
UPDATE sessions SET oidc_id_token = 'plain:' || oidc_id_token WHERE oidc_id_token <> '';
UPDATE mail_outbox SET body = 'plain:' || body WHERE body <> '';
UPDATE push_outbox SET mail_body = 'plain:' || mail_body WHERE mail_body <> '';
UPDATE push_outbox SET url = 'plain:' || url WHERE url <> '';
-- 32 Bytes als base64 (URL-Zeichen, ohne Füllzeichen), wie in internal/push
ALTER TABLE push_keys ALTER COLUMN private_key TYPE text
  USING 'plain:' || rtrim(translate(encode(private_key, 'base64'), '+/', '-_'), '=');
