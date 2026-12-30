#!/usr/bin/env bash
# Builds the portal, updates the tables and serves. scripts/dev.sh runs this again after every change.
set -euo pipefail
cd "$(dirname "$0")/../.."

CGO_ENABLED=0 go build -o "$STATE/gopura" ./cmd/gopura

# A clean environment, because the program refuses unknown settings.
database="127.0.0.1:$POSTGRES_PORT/gopura?sslmode=disable"
env -i GOPURA_DATABASE_URL="postgres://gopura@$database" GOPURA_DATABASE_PASSWORD_FILE="$STATE/passwords/owner" \
  "$STATE/gopura" migrate || {
    echo "If another branch has changed the tables, start again after \"mise run dev:reset\"."
    exit 1
  }
exec env -i GOPURA_DATABASE_URL="postgres://gopura_app@$database" GOPURA_DATABASE_PASSWORD_FILE="$STATE/passwords/app" \
  GOPURA_URL="$ADDRESS" GOPURA_KEYCLOAK_URL="http://127.0.0.1:$KEYCLOAK_PORT" GOPURA_KEY_FILE="$STATE/passwords/portal-key" \
  GOPURA_KEYCLOAK_SETUP_SECRET_FILE="$STATE/passwords/keycloak-setup" \
  GOPURA_ADMINISTRATOR_USERNAME=jane GOPURA_ADMINISTRATOR_GIVEN_NAME=Jane GOPURA_ADMINISTRATOR_FAMILY_NAME=Doe \
  GOPURA_ADMINISTRATOR_EMAIL=jane@example.org GOPURA_ADMINISTRATOR_PASSWORD_FILE="$STATE/passwords/jane" \
  GOPURA_MAIL_HOST=127.0.0.1 GOPURA_MAIL_PORT="$SMTP_PORT" GOPURA_MAIL_ENCRYPTION=none GOPURA_MAIL_FROM=gopura@example.org \
  GOPURA_LISTEN="127.0.0.1:$PORTAL_PORT" GOPURA_INTERNAL_LISTEN="127.0.0.1:$HEALTH_PORT" \
  "$STATE/gopura" serve
