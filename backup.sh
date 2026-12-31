#!/usr/bin/env bash
# Makes a backup: one encrypted file in backups/ with both databases, the settings and the secrets. Everything keeps
# running meanwhile. Only the private key that setup.sh has shown opens it, with restore.sh.
set -euo pipefail

usage() {
  cat <<'USAGE'
Usage: ./backup.sh

Makes an encrypted backup of this installation in backups/. Copy it to another place: here it is lost together with the
server. See "Backup and restore" in docs/operations.md.

  --help   print this text
USAGE
}

fail() {
  printf '%s\n' "$@" >&2
  exit 1
}

if (($# > 0)); then
  case $1 in
  --help | -h)
    usage
    exit 0
    ;;
  *) fail "Unknown option: $1" "./backup.sh --help explains the command." ;;
  esac
fi
cd "$(dirname "${BASH_SOURCE[0]}")"
umask 077

[[ -f .env && -d secrets ]] || fail "There is no installation here. Run ./setup.sh first."
[[ ! -e backups/.restore/placed ]] ||
  fail "A restore is not complete here, so there is not everything to back up yet. Run the same ./restore.sh again."
key=secrets/backup-public-key
[[ -s $key ]] || fail "There is no key for backups yet. Run ./setup.sh in a terminal, it makes one."
docker info >/dev/null 2>&1 || fail "Docker does not answer. Is it running, and may $(id -un) use it?"
[[ -n $(docker compose ps --quiet --status running postgres) ]] ||
  fail "The database does not run. Start it: docker compose up --detach --wait"

mkdir -p backups
# What a killed run has left. A backup takes less than a day.
find backups -maxdepth 1 -name '.part.*' -mtime +0 -exec rm -rf {} +
work=$(mktemp -d backups/.part.XXXXXX)
trap 'rm -rf "$work"' EXIT
trap 'exit 1' INT TERM HUP

# dump DATABASE TABLE...: writes a database without the content of those tables.
dump() {
  local database=$1 table
  local -a without=()
  shift
  for table in "$@"; do without+=("--exclude-table-data=public.$table"); done
  docker compose exec -T postgres pg_dump --username postgres --format custom "${without[@]}" "$database" \
    </dev/null >"$work/$database.dump"
}

# At the same time, so that both are from the same moment, except for a fraction of a second. Sessions stay out:
# otherwise a restore would bring back one that has ended since.
dump gopura session &
portal=$!
dump keycloak offline_user_session offline_client_session &
engine=$!
failed=""
wait "$portal" || failed=yes
wait "$engine" || failed=yes
[[ -z $failed ]] || fail "The databases could not be read, see above. There is no new backup."

# An older release must not try to restore this.
migration=$(find migrations -name '[0-9]*' | sort | tail -n 1)
migration=${migration##*/}
{
  echo "migration=${migration%%_*}"
  sed -n 's/^FROM .*keycloak:\([0-9.]*\)@.*/engine=\1/p' keycloak/Dockerfile
} >"$work/release"

image=$(sed -n 's/^GOPURA_IMAGE=//p' .env | tail -n 1)
files=(.env secrets)
if [[ -e compose.override.yaml ]]; then files+=(compose.override.yaml); fi
# A linked file goes in with its content. Without a log driver nothing of it gets into the logs of Docker.
tar -c -h -f - "${files[@]}" -C "$work" release gopura.dump keycloak.dump |
  docker run --rm --interactive --pull never --log-driver none --network none --read-only --cap-drop ALL \
    "${image:-gopura:local}" \
    encrypt-backup "$(<"$key")" >"$work/archive" || fail "The archive could not be made, see above. There is no new backup."

file=backups/gopura-$(date -u +%Y-%m-%dT%H-%M-%SZ).tar.age
mv "$work/archive" "$file"
# For the portal, which says when the last one is too old. It runs as another user.
if mkdir -p data/status && chmod 755 data/status && date -u +%Y-%m-%dT%H:%M:%SZ >"$work/status"; then
  chmod 644 "$work/status"
  mv -f "$work/status" data/status/backup
else
  echo "Warning: the folder data/status cannot be written, so the portal does not know about this backup." >&2
  echo "Make it yours: sudo chown $(id -u) data/status" >&2
fi
echo "Made $file ($(du -h "$file" | cut -f 1)). Copy it to another place."
