#!/usr/bin/env bats
# Tests the image that "mise run build:image" made, as an installation runs it: read-only, without any right.

bats_require_minimum_version 1.5.0

image=gopura-keycloak:local

setup_file() {
  export name=gopura-keycloak-test-$$
  docker network create "$name" >/dev/null
  docker run --detach --name "$name-db" --network "$name" --network-alias postgres \
    --env POSTGRES_USER=keycloak --env POSTGRES_PASSWORD=test \
    "$(sed -n 's/^ *image: \(postgres:.*\)/\1/p' "$BATS_TEST_DIRNAME/../../compose.yaml")" >/dev/null
  wait_until 60 docker exec "$name-db" pg_isready --quiet --host 127.0.0.1
  # Like compose.yaml. The settings of the build are missing here on purpose: they must be in the image.
  docker run --detach --name "$name" --network "$name" --read-only --cap-drop ALL --security-opt no-new-privileges \
    --tmpfs /tmp --tmpfs /opt/keycloak/data:uid=1000,gid=0,mode=0700 \
    --env KC_DB_URL=jdbc:postgresql://postgres/keycloak --env KC_DB_USERNAME=keycloak --env KC_DB_PASSWORD=test \
    --env KC_HOSTNAME=https://gopura.test --env KC_HTTP_ENABLED=true --env KC_PROXY_HEADERS=xforwarded \
    --env KC_CACHE=local --health-interval 1s --health-retries 1 "$image" >/dev/null
  wait_until 90 health_is healthy || {
    docker logs "$name" >&2
    return 1
  }
}

teardown_file() {
  docker rm --force --volumes "$name" "$name-db" >/dev/null 2>&1 || true
  docker network rm "$name" >/dev/null
}

# Repeats a command until it succeeds, for at most $1 seconds.
wait_until() {
  local end=$((SECONDS + $1))
  shift
  until "$@" >/dev/null 2>&1; do
    if ((SECONDS >= end)); then
      echo "gave up waiting for: $*" >&2
      return 1
    fi
    sleep 0.2
  done
}

health_is() { [[ $(docker inspect --format '{{.State.Health.Status}}' "$name") == "$1" ]]; }

# Asks over the network, like the proxy. The images have no HTTP client.
fetch() {
  # shellcheck disable=SC2016 # The shell in the container expands them.
  docker exec "$name-db" bash -c \
    'exec 3<>"/dev/tcp/$1/8080" && printf "GET $2 HTTP/1.0\r\nHost: gopura.test\r\nX-Forwarded-Proto: https\r\n\r\n" >&3 && cat <&3' - "$name" "$1"
}

@test "the sign-in engine runs as an ordinary user" {
  [[ $(docker inspect --format '{{.Config.User}}' "$image") =~ ^[1-9][0-9]*(:[0-9]+)?$ ]]
}

@test "the image is built for this computer" {
  [ "$(docker inspect --format '{{.Architecture}}' "$image")" = "$(docker version --format '{{.Server.Arch}}')" ]
}

@test "it is prepared, and misses no folder to write into" {
  run docker logs "$name"
  [[ $output == *"started in"* ]]
  # It would build itself again, or wait ten seconds for each of these.
  [[ $output != *"Updating the configuration"* ]]
  [[ $output != *ARJUNA* ]]
  [[ $output != *"Read-only file system"* ]]
}

@test "it uses PostgreSQL" {
  run docker exec "$name-db" psql --username keycloak --tuples-only --no-align --command "select name from realm"
  [ "$output" = master ]
}

@test "its addresses are always those of the installation" {
  run fetch /realms/master/.well-known/openid-configuration
  [ "$status" -eq 0 ]
  [[ $output == *'"issuer":"https://gopura.test/realms/master"'* ]]
}

@test "no administrator exists" {
  run docker exec "$name-db" psql --username keycloak --tuples-only --no-align --command "select count(*) from user_entity"
  [ "$output" = 0 ]
}

@test "it recovers by itself when the database comes back" {
  # A realm that does not exist is looked up in the database, a known one is not.
  works() { [[ $(fetch /realms/other/.well-known/openid-configuration) == *" 404 "* ]]; }
  works
  docker restart --timeout 5 "$name-db"
  wait_until 60 works
}
