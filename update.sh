#!/usr/bin/env bash
# Brings the installation to a newer release, all parts together, and goes back by itself if that does not work.
#
# It works in two parts. The first one, from the installed release, only finds the new one and checks its signature. Then
# the script of the new release does the rest, as a copy in data/update/, because the checkout changes meanwhile.
set -euo pipefail

usage() {
  cat <<'USAGE'
Usage: ./update.sh [OPTION...]

Updates this installation to the newest release: portal, sign-in engine, database and proxy. If the new version does not
become healthy, the old one comes back with its data. See "Update" in docs/operations.md.

  --check           only tell whether there is an update
  --prefetch        check everything and download it, for a short interruption later
  --version X.Y.Z   a certain newer release
  --yes             ask nothing, for scheduled runs
  --skip-backup     without a backup before, asks for a confirmation
  --no-cleanup      keep the images of older releases
  --help            print this text

It ends with 0 if the installation is current, 1 if it stopped before any change, 2 if it went back to the old version, 3 if
somebody has to act, and with --check 10 if there is an update.
USAGE
}

fail() {
  printf '%s\n' "$@" >&2
  exit 1
}

# is_newer A B: whether version A is newer than B.
is_newer() { [[ $1 != "$2" && $(newest "$1" "$2") == "$1" ]]; }
newest() { printf '%s\n' "$@" | sort -t . -k 1,1n -k 2,2n -k 3,3n | tail -n 1; }

# setting NAME: a value of .env.
setting() { sed -n "s/^$1=//p" .env | tail -n 1; }

# confirm QUESTION: ends the script unless a person agrees.
confirm() {
  local answer=""
  [[ -t 0 ]] || fail "Nobody can be asked. --yes updates without a question."
  read -r -p "$1 [y/N] " answer || true
  [[ $answer == [yY] || $answer == [yY][eE][sS] ]] || fail "Stopped. Nothing has changed."
}

only_check=no only_prefetch=no wanted="" yes=no skip_backup=no cleanup=yes
given=("$@")
while (($# > 0)); do
  case $1 in
  --help | -h)
    usage
    exit 0
    ;;
  --check) only_check=yes ;;
  --prefetch) only_prefetch=yes ;;
  --version)
    [[ ${2:-} =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || fail "--version needs a version, for example 1.2.3."
    wanted=$2
    shift
    ;;
  --yes) yes=yes ;;
  --skip-backup) skip_backup=yes ;;
  --no-cleanup) cleanup=no ;;
  *) fail "Unknown option: $1" "./update.sh --help lists the options." ;;
  esac
  shift
done
[[ $yes == no || $skip_backup == no ]] || fail "--skip-backup needs somebody who confirms it, so it does not go with --yes."

# What an update needs to go back after an interruption. "state" exists as long as it is not decided which version stays:
#   changed    the database is as it was
#   copied     the new version may have changed it, and nobody could sign in yet
#   open       the new version works, and people may have used it
#   back       the database is being brought back, so it may be half of one
#   restored   the way back has brought back the database
work=data/update

