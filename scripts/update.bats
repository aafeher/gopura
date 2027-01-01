#!/usr/bin/env bats
# Tests what update.sh decides, with real signed tags but without Docker. scripts/update/update.bats updates a real
# installation.

bats_require_minimum_version 1.5.0

setup() {
  here=$BATS_TEST_TMPDIR origin=$BATS_TEST_TMPDIR/origin top=$BATS_TEST_TMPDIR/top calls=$BATS_TEST_TMPDIR/calls
  local source=$BATS_TEST_DIRNAME/..
  export GIT_CONFIG_GLOBAL=$here/gitconfig GIT_CONFIG_NOSYSTEM=1
  git config --global user.name Tester
  git config --global user.email tester@gopura.test
  git config --global gpg.format ssh
  git config --global user.signingkey "$here/key"
  git config --global init.defaultBranch main
  git config --global advice.detachedHead false
  ssh-keygen -q -t ed25519 -N "" -C "" -f "$here/key"
  ssh-keygen -q -t ed25519 -N "" -C "" -f "$here/foreign"

  mkdir -p "$origin/deploy" "$here/bin"
  cd "$origin" || return
  git init --quiet
  cp "$source/update.sh" "$source/compose.yaml" "$source/.gitignore" .
  cp "$source/deploy/images.sh" "$source/deploy/update-from" deploy/
  echo "maintainer namespaces=\"git\" $(cat "$here/key.pub")" >deploy/release-signers
  # Both write down that they ran, and fail on request.
  for script in setup backup; do
    printf '#!/bin/sh\necho "%s.sh" >>"%s"\n! grep -qx %s.sh "%s/fail" || { echo "%s says no"; exit 1; }\n' \
      "$script" "$calls" "$script" "$here" "$script" >"$script.sh"
    chmod +x "$script.sh"
  done
  # shellcheck disable=SC2016 # For the file.
  echo 'grep -q ^GOPURA_NEW= .env || echo GOPURA_NEW=default >>.env; echo new >secrets/keycloak.conf' >>setup.sh
  printf '# Changelog\n\n## [Unreleased]\n\n## [1.0.0] - 2026-01-01\n\nThe first.\n\n[1.0.0]: x\n' >CHANGELOG.md
  release 1.0.0
  git clone --quiet --branch v1.0.0 "$origin" "$top"
  cd "$top" || return
  mkdir secrets data
  echo old >secrets/keycloak.conf
  printf 'GOPURA_HOST=gopura.test\nGOPURA_IMAGE=%s\nGOPURA_KEYCLOAK_IMAGE=%s\nGOPURA_PULL=missing\n' \
    "ghcr.io/aafeher/gopura:1.0.0@sha256:0" "ghcr.io/aafeher/gopura-keycloak:1.0.0@sha256:0" >.env

  : >"$here/fail"
  : >"$calls"
  printf 'sha256:%064d' 7 >"$here/signed"
  printf '%s running healthy\n' proxy gopura keycloak postgres >"$here/services"
  # Docker writes down what it is asked for. "fail" holds parts of commands that fail. "running" holds the containers.
  echo id >"$here/running"
  echo "volume gopura_database" >"$here/mount"
  cat >"$here/bin/docker" <<EOF
#!/usr/bin/env bash
here="$here"
echo "docker \$*" >>"\$here/calls"
while IFS= read -r part; do
  if [[ "\$*" == *"\$part"* ]]; then echo "docker says no" >&2; exit 1; fi
done <"\$here/fail"
case "\$*" in
  "version --format {{.Server.Version}}") echo 29.1.0 ;;
  "version --format {{.Server.Arch}}") echo amd64 ;;
  "info "*) echo "\$here" ;;
  *" verify "*)
    [[ -s \$here/signed ]] || { echo "no signature" >&2; exit 1; }
    echo "\"docker-manifest-digest\":\"\$(cat "\$here/signed")\"" ;;
  "compose ps --format "*) cat "\$here/services" ;;
  "compose ps --quiet postgres") echo id ;;
  "inspect --format {{.Image}} id") echo sha256:postgres ;;
  "inspect --format {{range .Mounts}}"*) cat "\$here/mount" ;;
  "compose config") printf 'name: gopura\nservices: {}\nvolumes:\n  database:\n    name: gopura_database\n' ;;
  *" du -sk "*) printf '1000\t/x\n' ;;
  *" doctor") printf 'ok       %s: fine.\n' Database Sign-in Entrance ;;
  "ps --quiet "*service=proxy*) cat "\$here/open" 2>/dev/null ;;
  "ps --quiet "*) cat "\$here/running" ;;
  "stop "*) : >"\$here/running" ;;
  "compose up "*) echo "\$COMPOSE_PROJECT_NAME" >"\$here/project"; echo id >"\$here/running" ;;
