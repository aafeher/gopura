#!/usr/bin/env bash
# Runs all services for development until Ctrl C. "dev.sh reset" deletes the development data instead.
#
#   GOPURA_DEV_PORT   port of the installation, 8000 by default. The eight ports after it are used too.
set -euo pipefail
cd "$(dirname "$0")/.."

port=${GOPURA_DEV_PORT:-8000}
if ! [[ $port =~ ^[1-9][0-9]{3,4}$ ]] || ((port < 1024 || port > 65527)); then
  echo "GOPURA_DEV_PORT must be a number from 1024 to 65527." >&2
  exit 1
fi
address=http://localhost:$port
export PORTAL_PORT=$((port + 1)) HEALTH_PORT=$((port + 2)) VITE_PORT=$((port + 3))
export KEYCLOAK_PORT=$((port + 4)) POSTGRES_PORT=$((port + 5)) MAIL_PORT=$((port + 6)) EXAMPLE_PORT=$((port + 7))
export SMTP_PORT=$((port + 8))
export STATE=$PWD/.dev ADDRESS=$address

# The data belongs to this checkout, like the passwords in .dev.
project=gopura-dev-$(printf '%s' "$PWD" | cksum | cut -d ' ' -f 1)
docker=(docker compose --progress plain --project-name "$project" --file scripts/dev/compose.yaml)

case ${1:-} in
"" | reset) ;;
*)
  echo "Unknown command: $1. Use none, or \"reset\"." >&2
  exit 1
  ;;
esac
if ! docker info >/dev/null 2>&1; then
  echo "Docker does not answer. Start it, then try again." >&2
  exit 1
fi

# Only the owner may enter this folder. The files in it are readable, because the containers have other users.
mkdir -p "$STATE"
chmod 700 "$STATE"

# A link is created in one step together with its content, the number of this process.
if ! ln -s $$ "$STATE/lock" 2>/dev/null; then
  owner=$(readlink "$STATE/lock" || true)
  if [[ -n $owner && $(ps -p "$owner" -o args= 2>/dev/null) == *dev.sh* ]]; then
    echo "The development environment of this checkout is running already, as process $owner." >&2
    exit 1
  fi
  # Its owner was killed.
  ln -sfn $$ "$STATE/lock"
fi
trap 'rm -f "$STATE/lock"' EXIT

# Two programs can share a port without an error, and each would get a part of the requests.
for taken in "$port" "$PORTAL_PORT" "$HEALTH_PORT" "$VITE_PORT" "$EXAMPLE_PORT"; do
  # A browser can read "localhost" as either of the two.
  for host in 127.0.0.1 ::1; do
    if (exec 3<>"/dev/tcp/$host/$taken") 2>/dev/null; then
      echo "Port $taken is in use. Stop the other program, or choose other ports with GOPURA_DEV_PORT." >&2
      exit 1
    fi
  done
done

if [[ ${1:-} == reset ]]; then
  "${docker[@]}" down --volumes --remove-orphans
  rm -f "$STATE/demo-data"
  echo "The development data is deleted."
  exit 0
fi

if [[ ! -s $STATE/passwords/administrator ]] && docker volume inspect "${project}_data" >/dev/null 2>&1; then
  echo "The data of an earlier start is there, but its passwords in .dev are gone." >&2
  echo "Delete the data with \"mise run dev:reset\", then start again." >&2
  exit 1
fi
mkdir -p "$STATE/passwords"
chmod 755 "$STATE/passwords"
for name in postgres owner app keycloak administrator keycloak-setup portal-key jane demo; do
  if [[ ! -s $STATE/passwords/$name ]]; then
    od -An -N32 -tx1 /dev/urandom | tr -d ' \n' >"$STATE/passwords/$name"
    chmod 644 "$STATE/passwords/$name"
  fi
done
cat >"$STATE/keycloak.conf" <<EOF
db=postgres
hostname=$address
hostname-admin=http://localhost:$KEYCLOAK_PORT
db-url=jdbc:postgresql://postgres/keycloak
db-username=keycloak
db-password=$(<"$STATE/passwords/keycloak")
proxy-headers=xforwarded
health-enabled=true
bootstrap-admin-username=administrator
bootstrap-admin-password=$(<"$STATE/passwords/administrator")
bootstrap-admin-client-id=gopura-setup
bootstrap-admin-client-secret=$(<"$STATE/passwords/keycloak-setup")
EOF
chmod 644 "$STATE/keycloak.conf"

# Programs that run until the end, and at most one step of Docker that takes a while.
names=() pids=() step=

# Waits until a process group has ended, for 15 seconds at most.
gone() {
  local tries=30
  while kill -0 -- "-$1" 2>/dev/null; do
    if ((--tries == 0)); then
      kill -KILL -- "-$1" 2>/dev/null
      return 1
    fi
    sleep 0.5
  done
}

# Runs down with a limit, because Docker can hang.
down() {
  local pid tries=60
  "${docker[@]}" down --remove-orphans --timeout 10 </dev/null >/dev/null 2>&1 &
  pid=$!
  while kill -0 "$pid" 2>/dev/null; do
    if ((--tries == 0)); then
      kill -KILL -- "-$pid" 2>/dev/null
      return 1
    fi
    sleep 0.5
  done
  wait "$pid"
}

stop() {
  local code=$? pid
  # Nothing may stop the cleaning: no second signal, no failed step, and no terminal that has disappeared.
  set +e
  trap '' INT TERM HUP PIPE
  echo "Stopping."
  # First the step of Docker. Otherwise it could create a container after everything else is gone.
  if [[ -n $step ]]; then
    kill -- "-$step" 2>/dev/null
    gone "$step"
  fi
  for pid in ${pids[@]+"${pids[@]}"}; do kill "$pid" 2>/dev/null; done
  for pid in ${pids[@]+"${pids[@]}"}; do gone "$pid"; done
  down || echo "The containers could not be stopped. Look at them with \"docker ps\"." >&2
  rm -f "$STATE/lock"
  exit "$code"
}
trap stop EXIT
trap 'exit 130' INT
trap 'exit 143' TERM HUP

