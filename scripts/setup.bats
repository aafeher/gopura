#!/usr/bin/env bats
# Tests setup.sh without Docker. scripts/install/install.bats runs the installation that it makes.

bats_require_minimum_version 1.5.0

setup() {
  top=$BATS_TEST_TMPDIR/checkout
  mkdir -p "$top" "$BATS_TEST_TMPDIR/bin"
  cp "$BATS_TEST_DIRNAME/../setup.sh" "$top/"
  mkdir -p "$top/deploy/proxy" "$top/deploy/postgres"
  cp "$BATS_TEST_DIRNAME/../deploy/proxy/Caddyfile" "$top/deploy/proxy/"
  cp "$BATS_TEST_DIRNAME/../deploy/postgres/init.sh" "$top/deploy/postgres/"
  # Docker answers. A file named like a volume makes that volume exist.
  cat >"$BATS_TEST_TMPDIR/bin/docker" <<EOF
#!/bin/sh
case "\$1 \$2" in
  "volume inspect") [ -e "$BATS_TEST_TMPDIR/volume-\$3" ] ;;
  "compose config") [ ! -e "$BATS_TEST_TMPDIR/refuse" ] ;;
  *) [ ! -e "$BATS_TEST_TMPDIR/down" ] ;;
esac
EOF
  chmod +x "$BATS_TEST_TMPDIR/bin/docker"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
  unset COMPOSE_PROJECT_NAME
}

# Nobody can be asked here.
prepare() { "$top/setup.sh" "$@" </dev/null; }

setting() { sed -n "s/^$1=//p" "$top/.env"; }

# Everything that setup.sh made, with rights and content.
state() { (cd "$top" && find .env secrets data -exec ls -ld {} + && find .env secrets data -type f -exec cksum {} +); }

rights() { find "$top/$1" -prune -perm "$2" | grep -q .; }

key_pair() {
  openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj "/CN=$1" -addext "subjectAltName=DNS:$1" \
    -keyout "$BATS_TEST_TMPDIR/key.pem" -out "$BATS_TEST_TMPDIR/certificate.pem" 2>/dev/null
}

nothing_made() { [ ! -e "$top/.env" ] && [ ! -e "$top/secrets" ] && [ ! -e "$top/data" ]; }

@test "wrong answers are refused before anything is made" {
  local -a wrong
  local line
  while IFS= read -r line; do
    read -r -a wrong <<<"$line"
    echo "${wrong[*]}"
    run prepare "${wrong[@]}"
    [ "$status" -eq 1 ]
    nothing_made
  done <<'EOF'
--host https://gopura.test --certificate automatic
--host gopura.test:443 --certificate automatic
--host gopura.test/x --certificate automatic
--host * --certificate automatic
--host Gopura.test --certificate automatic
--host 192.0.2.1 --certificate automatic
--host -x.test --certificate automatic
--host gopura..test --certificate automatic
--host gopura.test --certificate none
--host gopura.test --certificate behind-proxy --trusted-proxy proxy.test
--host gopura.test --certificate behind-proxy --trusted-proxy 999.1.1.1
--host gopura.test --certificate behind-proxy --trusted-proxy 10.0.0.0/99
--host gopura.test --certificate behind-proxy --trusted-proxy 0.0.0.0/0
--host gopura.test --certificate behind-proxy --trusted-proxy ::/0
--host gopura.test --certificate behind-proxy --trusted-proxy :
--host gopura.test --certificate behind-proxy --trusted-proxy 1::2::3
--host gopura.test --certificate behind-proxy --trusted-proxy 1:2:3
--host gopura.test --certificate automatic --trusted-proxy 192.0.2.1
--host gopura.test --certificate behind-proxy --trusted-proxy local --key-file /missing
--host gopura.test --certificate own --certificate-file /missing --key-file /missing
--host gopura.test --certificate
--hots gopura.test
EOF
}

@test "a missing answer is named if nobody can be asked" {
  run prepare --host gopura.test
  [ "$status" -eq 1 ]
  [[ $output == *"--certificate is missing"* ]]
  nothing_made
}

@test "without Docker nothing is made" {
  touch "$BATS_TEST_TMPDIR/down"
  run prepare --host gopura.test --certificate automatic
  [ "$status" -eq 1 ]
  nothing_made
}

