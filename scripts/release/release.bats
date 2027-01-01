#!/usr/bin/env bats
# Runs the steps of a release with a tag, a key and a registry that exist only here. Needs Docker. What it cannot try is the
# signature of the images, because only GitHub can say who the workflow is.

bats_require_minimum_version 1.5.0

setup_file() {
  export top=$BATS_FILE_TMPDIR/checkout registry_container=gopura-release-test-$$
  local source=$BATS_TEST_DIRNAME/../..
  mkdir "$top"
  cp -R "$source/.git" "$top/"
  (cd "$source" && git ls-files -z --cached --others --exclude-standard |
    while IFS= read -r -d '' file; do if [[ -e $file ]]; then printf '%s\0' "$file"; fi; done |
    tar -c --null --files-from -) | tar -x -C "$top"
  cd "$top" || return
  # In a worktree .git is only a file.
  [[ -d .git ]] || return
  git tag --list | while read -r tag; do git tag --delete "$tag"; done
  git config user.name Tester
  git config user.email tester@gopura.test
  git config commit.gpgsign false
  git config core.hooksPath /dev/null
  git config gpg.format ssh
  git config user.signingkey "$BATS_FILE_TMPDIR/key"
  ssh-keygen -q -t ed25519 -N "" -C "" -f "$BATS_FILE_TMPDIR/key"
  ssh-keygen -q -t ed25519 -N "" -C "" -f "$BATS_FILE_TMPDIR/foreign"
  echo "maintainer namespaces=\"git\" $(cat "$BATS_FILE_TMPDIR/key.pub")" >>deploy/release-signers
  # After what is not released yet, which belongs to neither of them.
  awk '/^## \[[0-9]/ && !added { added = 1; print "## [0.0.7] - 2026-01-01\n\nFor the test.\n\n### Added\n\n- One thing.\n\n## [0.0.6] - 2026-01-01\n\nOlder.\n" } { print }' \
    CHANGELOG.md >changed && mv changed CHANGELOG.md
  git add --all
  git commit --quiet --message "a release"
  git update-ref refs/remotes/origin/main HEAD
  git tag --sign --message x v0.0.7
}

teardown_file() { docker rm --force --volumes "$registry_container" >/dev/null 2>&1 || true; }

setup() { cd "$top" || return; }

release() { scripts/release/release.sh "$@"; }

@test "only a signed tag on main with notes becomes a release" {
  release check 0.0.7
  for version in 0.0.8 v0.0.7 0.0.7-rc.1 0.0.07 "" x; do
    run ! release check "$version"
  done
  # Not signed, signed by somebody else, or without notes.
  # Signed by the maintainer, but for another version.
  git tag --sign --message x v0.0.6-rc.1
  git update-ref refs/tags/v0.0.6 refs/tags/v0.0.6-rc.1
  run ! release check 0.0.6
  [[ $output == *"not made as v0.0.6"* ]]
  git tag --delete v0.0.6 v0.0.6-rc.1
  git tag --annotate --no-sign --message x v0.0.6
  run ! release check 0.0.6
  git tag --delete v0.0.6
  git -c user.signingkey="$BATS_FILE_TMPDIR/foreign" tag --sign --message x v0.0.6
  run ! release check 0.0.6
  [[ $output == *"has signed"* ]]
  git tag --delete v0.0.6
  git tag --sign --message x v0.0.5
  run ! release check 0.0.5
  [[ $output == *"says nothing"* ]]
  git tag --delete v0.0.5
  git update-ref refs/remotes/origin/main HEAD~1
  run ! release check 0.0.7
  git update-ref refs/remotes/origin/main HEAD
  [[ $output == *"not on main"* ]]
}

@test "GitHub must say clearly that a release may begin" {
  mkdir "$BATS_TEST_TMPDIR/bin"
  # shellcheck disable=SC2016 # For the file.
  printf '#!/bin/sh\ncat "%s/answer"\nexit "$(cat "%s/exit")"\n' "$BATS_TEST_TMPDIR" "$BATS_TEST_TMPDIR" >"$BATS_TEST_TMPDIR/bin/gh"
  chmod +x "$BATS_TEST_TMPDIR/bin/gh"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
  answer() { echo "$2" >"$BATS_TEST_TMPDIR/answer" && echo "$1" >"$BATS_TEST_TMPDIR/exit"; }

  answer 0 '{"tag_name":"v0.0.7"}'
  run ! release unpublished 0.0.7
  for problem in "gh: Bad credentials (HTTP 401)" "gh: HTTP 502" "no connection"; do
    answer 1 "$problem"
    run ! release unpublished 0.0.7
    run ! release passed
  done
  answer 1 "gh: Not Found (HTTP 404)"
  release unpublished 0.0.7

  for result in failure "failure success" cancelled ""; do
    answer 0 "$result"
    run ! release passed
  done
  answer 0 success
  release passed
}

@test "the notes are the section of the changelog" {
  [ "$(release notes 0.0.7)" = $'For the test.\n\n### Added\n\n- One thing.' ]
  [ "$(release notes 0.0.6)" = "Older." ]
  [ -z "$(release notes 0.0)" ]
}

@test "the images have a list of contents and say how they were built" {
  docker run --detach --name "$registry_container" --publish 127.0.0.1::5000 \
    registry:3.1.5@sha256:b16f50434f3fc0f545c4b340b166b0d80f229c027859729bff1407396d006586 >/dev/null
  local registry name architecture digest index
  registry=$(docker port "$registry_container" 5000/tcp)
  release build "$registry" 0.0.7 >"$BATS_TEST_TMPDIR/digests"
  cat "$BATS_TEST_TMPDIR/digests"
  architecture=$(docker version --format '{{.Server.Arch}}')
  for name in gopura gopura-keycloak; do
    digest=$(sed -n "s/^$name-$architecture=//p" "$BATS_TEST_TMPDIR/digests")
    index=$(release join "$registry" 0.0.7 "$name" "$digest")
    [[ $index =~ ^sha256:[0-9a-f]{64}$ ]]
    # They must survive the step that joins the architectures.
    docker buildx imagetools inspect --format '{{json .SBOM}}' "$registry/$name@$index" | grep -q '"SPDXID"'
    docker buildx imagetools inspect --format '{{json .Provenance}}' "$registry/$name@$index" | grep -q "$(git rev-parse HEAD)"
  done
  # The program is alone in the last layer. Not every Docker takes images from a registry without encryption.
  digest=$(docker buildx imagetools inspect --raw "$registry/gopura:0.0.7" |
    jq -r --arg architecture "$architecture" '.manifests[] | select(.platform.architecture == $architecture).digest')
  digest=$(docker buildx imagetools inspect --raw "$registry/gopura@$digest" | jq -r '.layers[-1].digest')
  curl --silent --fail "http://$registry/v2/gopura/blobs/$digest" | tar -xz -C "$BATS_TEST_TMPDIR"
  [[ $("$BATS_TEST_TMPDIR/usr/local/bin/gopura" version) == "gopura v0.0.7 "* ]]
}
