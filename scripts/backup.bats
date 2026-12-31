#!/usr/bin/env bats
# Tests backup.sh and restore.sh without Docker. scripts/install/install.bats makes a real backup and restores it.

bats_require_minimum_version 1.5.0

setup() {
  old=$BATS_TEST_TMPDIR/old new=$BATS_TEST_TMPDIR/new key=$BATS_TEST_TMPDIR/key calls=$BATS_TEST_TMPDIR/calls
  mkdir -p "$BATS_TEST_TMPDIR/bin" "$old" "$new"
  local top
  for top in "$old" "$new"; do
    mkdir -p "$top/migrations" "$top/keycloak" "$top/deploy"
    cp "$BATS_TEST_DIRNAME/../deploy/images.sh" "$top/deploy/"
    cp "$BATS_TEST_DIRNAME/../backup.sh" "$BATS_TEST_DIRNAME/../restore.sh" "$top/"
    touch "$top/migrations/00001_first.sql" "$top/migrations/00010_last.sql" "$top/migrations/migrations.go" "$calls"
    echo "FROM quay.io/keycloak/keycloak:26.8.4@sha256:0" >"$top/keycloak/Dockerfile"
    printf '#!/bin/sh\n[ ! -e "%s/unfit" ] || { echo "does not fit"; exit 1; }\n' "$BATS_TEST_TMPDIR" >"$top/setup.sh"
    chmod +x "$top/setup.sh"
  done
  mkdir -p "$old/secrets/certificate"
  printf 'GOPURA_HOST=gopura.test\nGOPURA_PROXY_USER=4711:4711\n' >"$old/.env"
  echo public >"$old/secrets/backup-public-key"
  echo password >"$old/secrets/database-app"
  chmod 644 "$old/secrets/database-app"
  echo "services: {}" >"$old/compose.override.yaml"
  echo "the private key" >"$key"
  # Docker writes down what it is asked for. "fail" holds a part of the command that fails. The archive is not encrypted
  # here, but it begins with the key. The file "volume" holds the name of the volume that exists.
  cat >"$BATS_TEST_TMPDIR/bin/docker" <<EOF
#!/usr/bin/env bash
here="$BATS_TEST_TMPDIR"
echo "\$*" >>"\$here/calls"
if [[ -s \$here/fail && "\$*" == *"\$(cat "\$here/fail")"* ]]; then echo "docker says no" >&2; exit 1; fi
case "\$*" in
  *" verify "*)
    [[ -s \$here/signed ]] || { echo "no signature" >&2; exit 1; }
    echo "\"docker-manifest-digest\":\"\$(cat "\$here/signed")\"" ;;
  *" ps --quiet --status running postgres") [[ -e \$here/stopped ]] || echo id ;;
  *" pg_dump "*) echo "content of \${*: -1}" ;;
  *" pg_restore "*) cat >>"\$here/restored" ;;
  *" psql "*) cat "\$here/tables" ;;
  "compose config") printf 'services:\n  database:\n    name: wrong\nvolumes:\n  database:\n    name: %s\nx-more: {}\n' "\$(cat "\$here/name")" ;;
  *" encrypt-backup public") echo "the private key"; cat ;;
  *" decrypt-backup")
    IFS= read -r given; IFS= read -r wanted
    [[ \$given == "\$wanted" ]] || { echo "this key does not open the archive" >&2; exit 1; }
    cat ;;
  "volume inspect "*) grep -qxF "\$3" "\$here/volume" ;;
  *" run --rm databases") cp "\$here/name" "\$here/volume" ;;
  *" check-log") echo "The log is intact" ;;
esac
EOF
  echo gopura_database >"$BATS_TEST_TMPDIR/name"
  echo 0 >"$BATS_TEST_TMPDIR/tables"
  : >"$BATS_TEST_TMPDIR/volume"
  : >"$BATS_TEST_TMPDIR/restored"
  : >"$BATS_TEST_TMPDIR/fail"
  chmod +x "$BATS_TEST_TMPDIR/bin/docker"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
  unset COMPOSE_PROJECT_NAME
}

backup() { "$old/backup.sh" </dev/null && archive=$(echo "$old"/backups/gopura-*.tar.age); }
restore() { "$new/restore.sh" "$archive" --key-file "$key" </dev/null; }
# Everything in a folder, with its content.
state() { (cd "$1" && find . -type f -exec cksum {} + | sort); }
settings() { (cd "$new" && find .env secrets -type f -exec cksum {} + | sort); }
nothing_restored() {
  [ ! -e "$new/.env" ] && [ ! -e "$new/secrets" ] && [ ! -e "$new/compose.override.yaml" ] &&
    [ ! -e "$new/backups/.restore" ] && [ ! -s "$BATS_TEST_TMPDIR/restored" ]
}