@test "it makes settings and secrets that nobody else can read" {
  run prepare --host gopura.test --certificate automatic
  [ "$status" -eq 0 ]
  [ "$(setting GOPURA_HOST)" = gopura.test ]
  [ "$(setting GOPURA_CERTIFICATE)" = automatic ]
  [ "$(setting GOPURA_TLS_MIN)" = tls1.3 ]
  [ "$(setting GOPURA_HTTP_PORT)" = 80 ]
  [ "$(setting GOPURA_HTTPS_PORT)" = 443 ]
  rights .env 600
  rights secrets 700
  rights data 700

  local name password all="" shown=$output
  for name in database-postgres database-owner database-app database-keycloak keycloak-setup portal-key; do
    password=$(<"$top/secrets/$name")
    [[ $password =~ ^[0-9a-f]{64}$ ]]
    [[ $all != *"$password"* ]]
    all+=" $password"
    # Never on the screen, and never in the file that is not secret.
    [[ $shown != *"$password"* ]]
    run ! grep -q "$password" "$top/.env"
  done
  diff "$top/secrets/keycloak.conf" - <<EOF
db-password=$(<"$top/secrets/database-keycloak")
bootstrap-admin-client-id=gopura-setup
bootstrap-admin-client-secret=$(<"$top/secrets/keycloak-setup")
EOF
}

@test "a new key for an old installation is not made silently" {
  prepare --host gopura.test --certificate automatic
  touch "$BATS_TEST_TMPDIR/volume-gopura_database"
  run prepare
  [ "$status" -eq 0 ]
  [[ $output != *Warning* ]]
  rm "$top/secrets/portal-key"
  run prepare
  [ "$status" -eq 0 ]
  [[ $output == *"The portal is refused"* ]]
  [ -s "$top/secrets/portal-key" ]
}

@test "a second run changes nothing" {
  prepare --host gopura.test --certificate automatic
  echo "GOPURA_EXTRA=mine" >>"$top/.env"
  local before
  before=$(state)
  prepare
  [ "$(state)" = "$before" ]
  prepare --host gopura.test --certificate automatic
  [ "$(state)" = "$before" ]
  run prepare --host other.test
  [ "$status" -eq 1 ]
  [[ $output == *'GOPURA_HOST is already "gopura.test"'* ]]
  [ "$(state)" = "$before" ]
}

@test "a second run adds only what is missing" {
  prepare --host gopura.test --certificate automatic
  local password
  password=$(<"$top/secrets/database-postgres")
  rm "$top/secrets/database-app"
  sed -i.old -e '/^GOPURA_TLS_MIN=/d' -e 's/^GOPURA_HTTP_PORT=.*/GOPURA_HTTP_PORT=8000/' "$top/.env"
  prepare
  [ -s "$top/secrets/database-app" ]
  [ "$(<"$top/secrets/database-postgres")" = "$password" ]
  [ "$(setting GOPURA_TLS_MIN)" = tls1.3 ]
  [ "$(setting GOPURA_HTTP_PORT)" = 8000 ]
}

@test "new passwords are refused while an old database exists" {
  touch "$BATS_TEST_TMPDIR/volume-gopura_database"
  run prepare --host gopura.test --certificate automatic
  [ "$status" -eq 1 ]
  [[ $output == *"database of an earlier installation"* ]]
  nothing_made
  rm "$BATS_TEST_TMPDIR/volume-gopura_database"
  touch "$BATS_TEST_TMPDIR/volume-another_database"
  COMPOSE_PROJECT_NAME=another run prepare --host gopura.test --certificate automatic
  [ "$status" -eq 1 ]
}

@test "own certificate files are copied, also from a relative path" {
  key_pair gopura.test
  cd "$BATS_TEST_TMPDIR"
  run prepare --host gopura.test --certificate own --certificate-file certificate.pem --key-file key.pem
  [ "$status" -eq 0 ]
  [[ $output != *Warning* ]]
  cmp certificate.pem "$top/secrets/certificate/certificate.pem"
  cmp key.pem "$top/secrets/certificate/key.pem"
  rights secrets/certificate/key.pem 600
}

