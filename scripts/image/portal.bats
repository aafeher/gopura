#!/usr/bin/env bats
# Tests the image that "mise run build:image" made, as an installation runs it: read-only, without any right.

bats_require_minimum_version 1.5.0

image=gopura:local
hardened=(--read-only --cap-drop ALL --security-opt no-new-privileges)

setup_file() {
  export name=gopura-image-test-$$
  export secrets=$BATS_FILE_TMPDIR/secrets
  # Only the owner may enter the folder. The files are readable and mounted one by one, because every container has
  # a user of its own.
  mkdir -m 700 "$secrets"
  local role
  local -a mounts=()
  for role in postgres owner app keycloak; do
    printf '%s-password\n' "$role" >"$secrets/$role"
    chmod 644 "$secrets/$role"
    mounts+=(--volume "$secrets/$role:/run/passwords/$role:ro")
  done

  docker network create "$name" >/dev/null
  docker run --detach --name "$name-db" --network "$name" --network-alias postgres \
    "${mounts[@]}" \
    --volume "$BATS_TEST_DIRNAME/../../deploy/postgres/init.sh:/docker-entrypoint-initdb.d/init.sh:ro" \
    --env POSTGRES_PASSWORD_FILE=/run/passwords/postgres \
    --env GOPURA_OWNER_PASSWORD_FILE=/run/passwords/owner \
    --env GOPURA_APP_PASSWORD_FILE=/run/passwords/app \
    --env KEYCLOAK_PASSWORD_FILE=/run/passwords/keycloak \
    "$(sed -n 's/^FROM //p' "$BATS_TEST_DIRNAME/../../internal/store/storetest/Dockerfile")" >/dev/null
  wait_until 60 docker exec "$name-db" pg_isready --quiet --host 127.0.0.1 || {
    docker logs "$name-db" >&2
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

# Prints the options that connect the image to the database as the role $1 with the password file $2.
database() {
  printf '%s\n' --network "$name" --volume "$secrets/$2:/run/secrets/database:ro" \
    --env "GOPURA_DATABASE_URL=postgres://$1@postgres:5432/gopura?sslmode=disable" \
    --env GOPURA_DATABASE_PASSWORD_FILE=/run/secrets/database
}

health_is() { [[ $(docker inspect --format '{{.State.Health.Status}}' "$name") == "$1" ]]; }

says_health() { docker exec "$name" /usr/local/bin/gopura health 2>&1 | grep -q "$1"; }

# Asks the portal over the network, like the proxy. The database image has no HTTP client.
fetch() {
  # shellcheck disable=SC2016 # The shell in the container expands them.
  docker exec "$name-db" bash -c \
    'exec 3<>"/dev/tcp/$1/$2" && printf "GET $3 HTTP/1.0\r\nHost: localhost\r\n\r\n" >&3 && cat <&3' - "$name" "$1" "$2"
}

@test "the image contains neither a shell nor a package manager" {
  local container files
  container=$(docker create "$image")
  files=$(docker export "$container" | tar --list)
  docker rm "$container" >/dev/null
  [[ $files == *usr/local/bin/gopura* ]]
  run ! grep -E '(^|/)(sh|bash|dash|ash|busybox|apt|apt-get|dpkg|apk)$' <<<"$files"
}

@test "the program runs as an ordinary user" {
  local user
  user=$(docker inspect --format '{{.Config.User}}' "$image")
  [[ $user =~ ^[1-9][0-9]*:[1-9][0-9]*$ ]]
}

@test "the image is built for this computer" {
  [ "$(docker inspect --format '{{.Architecture}}' "$image")" = "$(docker version --format '{{.Server.Arch}}')" ]
}

@test "the program knows its version" {
  run docker run --rm "${hardened[@]}" "$image" version
  [ "$status" -eq 0 ]
  [[ $output == "gopura v"* ]]
  # "+dirty" would mean that the build saw other files than Git has.
  if [[ -z $(git -C "$BATS_TEST_DIRNAME" status --porcelain) ]]; then [[ $output != *dirty* ]]; fi
}

@test "without settings the portal does not start" {
  run docker run --rm "${hardened[@]}" "$image"
  [ "$status" -eq 1 ]
  [[ $output == *"GOPURA_DATABASE_URL: not set"* ]]
}

@test "the portal is ready only with a database, healthy only with the sign-in, and stops when it is asked to" {
  local options
  mapfile -t options < <(database gopura owner)
  docker run --rm "${hardened[@]}" "${options[@]}" "$image" migrate

  mapfile -t options < <(database gopura_app app)
  # There is no sign-in engine, and the portal starts nevertheless.
  printf '%064d\n' 0 >"$secrets/key"
  chmod 644 "$secrets/key"
  options+=(--volume "$secrets/key:/run/secrets/key:ro" --env GOPURA_KEYCLOAK_URL=http://keycloak:8080 --env GOPURA_URL=https://gopura.test
    --env GOPURA_KEY_FILE=/run/secrets/key --env GOPURA_KEYCLOAK_SETUP_SECRET_FILE=/run/secrets/key)
  docker run --detach --name "$name" "${hardened[@]}" "${options[@]}" \
    --health-interval 1s --health-start-period 1ms --health-retries 1 "$image"
  wait_until 20 says_health "sign-in is not set up"
  wait_until 20 health_is unhealthy

  # The interface is in the image.
  run fetch 8080 /
  [ "$status" -eq 0 ]
  [[ $output == *" 200 OK"* && $output == *'<div id="app"'* ]]
  # Health checks cannot be reached from another container.
  run fetch 8081 /health/ready
  [ "$status" -ne 0 ]
  [[ $output != *" 200 OK"* ]]

  docker pause "$name-db"
  wait_until 20 says_health "portal is not ready"
  docker unpause "$name-db"
  wait_until 30 says_health "sign-in is not set up"

  docker stop "$name"
  [ "$(docker inspect --format '{{.State.ExitCode}}' "$name")" -eq 0 ]
  run docker logs "$name"
  [[ $output == *'"msg":"stopped"'* ]]
}

@test "nothing that Git ignores gets into the build" {
  local top=$BATS_TEST_DIRNAME/../.. context=$BATS_TEST_TMPDIR/context file
  # One example for every entry of the list, which no other entry covers.
  local -a private=(
    .env .env.local secrets/database data/caddy/certificate backups/database.dump compose.override.yaml
    server.key deploy/server.pem deploy/backup.age CLAUDE.local.md .claude/settings.local.json .dev/passwords/app
    bin/gopura dist/gopura web/node_modules/a/index.js web/dist/app/index.html web/playwright-report/index.html
    web/test-results/a.png coverage/index.html cmd/a.test cmd/a.out .idea/a.xml .vscode/a.json a.swp .DS_Store
  )
  mkdir -p "$context/deploy/portal"
  for file in "${private[@]}" web/dist/.gitkeep .env.example .git/HEAD; do
    mkdir -p "$context/$(dirname "$file")"
    echo private >"$context/$file"
  done
  # The list above is real: Git ignores each of them.
  for file in "${private[@]}"; do git -C "$top" check-ignore --quiet --no-index "$file"; done

  printf 'FROM scratch\nCOPY . /\n' >"$context/deploy/portal/Dockerfile"
  cp "$top/deploy/portal/Dockerfile.dockerignore" "$context/deploy/portal/"
  docker build --quiet --file "$context/deploy/portal/Dockerfile" --output "$BATS_TEST_TMPDIR/seen" "$context"
  for file in "${private[@]}"; do
    [ ! -e "$BATS_TEST_TMPDIR/seen/$file" ] || {
      echo "$file gets into the build"
      return 1
    }
  done
  # Tracked files must get in: without them Go calls the version "dirty".
  [ -e "$BATS_TEST_TMPDIR/seen/web/dist/.gitkeep" ]
  [ -e "$BATS_TEST_TMPDIR/seen/.env.example" ]
  [ -e "$BATS_TEST_TMPDIR/seen/.git/HEAD" ]
}

@test "no tracked file is kept out of the build" {
  local top=$BATS_TEST_DIRNAME/../.. context=$BATS_TEST_TMPDIR/context
  mkdir "$context"
  git -C "$top" ls-files -z | (cd "$top" && xargs -0 tar --create) | tar --extract --directory "$context"
  mkdir -p "$context/deploy/portal"
  printf 'FROM scratch\nCOPY . /\n' >"$context/deploy/portal/Dockerfile"
  cp "$top/deploy/portal/Dockerfile.dockerignore" "$context/deploy/portal/"
  docker build --quiet --file "$context/deploy/portal/Dockerfile" --output "$BATS_TEST_TMPDIR/seen" "$context"
  diff <(cd "$context" && find . -type f | sort) <(cd "$BATS_TEST_TMPDIR/seen" && find . -type f | sort)
}