first_part() {
  local current="" to tags
  cd "$(dirname "${BASH_SOURCE[0]}")"
  umask 077
  . deploy/images.sh
  [[ -f .env && -d secrets ]] || fail "There is no installation here. Run ./setup.sh first."
  # Otherwise files of the checkout would change their owner.
  [[ -O .env ]] || fail "Run this as the owner of .env."
  if [[ -s $work/pid && $(ps -p "$(<"$work/pid")" -o args= 2>/dev/null) == *update.sh* ]]; then fail "Another update runs already."; fi
  if [[ -e $work/state && ($only_check == yes || $only_prefetch == yes) ]]; then
    fail "The last update was interrupted. Run ./update.sh first, it ends it."
  fi
  if [[ $only_check == no ]]; then
    mkdir -p "$work"
    # The second part and every step hold this too. So if a run was killed, its last step does not get in the way.
    if command -v flock >/dev/null; then
      exec 9>"$work/lock"
      if ! flock --nonblock 9; then
        echo "Waiting for the last step of an earlier run."
        flock --timeout 900 9 || fail "It does not end. Look for it: ps -ef | grep docker"
      fi
    fi
    echo $$ >"$work/pid"
    if [[ -e $work/state ]]; then
      echo "The last update was interrupted."
      GOPURA_UPDATE_TO=back exec bash "$work/update.sh" ${given[@]+"${given[@]}"}
    fi
    # It was decided, but the run ended before it had removed the copy of the database.
    if [[ -e $work/volume ]]; then forget_copy; fi
  fi

  if [[ $(setting GOPURA_IMAGE) =~ :([0-9]+\.[0-9]+\.[0-9]+)(@.*)?$ ]]; then current=${BASH_REMATCH[1]}; fi
  [[ -n $current ]] || fail "The images of this installation were built here, not downloaded with a release." \
    "This script updates only releases. See \"Update\" in docs/operations.md."
  [[ $(git rev-parse --verify --quiet "refs/tags/v$current^{commit}") == "$(git rev-parse HEAD)" ]] ||
    fail "This installation runs $current, but the checkout is something else. Check out v$current first: git checkout v$current"
  tags=$(git ls-remote --tags --refs origin 'refs/tags/v*') || fail "The releases cannot be looked up, see above. Nothing has changed."
  tags=$(sed -n -E 's|^.*refs/tags/v([0-9]+\.[0-9]+\.[0-9]+)$|\1|p' <<<"$tags")
  if [[ -n $wanted ]]; then
    to=$wanted
    [[ $to == "$current" ]] || is_newer "$to" "$current" ||
      fail "$to is older than the installed $current. The way back is a backup, see \"Restore\" in docs/operations.md."
    grep -qxF "$to" <<<"$tags" || fail "There is no release $to."
  else
    # shellcheck disable=SC2086 # Every word is a version.
    to=$(newest "$current" $tags)
  fi
  if [[ $to == "$current" ]]; then
    echo "Gopura $current is current."
    exit 0
  fi
  if [[ $only_check == yes ]]; then
    echo "Gopura $to is there. This installation runs $current."
    exit 10
  fi

  git -c gc.auto=0 -c maintenance.auto=false fetch --quiet --force --no-tags origin "refs/tags/v$to:refs/tags/v$to" || fail "The release $to could not be downloaded. Nothing has changed."
  check_tag "$to" || fail "Nothing has changed."
  # Those of an earlier update must never be used for this one.
  rm -f "$work/images.sh" "$work/update.sh"
  git show "v$to:deploy/images.sh" >"$work/images.sh" || fail "The release $to cannot be read. Nothing has changed."
  git show "v$to:update.sh" >"$work/update.sh" || fail "The release $to cannot be read. Nothing has changed."
  GOPURA_UPDATE_TO=$to exec bash "$work/update.sh" ${given[@]+"${given[@]}"}
}

# ---- From here on it is the script of the new release, and runs from data/update/.

# Runs a step. Its messages are for a failure.
quietly() {
  "$@" </dev/null >"$work/log" 2>&1 || {
    tail -n 20 "$work/log" >&2
    return 1
  }
}

# note NAME TEXT: writes it down for a later run, never half of it, and so that it survives a loss of power.
note() {
  printf '%s\n' "$2" >"$work/part" && sync && mv "$work/part" "$work/$1" && sync
}

# write_env FILE: replaces .env, which can be a link, by this file. Every step counts, also where "set -e" is off.
write_env() {
  local path
  if cmp -s "$1" .env; then return; fi
  path=$(readlink -f .env) && cat "$1" >"$path.update" && chmod 600 "$path.update" && mv "$path.update" "$path"
}

# What has changed since the installed release, from the changelog of the new one.
notes() {
  git show "v$to:CHANGELOG.md" | awk -v to="## [$to]" -v from="## [$from]" '
    index($0, from) == 1 || /^\[[^]]*\]: / { found = 0; over = 1 }
    index($0, to) == 1 && !over { found = 1 }
    found'
}

