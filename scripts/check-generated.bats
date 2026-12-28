#!/usr/bin/env bats

setup() {
  root=$BATS_TEST_DIRNAME/..
  mkdir -p "$BATS_TEST_TMPDIR/web/src" "$BATS_TEST_TMPDIR/keycloak"
  cp -R "$root/go.mod" "$root/go.sum" "$root/sqlc.yaml" "$root/api" "$root/internal" "$root/locales" "$root/migrations" "$root/scripts" \
    "$BATS_TEST_TMPDIR/"
  cp -R "$root/keycloak/theme" "$BATS_TEST_TMPDIR/keycloak/"
  cp -R "$root/web/src/api" "$root/web/src/styles" "$BATS_TEST_TMPDIR/web/src/"
  cp -R "$root/web/public" "$root/web/scripts" "$root/web/package.json" "$BATS_TEST_TMPDIR/web/"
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

@test "a changed text of an e-mail without a new mail is refused" {
  sed -i.old 's/"subject": "/&New: /' locales/en/sign-in-mail.json
  run scripts/check-generated.sh
  [ "$status" -eq 1 ]
  [[ "$output" == *"email/messages/messages_en.properties"* ]]
}

@test "a changed color without the copy for the sign-in pages is refused" {
  echo '/* new */' >>web/src/styles/tokens.css
  run scripts/check-generated.sh
  [ "$status" -eq 1 ]
  [[ "$output" == *"css/tokens.css"* ]]
  scripts/generate-theme.sh .
  run scripts/check-generated.sh
  [ "$status" -eq 0 ]
}

@test "a changed style of the sign-in pages without a new address is refused" {
  echo '/* new */' >>keycloak/theme/gopura/login/resources/css/gopura.css
  run scripts/check-generated.sh
  [ "$status" -eq 1 ]
  [[ "$output" == *"theme.properties"* ]]
}

@test "a font that is no longer used is refused" {
  touch keycloak/theme/gopura/login/resources/fonts/old.woff2
  run scripts/check-generated.sh
  [ "$status" -eq 1 ]
}
