#!/usr/bin/env bash
# The steps of a release, for .github/workflows/release.yml. scripts/release/release.bats runs the same steps with a
# registry of its own.
set -euo pipefail

usage() {
  cat <<'EOF'
Usage: scripts/release/release.sh STEP

  check VERSION             whether the checkout may become this release
  passed                    whether all checks of this commit have passed on GitHub
  unpublished VERSION       whether GitHub has no such release yet
  build REGISTRY VERSION    builds the images for this computer and pushes them without a name. Prints NAME-ARCHITECTURE=DIGEST.
  join REGISTRY VERSION NAME DIGEST...
                            gives the images of all architectures together the name REGISTRY/NAME:VERSION. Prints its digest.
  sign IMAGE@DIGEST         signs it as the workflow that runs this
  notes VERSION             prints the section of the changelog
EOF
}

fail() {
  printf '%s\n' "$@" >&2
  exit 1
}

cd "$(dirname "${BASH_SOURCE[0]}")/../.."
. deploy/images.sh
buildkit=moby/buildkit:v0.35.2@sha256:806a47f64ca083ba5729962932a9a5221cce2caf09948e20e671161835091f0c
scanner=docker/buildkit-syft-scanner:1.13.0@sha256:a190379321cf51fba8c284a1834555b55e7bf58d577d574db23370461defc430

notes() {
  awk -v title="## [$1]" '
    index($0, title) == 1 { found = 1; next }
    found && (/^## / || /^\[/) { exit }
    found
  ' CHANGELOG.md | sed -e '/./,$!d'
}

check() {
  local version=$1 tag=v$1
  [[ $version =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || fail "$version is not a version."
  [[ $(git rev-parse --verify --quiet "refs/tags/$tag^{commit}") == "$(git rev-parse HEAD)" ]] ||
    fail "This checkout is not $tag."
  # A signed tag also counts under another name, and then an old or unfinished version would become this one.
  [[ $(git for-each-ref --format='%(tag)' "refs/tags/$tag") == "$tag" ]] || fail "The tag was not made as $tag."
  git -c gpg.format=ssh -c gpg.ssh.allowedSignersFile=deploy/release-signers verify-tag "$tag" ||
    fail "Nobody from deploy/release-signers has signed $tag."
  git merge-base --is-ancestor HEAD origin/main || fail "$tag is not on main."
  [[ -n $(notes "$version") ]] || fail "CHANGELOG.md says nothing about $version."
}

passed() {
  local result
  result=$(gh api "repos/aafeher/gopura/commits/$(git rev-parse HEAD)/check-runs?check_name=All+checks&filter=latest" \
    --jq '[.check_runs[].conclusion] | unique | join(" ")') || fail "GitHub does not tell the result of the checks."
  [[ $result == success ]] || fail "The checks of this commit have not passed: ${result:-they did not run}."
}

# A release that somebody may have installed is never replaced, also not when a part of the workflow runs again.
unpublished() {
  local answer
  if answer=$(gh api "repos/aafeher/gopura/releases/tags/v$1" 2>&1); then fail "$1 is published already."; fi
  [[ $answer == *"HTTP 404"* ]] || fail "$answer" "GitHub does not tell whether $1 is published."
}

builder=""
remove_builder() { if [[ -n $builder ]]; then docker buildx rm --force "$builder" >/dev/null 2>&1 || true; fi; }

build() {
  local registry=$1 version=$2 name context file metadata digest architecture
  architecture=$(docker version --format '{{.Server.Arch}}')
  metadata=$(mktemp)
  trap remove_builder EXIT
  # The one of the daemon can neither push without a name nor add a list of contents.
  builder=$(docker buildx create --driver docker-container --driver-opt "image=$buildkit" --driver-opt network=host)
  for name in gopura gopura-keycloak; do
    context=. file=deploy/portal/Dockerfile
    if [[ $name == gopura-keycloak ]]; then context=keycloak file=keycloak/Dockerfile; fi
    docker buildx build --builder "$builder" --file "$file" --platform "linux/$architecture" \
      --provenance mode=max --sbom "generator=$scanner" \
      --label org.opencontainers.image.source=https://github.com/aafeher/gopura \
      --label "org.opencontainers.image.version=$version" \
      --label "org.opencontainers.image.revision=$(git rev-parse HEAD)" \
      --output "type=image,name=$registry/$name,push-by-digest=true,name-canonical=true,push=true" \
      --metadata-file "$metadata" "$context" >&2
    digest=$(sed -n 's/.*"containerimage.digest": "\(sha256:[0-9a-f]*\)".*/\1/p' "$metadata")
    [[ -n $digest ]] || fail "The build of $name did not tell its digest."
    echo "$name-$architecture=$digest"
  done
  rm -f "$metadata"
}

join() {
  local registry=$1 version=$2 name=$3
  shift 3
  docker buildx imagetools create --tag "$registry/$name:$version" "${@/#/$registry/$name@}" >&2
  docker buildx imagetools inspect --format '{{.Manifest.Digest}}' "$registry/$name:$version"
}

# There is no key to keep: GitHub tells the signing service which workflow runs, and that is what the signature says.
sign() {
  docker run --rm --user "$(id -u)" --env HOME=/tmp --env DOCKER_CONFIG=/docker --env ACTIONS_ID_TOKEN_REQUEST_URL \
    --env ACTIONS_ID_TOKEN_REQUEST_TOKEN --volume "${DOCKER_CONFIG:-$HOME/.docker}:/docker:ro" "$cosign" sign --yes "$1"
}

case ${1:-}/$# in
check/2 | passed/1 | unpublished/2 | build/3 | sign/2 | notes/2) "$@" ;;
join/*)
  (($# >= 5)) || fail "$(usage)"
  "$@"
  ;;
*) fail "$(usage)" ;;
esac
