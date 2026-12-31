#!/usr/bin/env bats
# Tests setup.sh without Docker. scripts/install/install.bats runs the installation that it makes.

bats_require_minimum_version 1.5.0

setup() {
  top=$BATS_TEST_TMPDIR/checkout
  mkdir -p "$top" "$BATS_TEST_TMPDIR/bin"
  cp "$BATS_TEST_DIRNAME/../setup.sh" "$top/"
  mkdir -p "$top/deploy/proxy" "$top/deploy/postgres" "$top/locales/en" "$top/locales/hu"
  cp "$BATS_TEST_DIRNAME/../deploy/proxy/Caddyfile" "$top/deploy/proxy/"
  cp "$BATS_TEST_DIRNAME/../deploy/postgres/init.sh" "$top/deploy/postgres/"
  cp "$BATS_TEST_DIRNAME/../deploy/images.sh" "$top/deploy/"
  # Docker answers. A file named like a volume makes that volume exist.
  cat >"$BATS_TEST_TMPDIR/bin/docker" <<EOF
#!/bin/sh
echo "\$*" >>"$BATS_TEST_TMPDIR/calls"
case "\$*" in *" verify "*) cat "$BATS_TEST_TMPDIR/signed" 2>/dev/null || { echo "no signature"; exit 1; } >&2; exit ;; esac
if [ "\$1" = pull ] && [ -e "$BATS_TEST_TMPDIR/no-download" ]; then echo "no route" >&2; exit 1; fi
case "\$1 \$2" in
  "version --format") cat "$BATS_TEST_TMPDIR/version" 2>/dev/null || echo 29.1.0 ;;
  "volume inspect") [ -e "$BATS_TEST_TMPDIR/volume-\$3" ] ;;
  "compose build") [ ! -e "$BATS_TEST_TMPDIR/broken" ] || { echo "no such base image"; exit 1; } ;;
  # Otherwise Docker writes the private key into its own logs.
  "run --rm") if [ -e "$BATS_TEST_TMPDIR/plant" ]; then sh "$BATS_TEST_TMPDIR/plant"; fi; case "\$*" in *"--log-driver none"*) ;; *) exit 1 ;; esac; echo AGE-SECRET-KEY-PQ-1TEST; echo age1pq1test ;;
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
  for name in database-postgres database-owner database-app database-keycloak keycloak-setup portal-key \
    administrator-password; do
    password=$(<"$top/secrets/$name")
    [[ $password =~ ^[0-9a-f]{64}$ || ($name == administrator* && $password =~ ^([0-9a-f]{6}-){3}[0-9a-f]{6}$) ]]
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
  [[ $output != *"Warning: secrets/portal-key"* && $output != *"Warning: the certificate"* ]]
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
  [[ $output != *"Warning: secrets/portal-key"* && $output != *"Warning: the certificate"* ]]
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

