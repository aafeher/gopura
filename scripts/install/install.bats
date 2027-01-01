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
  # The images of this checkout, not published ones.
  # In a worktree .git is only a file, and the tags would be those of the real one.
  [[ -d .git ]] || return
  git tag --points-at HEAD | while read -r tag; do git tag --delete "$tag"; done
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
  gopura:
    volumes:
      - ./secrets/authority.pem:/etc/ssl/certs/authority.pem:ro
  keycloak:
    volumes:
      - ./secrets/authority.pem:/opt/keycloak/conf/truststores/authority.pem:ro
EOF
  # The only difference from a server: ports and network that are free here.
  printf '%s\n' GOPURA_HTTP_PORT=127.0.0.1:0 GOPURA_HTTPS_PORT=127.0.0.1:0 "GOPURA_SUBNET=$GOPURA_SUBNET" >.env
  ./setup.sh --host gopura.test --certificate own --certificate-file "$BATS_FILE_TMPDIR/certificate.pem" \
    --key-file "$BATS_FILE_TMPDIR/key.pem" --mail-host mail.gopura.test --mail-port 1025 --mail-user gopura \
    --mail-password-file "$BATS_FILE_TMPDIR/mail-password" --mail-from gopura@gopura.test --language hu --time-zone Europe/Budapest --administrator-username jane --administrator-given-name Jane \
    --administrator-family-name "Doe Smith" --administrator-email jane@gopura.test \
    --backup-key-file "$BATS_FILE_TMPDIR/backup-key" </dev/null
  install -m 644 "$BATS_FILE_TMPDIR/authority.pem" secrets/authority.pem
  # On a server the image is missing and is built. Here an older one may exist.
  start --build
  export mail=$COMPOSE_PROJECT_NAME-mail front=$COMPOSE_PROJECT_NAME-front authority=$COMPOSE_PROJECT_NAME-authority
  export outside=${COMPOSE_PROJECT_NAME}_outside
  docker run --detach --name "$mail" --network "${COMPOSE_PROJECT_NAME}_outside" --network-alias mail.gopura.test \
    --publish 127.0.0.1::8025 --volume "$BATS_FILE_TMPDIR/mail.pem:/mail.pem:ro" \
    --volume "$BATS_FILE_TMPDIR/mail-key.pem:/mail-key.pem:ro" --env MP_DISABLE_VERSION_CHECK=true \
    --env MP_SMTP_TLS_CERT=/mail.pem --env MP_SMTP_TLS_KEY=/mail-key.pem --env MP_SMTP_REQUIRE_STARTTLS=true \
    --env "MP_SMTP_AUTH=gopura:right-password" \
    "$(sed -n 's/^ *image: \(axllent\/mailpit:\)/\1/p' scripts/dev/compose.yaml)" >/dev/null
}

