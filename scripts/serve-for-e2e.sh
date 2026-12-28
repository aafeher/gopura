#!/usr/bin/env bash
# Serves bin/gopura on the given port with an empty database and without the sign-in engine, until it is asked to stop. For the browser tests.
set -euo pipefail
port=$1
cd "$(dirname "$0")/.."

work=$(mktemp -d)
container=gopura-e2e-$$
stop() {
  # A second signal must not stop the cleaning.
  trap '' INT TERM
  if [[ -n ${server:-} ]]; then kill "$server" 2>/dev/null || true; fi
  # Also for "docker run": a container that is still being created cannot be removed.
  wait || true
  docker rm --force --volumes "$container" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap stop EXIT
trap 'exit 0' INT TERM

echo owner-of-e2e >"$work/owner"
echo app-of-e2e >"$work/app"
echo keycloak-of-e2e >"$work/keycloak"
printf '%064d\n' 0 >"$work/key"
# The user of the database in the container has another number.
chmod 755 "$work"
chmod 644 "$work"/*

image=$(sed -n 's/^FROM //p' internal/store/storetest/Dockerfile)
# With job control it gets a process group of its own, so that a signal to ours does not end it halfway.
set -m
docker run --detach --name "$container" --publish 127.0.0.1::5432 \
  --env POSTGRES_PASSWORD=superuser-of-e2e \
  --env GOPURA_OWNER_PASSWORD_FILE=/passwords/owner \
  --env GOPURA_APP_PASSWORD_FILE=/passwords/app \
  --env KEYCLOAK_PASSWORD_FILE=/passwords/keycloak \
  --volume "$work:/passwords:ro" \
  --volume "$PWD/deploy/postgres/init.sh:/docker-entrypoint-initdb.d/init.sh:ro" \
  "$image" >/dev/null &
set +m
wait $!
# Only the final server listens on TCP, not the one that runs init.sh.
tries=100
until docker exec "$container" pg_isready --quiet --host 127.0.0.1; do
  if ((--tries == 0)); then
    echo "The database did not start. Its last messages:" >&2
    docker logs --tail 20 "$container" >&2
    exit 1
  fi
  sleep 0.2
done
address=$(docker port "$container" 5432/tcp)
database="$address/gopura?sslmode=disable"

# A clean environment: the program refuses unknown settings, and the ones of the developer must not count.
env -i GOPURA_DATABASE_URL="postgres://gopura@$database" GOPURA_DATABASE_PASSWORD_FILE="$work/owner" \
  bin/gopura migrate >&2
env -i GOPURA_DATABASE_URL="postgres://gopura_app@$database" GOPURA_DATABASE_PASSWORD_FILE="$work/app" \
  GOPURA_KEYCLOAK_URL=http://127.0.0.1:1 GOPURA_KEY_FILE="$work/key" GOPURA_KEYCLOAK_SETUP_SECRET_FILE="$work/key" \
  GOPURA_LISTEN="127.0.0.1:$port" GOPURA_INTERNAL_LISTEN=127.0.0.1:0 bin/gopura serve >&2 &
server=$!
wait "$server"
