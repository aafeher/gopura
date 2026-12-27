#!/usr/bin/env bats
# Proves which paths deploy/proxy/Caddyfile lets through, and to which service. An echo stands in for both services.
# Two proxies run: one behind another proxy, without TLS, and one with a certificate. scripts/image/proxy.bats tests the
# image, and certificates that the proxy gets itself.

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
{$PADDING}
"
	# The sign-in engine sends one too.
	header Strict-Transport-Security "max-age=1; includeSubDomains"
	header Content-Type text/css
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
  # Short answers are not compressed.
  PADDING=$(printf 'x%.0s' {1..600}) caddy run --adapter caddyfile --config "$sockets/Echo" >"$sockets/echo.log" 2>&1 3>&- &
  echo $! >>"$sockets/pids"
  openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=localhost -addext subjectAltName=DNS:localhost \
    -keyout "$sockets/key.pem" -out "$sockets/certificate.pem" 2>/dev/null
  start_proxy GOPURA_PROXY_CERTIFICATE=behind-proxy
  export port=$http
  start_proxy GOPURA_PROXY_CERTIFICATE=own GOPURA_PROXY_CERTIFICATE_FILE="$sockets/certificate.pem" \
    GOPURA_PROXY_KEY_FILE="$sockets/key.pem"
  export http https

  # Not every curl speaks HTTP/3, so another proxy does it. It passes paths on unchanged and cannot use another version.
  cat >"$sockets/Visitor" <<'EOF'
{
	admin off
	persist_config off
}
http://:82 {
	bind unix/{$sockets}/visitor
	reverse_proxy https://127.0.0.1:{$https} {
		header_up Host localhost:{$https}
		transport http {
			versions 3
			tls_server_name localhost
			tls_trust_pool file {$sockets}/certificate.pem
		}
	}
}
EOF
  caddy run --adapter caddyfile --config "$sockets/Visitor" >"$sockets/visitor.log" 2>&1 3>&- &
  echo $! >>"$sockets/pids"
  for _ in {1..50}; do
    if [[ -S $sockets/visitor && -S $sockets/portal && -S $sockets/engine ]]; then return 0; fi
    sleep 0.1
  done
  cat "$sockets"/*.log >&2
  return 1
}

# Starts the proxy with the settings given and sets its ports, http and https. The visitor needs a real address, because
# the proxy passes it on. Somebody else may use the ports, so try others.
start_proxy() {
  local try proxy log
  for try in {1..5}; do
    http=$((20000 + RANDOM % 9999))
    https=$((http + 1))
    log=$sockets/proxy-$http.log
    if in_use "$http" || in_use "$https"; then continue; fi
    env GOPURA_PROXY_HOST=localhost GOPURA_PROXY_HTTP_PORT=$http GOPURA_PROXY_HTTPS_PORT=$https \
      GOPURA_PROXY_BIND=127.0.0.1 GOPURA_PROXY_PORTAL="unix/$sockets/portal" GOPURA_PROXY_KEYCLOAK="unix/$sockets/engine" "$@" \
      caddy run --adapter caddyfile --config "$BATS_TEST_DIRNAME/../deploy/proxy/Caddyfile" >"$log" 2>&1 3>&- &
    proxy=$!
    echo "$proxy" >>"$sockets/pids"
    for _ in {1..50}; do
      if ! kill -0 "$proxy" 2>/dev/null; then break; fi
      if grep -q 'serving initial configuration' "$log"; then return 0; fi
      sleep 0.1
    done
    kill "$proxy" 2>/dev/null || true
    echo "try $try:" >&2
    cat "$log" >&2
  done
  return 1
}

# Two proxies could share a port without an error.
in_use() { (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }

teardown_file() {
  while read -r pid; do kill "$pid" && wait "$pid"; done <"$sockets/pids" || true
  rm -rf "$sockets"
}

ways=(plain http1 http2 http3)

# Sends the path $2 exactly as written, over $1. The first line of the answer is the status, the second the service and
# what it got.
ask() {
  local -a to
  case $1 in
  plain) to=("http://localhost:$port$2") ;;
  http1) to=(--http1.1 "https://localhost:$https$2") ;;
  http2) to=(--http2 "https://localhost:$https$2") ;;
  http3) to=(--unix-socket "$sockets/visitor" "http://localhost$2") ;;
  esac
  request "${@:3}" --output "$BATS_TEST_TMPDIR/body" --write-out '%{http_code}\n' "${to[@]}" || return
  cat "$BATS_TEST_TMPDIR/body"
}

request() {
  curl --disable --noproxy '*' --silent --path-as-is --max-time 5 --cacert "$sockets/certificate.pem" "$@"
}

refused() {
  local way path answer
  for way in "${ways[@]}"; do
    for path in "$@"; do
      answer=$(ask "$way" "$path")
      if [[ $answer != 404 ]]; then
        echo "$path over $way answered: $answer"
        return 1
      fi
    done
  done
}

reaches() {
  local service=$1 way path answer
  shift
  for way in "${ways[@]}"; do
    for path in "$@"; do
      answer=$(ask "$way" "$path" | head -n 2)
      if [[ $answer != "200"$'\n'"$service $path" ]]; then
        echo "$path over $way answered: $answer"
        return 1
      fi
    done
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
    run ask plain "$path" --header "X-Forwarded-For: 203.0.113.9" --header "X-Forwarded-Proto: gopher" \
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
  run ask plain /realms/gopura/protocol/x --header "Connection: Upgrade, HTTP2-Settings" --header "Upgrade: h2c" \
    --header "HTTP2-Settings: AAMAAABkAAQAAP__"
  [ "${lines[0]}" = 200 ]
  [ "${lines[10]}" = "upgrade " ]
}

@test "a visitor cannot pretend another address over TLS either" {
  run ask http2 /settings --header "X-Forwarded-For: 203.0.113.9" --header "X-Forwarded-Proto: http"
  [ "${lines[3]}" = "for 127.0.0.1" ]
  [ "${lines[4]}" = "proto https" ]
}

@test "a trusted proxy in front names the address of the visitor" {
  start_proxy GOPURA_PROXY_CERTIFICATE=behind-proxy GOPURA_PROXY_TRUSTED="127.0.0.1 192.0.2.0/24"
  # The visitor can only add addresses on the left.
  run request --header "X-Forwarded-For: 203.0.113.66, 203.0.113.9, 192.0.2.7" \
    --header "X-Forwarded-Proto: https" --header "X-Forwarded-Host: evil.example" \
    "http://localhost:$http/settings"
  [ "${lines[2]}" = "for 203.0.113.9" ]
  [ "${lines[3]}" = "proto https" ]
  [ "${lines[8]}" = "as localhost:$http" ]
}

@test "another host name gets nothing" {
  run request --write-out '%{http_code}' --header "Host: evil.example" "http://localhost:$port/settings"
  [ "$output" = 421 ]
  run request --write-out '%{http_code}' --header "Host: evil.example" "http://localhost:$http/settings"
  [ "$output" = 421 ]
  run request --write-out '%{http_code}' --header "Host: evil.example" "https://localhost:$https/settings"
  [ "$output" = 421 ]
  # Without a certificate for the name there is no connection.
  run request --insecure --resolve "evil.example:$https:127.0.0.1" "https://evil.example:$https/settings"
  [ "$status" -eq 35 ]
}

@test "http leads to https, and only there" {
  run request --write-out '%{http_code} %{redirect_url}' "http://localhost:$http//evil.example/a?b=c"
  [ "$output" = "308 https://localhost//evil.example/a?b=c" ]
}

@test "TLS 1.2 is refused unless a setting allows it" {
  run request --tls-max 1.2 "https://localhost:$https/"
  [ "$status" -eq 35 ]
  start_proxy GOPURA_PROXY_CERTIFICATE=own GOPURA_PROXY_CERTIFICATE_FILE="$sockets/certificate.pem" \
    GOPURA_PROXY_KEY_FILE="$sockets/key.pem" GOPURA_PROXY_TLS_MIN=tls1.2
  run request --tls-max 1.2 --output /dev/null --write-out '%{http_code}' "https://localhost:$https/"
  [ "$output" = 200 ]
}

@test "browsers are told once to use https only, on every answer" {
  local url
  for url in "http://localhost:$port/" "https://localhost:$https/" "https://localhost:$https/admin/" \
    "https://localhost:$https/realms/gopura/protocol/x"; do
    run request --dump-header - --output /dev/null "$url"
    [ "$(grep -ic '^strict-transport-security:' <<<"$output")" -eq 1 ]
    grep -qi '^strict-transport-security: max-age=31536000.\{0,1\}$' <<<"$output"
  done
  # Also while the portal is down.
  start_proxy GOPURA_PROXY_CERTIFICATE=behind-proxy GOPURA_PROXY_PORTAL="unix/$sockets/nothing"
  run request --dump-header - "http://localhost:$http/"
  [[ $output == "HTTP/1.1 502"* ]]
  grep -qi '^strict-transport-security: max-age=31536000' <<<"$output"
}

# The size of a compressed page would tell something about the secrets in it.
@test "only files are compressed, never pages or answers" {
  local path
  for path in /assets/index-abc.js /resources/abcde/login/gopura/css/styles.css; do
    run request --dump-header - --output /dev/null --header "Accept-Encoding: gzip" "https://localhost:$https$path"
    grep -qi '^content-encoding: gzip' <<<"$output"
  done
  for path in / /api/v1/session /realms/gopura/login-actions/authenticate; do
    run request --dump-header - --output /dev/null --header "Accept-Encoding: gzip" "https://localhost:$https$path"
    grep -qi '^http/2 200' <<<"$output"
    ! grep -qi '^content-encoding' <<<"$output" || return 1
  done
}

@test "a certificate for another name does not make the proxy ask an authority" {
  openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=other.example -addext subjectAltName=DNS:other.example \
    -keyout "$BATS_TEST_TMPDIR/key.pem" -out "$BATS_TEST_TMPDIR/certificate.pem" 2>/dev/null
  start_proxy GOPURA_PROXY_CERTIFICATE=own GOPURA_PROXY_CERTIFICATE_FILE="$BATS_TEST_TMPDIR/certificate.pem" \
    GOPURA_PROXY_KEY_FILE="$BATS_TEST_TMPDIR/key.pem"
  # The proxy starts to ask right after its start.
  sleep 1
  run grep -iE 'obtain|acme' "$sockets/proxy-$http.log"
  [ "$status" -eq 1 ]
}

# Internal networks have no way out, and a firewall that never answers must not delay the start.
@test "an own certificate does not make the proxy ask the hosts that it names" {
  cat >"$BATS_TEST_TMPDIR/Named" <<'EOF'
{
	admin off
	persist_config off
}
http://:83 {
	bind unix/{$sockets}/named
	respond 404
	log {
		output stderr
	}
}
EOF
  # Something that accepts a connection and notes it. Where the certificate leads, only this answers.
  start_proxy GOPURA_PROXY_CERTIFICATE=behind-proxy GOPURA_PROXY_PORTAL="unix/$sockets/named"
  local named=$http
  caddy run --adapter caddyfile --config "$BATS_TEST_TMPDIR/Named" >"$BATS_TEST_TMPDIR/named.log" 2>&1 3>&- &
  echo $! >>"$sockets/pids"
  for _ in {1..50}; do
    [[ ! -S $sockets/named ]] || break
    sleep 0.1
  done
  request --output /dev/null "http://localhost:$named/proof"
  grep -q '"uri":"/proof"' "$BATS_TEST_TMPDIR/named.log"

  openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=Authority \
    -keyout "$BATS_TEST_TMPDIR/ca-key.pem" -out "$BATS_TEST_TMPDIR/ca.pem" 2>/dev/null
  openssl req -newkey rsa:2048 -nodes -subj /CN=localhost \
    -keyout "$BATS_TEST_TMPDIR/key.pem" -out "$BATS_TEST_TMPDIR/request.pem" 2>/dev/null
  printf 'subjectAltName=DNS:localhost\nauthorityInfoAccess=OCSP;URI:http://localhost:%s/ocsp,caIssuers;URI:http://localhost:%s/issuer\n' \
    "$named" "$named" >"$BATS_TEST_TMPDIR/extensions"
  openssl x509 -req -days 2 -in "$BATS_TEST_TMPDIR/request.pem" -CA "$BATS_TEST_TMPDIR/ca.pem" -set_serial 1 \
    -CAkey "$BATS_TEST_TMPDIR/ca-key.pem" -extfile "$BATS_TEST_TMPDIR/extensions" \
    -out "$BATS_TEST_TMPDIR/certificate.pem" 2>/dev/null
  start_proxy GOPURA_PROXY_CERTIFICATE=own GOPURA_PROXY_CERTIFICATE_FILE="$BATS_TEST_TMPDIR/certificate.pem" \
    GOPURA_PROXY_KEY_FILE="$BATS_TEST_TMPDIR/key.pem"
  request --cacert "$BATS_TEST_TMPDIR/ca.pem" --output /dev/null "https://localhost:$https/"
  sleep 0.5
  run grep -E '"uri":"/(ocsp|issuer)"' "$BATS_TEST_TMPDIR/named.log"
  [ "$status" -eq 1 ]
}

# An authority of its own would issue certificates that no browser accepts, and leave its keys on the server.
@test "the proxy never becomes an authority itself" {
  local type data=$BATS_TEST_TMPDIR/data
  for type in automatic own behind-proxy; do
    XDG_DATA_HOME=$data run validate GOPURA_PROXY_CERTIFICATE="$type" GOPURA_PROXY_HOST=gopura.internal \
      GOPURA_PROXY_PORTAL=127.0.0.1:1 GOPURA_PROXY_KEYCLOAK=127.0.0.1:2 \
      GOPURA_PROXY_CERTIFICATE_FILE="$sockets/certificate.pem" GOPURA_PROXY_KEY_FILE="$sockets/key.pem"
    [ "$status" -eq 0 ]
    [ ! -e "$data/caddy/pki" ]
  done
  # Not even for a name that no public authority knows.
  run env GOPURA_PROXY_CERTIFICATE=automatic GOPURA_PROXY_HOST=gopura.internal GOPURA_PROXY_PORTAL=127.0.0.1:1 \
    GOPURA_PROXY_KEYCLOAK=127.0.0.1:2 caddy adapt --adapter caddyfile --config "$BATS_TEST_DIRNAME/../deploy/proxy/Caddyfile"
  [[ $output == *'"subjects":["gopura.internal"],"issuers":[{'*'"module":"acme"}]'* ]]
  [[ $output != *'"module":"internal"'* ]]
}

@test "the proxy stops although an answer never ends" {
  run env GOPURA_PROXY_CERTIFICATE=automatic GOPURA_PROXY_HOST=localhost GOPURA_PROXY_PORTAL=127.0.0.1:1 \
    GOPURA_PROXY_KEYCLOAK=127.0.0.1:2 caddy adapt --adapter caddyfile --config "$BATS_TEST_DIRNAME/../deploy/proxy/Caddyfile"
  [[ $output == *'"grace_period":8000000000'* ]]
}

@test "the proxy cannot be changed while it runs" {
  run env GOPURA_PROXY_CERTIFICATE=automatic GOPURA_PROXY_HOST=localhost GOPURA_PROXY_PORTAL=127.0.0.1:1 \
    GOPURA_PROXY_KEYCLOAK=127.0.0.1:2 caddy adapt --adapter caddyfile --config "$BATS_TEST_DIRNAME/../deploy/proxy/Caddyfile"
  [[ $output == *'"admin":{"disabled":true'* ]]
}

# Somebody who recorded it could send it a second time.
@test "early data is refused" {
  run env GOPURA_PROXY_CERTIFICATE=automatic GOPURA_PROXY_HOST=localhost GOPURA_PROXY_PORTAL=127.0.0.1:1 \
    GOPURA_PROXY_KEYCLOAK=127.0.0.1:2 caddy adapt --adapter caddyfile --config "$BATS_TEST_DIRNAME/../deploy/proxy/Caddyfile"
  [[ $output == *'"allow_0rtt":false'* ]]
}

validate() {
  env "$@" caddy validate --adapter caddyfile --config "$BATS_TEST_DIRNAME/../deploy/proxy/Caddyfile"
}

@test "the proxy does not start if a setting is missing or empty" {
  local type setting other
  local -a all rest
  for type in automatic own behind-proxy; do
    all=(GOPURA_PROXY_CERTIFICATE="$type" GOPURA_PROXY_HOST=localhost GOPURA_PROXY_PORTAL=127.0.0.1:1
      GOPURA_PROXY_KEYCLOAK=127.0.0.1:2)
    if [[ $type == own ]]; then
      all+=(GOPURA_PROXY_CERTIFICATE_FILE="$sockets/certificate.pem" GOPURA_PROXY_KEY_FILE="$sockets/key.pem")
    fi
    run validate "${all[@]}"
    [ "$status" -eq 0 ]
    for setting in "${all[@]}"; do
      echo "$type without $setting"
      run validate "${all[@]}" "${setting%%=*}="
      [ "$status" -ne 0 ]
      rest=()
      for other in "${all[@]}"; do [[ $other == "$setting" ]] || rest+=("$other"); done
      run validate "${rest[@]}"
      [ "$status" -ne 0 ]
    done
  done
}

@test "the proxy does not start without both files of an own certificate" {
  run validate GOPURA_PROXY_CERTIFICATE=own GOPURA_PROXY_HOST=localhost GOPURA_PROXY_PORTAL=127.0.0.1:1 \
    GOPURA_PROXY_KEYCLOAK=127.0.0.1:2
  [ "$status" -ne 0 ]
}

@test "the proxy does not start with a wrong setting" {
  local -a all=(GOPURA_PROXY_CERTIFICATE=automatic GOPURA_PROXY_HOST=localhost GOPURA_PROXY_PORTAL=127.0.0.1:1
    GOPURA_PROXY_KEYCLOAK=127.0.0.1:2)
  local wrong
  for wrong in GOPURA_PROXY_CERTIFICATE=none GOPURA_PROXY_TLS_MIN=tls1.1 GOPURA_PROXY_TRUSTED=proxy.example; do
    echo "$wrong"
    run validate "${all[@]}" "$wrong"
    [ "$status" -ne 0 ]
  done
}
