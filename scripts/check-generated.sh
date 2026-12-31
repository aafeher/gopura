#!/usr/bin/env bash
# Fails if committed generated code differs from what the generators write, including files that are no longer needed.
set -euo pipefail
cd "$(dirname "$0")/.."

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

mkdir -p "$work/internal/store"
cp sqlc.yaml "$work/"
cp -R migrations "$work/"
cp -R internal/store/goose.sql internal/store/river.sql internal/store/queries "$work/internal/store/"
(cd "$work" && sqlc generate)

scripts/generate-api.sh "$work"

mkdir "$work/keycloak" "$work/internal/mail"
cp -R keycloak/theme "$work/keycloak/"
scripts/generate-theme.sh "$work"

outdated=0
for path in internal/store/generated api web/src/api/generated keycloak/theme internal/mail/page.html; do
  diff -r "$work/$path" "$path" || outdated=1
done
if ((outdated)); then
  echo 'Generated code is outdated. Run "mise run gen" and commit the result.' >&2
  exit 1
fi
