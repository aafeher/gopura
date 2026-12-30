#!/usr/bin/env bash
# Adds the demo data, then runs the example application with the client secret from the portal. scripts/dev.sh runs this once
# the portal answers.
set -euo pipefail
cd "$(dirname "$0")/../.."

# Bash would end alone, and leave the program behind that it waits for.
trap 'kill $(jobs -p) 2>/dev/null; exit 143' TERM
run() {
  "$@" &
  wait $!
}

export CGO_ENABLED=0
run go build -o "$STATE/demo" ./scripts/dev/demo
run go build -o "$STATE/example-app" ./examples/app

example=http://localhost:$EXAMPLE_PORT
run env -i GOPURA_DATABASE_URL="postgres://gopura_app@127.0.0.1:$POSTGRES_PORT/gopura?sslmode=disable" \
  GOPURA_DATABASE_PASSWORD_FILE="$STATE/passwords/app" \
  GOPURA_URL="$ADDRESS" GOPURA_KEYCLOAK_URL="http://127.0.0.1:$KEYCLOAK_PORT" GOPURA_KEY_FILE="$STATE/passwords/portal-key" \
  GOPURA_KEYCLOAK_SETUP_SECRET_FILE="$STATE/passwords/keycloak-setup" DEMO_PASSWORD_FILE="$STATE/passwords/demo" \
  "$STATE/demo" "$example" "$STATE/example-secret" "$STATE/demo-data"
exec env -i APP_ISSUER="$ADDRESS/realms/gopura" APP_CLIENT_ID=demo APP_CLIENT_SECRET_FILE="$STATE/example-secret" \
  APP_URL="$example" APP_LISTEN="127.0.0.1:$EXAMPLE_PORT" \
  "$STATE/example-app"
