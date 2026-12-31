#!/bin/sh
# Starts Tickytally for the browser tests on a fresh database.
# TT_E2E_ADMIN_URL: PostgreSQL connection of a user that may create databases.
set -eu
ADMIN_URL="${TT_E2E_ADMIN_URL:-postgres://tt:tt@localhost:5432/tt?sslmode=disable}"
DB_URL=$(printf '%s' "$ADMIN_URL" | sed 's#/[^/?]*?#/tt_e2e?#')
psql -q "$ADMIN_URL" -c "DROP DATABASE IF EXISTS tt_e2e WITH (FORCE)" -c "CREATE DATABASE tt_e2e"
rm -rf "${TT_E2E_MAILDIR:-/tmp/tt-e2e-mail}"
export TT_DATABASE_URL="$DB_URL" TT_BASE_URL="http://localhost:8091" TT_LISTEN="localhost:8091" \
  TT_SMTP_URL="file://${TT_E2E_MAILDIR:-/tmp/tt-e2e-mail}" TT_MAIL_FROM="Tickytally <noreply@example.com>"
export TT_SECRET_KEY="${TT_SECRET_KEY:-$(head -c 32 /dev/urandom | base64)}"
go build -o /tmp/tickytally-e2e ./cmd/tickytally
# OpenID provider for the login test, on 127.0.0.1:8092 (another site than localhost)
go build -o /tmp/tt-fakeidp ./tests/e2e/fakeidp
/tmp/tt-fakeidp &
/tmp/tickytally-e2e admin admin@example.com "Ada Admin"
exec /tmp/tickytally-e2e serve
