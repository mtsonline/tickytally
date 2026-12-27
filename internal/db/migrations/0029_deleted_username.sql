-- Gelöschte Konten: Der Benutzername blieb bisher stehen (DSGVO Art. 17) und war dadurch weiter vergeben.
UPDATE users SET username = NULL WHERE kind = 'deleted' AND username IS NOT NULL;
