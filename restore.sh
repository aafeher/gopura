#!/usr/bin/env bash
# Brings an installation back from a file that backup.sh has made, on a server that has none. After an interruption or a
# failure it can be run again: it goes on where it was. It never removes an installation, not even an unfinished one.
set -euo pipefail

usage() {
  cat <<'USAGE'
Usage: ./restore.sh FILE [--key-file FILE]

Brings an installation back from a backup, in a checkout without an installation. Asks for the private key that setup.sh
has shown. See "Backup and restore" in docs/operations.md.

  --key-file FILE   file that contains the private key
  --help            print this text
USAGE
}

fail() {
  printf '%s\n' "$@" >&2
  exit 1
}

file="" key_file=""
while (($# > 0)); do
  case $1 in
  --help | -h)
    usage
    exit 0
    ;;
  --key-file)
    [[ -n ${2:-} ]] || fail "$1 needs a value."
    key_file=$2
    shift 2
    ;;
  -*) fail "Unknown option: $1" "./restore.sh --help lists the options." ;;
  *)
    [[ -z $file ]] || fail "Only one file can be restored."
    file=$1
    shift
    ;;
  esac
done
[[ -n $file ]] || fail "Which backup? ./restore.sh --help explains the command."
[[ -f $file && -r $file ]] || fail "The file \"$file\" cannot be read."
[[ -z $key_file || -r $key_file ]] || fail "The file \"$key_file\" cannot be read."

