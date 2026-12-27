#!/usr/bin/env bats
# Proves which paths deploy/proxy/Caddyfile lets through, and to which service. An echo stands in for both services.

setup_file() {
  # The services listen on sockets, so that nothing on the computer is in the way.
  sockets=$(mktemp -d "${TMPDIR:-/tmp}/proxy.XXXXXX")
  export sockets XDG_DATA_HOME=$sockets XDG_CONFIG_HOME=$sockets
  : >"$sockets/pids"
  # An interrupted run does not reach teardown_file. This waits for its end and cleans up instead.
  (
    trap '' INT TERM HUP
    while [[ -d $sockets ]] && kill -0 "$BATS_ROOT_PID" 2>/dev/null; do sleep 0.5; done
    if [[ -d $sockets ]]; then
      xargs kill <"$sockets/pids" || true
      rm -rf "$sockets"
    fi
  ) >/dev/null 2>&1 3>&- &
  cat >"$sockets/Echo" <<'EOF'
{
	admin off
	persist_config off
}
(echo) {
	respond "{args[0]} {http.request.uri}
host {http.request.hostport}
for {http.request.header.X-Forwarded-For}
proto {http.request.header.X-Forwarded-Proto}
port {http.request.header.X-Forwarded-Port}
prefix {http.request.header.X-Forwarded-Prefix}
forwarded {http.request.header.Forwarded}
ssl {http.request.header.X-Forwarded-Ssl}
as {http.request.header.X-Forwarded-Host}
upgrade {http.request.header.Upgrade}{http.request.header.HTTP2-Settings}
"
}
http://:80 {
	bind unix/{$sockets}/portal
	import echo portal
}
http://:81 {
	bind unix/{$sockets}/engine
	import echo engine
}
EOF
  caddy run --adapter caddyfile --config "$sockets/Echo" >"$sockets/echo.log" 2>&1 3>&- &
  echo $! >>"$sockets/pids"
  # The visitor needs a real address, because the proxy passes it on. Somebody else may use the port, so try others.
  local try proxy
  for try in {1..5}; do
    port=$((20000 + RANDOM % 10000))
    GOPURA_PROXY_ADDRESS=http://localhost:$port GOPURA_PROXY_BIND=127.0.0.1 \
      GOPURA_PROXY_PORTAL=unix/$sockets/portal GOPURA_PROXY_KEYCLOAK=unix/$sockets/engine \
      caddy run --adapter caddyfile --config "$BATS_TEST_DIRNAME/../deploy/proxy/Caddyfile" >"$sockets/proxy.log" 2>&1 3>&- &
    proxy=$!
    echo "$proxy" >>"$sockets/pids"
    for _ in {1..50}; do
      if ! kill -0 "$proxy" 2>/dev/null; then break; fi
      if grep -q 'serving initial configuration' "$sockets/proxy.log" && [[ -S $sockets/portal && -S $sockets/engine ]]; then
        export port
        return 0
      fi
      sleep 0.1
    done
    kill "$proxy" 2>/dev/null || true
    echo "try $try:" >&2
    cat "$sockets"/*.log >&2
  done
  return 1
}

teardown_file() {
  while read -r pid; do kill "$pid" && wait "$pid"; done <"$sockets/pids" || true
  rm -rf "$sockets"
}

# Sends the path exactly as written. The first line of the answer is the status, the second the service and what it got.
ask() {
  curl --disable --noproxy '*' --silent --path-as-is --max-time 5 --output "$BATS_TEST_TMPDIR/body" \
    --write-out '%{http_code}\n' "${@:2}" "http://localhost:$port$1" || return
  cat "$BATS_TEST_TMPDIR/body"
}

refused() {
  local path answer
  for path in "$@"; do
    answer=$(ask "$path")
    if [[ $answer != 404 ]]; then
      echo "$path answered: $answer"
      return 1
    fi
  done
}

reaches() {
  local service=$1 path answer
  shift
  for path in "$@"; do
    answer=$(ask "$path" | head -n 2)
    if [[ $answer != "200"$'\n'"$service $path" ]]; then
      echo "$path answered: $answer"
      return 1
    fi
  done
}

@test "the administration of the sign-in engine cannot be reached" {
  refused /admin /admin/ /admin/master/console/ /admin/realms/gopura/users /ADMIN/ /Admin/realms
}

@test "other realms and other parts of our realm cannot be reached" {
  refused /realms /realms/ /realms/master /realms/master/ \
    /realms/master/protocol/openid-connect/token /realms/master/.well-known/openid-configuration \
    /realms/gopura2/protocol/openid-connect/auth \
    /realms/gopura /realms/gopura/ /realms/gopura/account /realms/gopura/account/ \
    /realms/gopura/clients-registrations/openid-connect /realms/gopura/broker/x/endpoint /realms/gopura/authz/x \
    /realms/gopura/protocol /realms/gopura/login-actions /realms/gopura/protocolx/ /resources
}

@test "dots do not lead out of the allowed paths" {
  refused /realms/gopura/protocol/../../../admin/ /realms/gopura/protocol/../account/ \
    /resources/../admin/ /resources/../realms/master/ /resources/.. /resources/./x /x/../admin/ /./admin/
}

@test "encoded dots, slashes and letters do not lead out of the allowed paths" {
  refused /realms/gopura/protocol/%2e%2e/%2E%2E/%2e%2e/admin/ /realms/gopura/protocol/.%2e/account/ \
    /realms/gopura/protocol/..%2f..%2f..%2fadmin/ /resources/..%2Fadmin/ /resources/..%5cadmin/ \
    '/resources/..\admin/' /%61dmin/ /realms/%6daster/ /realms/gopura/%61ccount/ \
    /resources/%252e%252e/admin/ /resources/%25%32%65%25%32%65/admin/ /resources/%00/../admin/ /resources/x%00
  # These would stay inside, but the service could read them in another way.
  refused /resources/x%2e /resources/x%2Fy /resources/x%5cy '/resources/x\y' /resources/x%3by /resources/x%2525
}

@test "parameters of a segment and double slashes do not lead out of the allowed paths" {
  refused '/realms/gopura/protocol/..;/..;/..;/admin/' '/admin;x=y/' '/admin;/' '/realms;x/master/' \
    '/realms/gopura;x/account/' '/resources/..%3b/admin/' '/x;/' \
    //admin/ /realms//master/ /resources//x ///realms/master/ /x//admin/
}

@test "the sign-in pages reach the sign-in engine" {
  reaches engine /realms/gopura/protocol/openid-connect/auth \
    '/realms/gopura/protocol/openid-connect/auth?redirect_uri=http%3A%2F%2Flocalhost%2Fx%3B&state=../a//b;c' \
    /realms/gopura/protocol/saml /realms/gopura/login-actions/authenticate \
    /realms/gopura/.well-known/openid-configuration /resources/abcde/login/gopura/css/styles.css
}

@test "everything else reaches the portal" {
  reaches portal / /settings /api/v1/session /assets/index-abc.js '/?next=/admin/../x' /administration /realms-x \
    /.well-known/change-password /metrics /health /health/ready /a%20b /%C3%A1rv%C3%ADz
}

@test "a visitor cannot pretend another address, host, scheme, port or prefix" {
  for path in /settings /realms/gopura/protocol/x; do
    run ask "$path" --header "X-Forwarded-For: 203.0.113.9" --header "X-Forwarded-Proto: gopher" \
      --header "X-Forwarded-Port: 666" --header "X-Forwarded-Prefix: /evil" --header "Forwarded: for=203.0.113.9" \
      --header "X-Forwarded-Ssl: on" --header "X-Forwarded-Host: evil.example"
    [ "${lines[0]}" = 200 ]
    [ "${lines[2]}" = "host localhost:$port" ]
    [ "${lines[3]}" = "for 127.0.0.1" ]
    [ "${lines[4]}" = "proto http" ]
    [ "${lines[5]}" = "port " ]
    [ "${lines[6]}" = "prefix " ]
    [ "${lines[7]}" = "forwarded " ]
    [ "${lines[8]}" = "ssl " ]
    [ "${lines[9]}" = "as localhost:$port" ]
  done
}

# After a change to HTTP/2 the proxy would no longer see the paths.
@test "a connection to the sign-in engine cannot change its protocol" {
  run ask /realms/gopura/protocol/x --header "Connection: Upgrade, HTTP2-Settings" --header "Upgrade: h2c" \
    --header "HTTP2-Settings: AAMAAABkAAQAAP__"
  [ "${lines[0]}" = 200 ]
  [ "${lines[10]}" = "upgrade " ]
}

@test "the proxy cannot be changed while it runs" {
  run env GOPURA_PROXY_ADDRESS=http://localhost GOPURA_PROXY_PORTAL=127.0.0.1:1 GOPURA_PROXY_KEYCLOAK=127.0.0.1:2 \
    caddy adapt --adapter caddyfile --config "$BATS_TEST_DIRNAME/../deploy/proxy/Caddyfile"
  [[ $output == *'"admin":{"disabled":true'* ]]
}

@test "the proxy does not start without its address or the address of a service" {
  local all=(GOPURA_PROXY_ADDRESS=http://localhost GOPURA_PROXY_PORTAL=127.0.0.1:1 GOPURA_PROXY_KEYCLOAK=127.0.0.1:2)
  local validate=(caddy validate --adapter caddyfile --config "$BATS_TEST_DIRNAME/../deploy/proxy/Caddyfile")
  run env "${all[@]}" "${validate[@]}"
  [ "$status" -eq 0 ]
  for setting in "${all[@]}"; do
    run env "${all[@]}" "${setting%%=*}=" "${validate[@]}"
    [ "$status" -ne 0 ]
    local rest=()
    for other in "${all[@]}"; do [[ $other == "$setting" ]] || rest+=("$other"); done
    run env -u "${setting%%=*}" "${rest[@]}" "${validate[@]}"
    [ "$status" -ne 0 ]
  done
}