@test "without an installation, a key or a database there is no backup" {
  run "$new/backup.sh"
  [[ $status == 1 && $output == *"no installation here"* ]]
  run "$old/backup.sh" now
  [[ $status == 1 && $output == *"Unknown option"* ]]
  touch "$BATS_TEST_TMPDIR/stopped"
  run "$old/backup.sh"
  [[ $status == 1 && $output == *"does not run"* ]]
  : >"$old/secrets/backup-public-key"
  run "$old/backup.sh"
  [[ $status == 1 && $output == *"no key for backups"* ]]
  [ ! -e "$old/backups" ]
}

@test "a backup that fails leaves no file that looks like one" {
  local step
  for step in "exclude-table-data=public.session gopura" "offline_client_session keycloak" encrypt-backup; do
    echo "$step" >"$BATS_TEST_TMPDIR/fail"
    run "$old/backup.sh"
    echo "$output"
    [[ $status == 1 && $output == *"docker says no"* && $output == *"no new backup"* ]]
    [ -z "$(ls -A "$old/backups")" ]
    [ ! -e "$old/data/status/backup" ]
  done
}

@test "a backup is one file that only the owner reads" {
  mkdir -p "$old/backups/.part.old" "$old/backups/.part.new"
  touch -t 202001010000 "$old/backups/.part.old"
  backup
  [ -f "$archive" ]
  find "$archive" -perm 600 | grep -q .
  # Docker would write what comes out of a container into its own logs.
  grep encrypt-backup "$calls" | grep -q -- "--log-driver none"
  # The portal reads when that was, as another user.
  find "$old/data/status/backup" -perm 644 | grep -q .
  [[ $(<"$old/data/status/backup") =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$ ]]
  # What a killed run has left goes with a later one, but not that of one that still runs.
  [ ! -e "$old/backups/.part.old" ]
  [ -e "$old/backups/.part.new" ]
}

@test "a restore never replaces an installation" {
  backup
  local before name
  before=$(state "$old")
  run "$old/restore.sh" "$archive" --key-file "$key"
  [[ $status == 1 && $output == *"installation here already"* ]]
  [ "$(state "$old")" = "$before" ]
  echo gopura_database >"$BATS_TEST_TMPDIR/volume"
  run restore
  [[ $status == 1 && $output == *"database of an installation"* ]]
  [ -s "$BATS_TEST_TMPDIR/volume" ]
  nothing_restored
  for name in compose.override.yaml secrets; do
    mkdir "$new/$name"
    run restore
    [[ $status == 1 && $output == *"$name exists"* ]]
  done
}

@test "what cannot be restored leaves nothing behind" {
  backup
  run "$new/restore.sh"
  [[ $status == 1 && $output == *"Which backup?"* ]]
  run "$new/restore.sh" "$BATS_TEST_TMPDIR/nothing"
  [[ $status == 1 && $output == *"cannot be read"* ]]
  run "$new/restore.sh" "$archive" </dev/null
  [[ $status == 1 && $output == *"nobody can be asked"* ]]
  nothing_restored

  echo "another key" >"$key"
  run restore
  [[ $status == 1 && $output == *"does not open"* && $output != *"another key"* ]]
  nothing_restored
  echo "the private key" >"$key"

  head -c 1500 "$archive" >"$BATS_TEST_TMPDIR/cut"
  run "$new/restore.sh" "$BATS_TEST_TMPDIR/cut" --key-file "$key"
  [ "$status" -eq 1 ]
  nothing_restored

  echo build >"$BATS_TEST_TMPDIR/fail"
  run restore
  [[ $status == 1 && $output == *"docker says no"* && $output == *"could not be built"* ]]
  nothing_restored
}

@test "an older release does not restore the backup of a newer one" {
  touch "$old/migrations/00011_later.sql"
  backup
  run restore
  [[ $status == 1 && $output == *"newer release"* ]]
  nothing_restored
  touch "$new/migrations/00011_later.sql"
  sed -i.bak s/26.8.4/26.8.3/ "$new/keycloak/Dockerfile"
  run restore
  [[ $status == 1 && $output == *"newer release"* ]]
  nothing_restored
  sed -i.bak s/26.8.3/26.10.0/ "$new/keycloak/Dockerfile"
  touch "$new/migrations/00012_last.sql"
  restore
}