# Paths in the answers count from where the person is, everything else from this folder.
start=$PWD
absolute() { if [[ $1 == /* ]]; then printf '%s' "$1"; else printf '%s/%s' "$start" "$1"; fi; }
file=$(absolute "$file")
if [[ -n $key_file ]]; then key_file=$(absolute "$key_file"); fi
cd "$(dirname "${BASH_SOURCE[0]}")"
umask 077
. deploy/images.sh

docker info >/dev/null 2>&1 || fail "Docker does not answer. Is it running, and may $(id -un) use it?"

# This folder exists as long as a restore is not complete. With "placed" in it the content of the backup is here, and the
# steps that are left can be done or repeated. A step that is done takes its file away.
work=backups/.restore
files=$work/files
checksum=$(cksum <"$file")

# note NAME TEXT: writes it down for a later run, never half of it.
note() {
  echo "$2" >"$work/part"
  mv "$work/part" "$work/$1"
}

open_backup() {
  local path key="" migration engine project volume version image=gopura:local
  rm -rf "$work"
  for path in .env secrets compose.override.yaml; do
    [[ ! -e $path && ! -L $path ]] || fail "There is an installation here already: $path exists." \
      "A restore never replaces one. Use a fresh checkout on a server without an installation."
  done
  if [[ -n $key_file ]]; then
    key=$(<"$key_file")
  else
    [[ -t 0 ]] || fail "--key-file is missing, and nobody can be asked."
    IFS= read -r -s -p "Private key of the backup (it stays invisible): " key || fail "" "Stopped. Nothing has changed."
    echo
  fi

  mkdir -p "$files"
  version=$(checked_out_release) || exit 1
  if [[ -n $version ]]; then
    echo "Checking the signature of Gopura $version, and downloading it."
    image=$(release_image gopura "$version") || fail "Nothing has changed."
    quietly docker pull "$image" || fail "The portal could not be downloaded. Nothing has changed."
  else
    echo "Building the portal. The first time this takes a few minutes."
    # The settings are still in the archive, and Compose wants some.
    quietly env GOPURA_HOST=none GOPURA_CERTIFICATE=none GOPURA_TLS_MIN=none GOPURA_PROXY_USER=none GOPURA_HTTP_PORT=80 \
      GOPURA_HTTPS_PORT=443 GOPURA_SUBNET=198.18.71.0/28 docker compose build gopura ||
      fail "The portal could not be built. Nothing has changed."
  fi

  echo "Opening the backup."
  # Without a log driver nothing of it gets into the logs of Docker. The owner of the files can be another number here.
  {
    printf '%s\n' "$key"
    cat "$file"
  } | docker run --rm --interactive --pull never --log-driver none --network none --read-only --cap-drop ALL \
    "$image" decrypt-backup |
    tar -x -p --no-same-owner -f - -C "$files" || fail "The backup could not be opened, see above. Nothing has changed."
  for path in release .env secrets gopura.dump keycloak.dump; do
    [[ -e $files/$path ]] || fail "This is not a backup of an installation: $path is missing. Nothing has changed."
  done

  migration=$(find migrations -name '[0-9]*' | sort | tail -n 1)
  migration=${migration##*/}
  engine=$(sed -n 's/^FROM .*keycloak:\([0-9.]*\)@.*/\1/p' keycloak/Dockerfile)
  if is_newer "$(sed -n 's/^migration=//p' "$files/release")" "${migration%%_*}" ||
    is_newer "$(sed -n 's/^engine=//p' "$files/release")" "$engine"; then
    fail "The backup is from a newer release than this checkout. Check out that release or a newer one. Nothing has changed."
  fi

  project=${COMPOSE_PROJECT_NAME:-$(sed -n 's/^COMPOSE_PROJECT_NAME=//p' "$files/.env" | tail -n 1)}
  volume=${project:-gopura}_database
  if docker volume inspect "$volume" >/dev/null 2>&1; then
    fail "There is a database of an installation on this server already. A restore never replaces one." \
      "Only if you do not need it: docker volume rm $volume"
  fi
  note placed "$checksum"
}

# Runs a step. Its messages are for a failure.
quietly() {
  "$@" </dev/null >"$work/log" 2>&1 || {
    tail -n 20 "$work/log" >&2
    return 1
  }
}

# is_newer A B: whether version A is newer than B.
is_newer() { [[ $1 != "$2" && $(printf '%s\n' "$1" "$2" | sort -t . -k 1,1n -k 2,2n -k 3,3n | tail -n 1) == "$1" ]]; }

stuck=no
finish() {
  if [[ $stuck == yes ]]; then return; fi
  if [[ -e $work/placed ]]; then
    printf '%s\n' "The restore is not complete, and $work holds the content of the backup unencrypted." \
      "Correct the problem, also in .env, then run the same command again: it goes on where it was." >&2
  else
    rm -rf "$work"
  fi
}

if [[ -e $work/placed && $(<"$work/placed") != "$checksum" ]]; then
  fail "The restore of another file is not complete here. Run ./restore.sh with that file again, or use a fresh checkout."
fi
trap finish EXIT
trap 'exit 1' INT TERM HUP
if [[ -e $work/placed ]]; then echo "Going on with the restore that is not complete."; else open_backup; fi

# Between two runs somebody can have made another installation here.
foreign() {
  stuck=yes
  fail "$1 is not from this restore. A restore never replaces an installation." \
    "Use a fresh checkout for it, and delete $work here: it holds the content of the backup unencrypted."
}
if [[ -e $files/.env ]]; then
  # The proxy ran as the owner of the old folder, which can be another number here. The images are those of this checkout,
  # which can be newer. setup.sh finds both.
  sed -E '/^GOPURA_(PROXY_USER|IMAGE|KEYCLOAK_IMAGE|PULL)=/d' "$files/.env" >"$work/env"
  if [[ -e .env ]]; then cmp -s "$work/env" .env || foreign .env; fi
  mv "$work/env" .env
  rm "$files/.env"
fi
if [[ -e $files/secrets ]]; then
  if [[ ! -e $work/copying ]]; then
    [[ ! -e secrets ]] || foreign secrets
    note copying secrets
  fi
  mkdir -p secrets
  cp -pR "$files/secrets/." secrets/
  rm -rf "$files/secrets"
fi
if [[ -e $files/compose.override.yaml ]]; then
  [[ ! -e compose.override.yaml ]] || foreign compose.override.yaml
  mv "$files/compose.override.yaml" compose.override.yaml
fi
quietly ./setup.sh || fail "The settings of the backup do not work here."

# Only the volume that this restore has made may be filled. The settings can give it any name.
volume=$(docker compose config | sed -n '/^volumes:/,$ { /^  database:/,/^  [^ ]/ s/^    name: //p; }' | tr -d "\"'")
[[ -n $volume ]] || fail "Docker Compose does not tell the name of the database volume."
if [[ -e $work/volume ]]; then
  [[ $(<"$work/volume") == "$volume" ]] ||
    fail "The restore has begun with the volume $(<"$work/volume"), but the settings now name $volume."
elif docker volume inspect "$volume" >/dev/null 2>&1; then
  fail "There is a database of an installation on this server already: the volume $volume. A restore never replaces one."
else
  note volume "$volume"
fi

echo "Bringing back the databases."
quietly docker compose run --rm databases || fail "The database did not start."
for database in gopura keycloak; do
  dump=$files/$database.dump
  if [[ ! -e $dump ]]; then continue; fi
  tables=$(docker compose exec -T postgres psql --username postgres --dbname "$database" --no-align --tuples-only \
    --command "select count(*) from pg_tables where schemaname = 'public'" </dev/null) ||
    fail "The database $database does not answer."
  # Somebody has started the services meanwhile, or the last run ended in the moment after this step.
  if [[ $tables != 0 ]]; then stuck=yes; fi
  [[ $tables == 0 ]] || fail "The database $database has content already, and a restore never replaces it." \
    "If it is not needed: docker compose down --volumes, then delete $work, .env, secrets and compose.override.yaml."
  docker compose exec -T postgres pg_restore --username postgres --dbname "$database" --exit-on-error \
    --single-transaction <"$dump" || fail "The database $database could not be restored."
  rm "$dump"
done

echo "Starting. The first time this takes a few minutes."
# After a failed start Docker does not wait for a portal that has given up waiting for the sign-in engine.
docker compose stop gopura || fail "The portal could not be stopped."
docker compose up --detach --wait || fail "The data is back, but not every service has started." \
  "Look at: docker compose ps, and docker compose logs"
echo
intact=yes
docker compose exec -T gopura /usr/local/bin/gopura check-log </dev/null || intact=no
rm -rf "$work"
[[ $intact == yes ]] ||
  fail "The data is back, but its log is not intact, see \"Check the log\" in docs/operations.md."
cat <<EOT

Restored. Everybody has to sign in again.
  https://$(sed -n 's/^GOPURA_HOST=//p' .env | tail -n 1)

This server does not make backups by itself yet: sudo ./backup.sh --schedule
EOT
