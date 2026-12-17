#!/bin/sh
# Legt einmalig .env aus .env.example an und setzt ein zufälliges Datenbank-Passwort.
# Eine vorhandene .env wird nie überschrieben.
set -eu
cd "$(dirname "$0")/.."
if [ -e .env ]; then
  echo ".env gibt es schon, nichts geändert."
  exit 0
fi
pw=$(od -An -N24 -tx1 /dev/urandom | tr -d ' \n')
umask 077
sed "s/^TT_DB_PASSWORD=.*/TT_DB_PASSWORD=$pw/" .env.example > .env
echo ".env angelegt. Bitte TT_HOST, TT_ADMIN_EMAIL, TT_SMTP_URL und TT_MAIL_FROM eintragen, dann: docker compose up -d"
