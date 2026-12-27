#!/usr/bin/env bats
# Tests the proxy in its image, as an installation runs it: read-only, without any right, as an ordinary user. A small
# certificate authority stands in for the public one. scripts/proxy.bats tests the paths and the other settings.

image=$(sed -n 's/^ *image: \(caddy:.*\)/\1/p' "$BATS_TEST_DIRNAME/../../compose.yaml")

setup_file() {
  export name=gopura-proxy-test-$$ work=$BATS_FILE_TMPDIR
  mkdir "$work/data"
  cat >"$work/Authority" <<'EOF'
{
	admin off
	skip_install_trust
}
https://authority.test {
	tls internal
	acme_server
}
http://:8080 {
	respond "the portal"
}
EOF
  # The only change: another authority than the public one.
  sed 's|^\tadmin off$|&\n\tacme_ca https://authority.test/acme/local/directory\n\tacme_ca_root /authority.pem|' \
    "$BATS_TEST_DIRNAME/../../deploy/proxy/Caddyfile" >"$work/Caddyfile"
  grep -q acme_ca_root "$work/Caddyfile"

  docker network create "$name" >/dev/null
  docker run --detach --name "$name-authority" --network "$name" --network-alias authority.test \
    --volume "$work/Authority:/etc/caddy/Caddyfile:ro" "$image" >/dev/null
  wait_until 20 copy_root
  start_proxy
}

teardown_file() {
  docker rm --force --volumes "$name" "$name-authority" >/dev/null 2>&1 || true
  docker network rm "$name" >/dev/null
}

copy_root() {
  docker exec "$name-authority" cat /data/caddy/pki/authorities/local/root.crt >"$work/authority.pem" &&
    [[ -s $work/authority.pem ]]
}

start_proxy() {
  docker run --detach --name "$name" --network "$name" --network-alias gopura.test \
    --read-only --cap-drop ALL --security-opt no-new-privileges --user "$(id -u):$(id -g)" \
    --publish 127.0.0.1::80 --publish 127.0.0.1::443 \
    --env GOPURA_PROXY_CERTIFICATE=automatic --env GOPURA_PROXY_HOST=gopura.test \
    --env GOPURA_PROXY_PORTAL="$name-authority:8080" --env GOPURA_PROXY_KEYCLOAK="$name-authority:8080" \
    --volume "$work/Caddyfile:/etc/caddy/Caddyfile:ro" --volume "$work/authority.pem:/authority.pem:ro" \
    --volume "$work/data:/data" "$image" >/dev/null
  wait_until 30 visit --output /dev/null || {
    docker logs "$name" >&2
    return 1
  }
}

# Repeats a command until it succeeds, for at most $1 seconds.
wait_until() {
  local end=$((SECONDS + $1))
  shift
  until "$@" >/dev/null 2>&1; do
    if ((SECONDS >= end)); then
      echo "gave up waiting for: $*" >&2
      return 1
    fi
    sleep 0.2
  done
}

# The address on this computer for the port $1 of the proxy.
published() { docker port "$name" "$1/tcp"; }

visit() {
  curl --disable --noproxy '*' --silent --max-time 5 --cacert "$work/authority.pem" \
    --connect-to "gopura.test:443:$(published 443)" "$@" https://gopura.test/
}

fingerprint() {
  openssl s_client -connect "$(published 443)" -servername gopura.test </dev/null 2>/dev/null |
    openssl x509 -noout -fingerprint -sha256
}

@test "the image has the version that the tests on this computer use" {
  [ "$(docker run --rm "$image" caddy version)" = "$(caddy version)" ]
}

@test "the proxy gets a certificate itself and serves the portal with it" {
  run visit
  [ "$status" -eq 0 ]
  [ "$output" = "the portal" ]
}

@test "the key exchange is safe from quantum computers" {
  run openssl s_client -connect "$(published 443)" -servername gopura.test -groups X25519MLKEM768 </dev/null
  [[ $output == *"Negotiated TLS1.3 group: X25519MLKEM768"* ]]
}

@test "TLS 1.2 is refused" {
  run visit --tls-max 1.2
  [ "$status" -eq 35 ]
}

@test "a new container keeps the certificate" {
  local before
  before=$(fingerprint)
  [[ $before == *Fingerprint=* ]]
  docker rm --force "$name" >/dev/null
  start_proxy
  [ "$(fingerprint)" = "$before" ]
}

@test "the proxy stops when it is asked to" {
  docker stop "$name"
  [ "$(docker inspect --format '{{.State.ExitCode}}' "$name")" -eq 0 ]
  docker start "$name"
}
