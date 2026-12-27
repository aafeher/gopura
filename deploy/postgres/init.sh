#!/usr/bin/env bash
# Creates the databases of the portal and of the sign-in engine, and their roles. The PostgreSQL image runs this once, on an empty data folder.
# It can be repeated: it adds what is missing and sets the passwords again.
#
#   GOPURA_OWNER_PASSWORD_FILE   password of gopura, which owns the database and runs migrations
#   GOPURA_APP_PASSWORD_FILE     password of gopura_app, which runs the portal
#   KEYCLOAK_PASSWORD_FILE       password of keycloak, which owns the database of the sign-in engine
set -euo pipefail

fail() {
  echo "$1" >&2
  echo "The databases are not ready, and a restart does not repair them." >&2
  echo "Correct the problem, then run $0 again inside the database container." >&2
  exit 1
}

# Sets the variable $1 to the content of the file that the variable $2 names, without line ends, like the portal does.
read_password() {
  local content
  [[ -n ${!2:-} ]] || fail "$2 is not set."
  content=$(cat -- "${!2}") || fail "$2: the file cannot be read by the user $(id -un)."
  while [[ $content == *[$'\r\n'] ]]; do content=${content%?}; done
  [[ -n $content ]] || fail "$2: the file is empty."
  printf -v "$1" '%s' "$content"
}

owner_password="" app_password="" keycloak_password=""
read_password owner_password GOPURA_OWNER_PASSWORD_FILE
read_password app_password GOPURA_APP_PASSWORD_FILE
read_password keycloak_password KEYCLOAK_PASSWORD_FILE

# The passwords go through the environment, because every user can read the arguments of a process.
OWNER_PASSWORD=$owner_password APP_PASSWORD=$app_password KEYCLOAK_PASSWORD=$keycloak_password \
  psql --no-psqlrc --set=ON_ERROR_STOP=1 --username="${POSTGRES_USER:-postgres}" --dbname=postgres <<'SQL' || fail "PostgreSQL refused a step, see above."
-- Keep the passwords out of the server log, even if a statement fails.
set log_statement = 'none';
set log_min_error_statement = 'panic';
set log_min_duration_statement = -1;

\getenv owner_password OWNER_PASSWORD
\getenv app_password APP_PASSWORD
\getenv keycloak_password KEYCLOAK_PASSWORD

select 'create role ' || name from unnest(array['gopura', 'gopura_app', 'keycloak']) as name
where not exists (select from pg_roles where rolname = name) \gexec
alter role gopura login password :'owner_password';
alter role gopura_app login password :'app_password';
alter role keycloak login password :'keycloak_password';

select format('create database %1$I owner %1$I', name) from unnest(array['gopura', 'keycloak']) as name
where not exists (select from pg_database where datname = name) \gexec
grant connect on database gopura to gopura_app;

-- By default every role may enter every database. Owners keep their right.
revoke all on database gopura, keycloak, postgres, template1 from public;
SQL
