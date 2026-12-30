#!/usr/bin/env bash
# Serves a whole installation on the given port until it is asked to stop: bin/gopura, the image of the sign-in engine and
# an empty database, behind the proxy, and a mail server that keeps every message. The four ports after it and the
# sixth are used too. For the browser tests.
set -euo pipefail
port=$1 smtp=$(($1 + 6))
cd "$(dirname "$0")/.."

work=$(mktemp -d)
name=gopura-e2e-$$
programs=()
stop() {
  # A second signal must not stop the cleaning.
  trap '' INT TERM
  if ((${#programs[@]})); then kill "${programs[@]}" 2>/dev/null || true; fi
  # Also for "docker run": a container that is still being created cannot be removed.
  wait || true
  docker rm --force --volumes "$name-database" "$name-engine" "$name-mail" >/dev/null 2>&1 || true
  docker network rm "$name" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap stop EXIT
trap 'exit 0' INT TERM

echo owner-of-e2e >"$work/owner"
echo app-of-e2e >"$work/app"
echo keycloak-of-e2e >"$work/keycloak"
printf '%064d\n' 0 >"$work/key"
# The user of the database in the container has another number.
cat >"$work/keycloak.conf" <<EOF
db-url=jdbc:postgresql://$name-database/keycloak
db-username=keycloak
db-password=keycloak-of-e2e
hostname=http://localhost:$port
http-enabled=true
proxy-headers=xforwarded
cache=local
bootstrap-admin-username=administrator-of-e2e
bootstrap-admin-password=administrator-of-e2e
bootstrap-admin-client-id=gopura-setup
bootstrap-admin-client-secret=setup-of-e2e
EOF
echo setup-of-e2e >"$work/setup"
echo start-password-of-e2e >"$work/administrator"
chmod 755 "$work"
chmod 644 "$work"/*

# Runs a step of Docker. With job control it gets a process group of its own, so that a signal to ours does not end it
# halfway.
docker_step() {
  set -m
  docker "$@" >/dev/null &
  set +m
  wait $!
}

# Waits until a command works. Otherwise shows the last messages of the container.
until_works() {
  local container=$1 tries=600
  shift
  until "$@" >/dev/null 2>&1; do
    if ((--tries == 0)); then
      echo "$container did not start. Its last messages:" >&2
      docker logs --tail 20 "$container" >&2
      exit 1
    fi
    sleep 0.2
  done
}

docker_step network create "$name"
image=$(sed -n 's/^FROM //p' internal/store/storetest/Dockerfile)
docker_step run --detach --name "$name-database" --network "$name" --publish 127.0.0.1::5432 \
  --env POSTGRES_PASSWORD=superuser-of-e2e \
  --env GOPURA_OWNER_PASSWORD_FILE=/passwords/owner \
  --env GOPURA_APP_PASSWORD_FILE=/passwords/app \
  --env KEYCLOAK_PASSWORD_FILE=/passwords/keycloak \
  --volume "$work:/passwords:ro" \
  --volume "$PWD/deploy/postgres/init.sh:/docker-entrypoint-initdb.d/init.sh:ro" \
  "$image"
# Only the final server listens on TCP, not the one that runs init.sh.
until_works "$name-database" docker exec "$name-database" pg_isready --quiet --host 127.0.0.1
address=$(docker port "$name-database" 5432/tcp)
database="$address/gopura?sslmode=disable"

# A clean environment: the program refuses unknown settings, and the ones of the developer must not count.
env -i GOPURA_DATABASE_URL="postgres://gopura@$database" GOPURA_DATABASE_PASSWORD_FILE="$work/owner" \
  bin/gopura migrate >&2
docker_step run --detach --name "$name-engine" --network "$name" --publish "127.0.0.1:$((port + 1)):8080" \
  --publish "127.0.0.1:$((port + 4)):8025" --publish "127.0.0.1:$smtp:$smtp" \
  --volume "$work/keycloak.conf:/opt/keycloak/conf/keycloak.conf:ro" gopura-keycloak:local
# In the network of the engine, so that the engine and the portal reach it at the same address: 127.0.0.1.
docker_step run --detach --name "$name-mail" --network "container:$name-engine" --env MP_DISABLE_VERSION_CHECK=true \
  --env "MP_SMTP_BIND_ADDR=0.0.0.0:$smtp" \
  "$(sed -n 's/^ *image: \(axllent\/mailpit:\)/\1/p' scripts/dev/compose.yaml)"
until_works "$name-engine" curl --disable --noproxy '*' --fail --silent "http://127.0.0.1:$((port + 1))/realms/master"

env -i GOPURA_DATABASE_URL="postgres://gopura_app@$database" GOPURA_DATABASE_PASSWORD_FILE="$work/app" \
  GOPURA_URL="http://localhost:$port" GOPURA_KEYCLOAK_URL="http://127.0.0.1:$((port + 1))" GOPURA_KEY_FILE="$work/key" \
  GOPURA_KEYCLOAK_SETUP_SECRET_FILE="$work/setup" \
  GOPURA_ADMINISTRATOR_USERNAME=first GOPURA_ADMINISTRATOR_GIVEN_NAME=Dóra GOPURA_ADMINISTRATOR_FAMILY_NAME=Nagy \
  GOPURA_ADMINISTRATOR_EMAIL=first@example.org GOPURA_ADMINISTRATOR_PASSWORD_FILE="$work/administrator" \
  GOPURA_MAIL_HOST=127.0.0.1 GOPURA_MAIL_PORT=$smtp GOPURA_MAIL_ENCRYPTION=none GOPURA_MAIL_FROM=gopura@example.org \
  GOPURA_LISTEN="127.0.0.1:$((port + 2))" GOPURA_INTERNAL_LISTEN="127.0.0.1:$((port + 3))" bin/gopura serve \
  > >(tee "$work/portal" >&2) 2>&1 &
programs+=($!)
# At its first start the portal corrects the engine twice. The tests wait for the proxy, so nothing that they change there
# is corrected again.
until grep -q 'made the first administrator' "$work/portal" 2>/dev/null; do
  if ! kill -0 "${programs[0]}" 2>/dev/null; then
    echo "The portal ended before the sign-in engine was ready." >&2
    exit 1
  fi
  sleep 0.2
done
GOPURA_PROXY_CERTIFICATE=behind-proxy GOPURA_PROXY_HOST=localhost GOPURA_PROXY_HTTP_PORT=$port \
  GOPURA_PROXY_BIND=127.0.0.1 \
  GOPURA_PROXY_PORTAL=127.0.0.1:$((port + 2)) GOPURA_PROXY_KEYCLOAK=127.0.0.1:$((port + 1)) \
  XDG_DATA_HOME=$work XDG_CONFIG_HOME=$work \
  caddy run --adapter caddyfile --config deploy/proxy/Caddyfile >"$work/proxy" 2>&1 &
programs+=($!)
# Whichever ends first ends everything.
while kill -0 "${programs[0]}" 2>/dev/null && kill -0 "${programs[1]}" 2>/dev/null; do
  sleep 0.5 &
  wait $! || true
done
echo "The portal or the proxy ended. The last messages of the proxy:" >&2
tail -n 5 "$work/proxy" >&2
# "exit" here would hide from ShellCheck that the trap uses stop.
false