look() {
  local oldest text
  oldest=$(git show "v$to:deploy/update-from")
  if is_newer "$oldest" "$from"; then
    fail "Gopura $to can only follow $oldest or newer. Install that first: ./update.sh --version $oldest"
  fi
  text=$(notes)
  printf '%s\n\n%s\n\n' "Gopura $to follows $from." "$text"
  if [[ $yes == yes && $text == *"### Before you update"* ]]; then
    fail "Somebody has to do something before this update, see \"Before you update\" above. After that run ./update.sh without --yes."
  fi
  if [[ $only_prefetch == no && $yes == no ]]; then confirm "Update now? People cannot sign in for about two minutes."; fi
}

disk() { df -Pk "$1" | awk 'NR == 2 { print $1, $NF }'; }

# enough FOLDER KILOBYTES: whether the disk of this folder has room.
enough() {
  local free
  free=$(df -Pk "$1" | awk 'NR == 2 { print $4 }')
  ((free >= $2)) || fail "The update needs $(($2 / 1024)) MB on the disk of $1, and $((free / 1024)) MB are free. Nothing has changed."
}

# Prints a file of yours in a place into which the release brings one. "git checkout" would replace it.
in_the_way() {
  local file part
  while IFS= read -r -d '' file; do
    part=$file
    if [[ -e $file || -L $file ]]; then echo "$file"; fi
    # A file of yours can also be in the place of a folder.
    while [[ $part == */* ]]; do
      part=${part%/*}
      # Git would also replace a link to a folder.
      if [[ -L $part || (-e $part && ! -d $part) ]] && ! git ls-files --error-unmatch -- "$part" >/dev/null 2>&1; then
        echo "$part"
      fi
    done
  done < <(git diff -z --name-only --no-renames --diff-filter=A HEAD "v$to")
}

# The volume with the database, as the running container has it. The settings can give it any name.
database_volume() {
  docker inspect --format '{{range .Mounts}}{{if eq .Destination "/var/lib/postgresql"}}{{.Type}} {{.Name}}{{end}}{{end}}' \
    "$(docker compose ps --quiet postgres)" | sed -n 's/^volume //p'
}

preflight() {
  local version architecture changed services service size docker_folder env yours
  echo "Checking this installation."
  version=$(docker version --format '{{.Server.Version}}') || fail "Docker does not answer. Is it running, and may $(id -un) use it?"
  if [[ $version =~ ^([0-9]+)\. ]] && ((BASH_REMATCH[1] < 28)); then fail "Docker $version is too old, 28 is needed."; fi
  architecture=$(docker version --format '{{.Server.Arch}}')
  [[ $architecture == amd64 || $architecture == arm64 ]] || fail "There are no images for $architecture."

  changed=$(git status --porcelain --untracked-files=no)
  [[ -z $changed ]] || fail "These files are not as in the release, and the update would lose the changes:" "$changed" \
    "Your own additions belong in compose.override.yaml. Without them: git checkout ."
  yours=$(in_the_way)
  [[ -z $yours ]] || fail "The release brings files to places where there is something of yours. Move it away:" "$yours"
  env=$(readlink -f .env)
  [[ -w $(dirname "$env") ]] || fail "The folder of $env cannot be written, and the update has to replace that file."

  services=$(docker compose ps --format '{{.Service}} {{.State}} {{.Health}}')
  for service in proxy gopura keycloak postgres; do
    grep -qx "$service running healthy" <<<"$services" ||
      fail "The service $service is not healthy, so nobody could tell what the update has done. See \"Find out what is wrong\" in docs/operations.md."
  done
  if grep -q "^emergency running" <<<"$services"; then fail "The administration for emergencies is open. Close it first."; fi
  # What is wrong already would look like a fault of the new version.
  works Database Sign-in Entrance || fail "This installation has a problem, see above. Solve it before the update."

  [[ -n $(database_volume) ]] || fail "The database is not in a volume of Docker, so it could not be brought back."

  # Copies of the database for a short time: the backup and its trial in backups/, the database of that trial, and the one
  # for the way back. "du" complains about files that end meanwhile.
  size=$(docker compose exec -T postgres du -sk /var/lib/postgresql </dev/null 2>/dev/null | cut -f 1) || true
  [[ $size =~ ^[0-9]+$ ]] || fail "The size of the database cannot be found out. Nothing has changed."
  docker_folder=$(docker info --format '{{.DockerRootDir}}')
  # It cannot always be seen, but its disk can.
  while [[ ! -d $docker_folder ]]; do docker_folder=$(dirname "$docker_folder"); done
  if [[ $(disk "$docker_folder") == "$(disk .)" ]]; then
    enough . $((3584 * 1024 + 4 * size))
  else
    enough "$docker_folder" $((3 * 1024 * 1024 + 2 * size))
    enough . $((512 * 1024 + 2 * size))
  fi
}

prefetch() {
  local other
  echo "Checking the signatures."
  image=$(release_image gopura "$to") || fail "Nothing has changed."
  keycloak_image=$(release_image gopura-keycloak "$to") || fail "Nothing has changed."
  echo "Downloading, while $from keeps running."
  while IFS= read -r other; do
    quietly docker pull "$other" || fail "$other could not be downloaded. Nothing has changed."
  done < <(printf '%s\n' "$image" "$keycloak_image" && git show "v$to:compose.yaml" | sed -n 's/^ *image: \([^$ ]*@sha256:[0-9a-f]*\)$/\1/p' | sort -u)
}

# From the first change on the end of this script brings the old version back, unless the new one works.
configure() {
  echo "Changing the configuration."
  cat .env >"$work/env"
  # setup.sh derives it from other files, each release in its own way.
  cat secrets/keycloak.conf >"$work/keycloak.conf"
  note previous "$(git rev-parse HEAD)"
  # A broken release must not be asked for these on the way back.
  note project "$(docker compose config | sed -n 's/^name: //p' | tr -d "\"'")"
  note volume "$(database_volume)"
  note postgres "$(docker inspect --format '{{.Image}}' "$(docker compose ps --quiet postgres)")"
  [[ -n $(<"$work/project") && -n $(<"$work/volume") && -n $(<"$work/postgres") ]]
  export_project
  back=yes
  note state changed
  check_out "v$to"
  sed -E "s|^GOPURA_IMAGE=.*|GOPURA_IMAGE=$image|; s|^GOPURA_KEYCLOAK_IMAGE=.*|GOPURA_KEYCLOAK_IMAGE=$keycloak_image|" \
    "$work/env" >"$work/new_env"
  write_env "$work/new_env"
  # Adds what is new in this release.
  quietly ./setup.sh
}

# A later run may come from another shell, where the name of the project was not set.
export_project() {
  COMPOSE_PROJECT_NAME=$(<"$work/project")
  export COMPOSE_PROJECT_NAME
}

# The services read files of the checkout as users of their own, so everybody may read these.
check_out() { (umask 022 && quietly git checkout --quiet --force --detach "$1"); }

# Every container of this installation, also one that the new release does not know any more. The database is the last.
# A copy of a database that still runs would be worthless, so every step counts, also where "set -e" is off.
stop_all() {
  local all database
  local -a ours=(docker ps --quiet --filter "label=com.docker.compose.project=$(<"$work/project")")
  # A copy that goes on although its run was killed.
  quietly docker rm --force "$(copier)" || return 1
  database=$("${ours[@]}" --filter label=com.docker.compose.service=postgres) && all=$("${ours[@]}") || return 1
  all=$(grep -vxF "${database:-none}" <<<"$all" || true)
  # shellcheck disable=SC2086 # Every word is a container.
  if [[ -n $all ]]; then quietly docker stop --timeout 60 $all || return 1; fi
  # shellcheck disable=SC2086
  if [[ -n $database ]]; then quietly docker stop --timeout 120 $database || return 1; fi
  all=$("${ours[@]}") && [[ -z $all ]]
}

copier() { echo "$(<"$work/project")-update-copy"; }

# copy FROM TO: makes the volume TO equal to FROM. A new volume takes the owner of the folder in the image.
copy() {
  # Docker would make an empty one without a word, and the copy of nothing would be the end of the database.
  quietly docker volume inspect "$1" || return 1
  # shellcheck disable=SC2016 # The shell in the container expands it.
  quietly docker run --rm --name "$(copier)" --pull never --network none --cap-drop ALL --read-only --user 999:999 --entrypoint bash \
    --mount "type=volume,source=$1,target=/from,readonly" --mount "type=volume,source=$2,target=/var/lib/postgresql" \
    "$(<"$work/postgres")" \
    -euo pipefail -c '
      [[ -n $(find /from -maxdepth 4 -name PG_VERSION -print -quit) ]] || { echo "There is no database in the volume."; exit 1; }
      find /var/lib/postgresql -mindepth 1 -delete; cp -a /from/. /var/lib/postgresql/; sync -f /var/lib/postgresql'
}

# works CHECK...: whether these checks of the doctor find no problem. The portal needs a moment after its start.
works() {
  local check answer all
  for _ in {1..30}; do
    all=yes answer=$(docker compose run --rm --no-deps -T gopura doctor </dev/null 2>/dev/null || true)
    for check in "$@"; do grep -q "^ok *$check:" <<<"$answer" || all=no; done
    if [[ $all == yes ]]; then return; fi
    sleep 2
  done
  printf '%s\n' "$answer" >&2
  return 1
}

# The proxy comes last: nobody can sign in before the new version is checked, because the way back loses what they do.
switch() {
  local volume
  volume=$(<"$work/volume")
  echo "Stopping $from. From now on nobody can sign in."
  SECONDS=0
  stop_all
  copy "$volume" "${volume}_before_update"
  note state copied
  echo "Starting $to."
  quietly docker compose up --detach --wait --wait-timeout 600 --remove-orphans gopura keycloak
  works Database Sign-in
  note since "$(date)"
  note state open
  quietly docker compose up --detach --wait --wait-timeout 120
  works Entrance
  rm "$work/state"
}

# Brings the old version back. If it is interrupted too, the next run does it again from the beginning.
go_back() {
  echo "Going back to the version from before." >&2
  export_project
  case $(<"$work/state") in
  changed) ;;
  # Docker does not wait for a portal that has given up waiting for the sign-in engine.
  restored) stop_all || return 1 ;;
  copied | open | back)
    # From here on the database can be half of one, so nobody may take it for the one of a working version.
    note state back && stop_all && copy "$(<"$work/volume")_before_update" "$(<"$work/volume")" && note state restored || return 1
    ;;
  *)
    echo "$work/state is damaged, so nobody knows whether the new version has changed the database." >&2
    return 1
    ;;
  esac
  write_env "$work/env" || return 1
  if ! cmp -s "$work/keycloak.conf" secrets/keycloak.conf; then cat "$work/keycloak.conf" >secrets/keycloak.conf || return 1; fi
  # Nothing of anybody is lost: the files were those of the release.
  check_out "$(<"$work/previous")" || return 1
  quietly docker compose up --detach --wait --wait-timeout 600 --remove-orphans || return 1
  rm "$work/state"
  forget_copy
}

forget_copy() {
  local copy
  copy=$(<"$work/volume")_before_update
  if docker volume inspect "$copy" >/dev/null 2>&1; then
    docker volume rm "$copy" >/dev/null || echo "Warning: the volume $copy, a copy of the old database, could not be removed." >&2
  fi
  rm -f "$work/env" "$work/new_env" "$work/keycloak.conf" "$work/previous" "$work/project" "$work/postgres" "$work/since"
  # The last one, because the next run finds by it that something is left.
  rm -f "$work/volume"
}

# Whether the proxy runs, so that people can sign in.
is_open() {
  [[ -n $(docker ps --quiet --filter "label=com.docker.compose.project=$(<"$work/project")" --filter label=com.docker.compose.service=proxy) ]]
}

# Ends an update that was interrupted.
resume() {
  back=yes
  # Somebody can have started the services by hand instead of running this script.
  if [[ $(<"$work/state") == copied ]] && is_open; then
    note since "$(date)"
    note state open
  fi
  if [[ $(<"$work/state") != open ]]; then exit; fi
  # Whoever has signed in since then would lose what they have done.
  back=no
  export_project
  # The interruption may have come before the proxy started.
  quietly docker compose up --detach --wait --wait-timeout 600 --remove-orphans || true
  if works Database Sign-in Entrance; then
    rm "$work/state"
    set +e
    forget_copy
    echo "The new version works, so it stays."
    exit 0
  fi
  echo "The new version runs since $(<"$work/since"), but it has a problem, see above." >&2
  if [[ -t 0 && $yes == no ]]; then
    local answer=""
    read -r -p "Go back to the old version? Everything that has happened since then is lost. [y/N] " answer || true
    if [[ $answer == [yY] || $answer == [yY][eE][sS] ]]; then
      back=yes
      exit
    fi
  fi
  printf '%s\n' "Solve the problem and run ./update.sh again, then the new version stays." \
    "Or run it in a terminal without --yes and go back." >&2
  exit 3
}

clean_up() {
  local name id keep
  for name in gopura gopura-keycloak; do
    keep=$(docker image inspect --format '{{.Id}}' "$image" "$keycloak_image" "$old_image" "$old_keycloak_image" 2>/dev/null || true)
    while IFS= read -r id; do
      if [[ -n $id ]] && ! grep -qxF "$id" <<<"$keep"; then
        docker image rm "$id" >/dev/null 2>&1 || echo "Warning: the old image $id could not be removed." >&2
      fi
    done < <(docker image ls --quiet --no-trunc --filter "reference=$release_images/$name" | sort -u)
  done
}

# shellcheck disable=SC2329 # The trap calls it.
interrupted() {
  if [[ -e $work/state && $(<"$work/state") == open ]]; then
    # People may have used the new version.
    back=no
    echo "Interrupted before the last check. Run ./update.sh again, it ends the update." >&2 || true
    exit 3
  fi
  exit 1
}

# shellcheck disable=SC2329 # The trap calls it.
finish() {
  local code=$?
  # Also without a terminal, or without anybody who reads what this prints, the old version has to come back.
  trap '' INT TERM HUP PIPE
  set +e
  if [[ $back == yes && -e $work/state ]]; then
    echo "The update did not work, see above." >&2 || {
      # Nobody reads any more. The old Bash of macOS keeps what it could not write, and would put it into the next file.
      exec >/dev/null 2>&1
      echo
    }
    if go_back; then
      echo "The old version runs again, with its data." >&2
      code=2
    else
      printf '%s\n' "The old version could not be brought back, see above. Its data is safe." \
        "Correct the problem, then run ./update.sh again. Change nothing else, and do not delete data/update." >&2
      code=3
    fi
  fi
  rm -f "$work/pid" "$work/part" "$work/log"
  exit "$code"
}

second_part() {
  cd "$(dirname "${BASH_SOURCE[0]}")/../.."
  umask 077
  # shellcheck source=deploy/images.sh
  . "$work/images.sh"
  trap finish EXIT
  trap interrupted INT TERM HUP
  # If nobody reads the output any more, that is no reason to stop where it happens to be.
  trap '' PIPE
  if [[ $to == back ]]; then resume; fi

  old_image=$(setting GOPURA_IMAGE) old_keycloak_image=$(setting GOPURA_KEYCLOAK_IMAGE)
  from=${old_image%@*}
  from=${from##*:}
  look
  preflight
  prefetch
  if [[ $only_prefetch == yes ]]; then
    echo "Everything for $to is here. Nothing has changed. The update: ./update.sh --version $to"
    exit
  fi
  if [[ $skip_backup == yes ]]; then
    confirm "Really without a backup? If this server breaks meanwhile, the newest one is all you have."
  else
    ./backup.sh || fail "Without a good backup there is no update. $from keeps running."
  fi
  configure
  switch
  # The new version stays. Nothing that fails from here on, not even a message, changes that.
  set +e
  echo "Gopura $to works. The interruption took $SECONDS seconds."
  forget_copy
  if [[ $cleanup == yes ]]; then clean_up; fi
  echo "This installation runs Gopura $to."
  exit 0
}

to=${GOPURA_UPDATE_TO:-}
# Whether the end of the script brings the old version back.
back=no
from="" image="" keycloak_image="" old_image="" old_keycloak_image=""
if [[ -z $to ]]; then first_part; else second_part; fi