esac
EOF
  printf '#!/bin/sh\nexit 0\n' >"$here/bin/sleep"
  chmod +x "$here/bin/docker" "$here/bin/sleep"
  PATH=$here/bin:$PATH
}

# release VERSION [NOTES]: publishes the state of the origin.
release() {
  if [[ -n ${2:-} ]]; then
    # Not with -v: the awk of macOS takes no line breaks there.
    new="## [$1] - 2026-02-02" notes="$2" \
      awk '{ print } /^## \[Unreleased\]/ { print "\n" ENVIRON["new"] "\n\n" ENVIRON["notes"] }' \
      "$origin/CHANGELOG.md" >"$here/part"
    mv "$here/part" "$origin/CHANGELOG.md"
  fi
  git -C "$origin" add --all
  git -C "$origin" commit --quiet --allow-empty --message "$1"
  git -C "$origin" tag --sign --message x "v$1"
}

update() { "$top/update.sh" "$@" </dev/null; }
# Everything that an update may change.
state() { (cd "$top" && git rev-parse HEAD && cksum .env secrets/keycloak.conf && git status --porcelain); }
unchanged() { [ "$(state)" = "$before" ] && run ! grep -E "docker (stop|compose up)" "$calls"; }

@test "a current installation stays as it is" {
  before=$(state)
  run update --yes
  [[ $status == 0 && $output == *"1.0.0 is current"* ]]
  run update --check
  [ "$status" -eq 0 ]
  unchanged
}

@test "an update is found in the order of versions, not of letters" {
  release 1.2.0 "Second."
  release 1.10.0 "Tenth."
  git -C "$origin" tag v2.0.0-rc.1
  before=$(state)
  run update --check
  [[ $status == 10 && $output == *"1.10.0 is there"* ]]
  unchanged
}

@test "wrong options and other checkouts change nothing" {
  release 1.1.0 "Second."
  before=$(state)
  for options in "--now" "--version" "--version 1" "--version v1.1.0" "--version 0.9.0" "--version 1.3.0" "--yes --skip-backup"; do
    # shellcheck disable=SC2086 # They are several.
    run update $options
    echo "$options: $output"
    [ "$status" -eq 1 ]
  done
  # Nobody can be asked.
  run update
  [[ $status == 1 && $output == *"--yes"* ]]
  unchanged
  git -C "$top" checkout --quiet --detach
  git -C "$top" commit --quiet --allow-empty --message mine
  run update --yes
  [[ $status == 1 && $output == *"the checkout is something else"* ]]
  sed -i.bak '/^GOPURA_IMAGE=/d' "$top/.env"
  run update --yes
  [[ $status == 1 && $output == *"were built here"* ]]
  rm "$top/.env"
  run update --yes
  [[ $status == 1 && $output == *"no installation here"* ]]
}

