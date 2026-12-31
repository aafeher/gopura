#!/usr/bin/env bats
# Tests how scripts/dev.sh starts, refuses and stops. Stand-ins that only leave a trace replace Docker and all programs.

setup() {
  repository=$BATS_TEST_TMPDIR/repository
  mkdir -p "$repository/scripts/dev" "$repository/web/node_modules/.bin" "$BATS_TEST_TMPDIR/bin"
  cp "$BATS_TEST_DIRNAME/dev.sh" "$repository/scripts/"
  cd "$BATS_TEST_TMPDIR/bin" || return
  cat >docker <<'EOF'
#!/usr/bin/env bash
if [[ $1 == info ]]; then exit "${DOCKER_ANSWERS:-0}"; fi
echo "docker $*" >>"$CALLS"
# Like the real one, it knows only containers that a start has named.
if [[ "$*" == *" ps "* ]] && grep -q "^docker .* up .* ${*: -1}\( \|$\)" "$CALLS"; then echo "container-of-${*: -1}"; fi
if [[ "$*" == "volume inspect "* ]]; then exit "${VOLUME_MISSING:-1}"; fi
if [[ -n ${DOCKER_FAILS:-} && "$*" == *$DOCKER_FAILS* ]]; then exit 1; fi
if [[ "$*" == "wait "* ]]; then exec "$PROGRAM" "docker $*"; fi
if [[ -n ${DOCKER_HANGS:-} && "$*" == *$DOCKER_HANGS* ]]; then
  # Like the real one, which runs its work in a second process.
  "$PROGRAM" "docker $*" &
  wait
fi
EOF
  # Stands in for every program that runs until it is stopped. Its name is the mark of this test.
  export PROGRAM=$BATS_TEST_TMPDIR/bin/program-$BATS_ROOT_PID-$BATS_TEST_NUMBER
  cat >"$PROGRAM" <<'EOF'
#!/usr/bin/env node
const trace = (what) => require("node:fs").appendFileSync(process.env.CALLS, `${what}: ${process.argv[2]}\n`);
setInterval(() => {}, 1000);
process.on("SIGTERM", () => {
  trace("asked to end");
  process.exit();
});
trace("running");
EOF
  for name in caddy watchexec vite; do
    cat >"$name" <<'EOF'
#!/usr/bin/env bash
echo "$(basename "$0") $* BIND=${GOPURA_PROXY_BIND:-}" >>"$CALLS"
if [[ ${PROGRAM_FAILS:-} == "$(basename "$0")" ]]; then exit 7; fi
exec "$PROGRAM" "$(basename "$0")"
EOF
  done
  # Both ways to the portal answer as soon as the three programs run and both containers are watched.
  cat >curl <<'EOF'
#!/bin/sh
[ $(($(grep -c '^running: ' "$CALLS") - $(grep -c '^asked to end: ' "$CALLS"))) -ge 6 ] && echo 401
EOF
  # The limits count steps, so they pass faster here.
  printf '#!/bin/sh\nexec %s 0.02\n' "$(command -v sleep)" >"./sleep"
  chmod +x ./*
  mv vite "$repository/web/node_modules/.bin/"
  cp caddy "$repository/scripts/dev/example.sh"
  # Runs the script in a session of its own, sends signals and prints how it ended.
  # Arguments: text to wait for, then signals. "close" closes the output, like a terminal that disappears.
  cat >"$BATS_TEST_TMPDIR/person.js" <<'EOF'
const { spawn } = require("node:child_process");
const [script, text, ...signals] = process.argv.slice(2);
const child = spawn(script, [], { detached: true, stdio: ["ignore", "pipe", "pipe"] });
let seen = "", sent = false;
const calls = () => require("node:fs").readFileSync(process.env.CALLS, "utf8");
const act = () => {
  if (sent || !(seen + calls()).includes(text)) return;
  sent = true;
  for (const [i, signal] of signals.entries())
    setTimeout(() => {
      if (signal === "close") { child.stdout.destroy(); child.stderr.destroy(); }
      else if (child.exitCode === null) child.kill(signal);
    }, i * 60);
};
for (const stream of [child.stdout, child.stderr]) stream.on("data", (d) => { seen += d; });
const poll = setInterval(act, 20);
const limit = setTimeout(() => { seen += "\nTOO LATE\n"; child.kill("SIGKILL"); }, 15000);
child.on("exit", (code, signal) => {
  clearInterval(poll); clearTimeout(limit);
  console.log(`${seen}\nended with ${code ?? signal}`);
  process.exit();
});
EOF
  export CALLS=$BATS_TEST_TMPDIR/calls PATH=$BATS_TEST_TMPDIR/bin:$PATH
  free_ports
  : >"$CALLS"
}

# Below the ports that systems give to outgoing connections: there a connection can even reach itself.
free_ports() {
  local port
  export GOPURA_DEV_PORT=$((20000 + RANDOM % 10000))
  for port in $(seq "$GOPURA_DEV_PORT" $((GOPURA_DEV_PORT + 8))); do
    if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null || (exec 3<>"/dev/tcp/::1/$port") 2>/dev/null; then
      free_ports
      return
    fi
  done
}

person() { run node "$BATS_TEST_TMPDIR/person.js" "$repository/scripts/dev.sh" "$@"; }

# Sends the signals once the last program runs. What an earlier start has left would count too.
person_when_running() {
  : >"$CALLS"
  person "running: example.sh" "$@"
}

nothing_is_left() {
  if pgrep -fl "$PROGRAM"; then return 1; fi
  [[ $(grep -c " down " "$CALLS") -ge 1 && $(tail -n 1 "$CALLS") == *" down "* ]]
  [ ! -e "$repository/.dev/lock" ] && [ ! -L "$repository/.dev/lock" ]
}

teardown() {
  if [[ -n ${listener:-} ]]; then kill "$listener" || true; fi
  pkill -KILL -f "$PROGRAM" || true
}

listen() {
  node -e 'require("node:net").createServer().listen(+process.argv[1], process.argv[2], () => console.log("ready"))' "$1" "$2" \
    >"$BATS_TEST_TMPDIR/listener" 3>&- &
  listener=$!
  until [[ -s $BATS_TEST_TMPDIR/listener ]]; do sleep 0.05; done
}

@test "nothing is started or deleted if a port is in use" {
  for place in 0/127.0.0.1 1/127.0.0.1 2/127.0.0.1 3/127.0.0.1 7/127.0.0.1 0/::1; do
    offset=${place%/*}
    listen $((GOPURA_DEV_PORT + offset)) "${place#*/}"
    for command in "" reset; do
      DOCKER_FAILS=" up " run "$repository/scripts/dev.sh" ${command:+"$command"}
      [ "$status" -eq 1 ]
      [[ $output == *"Port $((GOPURA_DEV_PORT + offset)) is in use"* ]]
      [ ! -s "$CALLS" ]
    done
    kill "$listener"
    wait "$listener" || true
    rm "$BATS_TEST_TMPDIR/listener"
  done
  listener=
}

