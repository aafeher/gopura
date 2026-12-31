# shellcheck shell=bash
# Finds and checks what belongs to a release. For setup.sh, update.sh and restore.sh, which source it from the top of the
# checkout, and for the release workflow.

release_images=ghcr.io/aafeher
release_workflow=https://github.com/aafeher/gopura/.github/workflows/release.yml
cosign=ghcr.io/sigstore/cosign/cosign:v3.1.7@sha256:14c59b6bf8c81a92558aef3628978860e0ca4997797cff8d1bb363d61266134d

# Prints the version if this checkout is a release, otherwise nothing: then the images are built here.
checked_out_release() {
  local tags
  [[ -e .git ]] || return 0
  # For example a folder that belongs to somebody else. Building instead would surprise whoever wants the release.
  tags=$(git tag --points-at HEAD) || {
    echo "Git cannot tell which release this checkout is, see above." >&2
    return 1
  }
  sed -n -E 's/^v([0-9]+\.[0-9]+\.[0-9]+)$/\1/p' <<<"$tags" | tail -n 1
}

# release_image NAME VERSION: checks that our release workflow has signed this image for this version, and prints its name
# with the digest that was signed. Whoever uses that name gets exactly this content.
release_image() {
  local image=$release_images/$1:$2 answer digest log
  log=$(mktemp)
  # It keeps nothing, except for a moment what it needs to check signatures.
  answer=$(docker run --rm --read-only --cap-drop ALL --tmpfs /tmp:mode=1777 --env HOME=/tmp "$cosign" verify \
    --output json --certificate-oidc-issuer https://token.actions.githubusercontent.com \
    --certificate-identity "$release_workflow@refs/tags/v$2" "$image" 2>"$log") || {
      tail -n 5 "$log" >&2
      rm -f "$log"
      echo "The signature of $image could not be checked, so it is not used." >&2
      return 1
    }
  rm -f "$log"
  digest=$(grep -o '"docker-manifest-digest":"sha256:[0-9a-f]\{64\}"' <<<"$answer" | sort -u | cut -d '"' -f 4)
  # Several signatures are fine, several contents are not.
  if [[ ! $digest =~ ^sha256:[0-9a-f]{64}$ ]]; then
    echo "The answer about the signature of $image is not clear, so it is not used." >&2
    return 1
  fi
  printf '%s@%s\n' "$image" "$digest"
}

# check_tag VERSION: whether somebody from the list of this checkout has signed the tag of this version.
check_tag() {
  local tag=v$1
  # A signed tag also counts under another name, and then an old or unfinished version would become this one.
  [[ $(git for-each-ref --format='%(tag)' "refs/tags/$tag") == "$tag" ]] || {
    echo "The tag was not made as $tag." >&2
    return 1
  }
  # Git chooses the program by the kind of the signature. The others would accept every key that somebody has once imported.
  git -c gpg.ssh.allowedSignersFile=deploy/release-signers -c gpg.program=false -c gpg.openpgp.program=false \
    -c gpg.x509.program=false verify-tag "$tag" || {
      echo "Nobody from deploy/release-signers has signed $tag." >&2
      return 1
    }
}
