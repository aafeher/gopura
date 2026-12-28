#!/usr/bin/env bats
# Tests emergency.sh without Docker. scripts/install/install.bats opens a real administration with it.

bats_require_minimum_version 1.5.0

setup() {
  top=$BATS_TEST_TMPDIR/checkout
  calls=$BATS_TEST_TMPDIR/calls
  mkdir -p "$top/secrets" "$BATS_TEST_TMPDIR/bin"
  cp "$BATS_TEST_DIRNAME/../emergency.sh" "$top/"
  touch "$top/.env" "$calls"
  echo secret >"$top/secrets/keycloak.conf"
  # Docker writes down what it is asked for. A file "fail" holds the beginning of the command that fails, "open" and
  # "running" say which engine runs.
  cat >"$BATS_TEST_TMPDIR/bin/docker" <<EOF
#!/usr/bin/env bash
cd "$BATS_TEST_TMPDIR"
echo "\$*" >>calls
if [[ -s fail && "\$*" == "\$(cat fail)"* ]]; then echo "docker says no"; exit 1; fi
case "\$*" in
  "compose ps --quiet emergency") [[ ! -e open ]] || echo second ;;
  "compose ps --quiet keycloak") [[ ! -e running ]] || echo first ;;
  "compose up"*emergency) touch open ;;
  "compose stop emergency") rm -f open ;;
  "wait "*) exec sleep 20 ;;
esac
EOF
  chmod +x "$BATS_TEST_TMPDIR/bin/docker"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
}

# Runs emergency.sh, ends it with the signal $1 once it is open, and leaves its code in $status and its text in $output.
open_and_end() {
  # With job control it gets Ctrl C like in a terminal. Without, it would ignore that signal.
  set -m
  "$top/emergency.sh" >"$BATS_TEST_TMPDIR/text" 2>&1 3>&- &
  local pid=$! try
  set +m
  for ((try = 0; try < 100; try++)); do
    if grep -q "^wait" "$calls"; then break; fi
    sleep 0.1
  done
  kill "-$1" "$pid"
  status=0
  wait "$pid" || status=$?
  output=$(<"$BATS_TEST_TMPDIR/text")
  echo "$output"
}

@test "wrong options are refused before anything happens" {
  local option
  for option in "--port" "--port x" "--port 80" "--port 1023" "--port 08090" "--port 65536" "--port 8090;id" "--other"; do
    echo "$option"
    # shellcheck disable=SC2086 # Two words are two arguments.
    run "$top/emergency.sh" $option
    [ "$status" -eq 1 ]
    [ ! -s "$calls" ]
  done
}

@test "without an installation it makes nothing" {
  rm "$top/.env"
  run "$top/emergency.sh"
  [ "$status" -eq 1 ]
  [[ $output == *"./setup.sh"* ]]
  run ! grep bootstrap-admin "$calls"
}

@test "a second one at the same time is refused, and does not close the first" {
  touch "$BATS_TEST_TMPDIR/open"
  run "$top/emergency.sh"
  [ "$status" -eq 1 ]
  run ! grep -E 'bootstrap-admin|stop|restart' "$calls"
}

@test "every way to end it removes the account and stops the engine" {
  local signal
  touch "$BATS_TEST_TMPDIR/running"
  for signal in INT TERM HUP; do
    : >"$calls"
    open_and_end "$signal"
    [ "$status" -eq 0 ]
    [[ $output == *"The account is removed."* ]]
    grep "^exec --env ACCOUNT_PASSWORD second" "$calls"
    grep "^compose stop emergency" "$calls"
    grep "^compose restart keycloak" "$calls"
  done
}

@test "the password is in no command" {
  open_and_end TERM
  local password
  password=$(sed -n 's/^ *Password  *//p' <<<"$output")
  [[ $password =~ ^[0-9a-f]{32}$ ]]
  run ! grep -F "$password" "$calls"
}

@test "a stopped installation is not started" {
  open_and_end TERM
  [ "$status" -eq 0 ]
  run ! grep -E '^compose (restart|up).* keycloak$' "$calls"
}

@test "an account that could not be removed is reported" {
  echo "exec" >"$BATS_TEST_TMPDIR/fail"
  open_and_end TERM
  [ "$status" -eq 1 ]
  [[ $output == *"docker says no"*"THE ACCOUNT IS STILL THERE"* ]]
  [[ $output != *"The account is removed."* ]]
  grep "^compose stop emergency" "$calls"
}

@test "if the engine does not start, for example because the port is taken, there is no account" {
  echo "compose up" >"$BATS_TEST_TMPDIR/fail"
  run "$top/emergency.sh"
  [ "$status" -eq 1 ]
  [[ $output == *"docker says no"*"did not open"* ]]
  [[ $output != *"Password "* ]]
  run ! grep bootstrap-admin "$calls"
  grep "^compose stop emergency" "$calls"
}

@test "if the account cannot be made, it says why and removes what may be there" {
  echo "compose run" >"$BATS_TEST_TMPDIR/fail"
  run "$top/emergency.sh"
  [ "$status" -eq 1 ]
  [[ $output == *"docker says no"*"did not open"*"THE ACCOUNT IS STILL THERE"*"--port"* ]]
  [[ $output != *"Password "* ]]
  grep "^compose stop emergency" "$calls"
}
