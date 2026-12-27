#!/usr/bin/env bats

setup() {
  root=$BATS_TEST_DIRNAME/..
  mkdir -p "$BATS_TEST_TMPDIR/web/src"
  cp -R "$root/go.mod" "$root/go.sum" "$root/sqlc.yaml" "$root/api" "$root/internal" "$root/migrations" "$root/scripts" \
    "$BATS_TEST_TMPDIR/"
  cp -R "$root/web/src/api" "$BATS_TEST_TMPDIR/web/src/"
  ln -s "$(cd "$root/web/node_modules" && pwd)" "$BATS_TEST_TMPDIR/web/node_modules"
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

@test "a changed operation without a new description and client is refused" {
  sed -i.old 's/json:"displayName"/json:"fullName"/' internal/api/session.go
  run scripts/check-generated.sh
  [ "$status" -eq 1 ]
  [[ "$output" == *"api/openapi.yaml"* ]]
  [[ "$output" == *"web/src/api/generated/schema.ts"* ]]
}

@test "a client edited by hand is refused" {
  echo '// edited' >>web/src/api/generated/schema.ts
  run scripts/check-generated.sh
  [ "$status" -eq 1 ]
}

@test "a client file that is not generated is refused" {
  echo 'export {};' >web/src/api/generated/old.ts
  run scripts/check-generated.sh
  [ "$status" -eq 1 ]
}

@test "generating removes a client file that is no longer needed" {
  echo 'export {};' >web/src/api/generated/old.ts
  scripts/generate-api.sh .
  run scripts/check-generated.sh
  [ "$status" -eq 0 ]
}

@test "a failed generator of the client keeps the committed files" {
  sed -i.old 's/json:"displayName"/json:"fullName"/' internal/api/session.go
  cp -R api web/src/api/generated "$BATS_TEST_TMPDIR/scripts/"
  rm web/node_modules
  if scripts/generate-api.sh .; then return 1; fi
  diff -r scripts/api api
  diff -r scripts/generated web/src/api/generated
}

@test "code that does not build keeps the committed files" {
  echo 'broken' >>internal/api/session.go
  run scripts/generate-api.sh .
  [ "$status" -ne 0 ]
  [ -s api/openapi.yaml ]
  [ -s web/src/api/generated/schema.ts ]
}