@test "a trusted network with the address of this server is refused, because visitors can have it too" {
  local network
  for network in 198.18.71.0/28 198.18.0.0/15 "128.0.0.0/1" 198.18.71.1/32; do
    echo "$network"
    run prepare --host gopura.test --certificate behind-proxy --trusted-proxy "$network"
    [[ $status == 1 && $output == *"contains 198.18.71.1"* ]]
    nothing_made
  done
  for network in 198.18.71.16/28 198.18.71.2 2001:db8::/32; do
    echo "$network"
    prepare --host gopura.test --certificate behind-proxy --trusted-proxy "$network"
    rm "$top/.env"
  done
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

@test "a person is asked for the mail server and its password" {
  [[ $(uname) == Linux ]] || skip "only on Linux"
  # Slowly, because the password is read after the terminal has forgotten what was typed before.
  { printf 'gopura.test\n\nhu\nEurope/Vienna\njane\nJane\nDoe\njane@gopura.test\nmail.test\n\n\nme\nme@gopura.test\n' && sleep 2 && printf ' secret \n\n'; } |
    script --quiet --return --command "$top/setup.sh" "$BATS_TEST_TMPDIR/screen"
  [ "$(setting GOPURA_MAIL_PORT)" = 587 ]
  [ "$(setting GOPURA_MAIL_USER)" = me ]
  printf ' secret ' | cmp - "$top/secrets/mail-password"
  run ! grep -q ' secret ' "$BATS_TEST_TMPDIR/screen"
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
  printf 'https://x\ngopura.test\n\n\nNowhere/Else\nEurope/Vienna\nJane\njane\nJane\nDoe\njane\njane@gopura.test\n\n\n' | script --quiet --return --command "$top/setup.sh" /dev/null
  [ "$(setting GOPURA_HOST)" = gopura.test ]
  [ "$(setting GOPURA_CERTIFICATE)" = automatic ]
  [ "$(setting GOPURA_LANGUAGE)" = en ]
  [ "$(setting GOPURA_TIME_ZONE)" = Europe/Vienna ]
  [ "$(setting GOPURA_ADMINISTRATOR_USERNAME)" = jane ]
  [ "$(setting GOPURA_ADMINISTRATOR_EMAIL)" = jane@gopura.test ]
}

# The line that Docker Compose reads must arrive unchanged in the portal.
with_mail() {
  prepare --host gopura.test --certificate automatic --mail-host mail.test --mail-from gopura@gopura.test "$@"
}

@test "without a mail server it says what does not work" {
  run prepare --host gopura.test --certificate automatic
  [ "$status" -eq 0 ]
  [[ $output == *"Warning: there is no mail server"* ]]
  run ! grep -q GOPURA_MAIL "$top/.env"
  # Docker needs the file anyway, and the sign-in engine has a user of its own.
  rights secrets/mail-password 644
  [ -e "$top/secrets/mail-password" ] && [ ! -s "$top/secrets/mail-password" ]
}

@test "wrong answers about the mail server are refused before anything is made" {
  local -a wrong
  local expected line
  echo secret >"$BATS_TEST_TMPDIR/password"
  printf 'two\nlines\n' >"$BATS_TEST_TMPDIR/lines"
  : >"$BATS_TEST_TMPDIR/empty"
  cd "$BATS_TEST_TMPDIR"
  while IFS='|' read -r expected line; do
    read -r -a wrong <<<"$line"
    echo "${wrong[*]}"
    run prepare --host gopura.test --certificate automatic "${wrong[@]}"
    [ "$status" -eq 1 ]
    [[ $output == *"$expected"* ]]
    nothing_made
  done <<'EOF'
is not a host name|--mail-host smtp://mail.test --mail-from a@gopura.test
is not a host name|--mail-host mail.test:25 --mail-from a@gopura.test
is not a host name|--mail-host mail..test --mail-from a@gopura.test
is not a host name|--mail-host mail.-x.test --mail-from a@gopura.test
is not an address|--mail-host mail.test --mail-from a..b@gopura.test
is not an address|--mail-host mail.test --mail-from .a@gopura.test
is not an address|--mail-host mail.test --mail-from a@gopura..test
--mail-from is missing|--mail-host mail.test
is not an address|--mail-host mail.test --mail-from gopura
is not a port|--mail-host mail.test --mail-from a@gopura.test --mail-port 0
is not a port|--mail-host mail.test --mail-from a@gopura.test --mail-port 65536
is none of|--mail-host mail.test --mail-from a@gopura.test --mail-encryption ssl
--mail-password-file is missing|--mail-host mail.test --mail-from a@gopura.test --mail-user me
The user name contains|--mail-host mail.test --mail-from a@gopura.test --mail-user a$b --mail-password-file password
cannot be read|--mail-host mail.test --mail-from a@gopura.test --mail-user me --mail-password-file missing
is empty|--mail-host mail.test --mail-from a@gopura.test --mail-user me --mail-password-file empty
more than one line|--mail-host mail.test --mail-from a@gopura.test --mail-user me --mail-password-file lines
Without encryption|--mail-host mail.test --mail-from a@gopura.test --mail-user me --mail-password-file password --mail-encryption none
needs --mail-user|--mail-host mail.test --mail-from a@gopura.test --mail-password-file password
need --mail-host|--mail-from a@gopura.test
need --mail-host|--mail-host none --mail-from a@gopura.test
EOF
}

@test "the mail server can be added later, and its password is only in its file" {
  prepare --host gopura.test --certificate automatic
  local inode
  inode=$(ls -i "$top/secrets/mail-password")
  echo ' pass#word ' >"$BATS_TEST_TMPDIR/password"
  run with_mail --mail-user me@gopura.test --mail-password-file "$BATS_TEST_TMPDIR/password"
  [ "$status" -eq 0 ]
  [[ $output != *"no mail server"* && $output != *'pass#word'* ]]
  [ "$(setting GOPURA_MAIL_HOST)" = mail.test ]
  [ "$(setting GOPURA_MAIL_ENCRYPTION)" = starttls ]
  [ "$(setting GOPURA_MAIL_PORT)" = 587 ]
  [ "$(setting GOPURA_MAIL_USER)" = me@gopura.test ]
  [ "$(setting GOPURA_MAIL_FROM)" = gopura@gopura.test ]
  run ! grep -qF 'pass#word' "$top/.env"
  # Without the end of the line, and in the same file, because a running service has it open.
  printf ' pass#word ' | cmp - "$top/secrets/mail-password"
  [ "$(ls -i "$top/secrets/mail-password")" = "$inode" ]

  local before
  before=$(state)
  prepare
  with_mail --mail-user me@gopura.test --mail-password-file "$BATS_TEST_TMPDIR/password"
  [ "$(state)" = "$before" ]
  echo other >"$BATS_TEST_TMPDIR/password"
  run prepare --mail-password-file "$BATS_TEST_TMPDIR/password"
  [ "$status" -eq 1 ]
  [ "$(state)" = "$before" ]
  # As the message says, and also with an editor that leaves the end of the line. The new one can come from a pipe.
  echo >"$top/secrets/mail-password"
  prepare --mail-password-file <(printf 'other\r\n')
  [ "$(<"$top/secrets/mail-password")" = other ]
}

@test "the end of the line that an editor adds to the password is removed" {
  echo secret >"$BATS_TEST_TMPDIR/password"
  with_mail --mail-user me --mail-password-file "$BATS_TEST_TMPDIR/password"
  echo changed >"$top/secrets/mail-password"
  prepare
  printf changed | cmp - "$top/secrets/mail-password"
}

@test "settings that would keep the portal from starting are refused" {
  local line
  with_mail
  cp "$top/.env" "$BATS_TEST_TMPDIR/good"
  while IFS= read -r line; do
    echo "$line"
    sed "$line" "$BATS_TEST_TMPDIR/good" >"$top/.env"
    run prepare
    [ "$status" -eq 1 ]
    [[ $output == *"Delete "* ]]
  done <<'EOF'
/^GOPURA_MAIL_HOST=/d
s/^GOPURA_MAIL_HOST=.*/GOPURA_MAIL_HOST=none/
s/^GOPURA_MAIL_HOST=.*/GOPURA_MAIL_HOST=/
s/^GOPURA_MAIL_PORT=.*/GOPURA_MAIL_USER=/
s/^GOPURA_MAIL_PORT=.*/GOPURA_MAIL_USER=none/
EOF
  # Without all of them there is no mail server any more.
  sed '/^GOPURA_MAIL_/d' "$BATS_TEST_TMPDIR/good" >"$top/.env"
  prepare
}

@test "a mail server without a password is not asked about again" {
  local encryption port
  while read -r encryption port; do
    rm -rf "$top/.env" "$top/secrets" "$top/data"
    with_mail --mail-encryption "$encryption"
    [ "$(setting GOPURA_MAIL_PORT)" = "$port" ]
    run ! grep -q GOPURA_MAIL_USER "$top/.env"
    local before
    before=$(state)
    prepare
    [ "$(state)" = "$before" ]
  done <<'EOF'
starttls 587
tls 465
none 25
EOF
}

@test "a password is never sent without encryption, also after a change by hand" {
  echo secret >"$BATS_TEST_TMPDIR/password"
  with_mail --mail-user me --mail-password-file "$BATS_TEST_TMPDIR/password"
  sed -i.old 's/^GOPURA_MAIL_ENCRYPTION=.*/GOPURA_MAIL_ENCRYPTION=none/' "$top/.env"
  run prepare
  [ "$status" -eq 1 ]
  [[ $output == *"Without encryption"* ]]
}

# shellcheck disable=SC2120 # "run" passes more options.
with_administrator() {
  prepare --host gopura.test --certificate automatic --administrator-username jane.doe --administrator-given-name "Anna Mária" \
    --administrator-family-name "O'Neil-Szabó" --administrator-email jane@gopura.test "$@"
}

@test "without an administrator it says so, and one can be added later" {
  run prepare --host gopura.test --certificate automatic
  [ "$status" -eq 0 ]
  [[ $output == *"names no first administrator"* && $output != *"Start password"* ]]
  run ! grep -q GOPURA_ADMINISTRATOR "$top/.env"
  # Docker needs the file anyway, and the portal has a user of its own.
  rights secrets/administrator-password 644
  run with_administrator --language hu
  [ "$status" -eq 1 ]
  [[ $output == *'GOPURA_LANGUAGE is already "en"'* ]]
  run with_administrator
  [ "$status" -eq 0 ]
  [[ $output != *"names no first administrator"* && $output == *"jane.doe"* ]]
  [ "$(setting GOPURA_ADMINISTRATOR_USERNAME)" = jane.doe ]
  [ "$(setting GOPURA_ADMINISTRATOR_GIVEN_NAME)" = "Anna Mária" ]
  [ "$(setting GOPURA_ADMINISTRATOR_FAMILY_NAME)" = "O'Neil-Szabó" ]
  [ "$(setting GOPURA_ADMINISTRATOR_EMAIL)" = jane@gopura.test ]
  local before
  before=$(state)
  run prepare
  [ "$status" -eq 0 ]
  [[ $output != *"Start password"* && $output != *"names no first administrator"* ]]
  [ "$(state)" = "$before" ]
}

@test "the time zone comes from the answer, otherwise from the server" {
  run prepare --host gopura.test --certificate automatic --time-zone Europe/Budapest
  [ "$status" -eq 0 ]
  [ "$(setting GOPURA_TIME_ZONE)" = Europe/Budapest ]
  rm "$top/.env"
  printf '#!/bin/sh\necho /usr/share/zoneinfo/America/New_York\n' >"$BATS_TEST_TMPDIR/bin/readlink"
  chmod +x "$BATS_TEST_TMPDIR/bin/readlink"
  run prepare --host gopura.test --certificate automatic
  [ "$(setting GOPURA_TIME_ZONE)" = America/New_York ]
  rm "$top/.env"
  printf '#!/bin/sh\nexit 1\n' >"$BATS_TEST_TMPDIR/bin/readlink"
  run prepare --host gopura.test --certificate automatic
  [ "$(setting GOPURA_TIME_ZONE)" = UTC ]
}

@test "the start password is shown to a person, not to a log" {
  [[ $(uname) == Linux ]] || skip "only on Linux"
  run with_administrator
  [ "$status" -eq 0 ]
  [[ $output == *"in secrets/administrator-password"* && $output != *"$(<"$top/secrets/administrator-password")"* ]]
  rm -rf "$top/.env" "$top/secrets" "$top/data"
  printf 'gopura.test\n\n\n\njane\nJane\nDoe\njane@gopura.test\n\n\n' |
    script --quiet --return --command "$top/setup.sh" "$BATS_TEST_TMPDIR/screen" >/dev/null
  grep -qF "$(<"$top/secrets/administrator-password")" "$BATS_TEST_TMPDIR/screen"
}

@test "the private key for backups is shown once, and only the public one stays" {
  [[ $(uname) == Linux ]] || skip "only on Linux"
  prepare --host gopura.test --certificate automatic
  # Nobody has confirmed it, so the next run makes another one.
  run script --quiet --return --command "$top/setup.sh --mail-host none --administrator-username jane \
    --administrator-given-name Jane --administrator-family-name Doe --administrator-email jane@gopura.test" \
    "$BATS_TEST_TMPDIR/screen" <<<$'\x04'
  [ "$status" -ne 0 ]
  [ ! -e "$top/secrets/backup-public-key" ]
  printf 'none\n\n' | script --quiet --return --command "$top/setup.sh" "$BATS_TEST_TMPDIR/screen" >/dev/null
  grep -q AGE-SECRET-KEY-PQ-1TEST "$BATS_TEST_TMPDIR/screen"
  [ "$(<"$top/secrets/backup-public-key")" = age1pq1test ]
  run ! grep -rq AGE-SECRET-KEY "$top/.env" "$top/secrets"
  printf 'none\n' | script --quiet --return --command "$top/setup.sh" "$BATS_TEST_TMPDIR/screen" >/dev/null
  run ! grep -q AGE-SECRET-KEY "$BATS_TEST_TMPDIR/screen"
}

@test "without a person the private key for backups goes into the file that was asked for" {
  local key=$BATS_TEST_TMPDIR/backup-key
  run prepare --host gopura.test --certificate automatic
  [[ $status == 0 && $output == *"no key for backups"* && $output != *AGE-SECRET-KEY* ]]
  touch "$key"
  run prepare --backup-key-file "$key"
  [[ $status == 1 && $output == *"exists already"* ]]
  run prepare --backup-key-file "$BATS_TEST_TMPDIR/nowhere/key"
  [[ $status == 1 && $output == *"cannot be written"* ]]
  key=$BATS_TEST_TMPDIR/new-key
  run prepare --backup-key-file "$key"
  [[ $status == 0 && $output != *AGE-SECRET-KEY* && $output != *"no key for backups"* ]]
  [ "$(<"$key")" = AGE-SECRET-KEY-PQ-1TEST ]
  find "$key" -perm 600 | grep -q .
  # The same command again changes nothing, and says so.
  run prepare --backup-key-file "$key"
  [[ $status == 0 && $output == *"There is a key for backups already"* ]]
  [ "$(<"$top/secrets/backup-public-key")" = age1pq1test ]
}

@test "the private key for backups never goes into a file of somebody else" {
  local key=$BATS_TEST_TMPDIR/shared-key plant
  # While the key is being made, somebody makes the file, or a link to one of theirs.
  for plant in "touch $key; chmod 666 $key" "ln -s $key.theirs $key"; do
    echo "$plant" >"$BATS_TEST_TMPDIR/plant"
    run prepare --host gopura.test --certificate automatic --backup-key-file "$key"
    echo "$output"
    [[ $status == 1 && $output == *"somebody else"* && $output != *AGE-SECRET-KEY* ]]
    [[ ! -s $key && ! -e $key.theirs && ! -s $top/secrets/backup-public-key ]]
    rm "$key"
  done
}

@test "if the key for backups cannot be made, everything else is ready" {
  touch "$BATS_TEST_TMPDIR/broken"
  run prepare --host gopura.test --certificate automatic --backup-key-file "$BATS_TEST_TMPDIR/key"
  [[ $status == 0 && $output == *"no such base image"* && $output == *"no key for backups"* && $output == *"Ready. Next"* ]]
  [ ! -e "$BATS_TEST_TMPDIR/key" ]
}

@test "wrong answers about the language and the administrator are refused before anything is made" {
  local option value
  while IFS='|' read -r option value; do
    echo "$option $value"
    # The last one counts.
    run with_administrator "$option" "$value"
    [ "$status" -eq 1 ]
    [[ $output == *"$option"* ]]
    nothing_made
  done <<'EOF'
--language|de
--language|en, hu
--language|../en
--time-zone|Europe/Nowhere
--time-zone|Local
--time-zone|Europe
--time-zone|leapseconds
--time-zone|/etc/passwd
--time-zone|../zoneinfo/UTC
--administrator-username|Jane
--administrator-username|ja
--administrator-username|jane@gopura.test
--administrator-username|jane doe
--administrator-given-name|Ja$ne
--administrator-given-name|Jane # x
--administrator-given-name|'Jane'
--administrator-given-name|"Jane"
--administrator-family-name|Do\e
--administrator-family-name|[Doe
--administrator-family-name|Doe]
--administrator-family-name|<Doe>
--administrator-email|jane
--administrator-email|aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa@gopura.test
--administrator-family-name|Doe§
EOF
  run prepare --host gopura.test --certificate automatic --administrator-username jane
  [ "$status" -eq 1 ]
  [[ $output == *"--administrator-given-name is missing"* ]]
  nothing_made
}

@test "half an administrator in .env is refused, because the portal would not start" {
  # shellcheck disable=SC2119
  with_administrator
  sed -i.old '/^GOPURA_ADMINISTRATOR_USERNAME=/d' "$top/.env"
  run prepare
  [ "$status" -eq 1 ]
  [[ $output == *"--administrator-username is missing"* ]]
}

@test "the answers count the same in every language of the server" {
  local language tried=0
  for language in C $(locale -a | grep -i 'utf.*8$'); do
    echo "$language"
    LC_ALL=$language run with_administrator --administrator-username jané
    [ "$status" -eq 1 ]
    LC_ALL=$language run with_administrator --administrator-email jané@gopura.test
    [ "$status" -eq 1 ]
    LC_ALL=$language run with_administrator --host gopurá.test
    [ "$status" -eq 1 ]
    nothing_made
    LC_ALL=$language run with_administrator --administrator-given-name François --administrator-family-name Őrsi-Łuç
    [ "$status" -eq 0 ]
    [ "$(setting GOPURA_ADMINISTRATOR_GIVEN_NAME)" = François ]
    rm -rf "$top/.env" "$top/secrets" "$top/data"
    # Many of them behave the same.
    if ((++tried == 6)); then break; fi
  done
}

# Makes the checkout one of Git, with the tags $@.
tagged() {
  git -C "$top" init --quiet
  git -C "$top" -c user.name=x -c user.email=x@gopura.test -c commit.gpgsign=false commit --quiet --allow-empty --message x
  local tag
  for tag in "$@"; do git -C "$top" -c tag.gpgsign=false tag "$tag"; done
}

digest() { printf "sha256:%064d" "$1"; }

signature() { printf '[{"critical":{"image":{"docker-manifest-digest":"%s"}}}]\n' "$(digest "$1")"; }

@test "a release without a good signature makes nothing" {
  tagged v1.2.3
  run prepare --host gopura.test --certificate automatic
  echo "$output"
  [[ $status == 1 && $output == *"no signature"* && $output == *"could not be checked"* ]]
  nothing_made
  # An answer with two contents, or with none.
  for answer in "$(signature 1 && signature 2)" '[]'; do
    echo "$answer" >"$BATS_TEST_TMPDIR/signed"
    run prepare --host gopura.test --certificate automatic
    [[ $status == 1 && $output == *"not clear"* ]]
    nothing_made
  done
}

@test "a release uses exactly the images that are signed for it" {
  tagged v1.2.3 v1.2.3-rc.1 other
  { signature 7 && signature 7; } >"$BATS_TEST_TMPDIR/signed"
  prepare --host gopura.test --certificate automatic --backup-key-file "$BATS_TEST_TMPDIR/backup-key"
  [ "$(setting GOPURA_IMAGE)" = "ghcr.io/aafeher/gopura:1.2.3@$(digest 7)" ]
  [ "$(setting GOPURA_KEYCLOAK_IMAGE)" = "ghcr.io/aafeher/gopura-keycloak:1.2.3@$(digest 7)" ]
  [ "$(setting GOPURA_PULL)" = missing ]
  grep -qF -- "--certificate-identity https://github.com/aafeher/gopura/.github/workflows/release.yml@refs/tags/v1.2.3 " "$BATS_TEST_TMPDIR/calls"
  for name in gopura gopura-keycloak; do
    grep -qxF "pull --quiet ghcr.io/aafeher/$name:1.2.3@$(digest 7)" "$BATS_TEST_TMPDIR/calls"
  done
  # The key for backups comes from the same image.
  grep "new-backup-key" "$BATS_TEST_TMPDIR/calls" | grep -qF "gopura:1.2.3@$(digest 7) "
  run ! grep -q "compose build" "$BATS_TEST_TMPDIR/calls"

  # It stays with them, also when another release is checked out.
  git -C "$top" tag --delete v1.2.3
  git -C "$top" -c tag.gpgsign=false tag v1.3.0
  rm "$BATS_TEST_TMPDIR/signed"
  before=$(state)
  prepare
  [ "$(state)" = "$before" ]
}

@test "a checkout that is not a release builds its images" {
  tagged v1.2.3-rc.1 v1 1.2.3 other
  prepare --host gopura.test --certificate automatic --backup-key-file "$BATS_TEST_TMPDIR/backup-key"
  run ! grep -q "GOPURA_IMAGE\|GOPURA_PULL" "$top/.env"
  grep -q "compose build gopura" "$BATS_TEST_TMPDIR/calls"
  run ! grep -q " verify " "$BATS_TEST_TMPDIR/calls"
}

@test "an installation that was built here changes to a release only as a whole" {
  prepare --host gopura.test --certificate automatic --backup-key-file "$BATS_TEST_TMPDIR/backup-key"
  tagged v1.2.3
  signature 7 >"$BATS_TEST_TMPDIR/signed"
  touch "$BATS_TEST_TMPDIR/no-download"
  before=$(state)
  run prepare
  [[ $status == 1 && $output == *"no route"* ]]
  [ "$(state)" = "$before" ]

  rm "$BATS_TEST_TMPDIR/no-download"
  : >"$BATS_TEST_TMPDIR/calls"
  run prepare
  [[ $status == 0 && $output == *"replaces the images that were built here"* ]]
  [ "$(setting GOPURA_IMAGE)" = "ghcr.io/aafeher/gopura:1.2.3@$(digest 7)" ]
  # A backup before the next start needs it.
  grep -qxF "pull --quiet $(setting GOPURA_IMAGE)" "$BATS_TEST_TMPDIR/calls"

  # Half of it would be a mixture.
  sed -i.old /GOPURA_KEYCLOAK_IMAGE/d "$top/.env" && rm "$top/.env.old"
  run prepare
  [[ $status == 1 && $output == *"belong together"* ]]
}

@test "a Docker that is too old is refused" {
  for version in 27.5.1 20.10.5+dfsg1; do
    echo "$version" >"$BATS_TEST_TMPDIR/version"
    run prepare --host gopura.test --certificate automatic
    [[ $status == 1 && $output == *"$version is too old"* ]]
    nothing_made
  done
  echo 28.0.0 >"$BATS_TEST_TMPDIR/version"
  prepare --host gopura.test --certificate automatic
}