@test "a restore brings back settings, secrets and both databases" {
  backup
  run restore
  echo "$output"
  [[ $status == 0 && $output == *"The log is intact"* && $output == *"Everybody has to sign in again"* && $output == *https://gopura.test* ]]
  [[ $output != *"the private key"* ]]
  [ "$(cat "$BATS_TEST_TMPDIR/restored")" = $'content of gopura\ncontent of keycloak' ]
  [ "$(<"$new/secrets/database-app")" = password ]
  # The services read them as users of their own.
  find "$new/secrets/database-app" -perm 644 | grep -q .
  cmp "$old/compose.override.yaml" "$new/compose.override.yaml"
  # setup.sh finds out who the proxy is here.
  grep -q '^GOPURA_HOST=gopura.test$' "$new/.env"
  run ! grep -q GOPURA_PROXY_USER= "$new/.env"
  [ ! -e "$new/backups/.restore" ]
  run ! grep -qF "the private key" "$calls"
  # Docker would write the open archive into its own logs, and root would give the files to a foreign user.
  grep decrypt-backup "$calls" | grep -q -- "--log-driver none"
  grep -q -- "--no-same-owner" "$new/restore.sh"
  # From now on it is an installation.
  run restore
  [[ $status == 1 && $output == *"installation here already"* ]]
}

@test "a backup contains what a link points to" {
  mkdir "$old/real"
  mv "$old/.env" "$old/real/env"
  mv "$old/secrets/database-app" "$old/real/password"
  ln -s real/env "$old/.env"
  ln -s ../real/password "$old/secrets/database-app"
  backup
  restore
  grep -q '^GOPURA_HOST=gopura.test$' "$new/.env"
  [ "$(<"$new/secrets/database-app")" = password ]
}

@test "a restore goes on where it was, and keeps what was corrected" {
  backup
  touch "$BATS_TEST_TMPDIR/unfit"
  run restore
  [[ $status == 1 && $output == *"does not fit"* && $output == *"goes on where it was"* && $output == *unencrypted* ]]
  echo "GOPURA_HTTPS_PORT=8443" >>"$new/.env"
  echo corrected >"$new/secrets/database-app"
  rm "$BATS_TEST_TMPDIR/unfit"
  echo "dbname keycloak --exit-on-error" >"$BATS_TEST_TMPDIR/fail"
  run restore
  [[ $status == 1 && $output == *"Going on"* && $output == *"keycloak could not be restored"* ]]
  echo "up --detach" >"$BATS_TEST_TMPDIR/fail"
  run restore
  [[ $status == 1 && $output == *"not every service has started"* ]]
  : >"$BATS_TEST_TMPDIR/fail"
  run restore
  [[ $status == 0 && $output == *"The log is intact"* ]]
  # Each database exactly once.
  [ "$(cat "$BATS_TEST_TMPDIR/restored")" = $'content of gopura\ncontent of keycloak' ]
  grep -q '^GOPURA_HTTPS_PORT=8443$' "$new/.env"
  [ "$(<"$new/secrets/database-app")" = corrected ]
  [ ! -e "$new/backups/.restore" ]
}

@test "a restore can be interrupted by a signal" {
  backup
  # The step waits, as a real one would.
  cat >"$new/setup.sh" <<EOF
#!/bin/sh
touch "$BATS_TEST_TMPDIR/waits"
sleep 2
EOF
  "$new/restore.sh" "$archive" --key-file "$key" </dev/null >"$BATS_TEST_TMPDIR/output" 2>&1 3>&- &
  local pid=$!
  until [ -e "$BATS_TEST_TMPDIR/waits" ]; do sleep 0.1; done
  kill -TERM "$pid"
  local status=0
  wait "$pid" || status=$?
  [ "$status" -eq 1 ]
  grep -q "goes on where it was" "$BATS_TEST_TMPDIR/output"
  [ ! -s "$BATS_TEST_TMPDIR/restored" ]
  restore
  [ "$(cat "$BATS_TEST_TMPDIR/restored")" = $'content of gopura\ncontent of keycloak' ]
}

@test "going on with a restore removes nothing of an installation that is in use" {
  backup
  touch "$BATS_TEST_TMPDIR/unfit"
  run restore
  [ "$status" -eq 1 ]
  rm "$BATS_TEST_TMPDIR/unfit"
  # Somebody has started the services by hand, and now there is data.
  local before
  echo 12 >"$BATS_TEST_TMPDIR/tables"
  before=$(settings)
  run restore
  [[ $status == 1 && $output == *"has content already"* && $output != *"goes on where"* ]]
  [ "$(settings)" = "$before" ]
  [ ! -s "$BATS_TEST_TMPDIR/restored" ]
  # Another file, with a wrong key or not, changes nothing either.
  cp "$archive" "$BATS_TEST_TMPDIR/other"
  echo more >>"$BATS_TEST_TMPDIR/other"
  run "$new/restore.sh" "$BATS_TEST_TMPDIR/other" --key-file "$key"
  [[ $status == 1 && $output == *"another file is not complete"* ]]
  [ "$(settings)" = "$before" ]
  run ! grep -E "down|volume rm|rm --force" "$calls"
}

@test "a restore that ended early does not overwrite an installation that was made since" {
  backup
  # Ends as soon as the backup is open, as on a full disk.
  local tool name
  tool=$(command -v mv)
  printf '#!/bin/sh\ncase "$*" in *" .env") exit 1 ;; esac\nexec %s "$@"\n' "$tool" >"$BATS_TEST_TMPDIR/bin/mv"
  chmod +x "$BATS_TEST_TMPDIR/bin/mv"
  run restore
  rm "$BATS_TEST_TMPDIR/bin/mv"
  [[ $status == 1 && ! -e $new/.env && -e $new/backups/.restore/placed ]]
  echo "GOPURA_HOST=other.test" >"$new/.env"
  mkdir "$new/secrets"
  echo other >"$new/secrets/portal-key"
  echo "services: {other: {}}" >"$new/compose.override.yaml"
  # Each one on its own is enough.
  for name in .env secrets compose.override.yaml; do
    run restore
    echo "$output"
    [[ $status == 1 && $output == *"$name is not from this restore"* && $output != *"goes on where"* ]]
    [ "$(cat "$new/secrets/portal-key" 2>/dev/null || echo other)" = other ]
    rm -r "${new:?}/$name"
  done
  restore
}

@test "there is no backup of a restore that is not complete" {
  backup
  echo "dbname keycloak --exit-on-error" >"$BATS_TEST_TMPDIR/fail"
  run restore
  [ "$status" -eq 1 ]
  cp "$old/secrets/backup-public-key" "$new/secrets/"
  run "$new/backup.sh"
  [[ $status == 1 && $output == *"restore is not complete"* ]]
  [ -z "$(find "$new/backups" -name '*.age')" ]
}

@test "a volume that the restore has not made is not filled" {
  backup
  # The settings of the backup name it, so only they tell.
  echo shared >"$BATS_TEST_TMPDIR/name"
  echo shared >"$BATS_TEST_TMPDIR/volume"
  run restore
  [[ $status == 1 && $output == *"the volume shared"* ]]
  run ! grep databases "$calls"
  echo own >"$BATS_TEST_TMPDIR/name"
  echo "dbname keycloak --exit-on-error" >"$BATS_TEST_TMPDIR/fail"
  run restore
  [[ $status == 1 && $output == *"keycloak could not be restored"* ]]
  # As with another name of the project: one half here and the other one there.
  echo production >"$BATS_TEST_TMPDIR/name"
  run restore
  [[ $status == 1 && $output == *"begun with the volume own"* ]]
  echo own >"$BATS_TEST_TMPDIR/name"
  : >"$BATS_TEST_TMPDIR/fail"
  restore
}

@test "a changed log is reported after the restore" {
  backup
  echo check-log >"$BATS_TEST_TMPDIR/fail"
  run restore
  [[ $status == 1 && $output == *"The data is back, but its log is not intact"* ]]
  [ -e "$new/.env" ]
}

@test "a release encrypts and opens a backup with its own image" {
  first=ghcr.io/aafeher/gopura:1.2.3@sha256:$(printf '%064d' 1)
  printf 'GOPURA_IMAGE=%s\nGOPURA_KEYCLOAK_IMAGE=old\nGOPURA_PULL=missing\n' "$first" >>"$old/.env"
  backup
  grep -qF " $first encrypt-backup" "$calls"

  # The new checkout is the next release.
  git -C "$new" init --quiet
  git -C "$new" -c user.name=x -c user.email=x@gopura.test -c commit.gpgsign=false commit --quiet --allow-empty --message x
  git -C "$new" -c tag.gpgsign=false tag v1.3.0
  run restore
  [[ $status == 1 && $output == *"no signature"* && $output == *"Nothing has changed."* ]]
  [[ ! -e $new/.env && ! -e $new/secrets && ! -e $new/backups/.restore ]]
  printf 'sha256:%064d' 2 >"$BATS_TEST_TMPDIR/signed"
  restore
  grep -qF " ghcr.io/aafeher/gopura:1.3.0@sha256:$(printf '%064d' 2) decrypt-backup" "$calls"
  # setup.sh, which is not the real one here, then names the images of this release.
  run ! grep -q "GOPURA_IMAGE=\|GOPURA_KEYCLOAK_IMAGE=\|GOPURA_PULL=" "$new/.env"
}