@test "only a tag of the maintainer is run" {
  before=$(state)
  # The new release also says who may sign, but only the installed one is believed.
  echo "stranger namespaces=\"git\" $(cat "$here/foreign.pub")" >"$origin/deploy/release-signers"
  echo "echo OWNED" >>"$origin/update.sh"
  git -C "$origin" commit --quiet --all --message x
  git -C "$origin" -c user.signingkey="$here/foreign" tag --sign --message x v1.1.0
  run update --yes
  echo "$output"
  [[ $status == 1 && $output == *"has signed v1.1.0"* && $output != *OWNED* ]]
  git -C "$origin" tag --delete v1.1.0
  git -C "$origin" tag --annotate --no-sign --message x v1.1.0
  run update --yes
  [[ $status == 1 && $output != *OWNED* ]]
  # Git would also take a PGP signature of any key that this person has once imported.
  if command -v gpg >/dev/null; then
    export GNUPGHOME=$here/gnupg
    mkdir -m 700 "$GNUPGHOME"
    gpg --batch --quiet --passphrase "" --quick-generate-key stranger@gopura.test ed25519 sign never
    git -C "$origin" tag --delete v1.1.0
    git -C "$origin" -c gpg.format=openpgp -c user.signingkey=stranger@gopura.test tag --sign --message x v1.1.0
    git -C "$origin" verify-tag v1.1.0
    run update --yes
    gpgconf --kill all
    echo "$output"
    [[ $status == 1 && $output == *"has signed v1.1.0"* && $output != *OWNED* ]]
  fi
  # An old release under a new name.
  git -C "$origin" update-ref refs/tags/v1.1.0 refs/tags/v1.0.0
  run update --yes
  [[ $status == 1 && $output == *"not made as v1.1.0"* ]]
  unchanged
}

@test "everything that speaks against an update is found before it" {
  release 1.1.0 "Second."
  before=$(state)
  : >"$here/signed"
  run update --yes
  [[ $status == 1 && $output == *"no signature"* ]]
  printf 'sha256:%064d' 7 >"$here/signed"
  for step in "pull caddy" "version --format" " doctor" backup.sh; do
    echo "$step" >"$here/fail"
    run update --yes
    echo "$step: $output"
    [ "$status" -eq 1 ]
  done
  : >"$here/fail"
  sed -i.bak "s/keycloak running healthy/keycloak running unhealthy/" "$here/services"
  run update --yes
  [[ $status == 1 && $output == *"keycloak is not healthy"* ]]
  mv "$here/services.bak" "$here/services"
  unchanged
  echo "# mine" >>"$top/compose.yaml"
  before=$(state)
  run update --yes
  [[ $status == 1 && $output == *"compose.yaml"*"compose.override.yaml"* ]]
  unchanged
}

@test "a file that the release brings does not replace one of yours" {
  local name
  mkdir "$origin/extra"
  echo theirs | tee "$origin/notes.txt" "$origin/árvíz" >"$origin/extra/file"
  release 1.1.0 "Second."
  # Also a file or a link in the place of a folder, a name that Git writes in another way, and a link to nothing.
  for name in notes.txt árvíz extra; do
    echo mine >"$top/$name"
    before=$(state)
    run update --yes
    echo "$output"
    [[ $status == 1 && $output == *"something of yours"*"$name"* ]]
    unchanged
    rm "$top/$name"
  done
  for name in notes.txt extra; do
    ln -s "$here/bin" "$top/$name"
    run update --yes
    [[ $status == 1 && $output == *"something of yours"*"$name"* && -L $top/$name ]]
    rm "$top/$name"
  done
}

@test "a database that could not be brought back is not touched" {
  release 1.1.0 "Second."
  before=$(state)
  echo "bind " >"$here/mount"
  run update --yes
  [[ $status == 1 && $output == *"not in a volume"* ]]
  unchanged
}

@test "a link in the place of .env stays one" {
  release 1.1.0 "Second."
  mkdir "$here/settings"
  mv "$top/.env" "$here/settings/env"
  ln -s "$here/settings/env" "$top/.env"
  before=$(state)
  chmod 500 "$here/settings"
  if [[ ! -w $here/settings ]]; then
    run update --yes
    [[ $status == 1 && $output == *"cannot be written"* ]]
    unchanged
  fi
  chmod 700 "$here/settings"
  update --yes
  [ -L "$top/.env" ]
  grep -q "gopura:1.1.0@" "$here/settings/env"
}

