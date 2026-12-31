#!/usr/bin/env bash
# Makes a backup: one encrypted file in backups/ with both databases, the settings and the secrets. Everything keeps
# running meanwhile. Only the private key that setup.sh has shown opens it, with restore.sh.
set -euo pipefail

usage() {
  cat <<'USAGE'
Usage: ./backup.sh [--schedule | --unschedule]

Makes an encrypted backup of this installation in backups/. Copy it to another place: here it is lost together with the
server. Of the earlier ones it keeps 7 daily, 4 weekly and 12 monthly ones, and deletes the others. See "Backup and
restore" in docs/operations.md.

  --schedule     let systemd make a backup every night, and one now. Needs root.
  --unschedule   end that. The backups stay. Needs root.
  --help         print this text
USAGE
}

fail() {
  printf '%s\n' "$@" >&2
  exit 1
}

task=backup
if (($# > 0)); then
  case $1 in
  --schedule | --unschedule) task=${1#--} ;;
  --help | -h)
    usage
    exit 0
    ;;
  *) fail "Unknown option: $1" "./backup.sh --help explains the command." ;;
  esac
  (($# == 1)) || fail "Too many options. ./backup.sh --help explains the command."
fi
cd "$(dirname "${BASH_SOURCE[0]}")"

if [[ $task != backup ]]; then
  [[ -f .env ]] || fail "There is no installation here. Run ./setup.sh first."
  [[ -d /run/systemd/system ]] || fail "This server does not use systemd. Let its own scheduler run $PWD/backup.sh every night."
  [[ $(id -u) == 0 ]] || fail "The timers of the server belong to root: sudo ./backup.sh --$task"
  project=$(sed -n 's/^COMPOSE_PROJECT_NAME=//p' .env | tail -n 1 | tr -d "\"'")
  [[ -z $project || $project =~ ^[a-z0-9][a-z0-9_-]*$ ]] || fail "COMPOSE_PROJECT_NAME in .env is not a name for a project."
  unit=${project:-gopura}-backup
  folder=/etc/systemd/system
  # Another checkout can have the same name.
  if [[ -e $folder/$unit.service ]] && ! grep -qxF "WorkingDirectory=${PWD//%/%%}" "$folder/$unit.service"; then
    fail "$folder/$unit.service belongs to another installation. Nothing has changed."
  fi
fi
if [[ $task == unschedule ]]; then
  [[ -e $folder/$unit.timer ]] || fail "There is no timer for this installation."
  systemctl disable --now "$unit.timer"
  rm -f "$folder/$unit.timer" "$folder/$unit.service"
  systemctl daemon-reload
  echo "From now on nothing makes a backup by itself."
  exit
fi
if [[ $task == schedule ]]; then
  # A percent sign means something to systemd, and in a command a quotation mark, a backslash and a dollar sign too.
  path=${PWD//%/%%}
  [[ $path != *[\"\\\$]* ]] || fail "systemd cannot run a program in $PWD. Use a folder without \" \\ and \$ in its name."
  cat >"$folder/$unit.service" <<EOF
# Made by ./backup.sh --schedule
[Unit]
Description=Backup of Gopura
Wants=network-online.target
After=network-online.target docker.service

[Service]
Type=oneshot
User=$(stat -c %u .env)
WorkingDirectory=$path
ExecStart=/usr/bin/env bash "$path/backup.sh"
# After a night in which the server was off it runs while everything else starts too.
Environment=GOPURA_BACKUP_WAIT=600
Nice=10
IOSchedulingClass=idle
EOF
  cat >"$folder/$unit.timer" <<'EOF'
# Made by ./backup.sh --schedule
[Unit]
Description=Backup of Gopura every night

[Timer]
OnCalendar=*-*-* 04:00
# After a night in which the server was off.
Persistent=true

[Install]
WantedBy=timers.target
EOF
  systemctl daemon-reload
  echo "Making the first one, as the timer will do it."
  if ! systemctl start "$unit.service"; then
    # A log that cannot be confirmed is a reason for more backups, not for none.
    if [[ $(systemctl show --property ExecMainStatus --value "$unit.service") == 2 ]]; then
      echo "Warning: there is a backup, but the log in it could not be confirmed. See: journalctl --unit $unit" >&2
    elif systemctl is-enabled --quiet "$unit.timer"; then
      fail "That did not work. The timer from before stays. The reason: journalctl --unit $unit"
    else
      fail "That did not work, so there is no timer. The reason: journalctl --unit $unit"
    fi
  fi
  systemctl enable --now "$unit.timer"
  echo "From now on there is a backup every night at 04:00, the time of this server. Copy them to another place."
  exit
fi

umask 077

[[ -f .env && -d secrets ]] || fail "There is no installation here. Run ./setup.sh first."
[[ ! -e backups/.restore/placed ]] ||
  fail "A restore is not complete here, so there is not everything to back up yet. Run the same ./restore.sh again."
key=secrets/backup-public-key
[[ -s $key ]] || fail "There is no key for backups yet. Run ./setup.sh in a terminal, it makes one."
# The timer lets it wait for both, and for the end of an update.
SECONDS=0
until [[ ! -e data/update/state ]] && docker compose exec -T postgres pg_isready --quiet --host 127.0.0.1 </dev/null >/dev/null 2>&1; do
  ((SECONDS < ${GOPURA_BACKUP_WAIT:-0})) || break
  sleep 2
done
[[ ! -e data/update/state ]] || fail "An update is not complete here, so nobody knows which version stays. See ./update.sh --help."
docker info >/dev/null 2>&1 || fail "Docker does not answer. Is it running, and may $(id -un) use it?"
[[ -n $(docker compose ps --quiet --status running postgres) ]] ||
  fail "The database does not run. Start it: docker compose up --detach --wait"

mkdir -p backups
# The files of Docker's option --mount cannot have one.
[[ $PWD != *,* ]] || fail "Docker cannot use the folder $PWD. Use one without a comma in its name."
# remove NAME: removes the folder .part.NAME and the container of its trial. As long as the container is there, an empty
# folder stays, so that a later run knows of it.
remove() {
  local container=gopura-backup-trial-$1 left
  docker rm --force --volumes "$container" >/dev/null 2>&1 || true
  rm -rf "backups/.part.$1"
  if ! left=$(docker ps --all --quiet --filter "name=^$container\$") || [[ -n $left ]]; then
    mkdir "backups/.part.$1"
    echo 0 >"backups/.part.$1/pid"
    echo "Warning: the container $container, with a copy of the databases, could not be removed." >&2
    echo "The next backup tries it again. By hand: docker rm --force --volumes $container" >&2
  fi
}
# What a killed run has left. A backup takes less than a day. The last slash matters if the folder is a link.
while IFS= read -r left; do
  pid=$(cat "$left/pid" 2>/dev/null) || pid=""
  if [[ -n $(find "$left" -prune -mtime -1) && (-z $pid || $(ps -p "$pid" -o args= 2>/dev/null) == *backup.sh*) ]]; then continue; fi
  remove "${left##*.}"
done < <(find backups/ -maxdepth 1 -name '.part.*')
work=$(mktemp -d backups/.part.XXXXXX)
# The database in which the backup is tried.
trial=gopura-backup-trial-${work##*.} server=""
# shellcheck disable=SC2329 # The trap calls it.
cleanup() {
  # Whoever presses Ctrl-C twice must not leave the opened backup behind.
  trap '' INT TERM HUP
  # Otherwise it could still start the container after it was removed.
  if [[ -n $server ]]; then
    kill -KILL "$server" 2>/dev/null || true
    # So that the shell does not tell about it.
    wait "$server" 2>/dev/null || true
  fi
  remove "${work##*.}"
}
trap cleanup EXIT
echo $$ >"$work/pid"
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
image=${image:-gopura:local}
# Without a log driver nothing of what comes out gets into the logs of Docker.
portal() {
  docker run --rm --interactive --pull never --log-driver none --network none --read-only --cap-drop ALL "$image" "$@"
}
# The private key is not here, so the backup gets a second one for the trial. It is only in the memory of this script.
trial_key=$(portal new-backup-key </dev/null) && [[ $trial_key == *$'\n'* ]] ||
  fail "The key for the trial could not be made, see above. There is no new backup."

files=(.env secrets)
if [[ -e compose.override.yaml ]]; then files+=(compose.override.yaml); fi
# A linked file goes in with its content.
tar -c -h -f - "${files[@]}" -C "$work" release gopura.dump keycloak.dump |
  portal encrypt-backup "$(<"$key")" "${trial_key#*$'\n'}" >"$work/archive" ||
  fail "The archive could not be made, see above. There is no new backup."
rm "$work"/*.dump

# try_out: opens the archive and restores both databases from it, in a container that nobody else reaches.
try_out() {
  local opened=$PWD/$work/opened name database postgres
  local -a mounts=()
  mkdir "$opened"
  {
    printf '%s\n' "${trial_key%%$'\n'*}"
    cat "$work/archive"
  } | portal decrypt-backup | tar -x -p --no-same-owner -f - -C "$opened" || return 1
  [[ -s $opened/.env && -s $opened/release ]] || return 1

  for name in database-owner database-app database-keycloak; do
    mounts+=(--mount "type=bind,source=$opened/secrets/$name,target=/run/secrets/$name,readonly")
  done
  postgres=$(docker inspect --format '{{.Image}}' "$(docker compose ps --quiet postgres)") || return 1
  # Nothing of it has to survive, so it does not wait for the disk. What it says is only for a failure.
  docker run --name "$trial" --pull never --log-driver none --network none --cap-drop ALL \
    --security-opt no-new-privileges --user 999:999 --read-only --tmpfs /tmp --tmpfs /var/run/postgresql:uid=999,gid=999 \
    --env POSTGRES_HOST_AUTH_METHOD=trust --env POSTGRES_INITDB_ARGS=--no-sync \
    --env GOPURA_OWNER_PASSWORD_FILE=/run/secrets/database-owner --env GOPURA_APP_PASSWORD_FILE=/run/secrets/database-app \
    --env KEYCLOAK_PASSWORD_FILE=/run/secrets/database-keycloak "${mounts[@]}" \
    --mount "type=bind,source=$PWD/deploy/postgres/init.sh,target=/docker-entrypoint-initdb.d/init.sh,readonly" \
    "$postgres" -c fsync=off -c synchronous_commit=off -c full_page_writes=off </dev/null >"$work/log" 2>&1 &
  server=$!
  # Only the final server listens on TCP, not the one that prepares the empty volume.
  SECONDS=0
  until docker exec "$trial" pg_isready --quiet --host 127.0.0.1 2>/dev/null; do
    if ((SECONDS < 300)) && kill -0 "$server" 2>/dev/null; then
      sleep 0.5
      continue
    fi
    {
      echo "The database for the trial did not start:"
      tail -n 20 "$work/log"
    } >&2
    return 1
  done
  for database in gopura keycloak; do
    docker exec --interactive "$trial" pg_restore --username postgres --dbname "$database" --exit-on-error \
      --single-transaction <"$opened/$database.dump" || return 1
  done

  # Signatures of another key are normal after a replaced one, and the portal reports them itself.
  docker run --rm --pull never --log-driver none --network "container:$trial" --read-only --cap-drop ALL \
    --env 'GOPURA_DATABASE_URL=postgres://gopura_app@127.0.0.1:5432/gopura?sslmode=disable' \
    --env GOPURA_DATABASE_PASSWORD_FILE=/run/secrets/database-app --env GOPURA_KEY_FILE=/run/secrets/portal-key \
    --mount "type=bind,source=$opened/secrets/database-app,target=/run/secrets/database-app,readonly" \
    --mount "type=bind,source=$opened/secrets/portal-key,target=/run/secrets/portal-key,readonly" \
    "$image" check-log --any-key </dev/null >"$work/log" 2>&1 || intact=no
}
echo "Trying to restore it."
intact=yes
try_out || fail "The backup could not be restored for a try, see above. There is no new backup."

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
if [[ $intact == no ]]; then
  printf '%s\n' "Made $file, but the log in it could not be confirmed:" "$(<"$work/log")" \
    "Do not delete earlier backups. See \"Check the log\" in docs/operations.md." >&2
  exit 2
fi

# days YEAR MONTH DAY: the number of the day, as astronomers count. That of a Monday can be divided by 7.
days() {
  local shift=$(((14 - 10#$2) / 12)) year month
  year=$((10#$1 + 4800 - shift)) month=$((10#$2 + 12 * shift - 3))
  echo $((10#$3 + (153 * month + 2) / 5 + 365 * year + year / 4 - year / 100 + year / 400 - 32045))
}
# Deletes earlier backups, except the last one of each of the 7 newest days, 4 newest weeks and 12 newest months that have
# one. All of the newest day stay too, for example the one from before an update.
thin_out() {
  local digit='[0-9]' old name day newest="" last_day="" last_week="" last_month="" daily=0 weekly=0 monthly=0 keep
  while IFS= read -r old; do
    name=${old##*/gopura-} keep=no
    day=$(days "${name:0:4}" "${name:5:2}" "${name:8:2}")
    newest=${newest:-$day}
    if [[ ${old##*/} == "${file##*/}" || $day == "$newest" ]]; then keep=yes; fi
    if [[ $day != "$last_day" && $daily -lt 7 ]]; then
      last_day=$day daily=$((daily + 1)) keep=yes
    fi
    if [[ $((day / 7)) != "$last_week" && $weekly -lt 4 ]]; then
      last_week=$((day / 7)) weekly=$((weekly + 1)) keep=yes
    fi
    if [[ ${name:0:7} != "$last_month" && $monthly -lt 12 ]]; then
      last_month=${name:0:7} monthly=$((monthly + 1)) keep=yes
    fi
    if [[ $keep == no ]]; then
      rm -f "backups/${old##*/}"
      echo "Deleted the earlier backup ${old##*/}."
    fi
  done < <(find backups/ -maxdepth 1 -type f \
    -name "gopura-$digit$digit$digit$digit-$digit$digit-$digit${digit}T$digit$digit-$digit$digit-$digit${digit}Z.tar.age" | sort -r)
}
thin_out
echo "Made $file ($(du -h "$file" | cut -f 1)). Copy it to another place."