@test "own certificate files that cannot work are refused or named" {
  key_pair other.test
  # Exchanged by mistake.
  run prepare --host gopura.test --certificate own --certificate-file "$BATS_TEST_TMPDIR/key.pem" \
    --key-file "$BATS_TEST_TMPDIR/certificate.pem"
  [ "$status" -eq 1 ]
  nothing_made
  openssl rsa -aes256 -passout pass:x -in "$BATS_TEST_TMPDIR/key.pem" -out "$BATS_TEST_TMPDIR/locked.pem" 2>/dev/null
  run prepare --host gopura.test --certificate own --certificate-file "$BATS_TEST_TMPDIR/certificate.pem" \
    --key-file "$BATS_TEST_TMPDIR/locked.pem"
  [ "$status" -eq 1 ]
  [[ $output == *"protected with a password"* ]]
  nothing_made
  run prepare --host gopura.test --certificate own --certificate-file "$BATS_TEST_TMPDIR/certificate.pem" \
    --key-file "$BATS_TEST_TMPDIR/key.pem"
  [ "$status" -eq 0 ]
  [[ $output == *"Warning: the certificate is not for gopura.test"* ]]
}

@test "behind a proxy on the same server nobody else reaches the port" {
  prepare --host gopura.test --certificate behind-proxy --trusted-proxy local
  [ "$(setting GOPURA_HTTP_PORT)" = 127.0.0.1:8080 ]
  [ "$(setting GOPURA_HTTPS_PORT)" = 127.0.0.1:0 ]
  [ "$(setting GOPURA_TRUSTED_PROXY)" = 198.18.71.1 ]
}

@test "behind a proxy on another server its address is trusted" {
  prepare --host gopura.test --certificate behind-proxy --trusted-proxy 192.0.2.0/24
  [ "$(setting GOPURA_HTTP_PORT)" = 80 ]
  [ "$(setting GOPURA_TRUSTED_PROXY)" = 192.0.2.0/24 ]
}

@test "development and installation use the same images" {
  local repository=$BATS_TEST_DIRNAME/.. image
  for image in "$(sed -n 's/^ *image: \(postgres:\)/\1/p' "$repository/compose.yaml")" "$(sed -n 's/^FROM //p' "$repository/keycloak/Dockerfile")"; do
    [[ $image =~ ^[a-z./]+:[0-9.]+@sha256:[0-9a-f]{64}$ ]]
    grep -qxF "    image: $image" "$BATS_TEST_DIRNAME/dev/compose.yaml"
  done
}

@test "the same options again are accepted for every type" {
  key_pair gopura.test
  local options
  for options in "automatic" "behind-proxy --trusted-proxy local" "behind-proxy --trusted-proxy 2001:db8::/32" \
    "own --certificate-file $BATS_TEST_TMPDIR/certificate.pem --key-file $BATS_TEST_TMPDIR/key.pem"; do
    echo "$options"
    rm -rf "$top/.env" "$top/secrets" "$top/data"
    # shellcheck disable=SC2086 # Several words.
    prepare --host gopura.test --certificate $options
    local before
    before=$(state)
    # shellcheck disable=SC2086
    prepare --host gopura.test --certificate $options
    [ "$(state)" = "$before" ]
  done
}

@test "other certificate files than the present ones are not ignored" {
  key_pair gopura.test
  prepare --host gopura.test --certificate own --certificate-file "$BATS_TEST_TMPDIR/certificate.pem" --key-file "$BATS_TEST_TMPDIR/key.pem"
  key_pair gopura.test
  run prepare --certificate-file "$BATS_TEST_TMPDIR/certificate.pem" --key-file "$BATS_TEST_TMPDIR/key.pem"
  [ "$status" -eq 1 ]
  [[ $output == *"secrets/certificate/certificate.pem"*"docker compose restart proxy"* ]]
}

@test "a key that does not belong to the certificate is refused" {
  key_pair gopura.test
  cp "$BATS_TEST_TMPDIR/key.pem" "$BATS_TEST_TMPDIR/other.pem"
  key_pair gopura.test
  run prepare --host gopura.test --certificate own --certificate-file "$BATS_TEST_TMPDIR/certificate.pem" --key-file "$BATS_TEST_TMPDIR/other.pem"
  [ "$status" -eq 1 ]
  [[ $output == *"do not belong together"* ]]
  nothing_made
  # Also if somebody replaced only one of them later.
  prepare --host gopura.test --certificate own --certificate-file "$BATS_TEST_TMPDIR/certificate.pem" --key-file "$BATS_TEST_TMPDIR/key.pem"
  cp "$BATS_TEST_TMPDIR/other.pem" "$top/secrets/certificate/key.pem"
  run prepare
  [ "$status" -eq 1 ]
}