@test "what somebody has to do first is shown, and nothing happens without them" {
  release 1.1.0 $'### Before you update\n\nMove the thing.'
  # A line that only looks like the end, and a long history behind.
  release 1.2.0 "[The guide](x) is new."
  for _ in {1..9000}; do echo "Older things."; done >>"$origin/CHANGELOG.md"
  git -C "$origin" commit --quiet --all --message x
  git -C "$origin" tag --force --sign --message x v1.2.0
  before=$(state)
  run update --yes
  echo "$output" | head -n 40
  [[ $status == 1 && $output == *"Move the thing."* && $output != *"The first."* ]]
  unchanged
}

@test "a release that must come in between is named" {
  echo 1.1.0 >"$origin/deploy/update-from"
  release 1.1.0 "Second."
  release 1.2.0 "Third."
  before=$(state)
  run update --yes
  [[ $status == 1 && $output == *"--version 1.1.0"* ]]
  unchanged
}

@test "prefetch downloads, and the old version stays" {
  release 1.1.0 "Second."
  before=$(state)
  run update --prefetch
  echo "$output"
  [ "$status" -eq 0 ]
  for image in "ghcr.io/aafeher/gopura:1.1.0@sha256:" "ghcr.io/aafeher/gopura-keycloak:1.1.0@sha256:" caddy: postgres:; do
    grep -qF "docker pull $image" "$calls"
  done
  run ! grep backup.sh "$calls"
  unchanged
}

@test "an update changes the version and adds what is new" {
  echo "GOPURA_HOST=changed" >"$origin/newfile"
  release 1.1.0 "Second."
  run update --yes
  echo "$output"
  [[ $status == 0 && $output == *"runs Gopura 1.1.0"* ]]
  grep -qx "GOPURA_IMAGE=ghcr.io/aafeher/gopura:1.1.0@$(cat "$here/signed")" "$top/.env"
  grep -qx "GOPURA_KEYCLOAK_IMAGE=ghcr.io/aafeher/gopura-keycloak:1.1.0@$(cat "$here/signed")" "$top/.env"
  grep -qx GOPURA_HOST=gopura.test "$top/.env"
  grep -qx GOPURA_NEW=default "$top/.env"
  [ "$(git -C "$top" describe --tags --exact-match)" = v1.1.0 ]
  # The services are other users.
  [[ -n $(find "$top/newfile" -perm -044) && -n $(find "$top/.env" -perm 600) ]]
  # In this order: backup, stop, copy, everything except the proxy, then the proxy.
  [ "$(grep -n -m 1 backup.sh "$calls" | cut -d : -f 1)" -lt "$(grep -n -m 1 "docker stop" "$calls" | cut -d : -f 1)" ]
  [ "$(grep -c "docker compose up" "$calls")" -eq 2 ]
  grep -m 1 "docker compose up" "$calls" | grep -q "gopura keycloak"
  [ -z "$(find "$top/data/update" -name state -o -name volume -o -name env -o -name pid)" ]
  run update --yes
  [[ $status == 0 && $output == *"1.1.0 is current"* ]]
}

@test "every failure on the way brings the old version back" {
  release 1.1.0 "Second."
  before=$(state)
  # The first way back is as slow as the step that fails, so nothing of the old version may match.
  for step in setup.sh "source=gopura_database,target=/from" "--remove-orphans gopura keycloak" "--wait-timeout 120"; do
    echo "$step" >"$here/fail"
    : >"$calls"
    run update --yes
    echo "$step: $output"
    [[ $status == 2 && $output == *"old version runs again"* ]]
    [ "$(state)" = "$before" ]
    grep -q "docker compose up --detach --wait --wait-timeout 600 --remove-orphans$" "$calls"
    # The database comes back only if the new version may have changed it.
    if [[ $step == *wait* || $step == --remove* ]]; then
      grep -q "source=gopura_database_before_update,target=/from" "$calls"
    else
      run ! grep "source=gopura_database_before_update,target=/from" "$calls"
    fi
    [ ! -e "$top/data/update/state" ]
  done
}