teardown_file() {
  docker rm --force "$mail" "$front" "$authority" >/dev/null 2>&1
  if cd "$BATS_FILE_TMPDIR/other" 2>/dev/null; then
    COMPOSE_PROJECT_NAME=$COMPOSE_PROJECT_NAME-other docker compose down --volumes --timeout 5 >/dev/null 2>&1
  fi
  cd "$top" && docker compose --profile emergency down --volumes --remove-orphans --timeout 5 >/dev/null 2>&1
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

# Where the browser comes in, the authority that it trusts, and its own address. The last tests change them.
entrance() { docker compose port proxy 443; }
trusted=$BATS_FILE_TMPDIR/certificate.pem
visitor=127.0.0.1

# Prints the status that the path $1 answers through the proxy.
status() {
  curl --silent --max-time 10 --output /dev/null --write-out '%{http_code}' --cacert "$trusted" \
    --connect-to "gopura.test:443:$(entrance)" "https://gopura.test$1"
}

answers() { [ "$(status "$1")" = "$2" ]; }

# Opens a page as a browser does, with its cookies.
browse() {
  curl --silent --fail --location --max-time 20 --cookie "$BATS_TEST_TMPDIR/cookies" \
    --cookie-jar "$BATS_TEST_TMPDIR/cookies" --cacert "$trusted" --interface "$visitor" \
    --connect-to "gopura.test:443:$(entrance)" "$@"
}

# Sends the form of the page $1 with the other arguments as its fields.
submit() {
  local action field
  local -a fields=()
  # The page to sign in has a second form, for passkeys.
  action=$(sed -n '/action="/{s/.*action="\([^"]*\)".*/\1/;s/&amp;/\&/g;p;q;}' <<<"$1")
  # The page to sign out names no host.
  [[ $action != /* ]] || action=https://gopura.test$action
  [[ $action == https://gopura.test/* ]] || return
  shift
  for field in "$@"; do fields+=(--data-urlencode "$field"); done
  browse "${fields[@]}" "$action"
}

# Asks for a new password for the person $1.
forget_password() {
  rm -f "$BATS_TEST_TMPDIR/cookies"
  submit "$(browse https://gopura.test/realms/gopura/login-actions/reset-credentials)" "username=$1" >/dev/null
}

# What an authenticator app shows now (RFC 6238).
code_for() {
  local time hash
  time=$(printf '%016x' $(($(date +%s) / 30)) | sed 's/../\\x&/g')
  # shellcheck disable=SC2059 # The time is the format, so that it becomes bytes.
  hash=$(printf "$time" | openssl dgst -sha1 -hmac "$1" | sed 's/.* //')
  printf '%06d' $(((16#${hash:$((16#${hash:39:1} * 2)):8} & 0x7fffffff) % 1000000))
}

session_is() { [ "$(browse --no-fail --output /dev/null --write-out '%{http_code}' https://gopura.test/api/v1/session)" = "$1" ]; }

mails() { curl --silent --fail "http://$(docker port "$mail" 8025/tcp)/api/v1/messages"; }

arrived() { [[ $(mails) == *"\"Address\":\"$1\""* ]]; }

# Runs SQL as the superuser of the database.
sql() { docker compose exec -T postgres psql --username postgres --dbname gopura --no-align --tuples-only --command "$1"; }

sql_keycloak() {
  docker compose exec -T postgres psql --username postgres --dbname keycloak --no-align --tuples-only --command "$1"
}

# Without the first administrator of the portal, who has no rights in the engine.
accounts() { sql_keycloak "select username from user_entity where username <> 'jane' order by username"; }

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

# Starts emergency.sh and waits until it shows the account.
open_administration() {
  emergency_port=$((RANDOM % 4000 + 28000))
  ./emergency.sh --port "$emergency_port" >"$BATS_TEST_TMPDIR/opened" 2>&1 3>&- &
  emergency=$!
  wait_until 120 grep -E 'removes the account|did not open' "$BATS_TEST_TMPDIR/opened"
  grep 'removes the account' "$BATS_TEST_TMPDIR/opened" || {
    cat "$BATS_TEST_TMPDIR/opened"
    return 1
  }
}

# Prints the token of the administrator $1 with the password $2.
sign_in_as() {
  curl --silent --fail --max-time 10 --data grant_type=password --data client_id=admin-cli --data-urlencode "username=$1" \
    --data-urlencode "password=$2" "http://localhost:$emergency_port/realms/master/protocol/openid-connect/token" |
    sed -n 's/.*"access_token":"\([^"]*\)".*/\1/p' | grep .
}

services() { docker compose ps --all --format '{{.Service}}'; }

inspect() { docker inspect "$(docker compose ps --all --quiet "$1")" --format "$2"; }

@test "the portal answers over HTTPS, and only what belongs outside" {
  answers / 200
  answers /api/v1/session 401
  answers /admin/ 404
  answers /realms/master 404
  # The portal has made the realm by itself before the start was complete.
  answers /realms/gopura/.well-known/openid-configuration 200
}

@test "nobody has all rights in the sign-in engine" {
  wait_until 60 no_temporary_access
  [ "$(accounts)" = service-account-gopura-service ]
}

@test "a lost key is replaced as the guide says" {
  rm secrets/portal-key
  ./setup.sh </dev/null
  # It does not become healthy.
  docker compose up --detach --force-recreate gopura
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
  # A request that waits for Kata, and the job that tells her.
  sql "with person as (
      insert into person (keycloak_user_id, username, email, display_name, status)
      select name, name, name || '@gopura.test', name, 'active' from unnest(array['kata', 'imre']) as name returning id, username
    ), application as (
      insert into application (key, name, url, connection, owner_id)
      select 'wiki', '{\"en\": \"Wiki\"}', 'https://wiki.test/', 'manual', id from person where username = 'kata' returning id
    ), role as (
      insert into role (application_id, key, name) select id, 'reader', '{\"en\": \"Reader\"}' from application returning id
    ), step as (
      insert into approval_step (role_id, position, approver_kind) select id, 1, 'application_owner' from role
    ), request as (
      insert into access_request (requester_id, subject_id, role_id, reason, valid_until)
      select person.id, person.id, role.id, 'Work', '2099-12-31' from person, role where username = 'imre' returning id
    ), request_step as (
      insert into request_step (request_id, position, approver_kind) select id, 1, 'application_owner' from request
    )
    insert into river_job (args, kind, max_attempts, queue)
    select jsonb_build_object('notice', 'requested', 'request_id', request.id, 'person_id', person.id), 'notice', 84, 'mail'
    from request, person where username = 'kata'"
  wait_until 30 logged '"a message could not be sent'
  forget_password anna
  [[ $(docker compose logs keycloak) == *AuthenticationFailedException* ]]
  [[ $(mails) == *'"total":0'* ]]
  # As the guide says.
  : >secrets/mail-password
  echo "right-password" >"$BATS_TEST_TMPDIR/password"
  ./setup.sh --mail-password-file "$BATS_TEST_TMPDIR/password" </dev/null
  forget_password bela
  [[ $(mails) == *'"Address":"bela@gopura.test"'* ]]
  # The portal reads the password for every message, and tries again by itself.
  sql "update river_job set scheduled_at = now() where kind = 'notice'"
  wait_until 60 arrived kata@gopura.test
  [[ $(mails) == *'"total":2'*'"Subject":"imre hozzáférést igényel: Wiki"'* ]]
  sql "delete from request_step; delete from access_request; delete from approval_step; delete from role; delete from application;
    delete from person where username in ('kata', 'imre')"
  sql_keycloak "delete from user_entity where id in ('anna', 'bela')"
}

administrator_exists() {
  [ "$(sql "select role from portal_role join person on person.id = person_id where username = 'jane'")" = administrator ]
}

# The first sign-in of the first administrator, from the start password to a session.
sign_in_first() {
  local page secret start
  wait_until 60 administrator_exists
  start=$(<secrets/administrator-password)
  page=$(submit "$(browse https://gopura.test/api/v1/sign-in)" "username=jane" "password=$start")
  session_is 401
  secret=$(sed -n 's/.*name="totpSecret" value="\([^"]*\)".*/\1/p' <<<"$page")
  [ -n "$secret" ]
  page=$(submit "$page" "totp=$(code_for "$secret")" "totpSecret=$secret" "userLabel=")
  session_is 401
  submit "$page" "password-new=correct horse battery" "password-confirm=correct horse battery" >/dev/null
  session_is 200
}

@test "the first administrator signs in with the start password, which works only once" {
  local page
  [[ $(browse https://gopura.test/) == *'data-default-language="hu"'* ]]
  sign_in_first

  rm "$BATS_TEST_TMPDIR/cookies"
  page=$(submit "$(browse https://gopura.test/api/v1/sign-in)" "username=jane" "password=$(<secrets/administrator-password)")
  [[ $page == *'name="password"'* ]]
  # The next start brings nothing back.
  docker compose restart gopura
  wait_until 60 docker compose exec -T gopura /usr/local/bin/gopura health
  [ "$(sql "select count(*) from portal_role")" = 1 ]
  [ "$(sql "select count(*) from audit_event")" = 1 ]
}

@test "a session of the portal ends together with the one in the sign-in engine" {
  local link page code secret
  sql_keycloak "insert into user_entity (id, email, email_constraint, email_verified, enabled, realm_id, username,
    first_name, last_name, created_timestamp, not_before)
    select 'cili', 'cili@gopura.test', 'cili@gopura.test', true, true, id, 'cili', 'Cili', 'Kiss', 0, 0
    from realm where name = 'gopura'"
  forget_password cili
  link=$(curl --silent --fail "http://$(docker port "$mail" 8025/tcp)/view/latest.txt" |
    grep -o 'https://gopura.test/realms/gopura/login-actions/action-token[^[:space:]]*' | head -n 1)
  submit "$(browse "$link")" "password-new=correct horse battery" "password-confirm=correct horse battery" >/dev/null

  rm -f "$BATS_TEST_TMPDIR/cookies"
  session_is 401
  page=$(submit "$(browse https://gopura.test/api/v1/sign-in)" "username=cili" "password=correct horse battery")
  # The password is not enough: the first sign-in sets up the second factor.
  session_is 401
  secret=$(sed -n 's/.*name="totpSecret" value="\([^"]*\)".*/\1/p' <<<"$page")
  [ -n "$secret" ]
  submit "$page" "totp=$(code_for "$secret")" "totpSecret=$secret" "userLabel=" >/dev/null
  session_is 200
  # Signed out there, not here. The portal itself asks only once a minute, so it knows from the message.
  page=$(browse https://gopura.test/realms/gopura/protocol/openid-connect/logout)
  code=$(sed -n 's/.*name="session_code" value="\([^"]*\)".*/\1/p' <<<"$page")
  submit "$page" "session_code=$code" "confirmLogout=yes" >/dev/null
  wait_until 10 session_is 401
  sql_keycloak "delete from credential where user_id = 'cili'; delete from user_entity where id = 'cili'"
}

@test "an administrator with all rights exists only while the emergency command runs" {
  wait_until 60 no_temporary_access
  open_administration
  [ "$(accounts | wc -l)" -eq 2 ]
  [ "$(docker compose port emergency 8080)" = "127.0.0.1:$emergency_port" ]
  local token user password
  user=$(sed -n 's/^ *User name  *//p' "$BATS_TEST_TMPDIR/opened")
  password=$(sed -n 's/^ *Password  *//p' "$BATS_TEST_TMPDIR/opened")
  run ! sign_in_as "$user" wrong
  token=$(sign_in_as "$user" "$password")
  [ -n "$token" ]
  # From outside everything stays closed, and the proxy could not even open it.
  local address
  run docker compose exec -T proxy nc -z -w 3 emergency 8080
  [ "$status" -ne 0 ]
  for address in $(inspect emergency '{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}'); do
    [[ $address =~ ^[0-9.]+$ ]]
    run docker compose exec -T proxy nc -z -w 3 "$address" 8080
    [ "$status" -ne 0 ]
  done
  answers /admin/ 404
  answers /realms/master 404
  # What a person can do there: change the own password, and disable the realm.
  local -a admin=(curl --silent --fail --header "Authorization: Bearer $token" --header "Content-Type: application/json")
  local realms=http://localhost:$emergency_port/admin/realms id
  id=$("${admin[@]}" "$realms/master/users?username=$user" | sed -n 's/^\[{"id":"\([^"]*\)".*/\1/p')
  "${admin[@]}" --request PUT --data '{"type":"password","value":"changed","temporary":false}' "$realms/master/users/$id/reset-password"
  "${admin[@]}" --request PUT --data '{"displayName":"Changed"}' "$realms/gopura"

  kill "$emergency"
  wait "$emergency"
  [[ $(<"$BATS_TEST_TMPDIR/opened") == *"The account is removed."* ]]
  [ "$(accounts)" = service-account-gopura-service ]
  run ! curl --silent --max-time 5 "http://localhost:$emergency_port/"
  # The log tells later who was there, but not the password.
  [[ $(docker compose logs emergency) == *'type="LOGIN"'*"username=\"$user\""* ]]
  [[ $(docker compose logs emergency) != *"$password"* ]]
  answers /realms/gopura/.well-known/openid-configuration 200
}

@test "a port that is taken leaves no account behind" {
  wait_until 60 no_temporary_access
  local taken
  taken=$(docker compose port proxy 443)
  run ./emergency.sh --port "${taken##*:}"
  [ "$status" -eq 1 ]
  [[ $output == *"did not open"* ]]
  [ "$(accounts)" = service-account-gopura-service ]
}

@test "the account of a killed emergency command goes with the next one" {
  wait_until 60 no_temporary_access
  open_administration
  kill -9 "$emergency"
  run ./emergency.sh --port "$emergency_port"
  [ "$status" -eq 1 ]
  [[ $output == *"docker compose stop emergency"* ]]
  docker compose stop emergency
  [ "$(accounts | wc -l)" -eq 2 ]
  open_administration
  [ "$(accounts | wc -l)" -eq 3 ]
  kill "$emergency"
  wait "$emergency"
  [ "$(accounts)" = service-account-gopura-service ]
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
    # Its port is for the server itself.
    if [[ $service == emergency ]]; then
      [ "$(inspect emergency '{{range .HostConfig.PortBindings}}{{range .}}{{.HostIp}} {{end}}{{end}}')" = "127.0.0.1 " ]
      continue
    fi
    [ "$(inspect "$service" '{{len .HostConfig.PortBindings}}')" = 0 ]
  done
  [ "$count" -eq 7 ]
}

@test "the network has IPv6, or all visitors over IPv6 would have one address" {
  # Connections from this computer say nothing: Docker always passes those on itself.
  [ "$(docker network inspect --format '{{.EnableIPv6}}' "$outside")" = true ]
  # The proxy listens there too.
  local address
  address=$(inspect proxy '{{range .NetworkSettings.Networks}}{{.GlobalIPv6Address}}{{end}}')
  [[ $address == *:* ]]
  docker compose exec -T proxy nc -z -w 5 "$address" 443
}

@test "every container runs without rights and without a writable file system" {
  local service
  for service in $(services); do
    echo "$service"
    [[ $(inspect "$service" '{{.Config.User}}') =~ ^[1-9] ]]
    [ "$(inspect "$service" '{{.HostConfig.CapDrop}} {{.HostConfig.CapAdd}} {{.HostConfig.SecurityOpt}} {{.HostConfig.Privileged}}')" = \
      "[ALL] [] [no-new-privileges:true] false" ]
    [ "$(inspect "$service" '{{.HostConfig.ReadonlyRootfs}}')" = true ]
    # Otherwise strangers could fill the disk with lines.
    [ "$(inspect "$service" '{{index .HostConfig.LogConfig.Config "max-size"}}')" = 10m ]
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
emergency: keycloak.conf mail-password
gopura: administrator-password authority.pem database-app keycloak-setup mail-password portal-key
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
  for file in secrets/database-* secrets/keycloak-setup secrets/portal-key secrets/mail-password secrets/administrator-password; do
    [ -s "$file" ]
    # shellcheck disable=SC2046 # Every word is one container.
    run ! grep -qF -f "$file" <(
      docker compose logs 2>&1
      docker inspect $(docker compose ps --all --quiet)
    )
  done
}

@test "who fails to sign in, and what they have typed, is not in the log" {
  local typed=typed-into-the-wrong-field page
  page=$(submit "$(browse https://gopura.test/api/v1/sign-in)" "username=$typed" password=wrong)
  # It was refused, so there was something to write down.
  [[ $page == *'id="username"'* && $page == *"$typed"* ]]
  sleep 2
  run ! grep -F -e "$typed" -e LOGIN_ERROR <(docker compose logs keycloak 2>&1)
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
  diff <(echo "$before") <(echo "$after")
}

@test "a start of the portal corrects the applications in the sign-in engine" {
  # Added without a job, so only the start can bring it there.
  sql "insert into application (key, name, url, connection, redirect_uris)
    values ('wiki', '{\"en\": \"Wiki\"}', 'https://wiki.test/', 'oidc', '{https://wiki.test/callback}');
    insert into role (application_id, key, name) select id, 'viewer', '{\"en\": \"Viewer\"}' from application"
  redirect_is() {
    [ "$(sql_keycloak "select value from redirect_uris join client on client.id = redirect_uris.client_id
      where client.client_id = 'wiki'")" = "$1" ]
  }
  run ! redirect_is https://wiki.test/callback
  docker compose restart gopura
  wait_until 60 redirect_is https://wiki.test/callback
  # Somebody changed it in the engine. The engine starts first, because it remembers what it has read.
  sql_keycloak "update redirect_uris set value = 'https://evil.test/' where value = 'https://wiki.test/callback'"
  redirect_is https://evil.test/
  docker compose stop gopura
  docker compose restart keycloak
  docker compose up --detach --wait
  wait_until 90 redirect_is https://wiki.test/callback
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
  wait_until 120 docker compose exec -T gopura /usr/local/bin/gopura health
  wait_until 120 bash -c "[[ \$(docker inspect $(docker compose ps --quiet keycloak) --format '{{.State.Health.Status}}') == healthy ]]"
  answers / 200
}

@test "the log of what happened shows whether somebody has changed it" {
  # The portal signs soon after a start, then once an hour.
  docker compose restart --timeout 10 gopura
  # The command of the guide.
  wait_until 60 bash -c "docker compose exec -T gopura /usr/local/bin/gopura check-log | grep 'Signed up to position'"
  local first action
  # The portal checks the log too, and would remember what it finds in this moment.
  docker compose stop --timeout 10 gopura
  check_log() { docker compose run --rm --no-deps -T gopura check-log; }
  first=$(sql "select sequence from audit_link where position = 1")
  action=$(sql "select action from audit_event where sequence = $first")
  sql "update audit_event set action = 'nothing' where sequence = $first"
  run check_log
  [[ $status == 1 && $output == *"the entry is not what it was at position 1"* ]]
  sql "update audit_event set action = '$action' where sequence = $first"
  check_log
  docker compose start gopura
  wait_until 60 docker compose exec -T gopura /usr/local/bin/gopura health
}

@test "the timer of the server makes a backup" {
  # It is the real systemd, so only on a computer that is thrown away afterwards.
  [[ ${CI:-} == true ]] || skip "changes the systemd of this computer"
  echo "COMPOSE_PROJECT_NAME=$COMPOSE_PROJECT_NAME" >>.env
  run sudo ./backup.sh --schedule
  echo "$output"
  sudo journalctl --no-pager --unit "$COMPOSE_PROJECT_NAME-backup"
  [ "$status" -eq 0 ]
  find backups -name 'gopura-*.tar.age' -user "$(id -un)" | grep -q .
  systemctl list-timers "$COMPOSE_PROJECT_NAME-backup.timer" | grep -q "04:00"
  sudo ./backup.sh --unschedule
  run ! systemctl cat "$COMPOSE_PROJECT_NAME-backup.timer"
  sed -i '/^COMPOSE_PROJECT_NAME=/d' .env
  rm backups/gopura-*.tar.age data/status/backup
}

@test "a backup comes back on another server, with an intact log" {
  local archive page before after
  known() {
    sql "select sequence, encode(hash, 'hex') from audit_link order by position"
    sql "select username, status from person order by username"
    sql_keycloak "select username, type from user_entity left join credential on user_id = user_entity.id order by 1, 2"
  }
  sessions() {
    sql "select count(*) from session"
    sql_keycloak "select count(*) from offline_user_session"
  }
  start_page() { submit "$(browse https://gopura.test/api/v1/sign-in)" "username=jane" "password=correct horse battery"; }
  before=$(known)
  run ! grep -qx 0 <<<"$(sessions)"
  # The database has stopped in a test before, perhaps in the middle of the daily comparison. That begins again after half
  # an hour, and here at once.
  compared() { [[ $(sql "select count(*) from drift_check") != 0 ]]; }
  sql "update river_job set attempted_at = now() - interval '1 hour' where kind = 'drift_check' and state = 'running'"
  sql "update river_job set scheduled_at = now() where kind = 'drift_check' and state = 'retryable'"
  wait_until 90 compared
  # The guide has the same command.
  doctor() { docker compose run --rm --no-deps -T gopura doctor; }
  run doctor
  echo "$output"
  [[ $status == 1 && $(grep -c "^problem" <<<"$output") == 1 && $output == *"problem  Backup: The portal knows of no backup"* ]]
  run ./backup.sh
  echo "$output"
  [[ $status == 0 && $output == *"Trying to restore it."* ]]
  # The copy for the try is gone.
  [ -z "$(docker ps --all --quiet --filter name=gopura-backup-trial-)" ]
  run doctor
  echo "$output"
  [[ $status == 0 && $(grep -c "^ok" <<<"$output") == 9 && $output != *"What helps"* ]]
  archive=$(echo "$PWD"/backups/gopura-*.tar.age)
  [ -f "$archive" ]
  run ! grep -qaF "$(<secrets/database-app)" "$archive"
  # What comes later is not in it.
  sql "create table later ()"
  # It works while the portal is down too, and then says so.
  docker compose stop --timeout 10 gopura
  run doctor
  echo "$output"
  [[ $status == 1 && $(grep -c "^problem" <<<"$output") == 1 && $output == *"problem  Entrance:"*"the answer is 502"* ]]
  # Otherwise the network stays, and the other installation has the same addresses.
  docker network disconnect "${COMPOSE_PROJECT_NAME}_outside" "$mail"
  docker compose down --timeout 10

  # The other server: the same checkout without an installation, and a project of its own.
  export COMPOSE_PROJECT_NAME=$COMPOSE_PROJECT_NAME-other
  mkdir "$BATS_FILE_TMPDIR/other"
  tar -c --exclude=./.env --exclude=./secrets --exclude=./data --exclude=./backups --exclude=./compose.override.yaml . |
    tar -x -C "$BATS_FILE_TMPDIR/other"
  cd "$BATS_FILE_TMPDIR/other"
  cp "$archive" from-elsewhere.tar.age
  run ./restore.sh from-elsewhere.tar.age --key-file "$BATS_FILE_TMPDIR/key.pem" </dev/null
  [[ $status == 1 && $output == *"not a private key"* && ! -e .env ]]
  run ./restore.sh from-elsewhere.tar.age --key-file "$BATS_FILE_TMPDIR/backup-key" </dev/null
  echo "$output"
  [[ $status == 0 && $output == *"The log is intact"* ]]
  after=$(known)
  [ "$after" = "$before" ]
  [ -z "$(sql "select from pg_tables where tablename = 'later'")" ]
  # Nobody is still signed in, but the password and the second factor are the same.
  [ "$(sessions)" = $'0\n0' ]
  page=$(start_page)
  [[ $page == *'name="otp"'* ]]
  run ./backup.sh
  [ "$status" -eq 0 ]
  docker compose down --volumes --timeout 5
}

@test "the data survives when the containers are deleted" {
  # The test before has stopped everything.
  start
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
  answers /realms/gopura/.well-known/openid-configuration 200
  wait_until 30 no_temporary_access
}

# Puts the setting $1 with the value $2 into .env.
set_to() { sed -i "/^$1=/d" .env && echo "$1=$2" >>.env; }

# The image of the proxy, as a tool of the tests.
caddy() { sed -n 's/^    image: \(caddy:.*\)/\1/p' compose.yaml; }

# Makes a certificate for $1, signed by the authority of the company, as $2.pem and $2-key.pem.
certify() {
  openssl req -newkey rsa:2048 -nodes -subj "/CN=$1" -keyout "$BATS_FILE_TMPDIR/$2-key.pem" 2>/dev/null |
    openssl x509 -req -CA "$BATS_FILE_TMPDIR/authority.pem" -CAkey "$BATS_FILE_TMPDIR/authority-key.pem" -days 2 \
      -set_serial "0x$(openssl rand -hex 8)" -extfile <(echo "subjectAltName=DNS:$1") -out "$BATS_FILE_TMPDIR/$2.pem" 2>/dev/null
  chmod 644 "$BATS_FILE_TMPDIR/$2.pem" "$BATS_FILE_TMPDIR/$2-key.pem"
}

@test "behind another proxy on the same server everything works, and the address of the visitor arrives" {
  local port=$((RANDOM % 4000 + 24000))
  # The settings that setup.sh writes for the answers "behind-proxy" and "local".
  set_to GOPURA_CERTIFICATE behind-proxy
  set_to GOPURA_TRUSTED_PROXY "${GOPURA_SUBNET%.*}.17"
  # Only here: the engine writes down the address of a visitor.
  sed -i 's/^  keycloak:$/&\n    environment:\n      KC_SPI_EVENTS_LISTENER__JBOSS_LOGGING__ERROR_LEVEL: warn/' compose.override.yaml
  ./setup.sh </dev/null
  start
  certify gopura.test front
  cat >"$BATS_FILE_TMPDIR/front.conf" <<EOF
{
  auto_https off
  admin off
}
https://gopura.test:$port {
  bind 127.0.0.1
  tls /front.pem /front-key.pem
  reverse_proxy $(docker compose port proxy 80)
}
EOF
  docker run --detach --name "$front" --network host \
    --volume "$BATS_FILE_TMPDIR/front.conf:/etc/caddy/Caddyfile:ro" --volume "$BATS_FILE_TMPDIR/front.pem:/front.pem:ro" \
    --volume "$BATS_FILE_TMPDIR/front-key.pem:/front-key.pem:ro" "$(caddy)" >/dev/null
  entrance() { echo "127.0.0.1:$port"; }
  trusted=$BATS_FILE_TMPDIR/authority.pem
  wait_until 30 answers / 200
  answers /admin/ 404
  sign_in_first
  # The whole network 127.0.0.0/8 is this computer, so a visitor can have an address of their own.
  rm "$BATS_TEST_TMPDIR/cookies"
  visitor=127.0.0.7
  submit "$(browse https://gopura.test/api/v1/sign-in)" username=nobody password=wrong >/dev/null
  wait_until 10 seen 127.0.0.7
}

# Whether the sign-in engine has seen a visitor with the address $1.
seen() { [[ $(docker compose logs keycloak) == *"$1"* ]]; }

@test "an automatic certificate comes from the public authority" {
  # The same protocol, under the name of the public authority, but only in this network.
  certify acme-v02.api.letsencrypt.org public
  cat >"$BATS_FILE_TMPDIR/public.conf" <<'EOF'
{
  admin off
  skip_install_trust
}
https://acme-v02.api.letsencrypt.org {
  tls /public.pem /public-key.pem
  rewrite /directory /acme/local/directory
  acme_server
}
EOF
  docker run --detach --name "$authority" --network "$outside" \
    --network-alias acme-v02.api.letsencrypt.org --volume "$BATS_FILE_TMPDIR/public.conf:/etc/caddy/Caddyfile:ro" \
    --volume "$BATS_FILE_TMPDIR/public.pem:/public.pem:ro" --volume "$BATS_FILE_TMPDIR/public-key.pem:/public-key.pem:ro" \
    "$(caddy)" >/dev/null
  # It must find this server under its name, and be trusted like the real one.
  cat >>compose.override.yaml <<'EOF'
  proxy:
    networks:
      outside:
        aliases: [gopura.test]
    volumes:
      - ./secrets/authority.pem:/etc/ssl/certs/authority.pem:ro
EOF
  set_to GOPURA_CERTIFICATE automatic
  sed -i "/^GOPURA_TRUSTED_PROXY=/d" .env
  ./setup.sh </dev/null
  start
  trusted=$BATS_FILE_TMPDIR/issuer.pem
  docker cp "$authority:/data/caddy/pki/authorities/local/root.crt" "$trusted"
  wait_until 60 answers / 200
  answers /admin/ 404
  [[ $(submit "$(browse https://gopura.test/api/v1/sign-in)" username=jane password=wrong) == *'name="password"'* ]]
  [ "$(curl --silent --max-time 10 --header "Host: gopura.test" --output /dev/null --write-out '%{redirect_url}' \
    "http://$(docker compose port proxy 80)/x")" = https://gopura.test/x ]
  # It is kept, so that a restart asks for none.
  docker rm --force "$authority" >/dev/null
  docker compose up --detach --wait --force-recreate proxy
  wait_until 30 answers / 200
}
