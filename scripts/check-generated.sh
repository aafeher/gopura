#!/usr/bin/env bash
# Fails if the committed database code differs from what sqlc generates, including files that are no longer needed.
set -euo pipefail
cd "$(dirname "$0")/.."

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

mkdir -p "$work/internal/store"
cp sqlc.yaml "$work/"
cp -R migrations "$work/"
cp -R internal/store/goose.sql internal/store/queries "$work/internal/store/"
(cd "$work" && sqlc generate)

if ! diff -r "$work/internal/store/generated" internal/store/generated; then
  echo 'The database code is outdated. Run "mise run gen" and commit the result.' >&2
  exit 1
fi
