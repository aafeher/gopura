#!/usr/bin/env bats
# Installs a copy of this checkout as docs/operations.md describes, and tries what a server goes through.
# Needs Docker. It has a project, a network and ports of its own, so an installation on the same computer is safe.

bats_require_minimum_version 1.5.0

setup_file() {
  export COMPOSE_PROJECT_NAME=gopura-install-test-$$ top=$BATS_FILE_TMPDIR/checkout
  export GOPURA_SUBNET=198.18.$((RANDOM % 70 + 100)).16/28
  local source=$BATS_TEST_DIRNAME/../..
  mkdir "$top"
  # The history too, because the version of the portal comes from it.
  cp -R "$source/.git" "$top/"
  (cd "$source" && git ls-files -z --cached --others --exclude-standard |
    while IFS= read -r -d '' file; do if [[ -e $file ]]; then printf '%s\0' "$file"; fi; done |
    tar -c --null --files-from -) | tar -x -C "$top"

  cd "$top" || return
  # As if the person who cloned it lets nobody else read their files.
  chmod -R go-rwx .
  openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=gopura.test -addext subjectAltName=DNS:gopura.test \
    -keyout "$BATS_FILE_TMPDIR/key.pem" -out "$BATS_FILE_TMPDIR/certificate.pem" 2>/dev/null
  # A mail server in the network of the company, with an authority that only the company knows. It wants encryption and a
  # password.
  openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=authority -addext basicConstraints=critical,CA:TRUE \
    -keyout "$BATS_FILE_TMPDIR/authority-key.pem" -out "$BATS_FILE_TMPDIR/authority.pem" 2>/dev/null
  openssl req -newkey rsa:2048 -nodes -subj /CN=mail.gopura.test -keyout "$BATS_FILE_TMPDIR/mail-key.pem" 2>/dev/null |
    openssl x509 -req -CA "$BATS_FILE_TMPDIR/authority.pem" -CAkey "$BATS_FILE_TMPDIR/authority-key.pem" -days 2 -set_serial 2 \
      -extfile <(echo subjectAltName=DNS:mail.gopura.test) -out "$BATS_FILE_TMPDIR/mail.pem" 2>/dev/null
  chmod 644 "$BATS_FILE_TMPDIR/mail-key.pem" "$BATS_FILE_TMPDIR/mail.pem"
  echo "not the password" >"$BATS_FILE_TMPDIR/mail-password"
  # From the section "An authority of your own" of the guide, like "install" below.
  cat >compose.override.yaml <<'EOF'
services:
  keycloak:
    volumes:
      - ./secrets/authority.pem:/opt/keycloak/conf/truststores/authority.pem:ro
EOF
  # The only difference from a server: ports and network that are free here.
  printf '%s\n' GOPURA_HTTP_PORT=127.0.0.1:0 GOPURA_HTTPS_PORT=127.0.0.1:0 "GOPURA_SUBNET=$GOPURA_SUBNET" >.env
  ./setup.sh --host gopura.test --certificate own --certificate-file "$BATS_FILE_TMPDIR/certificate.pem" \
    --key-file "$BATS_FILE_TMPDIR/key.pem" --mail-host mail.gopura.test --mail-port 1025 --mail-user gopura \
    --mail-password-file "$BATS_FILE_TMPDIR/mail-password" --mail-from gopura@gopura.test </dev/null
  install -m 644 "$BATS_FILE_TMPDIR/authority.pem" secrets/authority.pem
  # On a server the image is missing and is built. Here an older one may exist.
  start --build
  export mail=$COMPOSE_PROJECT_NAME-mail
  docker run --detach --name "$mail" --network "${COMPOSE_PROJECT_NAME}_outside" --network-alias mail.gopura.test \
    --publish 127.0.0.1::8025 --volume "$BATS_FILE_TMPDIR/mail.pem:/mail.pem:ro" \
    --volume "$BATS_FILE_TMPDIR/mail-key.pem:/mail-key.pem:ro" --env MP_DISABLE_VERSION_CHECK=true \
    --env MP_SMTP_TLS_CERT=/mail.pem --env MP_SMTP_TLS_KEY=/mail-key.pem --env MP_SMTP_REQUIRE_STARTTLS=true \
    --env "MP_SMTP_AUTH=gopura:right-password" \
    "$(sed -n 's/^ *image: \(axllent\/mailpit:\)/\1/p' scripts/dev/compose.yaml)" >/dev/null
}

teardown_file() {
  docker rm --force "$mail" >/dev/null 2>&1
  cd "$top" && docker compose down --volumes --remove-orphans --timeout 5 >/dev/null 2>&1
}

setup() { cd "$top" || return; }

# The one command of the guide.
start() {
  timeout 400 docker compose up --detach --wait "$@" >"$BATS_FILE_TMPDIR/start.log" 2>&1 || {
    tail -n 20 "$BATS_FILE_TMPDIR/start.log"
    docker compose ps --all
    docker compose logs --tail 30
    return 1
  }
}