# Puts a name in front of every line. The proxy reports each step of its start, which nobody needs here.
label() {
  local line
  while IFS= read -r line; do
    if [[ $line != '{"level":"info"'* ]]; then printf '%-8s | %s\n' "$1" "$line"; fi
  done
}

# Runs a program in the background. It must not read the terminal: the system would stop it at the next key.
start() {
  local name=$1
  shift
  "$@" </dev/null > >(label "$name") 2>&1 &
  names+=("$name")
  pids+=($!)
}

begin() {
  "${docker[@]}" "$@" </dev/null &
  step=$!
}

# Waits for the step. If it fails, shows the last messages of the service.
finish() {
  wait "$step" || {
    step=
    "${docker[@]}" logs --tail 20 "$1" >&2 || true
    echo "The service \"$1\" did not start." >&2
    exit 1
  }
  step=
}

# Ends as soon as the container does.
watch() {
  local container
  container=$("${docker[@]}" ps --quiet "$1")
  start "$1" docker wait "$container"
}

request() { curl --disable --noproxy '*' --silent --max-time 5 --output /dev/null "$@"; }

# First the portal alone, because the development server of the interface reports every request that finds none.
# Then the whole way through the proxy. Without sign-in the portal answers 401 there.
answers() {
  request --fail "http://127.0.0.1:$HEALTH_PORT/health/ready" || return
  [[ $(request --write-out '%{http_code}' "$address/api/v1/session") == [24]* ]]
}

# With job control every program gets a process group of its own. Ctrl C then reaches only this script, which stops
# the others in order.
set -m

echo "Starting the database and the sign-in engine. The first time takes a few minutes, because it downloads them."
begin up --detach --wait postgres
finish postgres
watch postgres
# Again, in case the first start was interrupted.
begin exec --no-TTY postgres /docker-entrypoint-initdb.d/init.sh >/dev/null
finish postgres
begin up --detach --wait keycloak mail

GOPURA_PROXY_CERTIFICATE=behind-proxy GOPURA_PROXY_HOST=localhost GOPURA_PROXY_HTTP_PORT=$port \
  GOPURA_PROXY_BIND=127.0.0.1 \
  GOPURA_PROXY_PORTAL=127.0.0.1:$VITE_PORT GOPURA_PROXY_KEYCLOAK=127.0.0.1:$KEYCLOAK_PORT \
  XDG_DATA_HOME=$STATE XDG_CONFIG_HOME=$STATE \
  start proxy caddy run --adapter caddyfile --config deploy/proxy/Caddyfile
start web web/node_modules/.bin/vite web --host 127.0.0.1 --port "$VITE_PORT" --strictPort --clearScreen false
start portal watchexec --restart --shell=none --stop-timeout 10s --exts go,sql,mod,sum --ignore '*_test.go' \
  --watch cmd --watch internal --watch migrations --watch-non-recursive web --watch-non-recursive . \
  scripts/dev/portal.sh

# People sign in through the proxy, which keeps the administration closed. So the administration signs in at the port of the
# engine.
# shellcheck disable=SC2016 # Bash in the container reads the variables.
own_address='
  set -e
  cd /tmp
  password=$(sed -n "s/^bootstrap-admin-password=//p" /run/keycloak.conf)
  admin=/opt/keycloak/bin/kcadm.sh
  access=(--config /tmp/kcadm.config)
  $admin config credentials "${access[@]}" --server http://127.0.0.1:8080 --realm master --user administrator \
    --password "$password"
  $admin update realms/master "${access[@]}" --merge --set "attributes.frontendUrl=$1"
  rm -f /tmp/kcadm.config'

announced=
while true; do
  for i in "${!pids[@]}"; do
    if ! kill -0 "${pids[i]}" 2>/dev/null; then
      if [[ ${names[i]} == example ]]; then
        echo "The example application or its demo data does not work. The reason is above. Everything else goes on." >&2
        unset "pids[i]" "names[i]"
        continue
      fi
      case ${names[i]} in
      postgres | keycloak | mail) "${docker[@]}" logs --tail 20 "${names[i]}" >&2 || true ;;
      esac
      echo "\"${names[i]}\" ended. Its messages are above." >&2
      exit 1
    fi
  done
  if [[ -n $step ]] && ! kill -0 "$step" 2>/dev/null; then
    finish keycloak
    begin exec --no-TTY keycloak bash -c "$own_address" own-address "http://localhost:$KEYCLOAK_PORT" >/dev/null 2>&1
    finish keycloak
    watch keycloak
    watch mail
  fi
  if [[ -z $announced$step ]] && answers; then
    announced=yes
    echo
    echo "Ready: $address"
    echo "  user jane, an administrator, start password in .dev/passwords/jane"
    echo "Example application, ready in a moment: http://localhost:$EXAMPLE_PORT"
    echo "  user anna or ben, start password in .dev/passwords/demo"
    echo "Administration of the sign-in engine: http://localhost:$KEYCLOAK_PORT/admin/"
    echo "  user administrator, password in .dev/passwords/administrator"
    echo "E-mails: http://localhost:$MAIL_PORT"
    echo "Ctrl C stops everything. The data stays until \"mise run dev:reset\"."
    echo
    start example scripts/dev/example.sh
  fi
  # In small steps, so that a signal is handled at once.
  sleep 0.5 &
  wait $! || true
done
