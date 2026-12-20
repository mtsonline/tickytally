#!/bin/sh
# Prüfungen vor jedem Pull Request, wie in der CI.
# TT_TEST_DATABASE_URL / TT_E2E_ADMIN_URL: PostgreSQL-Benutzer, der Datenbanken anlegen darf.
set -eu
cd "$(dirname "$0")/.."
: "${TT_TEST_DATABASE_URL:=postgres://tt:tt@localhost:5432/tt?sslmode=disable}"
export TT_TEST_DATABASE_URL TT_E2E_ADMIN_URL="${TT_E2E_ADMIN_URL:-$TT_TEST_DATABASE_URL}"
echo "== gofmt"; test -z "$(gofmt -l .)" || { gofmt -l .; exit 1; }
echo "== go vet"; go vet ./...
echo "== go test"; go test -race -count=1 ./...
echo "== gosec"; go run github.com/securego/gosec/v2/cmd/gosec@latest -quiet -exclude-generated ./...
echo "== traps fit"; go run ./tools/traps -fit
echo "== version"; node tools/release.mjs --check
echo "== npm audit"; npm audit --audit-level=low
echo "== browser tests"; TT_E2E_UI_REQUESTS="${TMPDIR:-/tmp}/tt-ui-requests.json" npx playwright test
echo "== interface coverage"; go run ./tools/uicoverage -requests "${TMPDIR:-/tmp}/tt-ui-requests.json"
echo "precheck ok"