@test "after a change of the type the missing answer is added" {
  prepare --host gopura.test --certificate automatic
  # Empty or missing, both can happen.
  echo "GOPURA_TRUSTED_PROXY=" >>"$top/.env"
  sed -i.old 's/^GOPURA_CERTIFICATE=.*/GOPURA_CERTIFICATE=behind-proxy/' "$top/.env"
  prepare --trusted-proxy 192.0.2.10
  [ "$(setting GOPURA_TRUSTED_PROXY)" = 192.0.2.10 ]
}

@test "the address of this server is trusted only if nobody else reaches the port" {
  prepare --host gopura.test --certificate automatic
  sed -i.old 's/^GOPURA_CERTIFICATE=.*/GOPURA_CERTIFICATE=behind-proxy/' "$top/.env"
  local before
  before=$(state)
  run prepare --trusted-proxy local
  [ "$status" -eq 1 ]
  [[ $output == *"GOPURA_HTTP_PORT=127.0.0.1:8080"* ]]
  [ "$(state)" = "$before" ]
}

@test "another network does not silently end the trust" {
  prepare --host gopura.test --certificate behind-proxy --trusted-proxy local
  sed -i.old 's|^GOPURA_SUBNET=.*|GOPURA_SUBNET=198.18.99.16/28|' "$top/.env"
  run prepare
  [ "$status" -eq 1 ]
  [[ $output == *"GOPURA_TRUSTED_PROXY=198.18.99.17"* ]]
}

@test "wrong values that are already in .env are refused" {
  local line
  while IFS= read -r line; do
    echo "$line"
    prepare --host gopura.test --certificate behind-proxy --trusted-proxy 192.0.2.10
    echo "$line" >>"$top/.env"
    run prepare
    [ "$status" -eq 1 ]
    [[ $output == *"${line%%=*} in .env"* ]]
    rm "$top/.env"
  done <<'EOF'
GOPURA_HOST=https://gopura.test
GOPURA_CERTIFICATE="own"
GOPURA_TRUSTED_PROXY=192.0.2.10 0.0.0.0/0
GOPURA_SUBNET=198.18.71.0
EOF
  prepare --host gopura.test --certificate behind-proxy --trusted-proxy 192.0.2.10
  echo "GOPURA_TRUSTED_PROXY=192.0.2.10 192.0.2.11" >>"$top/.env"
  prepare
}

@test "for root the proxy runs as an ordinary user that owns its files" {
  # shellcheck disable=SC2016 # For the scripts.
  printf '#!/bin/sh\necho 0\n' >"$BATS_TEST_TMPDIR/bin/id"
  printf '#!/bin/sh\necho "$@" >>"%s/chown"\n' "$BATS_TEST_TMPDIR" >"$BATS_TEST_TMPDIR/bin/chown"
  chmod +x "$BATS_TEST_TMPDIR/bin/id" "$BATS_TEST_TMPDIR/bin/chown"
  prepare --host gopura.test --certificate automatic
  [ "$(setting GOPURA_PROXY_USER)" = 65532:65532 ]
  [ "$(<"$BATS_TEST_TMPDIR/chown")" = "-R 65532:65532 data/proxy secrets/certificate" ]
}

@test "the services can read their files from a checkout that is private" {
  chmod -R go-rwx "$top"
  prepare --host gopura.test --certificate automatic
  rights deploy/proxy/Caddyfile 644
  rights deploy/postgres/init.sh 755
}

@test "a link to the settings stays a link" {
  touch "$BATS_TEST_TMPDIR/settings"
  ln -s "$BATS_TEST_TMPDIR/settings" "$top/.env"
  prepare --host gopura.test --certificate automatic
  [ -L "$top/.env" ]
  grep -q '^GOPURA_HOST=gopura.test$' "$BATS_TEST_TMPDIR/settings"
}

@test "settings that Docker Compose refuses are reported" {
  touch "$BATS_TEST_TMPDIR/refuse"
  run prepare --host gopura.test --certificate automatic
  [ "$status" -eq 1 ]
  [[ $output == *"Docker Compose refuses the settings"* ]]
}

@test "a person is asked again after a wrong answer" {
  # "script" makes a terminal. The one of macOS works differently.
  [[ $(uname) == Linux ]] || skip "only on Linux"
  printf 'https://x\ngopura.test\n\n' | script --quiet --return --command "$top/setup.sh" /dev/null
  [ "$(setting GOPURA_HOST)" = gopura.test ]
  [ "$(setting GOPURA_CERTIFICATE)" = automatic ]
}