@test "a way back that fails asks for a person, and goes on with the next run" {
  release 1.1.0 "Second."
  before=$(state)
  printf '%s\n' "--remove-orphans gopura keycloak" "volume inspect gopura_database_before_update" >"$here/fail"
  run update --yes
  [[ $status == 3 && $output == *"run ./update.sh again"* ]]
  # Without its copy the database stays as it is.
  run ! grep "source=gopura_database_before_update,target=/from" "$calls"
  for option in --check --prefetch; do
    run update $option
    [[ $status == 1 && $output == *interrupted* ]]
  done
  : >"$here/fail"
  run update --yes
  echo "$output"
  [[ $status == 2 && $output == *"old version runs again"* ]]
  [ "$(state)" = "$before" ]
}

@test "a database that was brought back is not brought back again" {
  release 1.1.0 "Second."
  before=$(state)
  # The old version does not start either.
  printf '%s\n' "--remove-orphans" >"$here/fail"
  run update --yes
  [ "$status" -eq 3 ]
  [ "$(grep -c "source=gopura_database_before_update,target=/from" "$calls")" -eq 1 ]
  # Somebody repairs it, and people use it. The next run changes nothing of what they do.
  : >"$here/fail"
  run update --yes
  [ "$status" -eq 2 ]
  [ "$(grep -c "source=gopura_database_before_update,target=/from" "$calls")" -eq 1 ]
  [ "$(state)" = "$before" ]
}

@test "notes that are damaged decide nothing" {
  release 1.1.0 "Second."
  printf '%s\n' "--remove-orphans" >"$here/fail"
  run update --yes
  [ "$status" -eq 3 ]
  : >"$here/fail"
  : >"$top/data/update/state"
  : >"$calls"
  run update --yes
  [[ $status == 3 && $output == *"is damaged"* ]]
  run ! grep -E "docker (stop|run --rm --name|compose up)" "$calls"
}

@test "a way back whose start has failed begins with a stop, because Docker does not wait for an unhealthy portal" {
  release 1.1.0 "Second."
  echo "--wait-timeout 600 --remove-orphans" >"$here/fail"
  run update --yes
  [ "$status" -eq 3 ]
  [ "$(<"$top/data/update/state")" = restored ]
  : >"$here/fail"
  : >"$calls"
  echo id >"$here/running"
  run update --yes
  echo "$output"
  [ ! -e "$top/data/update/state" ]
  [[ $(grep -oE "^docker (stop|compose up)" "$calls" | head -n 1) == "docker stop" ]]
}

@test "a full disk on the way back does not cut off the settings" {
  release 1.1.0 "Second."
  before=$(state)
  echo "--remove-orphans gopura keycloak" >"$here/fail"
  local cat
  cat=$(command -v cat)
  # Only what goes into .env in the end is cut off.
  # shellcheck disable=SC2016 # For the file.
  printf '#!/bin/sh\ncase "$*" in *update/env) head -c 20 "$1"; exit 1 ;; esac\nexec %s "$@"\n' "$cat" >"$here/bin/cat"
  chmod +x "$here/bin/cat"
  run update --yes
  rm "$here/bin/cat"
  [ "$status" -eq 3 ]
  grep -q GOPURA_PULL "$top/.env"
  : >"$here/fail"
  run update --yes
  [ "$status" -eq 2 ]
  [ "$(state)" = "$before" ]
}

@test "the script of an earlier update is never used" {
  release 1.1.0 "Second."
  update --yes
  git -C "$origin" rm --quiet update.sh
  release 1.2.0 "Third."
  before=$(state)
  run update --yes
  [[ $status == 1 && $output == *"cannot be read"* ]]
  [ "$(state)" = "$before" ]
}

