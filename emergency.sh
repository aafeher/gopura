#!/usr/bin/env bash
# Opens the administration of the sign-in engine for an emergency. It makes an administrator with all rights and starts a
# second engine that only this server can reach. When it ends, both are gone. It can be run again after an interruption:
# every run removes the accounts of all earlier ones.
set -euo pipefail

usage() {
  cat <<'USAGE'
Usage: ./emergency.sh [--port PORT]

Opens the administration of the sign-in engine on this server until Ctrl C, with an account that exists only so long.
See "No administrator can sign in" in docs/operations.md.

  --port PORT   port on 127.0.0.1, 8090 by default
  --help        print this text
USAGE
}

fail() {
  printf '%s\n' "$@" >&2
  exit 1
}

port=8090
while (($# > 0)); do
  case $1 in
  --help | -h)
    usage
    exit 0
    ;;
  --port)
    port=${2:-}
    if [[ ! $port =~ ^[1-9][0-9]{3,4}$ ]] || ((port < 1024 || port > 65535)); then
      fail "--port needs a number from 1024 to 65535."
    fi
    shift 2
    ;;
  *) fail "Unknown option: $1" "./emergency.sh --help lists the options." ;;
  esac
done
export GOPURA_EMERGENCY_PORT=$port
cd "$(dirname "${BASH_SOURCE[0]}")"
umask 077

docker info >/dev/null 2>&1 || fail "Docker does not answer. Is it running, and may $(id -un) use it?"
[[ -f .env && -s secrets/keycloak.conf ]] || fail "There is no installation here. Run ./setup.sh first."
engine() { docker compose ps --quiet emergency 2>/dev/null; }
[[ -z $(engine) ]] || fail "The administration is open already, or an earlier run was killed." \
  "If nobody uses it: docker compose stop emergency, then run ./emergency.sh again."

work=$(mktemp -d)
step="" made=""

# Runs a step in a process group of its own, so that Ctrl C ends it only when we want. Its messages are for a failure.
run() {
  set -m
  "$@" </dev/null >"$work/log" 2>&1 &
  step=$!
  set +m
  local code=0
  wait "$step" || code=$?
  step=""
  return "$code"
}

random() { od -An -N"$1" -tx1 /dev/urandom | tr -d ' \n'; }

# Starts the second engine, or waits for it.
start() { run docker compose up --detach --wait emergency; }

# Makes the administrator $1 with the password in ACCOUNT_PASSWORD.
make_account() {
  made=yes
  run docker compose run --rm --env ACCOUNT_PASSWORD keycloak bootstrap-admin user --optimized --no-prompt \
    --username "$1" --password:env ACCOUNT_PASSWORD
}

# Removes every account that this script has made. It signs in with a new one, because the person may have changed the
# password of theirs, and removes that one last.
# shellcheck disable=SC2329 # finish calls it.
remove_accounts() {
  local name container
  name=emergency-$(random 4)
  ACCOUNT_PASSWORD=$(random 16)
  export ACCOUNT_PASSWORD
  # An engine that does not run cannot remove an account either, so it comes first.
  start && make_account "$name" || return
  container=$(engine)
  # shellcheck disable=SC2016 # The shell in the container expands them.
  run docker exec --env ACCOUNT_PASSWORD "$container" bash -euo pipefail -c '
    export KC_CLI_PASSWORD=$ACCOUNT_PASSWORD
    admin() { /opt/keycloak/bin/kcadm.sh "$@" --config /tmp/emergency; }
    admin config credentials --server http://localhost:8080 --realm master --user "$1"
    accounts=$(admin get users --target-realm master --query search=emergency- --query max=1000 \
      --fields id,username --format csv --noquotes)
    own=""
    while IFS=, read -r id name; do
      case $name in
      "$1") own=$id ;;
      emergency-*) admin delete "users/$id" --target-realm master ;;
      esac
    done <<<"$accounts"
    [[ -n $own ]]
    admin delete "users/$own" --target-realm master
  ' - "$name"
}

# shellcheck disable=SC2329 # The trap calls it.
finish() {
  local code=$?
  # Nothing may stop the cleaning: no second signal, no failed step, and no terminal that has disappeared.
  set +e
  trap '' INT TERM HUP PIPE
  if [[ -n $step ]]; then
    kill -- "-$step" 2>/dev/null
    wait "$step" 2>/dev/null
  fi
  echo
  echo "Closing. This takes about half a minute."
  if [[ -n $made ]] && ! remove_accounts; then
    tail -n 20 "$work/log" >&2
    echo "THE ACCOUNT IS STILL THERE, with all rights. Run ./emergency.sh again and close it, that removes it." \
      "If the port is taken, choose another one with --port." >&2
    code=1
  fi
  # Stopped, not removed: its log says who has signed in.
  if ! run docker compose stop emergency; then
    echo "The second engine is still running. Stop it with: docker compose stop emergency" >&2
    code=1
  fi
  if [[ -n $made && -n $(docker compose ps --quiet keycloak 2>/dev/null) ]]; then
    # It remembers settings and people, and does not notice what another engine has changed.
    if ! run docker compose restart keycloak || ! run docker compose up --detach --wait --no-recreate keycloak; then
      tail -n 20 "$work/log" >&2
      echo "The sign-in engine did not start again. Look at: docker compose logs keycloak" >&2
      code=1
    fi
  fi
  rm -rf "$work"
  if ((code == 0)); then echo "Closed.${made:+ The account is removed.}"; fi
  exit "$code"
}

trap finish EXIT
# A person ends it with one of these, so it is no failure.
trap 'exit 0' INT TERM HUP

echo "Opening. This takes about half a minute."
account=emergency-$(random 4)
ACCOUNT_PASSWORD=$(random 16)
export ACCOUNT_PASSWORD
password=$ACCOUNT_PASSWORD
# The engine comes first: if it does not start, for example because the port is taken, there is no account to remove.
{ start && make_account "$account"; } || {
  tail -n 20 "$work/log" >&2
  docker compose logs --tail 20 emergency >&2 || true
  echo "The administration did not open." >&2
  exit 1
}
cat <<EOT

  Address    http://localhost:$port/admin/
  User name  $account
  Password   $password

The address works only on this server. From your computer, open a tunnel first and leave it open:
  ssh -L $port:127.0.0.1:$port $(id -un)@${HOSTNAME:-server}

The account may do everything. Ctrl C closes the administration and removes the account.
EOT
container=$(engine)
# It returns only if the engine ends by itself.
run docker wait "$container" || true
echo "The second engine has ended. Its last messages:" >&2
docker logs --tail 20 "$container" >&2 || true
exit 1
