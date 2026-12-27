#!/usr/bin/env bats

setup() {
  script=$BATS_TEST_DIRNAME/../deploy/postgres/init.sh
  # A psql that only leaves a trace: nothing may reach the database without all passwords.
  printf '#!/bin/sh\ntouch "%s/called"\n' "$BATS_TEST_TMPDIR" >"$BATS_TEST_TMPDIR/psql"
  chmod +x "$BATS_TEST_TMPDIR/psql"
  PATH=$BATS_TEST_TMPDIR:$PATH
  echo secret >"$BATS_TEST_TMPDIR/password"
  : >"$BATS_TEST_TMPDIR/empty"
}

@test "the database is not created without a password for the owner" {
  run env -u GOPURA_OWNER_PASSWORD_FILE KEYCLOAK_PASSWORD_FILE="$BATS_TEST_TMPDIR/password" GOPURA_APP_PASSWORD_FILE="$BATS_TEST_TMPDIR/password" "$script"
  [ "$status" -eq 1 ]
  [[ $output == *GOPURA_OWNER_PASSWORD_FILE* ]]
  [ ! -e "$BATS_TEST_TMPDIR/called" ]
}

@test "the database is not created with an empty password for the portal" {
  run env KEYCLOAK_PASSWORD_FILE="$BATS_TEST_TMPDIR/password" GOPURA_OWNER_PASSWORD_FILE="$BATS_TEST_TMPDIR/password" GOPURA_APP_PASSWORD_FILE="$BATS_TEST_TMPDIR/empty" "$script"
  [ "$status" -eq 1 ]
  [[ $output == *GOPURA_APP_PASSWORD_FILE* ]]
  [ ! -e "$BATS_TEST_TMPDIR/called" ]
}

@test "the database is not created if a password file contains only line ends" {
  printf '\r\n\n' >"$BATS_TEST_TMPDIR/blank"
  run env KEYCLOAK_PASSWORD_FILE="$BATS_TEST_TMPDIR/password" GOPURA_OWNER_PASSWORD_FILE="$BATS_TEST_TMPDIR/password" GOPURA_APP_PASSWORD_FILE="$BATS_TEST_TMPDIR/blank" "$script"
  [ "$status" -eq 1 ]
  [[ $output == *GOPURA_APP_PASSWORD_FILE* ]]
  [ ! -e "$BATS_TEST_TMPDIR/called" ]
}

@test "the database is not created if a password file cannot be read" {
  run env KEYCLOAK_PASSWORD_FILE="$BATS_TEST_TMPDIR/password" GOPURA_OWNER_PASSWORD_FILE="$BATS_TEST_TMPDIR/missing" GOPURA_APP_PASSWORD_FILE="$BATS_TEST_TMPDIR/password" "$script"
  [ "$status" -eq 1 ]
  [[ $output == *"GOPURA_OWNER_PASSWORD_FILE: the file cannot be read"* ]]
  [[ $output == *"again inside the database container"* ]]
  [ ! -e "$BATS_TEST_TMPDIR/called" ]
}

@test "the database is not created without a password for the sign-in engine" {
  run env -u KEYCLOAK_PASSWORD_FILE GOPURA_OWNER_PASSWORD_FILE="$BATS_TEST_TMPDIR/password" \
    GOPURA_APP_PASSWORD_FILE="$BATS_TEST_TMPDIR/password" "$script"
  [ "$status" -eq 1 ]
  [[ $output == *KEYCLOAK_PASSWORD_FILE* ]]
  [ ! -e "$BATS_TEST_TMPDIR/called" ]
}