@test "the way back also comes without a terminal and without a reader" {
  release 1.1.0 "Second."
  before=$(state)
  sed -i.bak "s|^case |if [[ \"\$*\" == *\"--remove-orphans gopura keycloak\" ]]; then touch \"\$here/waits\"; /bin/sleep 2; exit 1; fi\n&|" "$here/bin/docker"
  "$top/update.sh" --yes </dev/null 2>&1 3>&- | (until [ -e "$here/waits" ]; do /bin/sleep 0.1; done) 3>&- || true
  tail -n 20 "$top"/data/update/* "$calls" || true
  [ ! -e "$top/data/update/state" ]
  [ "$(state)" = "$before" ]
}

@test "a database that does not stop is not copied" {
  release 1.1.0 "Second."
  echo "stop --timeout" >"$here/fail"
  before=$(state)
  run update --yes
  [ "$status" -eq 2 ]
  run ! grep "target=/from" "$calls"
  [ "$(state)" = "$before" ]
}

@test "an update that is killed or interrupted ends with the old version" {
  release 1.1.0 "Second."
  before=$(state)
  sed -i.bak "s|^case |if [[ \"\$*\" == *\"--remove-orphans gopura keycloak\" ]]; then touch \"\$here/waits\"; /bin/sleep 3; fi\n&|" "$here/bin/docker"
  local signal pid status
  # Only this shell knows the name.
  export COMPOSE_PROJECT_NAME=mine
  for signal in KILL TERM; do
    rm -f "$here/waits"
    "$top/update.sh" --yes </dev/null >"$here/output" 2>&1 3>&- &
    pid=$!
    until [ -e "$here/waits" ]; do /bin/sleep 0.1; done
    run update --yes
    [[ $status == 1 && $output == *"runs already"* ]]
    kill -$signal "$pid"
    status=0
    wait "$pid" || status=$?
    if [[ $signal == TERM ]]; then
      [ "$status" -eq 2 ]
    else
      [ "$(state)" != "$before" ]
      unset COMPOSE_PROJECT_NAME
      run update --yes
      [ "$(cat "$here/project")" = gopura ]
      [ "$status" -eq 2 ]
    fi
    [ "$(state)" = "$before" ]
  done
}

@test "a new version that people may have used is not taken away from them" {
  release 1.1.0 "Second."
  before=$(state)
  # Killed as soon as the proxy starts.
  sed -i.bak "s|^case |if [[ \"\$*\" == *\"--wait-timeout 120\" \&\& ! -e \$here/once ]]; then touch \"\$here/once\"; kill -KILL \$PPID \$(ps -o ppid= -p \$PPID); fi\n&|" "$here/bin/docker"
  run update --yes
  [[ $status != 0 && $(<"$top/data/update/state") == open ]]
  # It has a problem now, but going back would cost what people have done since.
  : >"$calls"
  echo " doctor" >"$here/fail"
  run update --yes
  echo "$output"
  [[ $status == 3 && $output == *"runs since"*"without --yes"* ]]
  run ! grep -E "docker (stop|run --rm --name)" "$calls"
  : >"$here/fail"
  run update --yes
  [[ $status == 0 && $output == *"so it stays"* ]]
  run ! grep -E "docker (stop|run --rm --name)" "$calls"
  [[ ! -e $top/data/update/state && $(git -C "$top" describe --tags --exact-match) == v1.1.0 ]]
}

@test "of two runs only one goes on" {
  command -v flock >/dev/null || skip "no flock here"
  release 1.1.0 "Second."
  release 1.2.0 "Third."
  mkdir -p "$top/data/update"
  (
    flock 9
    /bin/sleep 2
    git -C "$top" fetch --quiet origin tag v1.2.0
    git -C "$top" checkout --quiet v1.2.0
    sed -i.bak "s/:1.0.0@/:1.2.0@/" "$top/.env"
  ) 9>"$top/data/update/lock" 3>&- &
  /bin/sleep 0.5
  run update --yes --version 1.1.0
  echo "$output"
  [[ $status == 1 && $output == *Waiting*"older than the installed"* ]]
}

@test "there is no backup while it is open which version stays" {
  mkdir -p "$top/data/update"
  echo copied >"$top/data/update/state"
  cp "$BATS_TEST_DIRNAME/../backup.sh" "$top/"
  echo key >"$top/secrets/backup-public-key"
  run "$top/backup.sh"
  echo "$output"
  [[ $status == 1 && $output == *"update is not complete"* ]]
}

# at PART ACTION: does this once, when Docker is asked for PART. "killed" kills the script there, as a loss of power would.
at() { sed -i.bak "s|^case |if [[ \"\$*\" == *\"$1\"* \&\& ! -e \$here/once ]]; then touch \"\$here/once\"; $2; fi\n&|" "$here/bin/docker"; }
# shellcheck disable=SC2016 # The fake expands it.
killed='kill -KILL $PPID $(ps -o ppid= -p $PPID)'

@test "a way back that is killed never leaves half a database to the new version" {
  release 1.1.0 "Second."
  before=$(state)
  # The proxy does not start, so the way back begins after the point where people could sign in.
  echo "--wait-timeout 120" >"$here/fail"
  at "source=gopura_database_before_update,target=/from" "$killed"
  run update --yes
  [[ $status != 0 && $(<"$top/data/update/state") == back ]]
  : >"$here/fail"
  : >"$calls"
  # Also if somebody starts the services meanwhile.
  echo id >"$here/open"
  run update --yes
  echo "$output"
  [ "$status" -eq 2 ]
  grep -q "source=gopura_database_before_update,target=/from" "$calls"
  [ "$(state)" = "$before" ]
}

@test "a signal does not take away a version that people may have used" {
  release 1.1.0 "Second."
  # shellcheck disable=SC2016 # The fake expands it.
  at "--wait-timeout 120" 'touch "$here/waits"; /bin/sleep 2'
  "$top/update.sh" --yes </dev/null >"$here/output" 2>&1 3>&- &
  local pid=$! status=0
  until [ -e "$here/waits" ]; do /bin/sleep 0.1; done
  kill -TERM "$pid"
  wait "$pid" || status=$?
  cat "$here/output"
  [[ $status == 3 && $(<"$here/output") == *"Run ./update.sh again"* && $(<"$top/data/update/state") == open ]]
  run ! grep "source=gopura_database_before_update,target=/from" "$calls"
  # The next run also starts what is missing.
  : >"$calls"
  run update --yes
  [[ $status == 0 && $output == *"so it stays"* ]]
  grep -q "docker compose up" "$calls"
}

@test "a new version that somebody started by hand is not taken away either" {
  release 1.1.0 "Second."
  at "--remove-orphans gopura keycloak" "$killed"
  run update --yes
  [[ $status != 0 && $(<"$top/data/update/state") == copied ]]
  echo id >"$here/open"
  run update --yes
  [[ $status == 0 && $output == *"so it stays"* ]]
}

@test "an update that works stays, although nobody reads what it prints" {
  release 1.1.0 "Second."
  # shellcheck disable=SC2016 # The fake expands it.
  at "--wait-timeout 120" 'touch "$here/waits"; /bin/sleep 1'
  { "$top/update.sh" --yes </dev/null 2>&1 3>&- && touch "$here/fine"; } | (until [ -e "$here/waits" ]; do /bin/sleep 0.1; done) 3>&- || true
  [ -e "$here/fine" ]
  [[ ! -e $top/data/update/state && $(git -C "$top" describe --tags --exact-match) == v1.1.0 ]]
}

@test "a copy of the database that was left behind goes with the next run" {
  release 1.1.0 "Second."
  at "volume rm" "$killed"
  run update --yes
  [[ $status != 0 && ! -e $top/data/update/state && -e $top/data/update/volume ]]
  : >"$calls"
  run update --yes
  [[ $status == 0 && $output == *"is current"* && ! -e $top/data/update/volume ]]
  grep -q "docker volume rm gopura_database_before_update" "$calls"
}