@test "a wrong port is refused" {
  for wrong in 80 x 65528 080000 "8000;" -1; do
    GOPURA_DEV_PORT=$wrong run "$repository/scripts/dev.sh"
    [ "$status" -eq 1 ]
    [[ $output == *GOPURA_DEV_PORT* ]]
    [ ! -s "$CALLS" ]
  done
}

@test "an unknown command is refused" {
  run "$repository/scripts/dev.sh" rest
  [ "$status" -eq 1 ]
  [[ $output == *"Unknown command: rest"* ]]
  [ ! -s "$CALLS" ]
}

@test "the message is clear if Docker does not answer" {
  DOCKER_ANSWERS=1 run "$repository/scripts/dev.sh"
  [ "$status" -eq 1 ]
  [[ $output == "Docker does not answer."* ]]
}

@test "only the owner may enter the folder with the passwords, and they are kept" {
  person_when_running SIGINT
  [[ $(ls -ld "$repository/.dev") == drwx------* ]]
  first=$(cat "$repository"/.dev/passwords/*)
  [ "${#first}" -eq $((9 * 64)) ]
  VOLUME_MISSING=0 person_when_running SIGINT
  [[ $output == *"ended with 130" ]]
  [ "$(cat "$repository"/.dev/passwords/*)" = "$first" ]
  for name in postgres owner app keycloak administrator; do
    [[ $output$(cat "$CALLS") != *"$(cat "$repository/.dev/passwords/$name")"* ]]
  done
}

@test "data without its passwords is not used" {
  VOLUME_MISSING=0 DOCKER_FAILS=" up " run "$repository/scripts/dev.sh"
  [ "$status" -eq 1 ]
  [[ $output == *"mise run dev:reset"* ]]
  run grep -e " up " -e " down " "$CALLS"
  [ "$status" -eq 1 ]
}

@test "all programs listen on this computer only" {
  person_when_running SIGINT
  [[ $output == *"Ready: http://localhost:$GOPURA_DEV_PORT"* ]]
  grep "^caddy .*BIND=127.0.0.1$" "$CALLS"
  grep "^vite .*--host 127.0.0.1 --port $((GOPURA_DEV_PORT + 3)) --strictPort" "$CALLS"
  # Every published port has a variable of its own.
  run grep -oE '"[^" ]*_PORT:[^" ]*"' "$BATS_TEST_DIRNAME/dev/compose.yaml"
  [ "${#lines[@]}" -eq 4 ]
  for line in "${lines[@]}"; do [[ $line == '"127.0.0.1:$'* ]]; done
  grep 'GOPURA_LISTEN="127.0.0.1:.*GOPURA_INTERNAL_LISTEN="127.0.0.1:' "$BATS_TEST_DIRNAME/dev/portal.sh"
}

@test "the roles of the database are repaired after an interrupted first start" {
  person_when_running SIGINT
  grep "exec .*postgres /docker-entrypoint-initdb.d/init.sh" "$CALLS"
}

@test "nothing is left after Ctrl C, a request to end, or a closed terminal" {
  person_when_running SIGINT
  [[ $output == *"ended with 130" ]]
  nothing_is_left
  for name in caddy vite watchexec example.sh "docker wait container-of-postgres" "docker wait container-of-keycloak" "docker wait container-of-mail"; do
    grep -x "asked to end: $name" "$CALLS"
  done
  person_when_running SIGINT SIGINT SIGINT
  [[ $output == *"ended with 130" ]]
  nothing_is_left
  person_when_running SIGTERM
  [[ $output == *"ended with 143" ]]
  nothing_is_left
  person_when_running close SIGHUP
  [[ $output == *"ended with 143" ]]
  nothing_is_left
}

@test "nothing is left if a slow start of a container is interrupted" {
  for service in postgres keycloak; do
    : >"$CALLS"
    DOCKER_HANGS="--wait $service" person "running: docker compose" SIGINT
    [[ $output == *"ended with 130" ]]
    grep "asked to end: docker compose .*--wait $service" "$CALLS"
    nothing_is_left
  done
}

@test "it ends even if Docker does not stop the containers" {
  DOCKER_HANGS=" down " person_when_running SIGINT
  [[ $output == *"could not be stopped"*"ended with 130" ]]
  if pgrep -fl "$PROGRAM"; then return 1; fi
}

@test "everything stops if one program ends" {
  for name in caddy watchexec vite; do
    PROGRAM_FAILS=$name person "never"
    [[ $output == *"ended. Its messages are above."*"ended with 1" ]]
    nothing_is_left
  done
}

@test "the rest goes on without the example application" {
  PROGRAM_FAILS=example.sh person "Everything else goes on." SIGINT
  [[ $output == *"Everything else goes on."*"ended with 130" ]]
  [ "$(grep -c "^example.sh " "$CALLS")" -eq 1 ]
  grep -x "asked to end: caddy" "$CALLS"
  nothing_is_left
}

@test "everything stops if a container ends or does not start" {
  for problem in "wait container-of-postgres" "wait container-of-keycloak" "wait container-of-mail" "--wait postgres" "--wait keycloak"; do
    DOCKER_FAILS=$problem person "never"
    [[ $output == *"ended with 1" ]]
    grep " logs " "$CALLS"
    nothing_is_left
    : >"$CALLS"
  done
}

@test "a second start or a reset does not touch a running environment" {
  DOCKER_HANGS="--wait postgres" node "$BATS_TEST_TMPDIR/person.js" "$repository/scripts/dev.sh" STOP SIGINT 3>&- >"$BATS_TEST_TMPDIR/first" &
  first=$!
  until grep -q "^running: " "$CALLS"; do command -p sleep 0.05; done
  before=$(cat "$CALLS")
  for command in "" reset; do
    DOCKER_HANGS="" DOCKER_FAILS=" up " run "$repository/scripts/dev.sh" ${command:+"$command"}
    [ "$status" -eq 1 ]
    [[ $output == *"already"* ]]
    [ "$(cat "$CALLS")" = "$before" ]
  done
  echo STOP >>"$CALLS"
  wait "$first"
}

@test "a lock of a killed start does not stop the next one" {
  mkdir "$repository/.dev"
  node -e 0 &
  wait $!
  for owner in $! $$; do
    ln -s "$owner" "$repository/.dev/lock"
    person_when_running SIGINT
    [[ $output == *"ended with 130" ]]
    nothing_is_left
  done
}

@test "only reset deletes the data, and only the data of this checkout" {
  person_when_running SIGINT
  run grep -e --volumes "$CALLS"
  [ "$status" -eq 1 ]
  : >"$CALLS"
  touch "$repository/.dev/demo-data"
  run "$repository/scripts/dev.sh" reset
  [ "$status" -eq 0 ]
  [ ! -e "$repository/.dev/demo-data" ]
  grep -e " down --volumes " "$CALLS"
  project=$(grep -o -e "--project-name [^ ]*" "$CALLS" | sort -u)
  mv "$repository" "$BATS_TEST_TMPDIR/other"
  "$BATS_TEST_TMPDIR/other/scripts/dev.sh" reset
  [ "$(grep -o -e "--project-name [^ ]*" "$CALLS" | sort -u | wc -l)" -eq 2 ]
  [[ $project == "--project-name gopura-dev-"* ]]
}
