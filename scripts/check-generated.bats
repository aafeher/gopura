#!/usr/bin/env bats

setup() {
  root=$BATS_TEST_DIRNAME/..
  mkdir -p "$BATS_TEST_TMPDIR/scripts" "$BATS_TEST_TMPDIR/internal"
  cp "$root/scripts/check-generated.sh" "$BATS_TEST_TMPDIR/scripts/"
  cp -R "$root/sqlc.yaml" "$root/migrations" "$BATS_TEST_TMPDIR/"
  cp -R "$root/internal/store" "$BATS_TEST_TMPDIR/internal/"
  cd "$BATS_TEST_TMPDIR" || return
}

@test "current code is accepted" {
  run scripts/check-generated.sh
  [ "$status" -eq 0 ]
}

@test "a changed query without new code is refused" {
  printf '\n-- name: Another :one\nselect 1::int;\n' >>internal/store/queries/installation.sql
  run scripts/check-generated.sh
  [ "$status" -eq 1 ]
  [[ "$output" == *"mise run gen"* ]]
}

@test "code edited by hand is refused" {
  echo '// edited' >>internal/store/generated/db.go
  run scripts/check-generated.sh
  [ "$status" -eq 1 ]
}

@test "code without a query is refused" {
  echo 'package generated' >internal/store/generated/old.sql.go
  run scripts/check-generated.sh
  [ "$status" -eq 1 ]
}
