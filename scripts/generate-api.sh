#!/usr/bin/env bash
# Writes the OpenAPI file and the types of the client below the given folder. Nothing changes if a step fails.
set -euo pipefail
target=$(cd "$1" && pwd)
cd "$(dirname "$0")/.."

new=$(mktemp -d)
trap 'rm -rf "$new"' EXIT

go run ./scripts/openapi >"$new/openapi.yaml"
web/node_modules/.bin/openapi-typescript "$new/openapi.yaml" --output "$new/schema.ts" >&2

rm -rf "$target/api" "$target/web/src/api/generated"
mkdir -p "$target/api" "$target/web/src/api/generated"
# Not "mv": it would keep the restricted rights of a temporary file.
cp "$new/openapi.yaml" "$target/api/"
cp "$new/schema.ts" "$target/web/src/api/generated/"