wait_until() {
  local end=$((SECONDS + $1))
  shift
  until "$@" >/dev/null 2>&1; do
    if ((SECONDS >= end)); then
      echo "gave up waiting for: $*"
      return 1
    fi
    sleep 0.5
  done
}

# Prints the status that the path $1 answers through the proxy.
status() {
  local port
  port=$(docker compose port proxy 443)
  port=${port##*:}
  curl --silent --max-time 10 --output /dev/null --write-out '%{http_code}' \
    --cacert "$BATS_FILE_TMPDIR/certificate.pem" --resolve "gopura.test:$port:127.0.0.1" "https://gopura.test:$port$1"
}

answers() { [ "$(status "$1")" = "$2" ]; }

# Asks for a new password for the person $1, as a browser does.
forget_password() {
  local port cookies=$BATS_TEST_TMPDIR/cookies page action
  rm -f "$cookies"
  port=$(docker compose port proxy 443)
  port=${port##*:}
  local -a browser=(curl --silent --fail --location --max-time 20 --cookie "$cookies" --cookie-jar "$cookies"
    --cacert "$BATS_FILE_TMPDIR/certificate.pem" --connect-to "gopura.test:443:127.0.0.1:$port")
  page=$("${browser[@]}" "https://gopura.test/realms/gopura/login-actions/reset-credentials")
  action=$(sed -n 's/.*action="\([^"]*\)".*/\1/p' <<<"$page" | sed 's/&amp;/\&/g')
  [[ $action == https://gopura.test/* ]]
  "${browser[@]}" --data-urlencode "username=$1" "$action" >/dev/null
}

mails() { curl --silent --fail "http://$(docker port "$mail" 8025/tcp)/api/v1/messages"; }

# Runs SQL as the superuser of the database.
sql() { docker compose exec -T postgres psql --username postgres --dbname gopura --no-align --tuples-only --command "$1"; }

sql_keycloak() {
  docker compose exec -T postgres psql --username postgres --dbname keycloak --no-align --tuples-only --command "$1"
}

accounts() { sql_keycloak "select username from user_entity order by username"; }

no_temporary_access() {
  [ "$(sql_keycloak "select count(*) from client where client_id = 'gopura-service'")" = 1 ] &&
    [ "$(sql_keycloak "select count(*) from client where client_id = 'gopura-setup'")" = 0 ]
}

# Whether the portal has written $1 since its container exists.
logged() { [[ $(docker compose logs gopura) == *"$1"* ]]; }

# The command of the section "The portal is refused".
recover() {
  SETUP=$(cat secrets/keycloak-setup) docker compose run --rm --env SETUP keycloak \
    bootstrap-admin service --optimized --no-prompt --client-id gopura-setup --client-secret:env SETUP
}

services() { docker compose ps --all --format '{{.Service}}'; }

inspect() { docker inspect "$(docker compose ps --all --quiet "$1")" --format "$2"; }

@test "the portal answers over HTTPS, and only what belongs outside" {
  answers / 200
  answers /api/v1/session 401
  answers /admin/ 404
  answers /realms/master 404
  # The portal makes the realm by itself.
  wait_until 60 answers /realms/gopura/.well-known/openid-configuration 200
}

@test "nobody has all rights in the sign-in engine" {
  wait_until 60 no_temporary_access
  [ "$(accounts)" = service-account-gopura-service ]
}

@test "a lost key is replaced as the guide says" {
  rm secrets/portal-key
  ./setup.sh </dev/null
  docker compose up --detach --wait --force-recreate gopura
  wait_until 60 logged "the sign-in engine refuses the portal"
  recover
  docker compose up --detach --wait --force-recreate gopura
  wait_until 90 logged '"the sign-in engine is ready"'
  no_temporary_access
  [ "$(accounts)" = service-account-gopura-service ]
}

@test "e-mails are sent with encryption and the password from its file, which can change at any time" {
  wait_until 60 no_temporary_access
  # Two people, because nobody gets two messages within a short time.
  sql_keycloak "insert into user_entity (id, email, email_constraint, email_verified, enabled, realm_id, username,
    created_timestamp, not_before) select person, person || '@gopura.test', person || '@gopura.test', true, true, id,
    person, 0, 0
    from realm, (values ('anna'), ('bela')) as people (person) where name = 'gopura'"
  forget_password anna
  [[ $(docker compose logs keycloak) == *AuthenticationFailedException* ]]
  [[ $(mails) == *'"total":0'* ]]
  # As the guide says.
  : >secrets/mail-password
  echo "right-password" >"$BATS_TEST_TMPDIR/password"
  ./setup.sh --mail-password-file "$BATS_TEST_TMPDIR/password" </dev/null
  forget_password bela
  [[ $(mails) == *'"total":1'*'"Address":"gopura@gopura.test"'* ]]
  sql_keycloak "delete from user_entity where id in ('anna', 'bela')"
}

@test "the proxy does not reach the database" {
  local address
  address=$(inspect postgres '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}')
  [[ $address =~ ^[0-9.]+$ ]]
  run docker compose exec -T proxy nc -z -w 3 postgres 5432
  [ "$status" -ne 0 ]
  run docker compose exec -T proxy nc -z -w 3 "$address" 5432
  [ "$status" -ne 0 ]
  # The same attempt succeeds where it may.
  docker run --rm --network "${COMPOSE_PROJECT_NAME}_inside" --entrypoint nc \
    "$(inspect proxy '{{.Config.Image}}')" -z -w 3 "$address" 5432
}

@test "the database reaches nothing outside" {
  run docker compose exec -T postgres bash -c "timeout 3 bash -c 'exec 3<>/dev/tcp/${GOPURA_SUBNET%.*}.17/22' 2>&1"
  [[ $output == *unreachable* ]]
}

@test "only the proxy has ports on the server" {
  local service count=0
  for service in $(services); do
    count=$((count + 1))
    echo "$service"
    if [[ $service == proxy ]]; then continue; fi
    [ "$(inspect "$service" '{{len .HostConfig.PortBindings}}')" = 0 ]
  done
  [ "$count" -eq 6 ]
}

@test "every container runs without rights and without a writable file system" {
  local service
  for service in $(services); do
    echo "$service"
    [[ $(inspect "$service" '{{.Config.User}}') =~ ^[1-9] ]]
    [ "$(inspect "$service" '{{.HostConfig.CapDrop}} {{.HostConfig.CapAdd}} {{.HostConfig.SecurityOpt}} {{.HostConfig.Privileged}}')" = \
      "[ALL] [] [no-new-privileges:true] false" ]
    [ "$(inspect "$service" '{{.HostConfig.ReadonlyRootfs}}')" = true ]
  done
}

@test "every container gets only its own secrets" {
  local service
  for service in $(services); do
    printf '%s:' "$service"
    inspect "$service" '{{range .Mounts}}{{println .Source}}{{end}}' | sed -n 's|.*/secrets/| |p' | sort | tr -d '\n'
    echo
  done | sort >"$BATS_TEST_TMPDIR/secrets"
  diff "$BATS_TEST_TMPDIR/secrets" - <<'EOF'
databases: database-app database-keycloak database-owner database-postgres
gopura: database-app keycloak-setup portal-key
keycloak: authority.pem keycloak.conf mail-password
migrate: database-owner
postgres: database-postgres
proxy: certificate
EOF
}

@test "the sign-in engine misses no folder to write into" {
  local log
  log=$(docker compose logs keycloak)
  [[ $log == *"started in"* ]]
  # It would wait ten seconds for each of these at every start.
  [[ $log != *ARJUNA048006* ]]
  [[ $log != *"Read-only file system"* ]]
}

@test "no password is in a log or in the description of a container" {
  local file
  for file in secrets/database-* secrets/keycloak-setup secrets/portal-key secrets/mail-password; do
    [ -s "$file" ]
    # shellcheck disable=SC2046 # Every word is one container.
    run ! grep -qF -f "$file" <(
      docker compose logs 2>&1
      docker inspect $(docker compose ps --all --quiet)
    )
  done
}

@test "the same two commands again change nothing" {
  local before after
  before=$(
    docker compose ps --quiet proxy gopura keycloak postgres
    cksum .env secrets/database-*
  )
  ./setup.sh </dev/null
  # More than once, because the reason for a replacement could be chance.
  start
  start
  start
  after=$(
    docker compose ps --quiet proxy gopura keycloak postgres
    cksum .env secrets/database-*
  )
  [ "$after" = "$before" ]
}

@test "a database that stops does not stop the rest" {
  docker compose stop postgres
  answers / 200
  wait_until 30 bash -c '! docker compose exec -T gopura /usr/local/bin/gopura health'
  docker compose start postgres
  wait_until 60 docker compose exec -T gopura /usr/local/bin/gopura health
}

@test "after a crash the services find each other in any order" {
  # shellcheck disable=SC2046 # Every word is one container.
  docker kill $(docker compose ps --quiet)
  local service
  for service in proxy gopura keycloak postgres; do
    docker start "$(docker compose ps --all --quiet "$service")"
  done
  wait_until 60 docker compose exec -T gopura /usr/local/bin/gopura health
  wait_until 120 bash -c "[[ \$(docker inspect $(docker compose ps --quiet keycloak) --format '{{.State.Health.Status}}') == healthy ]]"
  answers / 200
}

@test "the data survives when the containers are deleted" {
  sql "create table marker as select 42 as answer"
  docker compose down --timeout 10
  start
  [ "$(sql "select answer from marker")" = 42 ]
}

@test "an interrupted first start is made up for" {
  docker compose down --volumes --timeout 5
  # In a group of its own, because the command is several processes.
  setsid docker compose up --detach --wait >/dev/null 2>&1 3>&- &
  local pid=$!
  # As soon as the database server is ready, before its roles and tables are complete.
  wait_until 60 docker compose exec -T postgres pg_isready --quiet --host 127.0.0.1
  kill -9 -- "-$pid"
  docker compose kill
  start
  answers /api/v1/session 401
  wait_until 60 answers /realms/gopura/.well-known/openid-configuration 200
  wait_until 30 no_temporary_access
}
