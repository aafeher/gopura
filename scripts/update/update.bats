#!/usr/bin/env bats
# Updates a real installation of the previous release to releases that exist only here: this checkout, which must work, one
# that does not, and one that is interrupted. As long as there is no release, it begins with this checkout too.
# Needs Docker. It has a project, a network, images and ports of its own, so an installation on the same computer is safe.
# It cannot try the signatures of the images, because only GitHub can say who the workflow is, nor their download: Docker
# takes none from a registry without encryption. So the images exist here already, and have no digest in their name.

bats_require_minimum_version 1.5.0

setup_file() {
  export COMPOSE_PROJECT_NAME=gopura-update-test-$$ top=$BATS_FILE_TMPDIR/top origin=$BATS_FILE_TMPDIR/origin
  export images=$COMPOSE_PROJECT_NAME real_docker
  real_docker=$(command -v docker)
  export GIT_CONFIG_GLOBAL=$BATS_FILE_TMPDIR/gitconfig GIT_CONFIG_NOSYSTEM=1
  local source=$BATS_TEST_DIRNAME/../..
  git config --global user.name Tester
  git config --global user.email tester@gopura.test
  git config --global init.defaultBranch main
  git config --global advice.detachedHead false
  git config --global gpg.format ssh
  git config --global user.signingkey "$BATS_FILE_TMPDIR/key"
  ssh-keygen -q -t ed25519 -N "" -C "" -f "$BATS_FILE_TMPDIR/key"

  build local "$source"
  # The newest release before this commit. Its images are built again, so nothing has to be published yet.
  local previous
  previous=$(git -C "$source" tag --merged HEAD --no-contains HEAD --list 'v[0-9]*.[0-9]*.[0-9]*' --sort=-v:refname | grep -v -m 1 -e -) || true
  echo "The installation begins with ${previous:-this checkout, because there is no release before it}." >&3
  if [[ -n $previous ]]; then
    git clone --quiet --branch "$previous" "$source" "$BATS_FILE_TMPDIR/previous"
    build previous "$BATS_FILE_TMPDIR/previous"
  fi
  mkdir "$BATS_FILE_TMPDIR/bin"
  cat >"$BATS_FILE_TMPDIR/bin/docker" <<EOF
#!/usr/bin/env bash
if [[ \$1 == pull && \${*: -1} == $images/* ]]; then exec "$real_docker" image inspect "\${*: -1}"; fi
exec "$real_docker" "\$@"
EOF
  chmod +x "$BATS_FILE_TMPDIR/bin/docker"
  PATH=$BATS_FILE_TMPDIR/bin:$PATH

  git init --quiet "$origin"
  if [[ -n $previous ]]; then
    fill "$BATS_FILE_TMPDIR/previous"
    base=previous publish 90.0.1
    git -C "$origin" rm -r --quiet .
    fill "$source"
    # There the previous release has its own number. Otherwise its notes would count as news.
    sed "s/^## \\[${previous#v}\\]/## [90.0.1]/" "$origin/CHANGELOG.md" >"$BATS_FILE_TMPDIR/part"
    mv "$BATS_FILE_TMPDIR/part" "$origin/CHANGELOG.md"
  else
    fill "$source"
    publish 90.0.1
  fi
  git clone --quiet --branch v90.0.1 "$origin" "$top"

  cd "$top" || return
  openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=gopura.test -addext subjectAltName=DNS:gopura.test \
    -keyout "$BATS_FILE_TMPDIR/key.pem" -out "$BATS_FILE_TMPDIR/certificate.pem" 2>/dev/null
  printf '%s\n' GOPURA_HTTP_PORT=127.0.0.1:0 GOPURA_HTTPS_PORT=127.0.0.1:0 \
    "GOPURA_SUBNET=198.18.$((RANDOM % 70 + 100)).32/28" >.env
  ./setup.sh --host gopura.test --certificate own --certificate-file "$BATS_FILE_TMPDIR/certificate.pem" \
    --key-file "$BATS_FILE_TMPDIR/key.pem" --mail-host none --language en --time-zone UTC --administrator-username jane \
    --administrator-given-name Jane --administrator-family-name Doe --administrator-email jane@gopura.test \
    --backup-key-file "$BATS_FILE_TMPDIR/backup-key" </dev/null
  docker compose up --detach --wait --wait-timeout 400 || {
    docker compose logs --tail 20 gopura keycloak
    return 1
  }
  database gopura "create table before_update as select 'still here' as content" >/dev/null
}

teardown_file() {
  cd "$top" && docker compose down --volumes --remove-orphans --timeout 5 >/dev/null 2>&1
  docker volume rm "${COMPOSE_PROJECT_NAME}_database_before_update" >/dev/null 2>&1
  docker image ls --format '{{.Repository}}:{{.Tag}}' --filter "reference=$images/*" | xargs -n 1 docker image rm >/dev/null 2>&1
  docker image rm gopura:previous gopura-keycloak:previous >/dev/null 2>&1
  return 0
}

setup() { cd "$top" || return; }

# build TAG FOLDER: builds both images of a checkout.
build() {
  docker build --quiet --load --file "$2/deploy/portal/Dockerfile" --tag "gopura:$1" "$2"
  docker build --quiet --load --tag "gopura-keycloak:$1" "$2/keycloak"
}

# fill FOLDER: makes the origin a copy of this checkout, with a key and images that exist only here.
fill() {
  (cd "$1" && git ls-files -z --cached --others --exclude-standard |
    while IFS= read -r -d '' file; do if [[ -e $file ]]; then printf '%s\0' "$file"; fi; done |
    tar -c --null --files-from -) | tar -x -C "$origin"
  echo "maintainer namespaces=\"git\" $(cat "$BATS_FILE_TMPDIR/key.pub")" >>"$origin/deploy/release-signers"
  cat >>"$origin/deploy/images.sh" <<EOF
release_images=$images
release_image() { echo "$images/\$1:\$2"; }
EOF
}

# publish VERSION [LINE [LINE]]: makes a release of the origin. The lines go into the images of the portal and the engine.
publish() {
  local name line=${2:-} version=$1
  for name in gopura gopura-keycloak; do
    printf 'FROM %s:%s\nLABEL test.version=%s\n%s\n' "$name" "${base:-local}" "$version" "$line" |
      docker build --quiet --load --tag "$images/$name:$version" - >/dev/null
    line=${3:-}
  done
  awk -v new="## [$version] - 2026-01-01" '{ print } /^## \[Unreleased\]/ { print "\n" new "\n\nFor the test." }' \
    "$origin/CHANGELOG.md" >"$BATS_FILE_TMPDIR/part"
  mv "$BATS_FILE_TMPDIR/part" "$origin/CHANGELOG.md"
  git -C "$origin" add --all
  git -C "$origin" commit --quiet --message "$version"
  git -C "$origin" tag --sign --message x "v$version"
}

database() { docker compose exec -T postgres psql --username postgres --no-align --tuples-only --dbname "$1" --command "$2" </dev/null; }

sign_in_page() {
  rm -f "$BATS_TEST_TMPDIR/cookies"
  curl --silent --show-error --location --max-time 20 --cookie "$BATS_TEST_TMPDIR/cookies" \
    --cookie-jar "$BATS_TEST_TMPDIR/cookies" --cacert "$BATS_FILE_TMPDIR/certificate.pem" \
    --connect-to "gopura.test:443:$(docker compose port proxy 443)" https://gopura.test/api/v1/sign-in
}

# runs VERSION: whether the installation has this version, with its data, and people can sign in.
runs() {
  local service
  [ "$(git describe --tags --exact-match)" = "v$1" ]
  for service in gopura keycloak; do
    [ "$(docker inspect --format '{{index .Config.Labels "test.version"}} {{.State.Health.Status}}' "$(docker compose ps --quiet $service)")" = "$1 healthy" ]
  done
  [ "$(database gopura "select content from before_update")" = "still here" ]
  # After the very first start the portal still prepares the sign-in engine.
  local end=$((SECONDS + 30))
  until sign_in_page | grep -q 'name="username"'; do
    ((SECONDS < end)) || {
      sign_in_page
      return 1
    }
    sleep 1
  done
  [ ! -e data/update/state ]
  run ! docker volume inspect "${COMPOSE_PROJECT_NAME}_database_before_update"
}

@test "one command brings the installation to the new release" {
  runs 90.0.1
  publish 90.0.2
  run ./update.sh --check
  echo "$output"
  [[ $status == 10 && $output == *"90.0.2 is there"* ]]
  run ./update.sh --prefetch </dev/null
  [ "$status" -eq 0 ]
  run ./update.sh --yes </dev/null
  echo "$output"
  [ "$status" -eq 0 ]
  # The target of the documentation.
  [ "$(sed -n 's/.*took \([0-9]*\) seconds.*/\1/p' <<<"$output")" -lt 120 ]
  runs 90.0.2
  ls backups/gopura-*.tar.age
}

@test "a release that destroys the data and does not start leaves the old version with its data" {
  # It runs with all rights before the engine fails.
  echo "psql --quiet --username=postgres --dbname=gopura --command='drop schema public cascade; create schema public authorization gopura'" \
    >>"$origin/deploy/postgres/init.sh"
  publish 90.0.3 "" 'ENTRYPOINT ["/bin/false"]'
  git -C "$origin" checkout --quiet v90.0.2 -- deploy/postgres/init.sh
  local time=$SECONDS
  run ./update.sh --yes </dev/null
  echo "$output"
  echo "took $((SECONDS - time)) seconds"
  [[ $status == 2 && $output == *"old version runs again"* ]]
  runs 90.0.2
}

@test "an update that is killed in the middle ends with the old version" {
  publish 90.0.4
  ./update.sh --yes </dev/null >"$BATS_TEST_TMPDIR/output" 2>&1 3>&- &
  local pid=$! end=$((SECONDS + 300))
  until grep -q "^Starting" "$BATS_TEST_TMPDIR/output"; do
    ((SECONDS < end))
    sleep 0.2
  done
  sleep 3
  kill -KILL "$pid"
  wait "$pid" || true
  run ./update.sh --yes </dev/null
  echo "$output"
  [[ $status == 2 && $output == *interrupted* ]]
  runs 90.0.2
  # And then it works.
  run ./update.sh --yes </dev/null
  echo "$output"
  [ "$status" -eq 0 ]
  runs 90.0.4
  # The images of the one before stay, for a quick way back.
  [ "$(docker image ls --format '{{.Tag}}' --filter "reference=$images/gopura" | sort | tr '\n' ' ')" = "90.0.2 90.0.4 " ]
}
