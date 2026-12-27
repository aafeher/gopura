#!/usr/bin/env bats

setup() {
  export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
  export GIT_AUTHOR_NAME="Ada Example" GIT_AUTHOR_EMAIL="ada@example.com"
  export GIT_COMMITTER_NAME="$GIT_AUTHOR_NAME" GIT_COMMITTER_EMAIL="$GIT_AUTHOR_EMAIL"
  scripts="$BATS_TEST_DIRNAME"
  signoff="Signed-off-by: Ada Example <ada@example.com>"
  cd "$BATS_TEST_TMPDIR" || return
  git init -q -b main .
}

# Checks a message made of the given lines.
check() {
  printf '%s\n' "$@" >message
  run "$scripts/check-commit.sh" message message
}

refused() {
  [ "$status" -eq 1 ]
  [[ "$output" == *"$1"* ]]
}

accepted() {
  echo "$output"
  [ "$status" -eq 0 ]
}

# Refused

@test "refuses an unknown type" {
  check "feature: add a thing" "" "$signoff"
  refused "type"
}

@test "refuses a subject without a type" {
  check "Add a thing" "" "$signoff"
  refused "type"
}

@test "refuses an unknown scope" {
  check "feat(kitchen): add a thing" "" "$signoff"
  refused "scope"
}

@test "refuses an empty scope" {
  check "feat(): add a thing" "" "$signoff"
  refused "scope"
}

@test "refuses a missing space after the colon" {
  check "feat:add a thing" "" "$signoff"
  refused "type"
}

@test "refuses 73 characters" {
  check "docs: $(printf 'a%.0s' {1..67})" "" "$signoff"
  refused "72"
}

@test "refuses a period at the end" {
  check "docs: add a thing." "" "$signoff"
  refused "period"
}

@test "refuses a period before the pull request number" {
  check "docs: add a thing. (#12)" "" "$signoff"
  refused "period"
}

@test "refuses a body without an empty line before it" {
  check "docs: add a thing" "Because." "" "$signoff"
  refused "empty line"
}

@test "refuses a missing sign-off" {
  check "docs: add a thing"
  refused "sign-off"
}

@test "refuses a sign-off by somebody else" {
  check "docs: add a thing" "" "Signed-off-by: Bob Example <bob@example.com>"
  refused "author"
}

@test "refuses a second sign-off by somebody else" {
  check "docs: add a thing" "" "$signoff" "Signed-off-by: Bob Example <bob@example.com>"
  refused "author"
}

@test "refuses a sign-off that is not in the last paragraph" {
  check "docs: add a thing" "" "$signoff" "" "More text."
  refused "footer"
}

@test "refuses another footer" {
  check "docs: add a thing" "" "Reviewed-by: Bob Example <bob@example.com>" "$signoff"
  refused "Reviewed-by"
}

@test "refuses another footer in an earlier paragraph" {
  check "docs: add a thing" "" "Co-authored-by: Bob Example <bob@example.com>" "" "$signoff"
  refused "Co-authored-by"
}

@test "refuses free text among the footers" {
  check "docs: add a thing" "" "Made on a Sunday" "$signoff"
  refused "Made on a Sunday"
}

@test "refuses an allowed footer in the wrong case" {
  check "docs: add a thing" "" "signed-off-by: Ada Example <ada@example.com>"
  refused "signed-off-by"
}

@test "refuses a breaking change without the footer" {
  check "feat(api)!: remove a thing" "" "$signoff"
  refused "BREAKING CHANGE"
}

@test "refuses the breaking change footer without the mark" {
  check "feat(api): remove a thing" "" "BREAKING CHANGE: use the other thing" "" "$signoff"
  refused "!"
}

@test "refuses an empty message" {
  check ""
  refused "empty"
}

@test "names every problem at once" {
  check "Add a thing."
  refused "type"
  refused "period"
  refused "sign-off"
}

@test "refuses two scopes" {
  check "feat(access api): add a thing" "" "$signoff"
  refused "scope"
}

@test "refuses other footers in a paragraph of their own" {
  for line in "Closes: #12" "Closes #12" "Cc: Bob <bob@example.com>" "Co-authored-by : Bob <bob@example.com>"; do
    check "docs: add a thing" "" "$line" "" "$signoff"
    refused "$line"
  done
}

@test "refuses a footer with an address inside a text" {
  check "docs: add a thing" "" "Some text" "Co-authored-by: Bob <bob@example.com>" "" "$signoff"
  refused "Co-authored-by"
}

@test "refuses text that only starts like an allowed footer" {
  check "docs: add a thing" "" "Fixes many things" "$signoff"
  refused "Fixes many things"
}

@test "refuses text after a breaking change that is not indented" {
  check "feat(api)!: remove a thing" "" "BREAKING CHANGE: use the other thing" "More text" "$signoff"
  refused "More text"
}

@test "refuses a period before spaces and the pull request number" {
  check "docs: add a thing.  (#12)" "" "$signoff"
  refused "period"
}

# Accepted

@test "accepts a subject with a sign-off" {
  check "docs: add a thing" "" "$signoff"
  accepted
}

@test "accepts scope, body and footers" {
  check "fix(jobs): retry a thing" "" "The other side may be down: wait." "" "Fixes #12" "Refs: #13" "$signoff"
  accepted
}

@test "accepts a breaking change" {
  check "feat(api)!: remove a thing" "" "BREAKING CHANGE: use the other thing" "and restart" "" "$signoff"
  accepted
}

@test "accepts an indented second line of a breaking change" {
  check "feat(api)!: remove a thing" "" "BREAKING CHANGE: use the other thing" "  and restart" "$signoff"
  accepted
}

@test "accepts a colon inside a text" {
  check "docs: add a thing" "" "The view is" "read-only: used by reports." "" "https://example.com/a" "" "$signoff"
  accepted
}

@test "accepts 72 characters, without the pull request number" {
  check "docs: $(printf 'a%.0s' {1..66}) (#1234)" "" "$signoff"
  accepted
}

@test "counts characters, not bytes" {
  check "docs: $(printf 'é%.0s' {1..66})" "" "$signoff"
  accepted
}

@test "ignores comments and the difference below the scissors line" {
  check "docs: add a thing" "" "$signoff" "# Please enter the message" \
    "# ------------------------ >8 ------------------------" "Other-footer: from the difference"
  accepted
}

@test "knows the scissors line with another comment character" {
  check "docs: add a thing" "" "$signoff" \
    "; ------------------------ >8 ------------------------" "Other-footer: from the difference"
  accepted
}

@test "accepts exactly the types and scopes in CONTRIBUTING.md" {
  guide="$scripts/../CONTRIBUTING.md"
  # shellcheck disable=SC2016
  types=$(sed -n '/^| Type/,/^$/p' "$guide" | cut -d'|' -f2 | grep -o '`[a-z]*`' | tr -d '`' | sort)
  # shellcheck disable=SC2016
  scopes=$(grep '^- \*\*Scopes:' "$guide" | grep -o '`[a-z0-9]*`' | tr -d '`' | sort)
  [ -n "$types" ]
  [ -n "$scopes" ]
  [ "$types" = "$("$scripts/check-commit.sh" types | sort)" ]
  [ "$scopes" = "$("$scripts/check-commit.sh" scopes | sort)" ]
}

# Ranges

@test "checks every commit of a range" {
  git commit -q --allow-empty -m "Before the rules"
  git commit -q --allow-empty -s -m "docs: add a thing"
  run "$scripts/check-commit.sh" range HEAD~1..HEAD
  accepted
  git commit -q --allow-empty -m "Bad one"
  git commit -q --allow-empty -s -m "docs: add another thing"
  run "$scripts/check-commit.sh" range HEAD~3..HEAD
  refused "Bad one"
}

@test "compares the sign-off with the author of the commit" {
  git commit -q --allow-empty -s -m "docs: add a thing" --author "Bob Example <bob@example.com>"
  run "$scripts/check-commit.sh" range HEAD
  refused "author"
}

@test "ignores the signature check that Git can print" {
  git config log.showSignature true
  git config gpg.format ssh
  git config user.signingKey "$PWD/key"
  ssh-keygen -q -t ed25519 -N "" -f key
  echo "ada@example.com $(cat key.pub)" >signers
  git config gpg.ssh.allowedSignersFile "$PWD/signers"
  git commit -q -S --allow-empty -s -m "docs: add a thing"
  [[ "$(git log -1 --format=%B)" == Good* ]]
  run "$scripts/check-commit.sh" range HEAD
  accepted
}

@test "fails on a range that does not exist" {
  run "$scripts/check-commit.sh" range nowhere..HEAD
  [ "$status" -ne 0 ]
}

# Hook

@test "the installed hook refuses and accepts commits" {
  mkdir scripts
  cp "$scripts/check-commit.sh" scripts/
  "$scripts/install-hook.sh"
  "$scripts/install-hook.sh"
  run git commit -q --allow-empty -s -m "Add a thing"
  [ "$status" -ne 0 ]
  run git commit -q --allow-empty -s -m "docs: add a thing"
  accepted
  run git commit -q --amend --allow-empty -s --no-edit --author "Bob Example <bob@example.com>"
  [ "$status" -ne 0 ]
}

@test "the hook sees lines with a hash that Git keeps" {
  mkdir scripts
  cp "$scripts/check-commit.sh" scripts/
  "$scripts/install-hook.sh"
  run git commit -q --allow-empty -s -m "docs: add a thing" -m "# Co-authored-by: Bob <bob@example.com>"
  [ "$status" -ne 0 ]
  # shellcheck disable=SC2016
  printf '#!/bin/sh\necho "# a comment" >>"$1"\n' >editor
  chmod +x editor
  GIT_EDITOR="$PWD/editor" run git commit -q --allow-empty -s -e -v -m "docs: add a thing"
  accepted
}

@test "the installer keeps a hook that is not ours" {
  echo "echo mine" >.git/hooks/commit-msg
  run "$scripts/install-hook.sh"
  [ "$status" -eq 1 ]
  [ "$(cat .git/hooks/commit-msg)" = "echo mine" ]
}

@test "the installer does not write into a shared hooks folder" {
  mkdir shared
  git config core.hooksPath "$PWD/shared"
  run "$scripts/install-hook.sh"
  [ "$status" -eq 1 ]
  [ -z "$(ls shared)" ]
}

# Titles of pull requests

@test "refuses a title that breaks the rules of a subject" {
  for title in "Add a thing" "feature: add a thing" "feat(kitchen): add a thing" "feat: add a thing." "" \
    "docs: $(printf 'a%.0s' {1..67})"; do
    run "$scripts/check-commit.sh" title "$title"
    refused "Title refused"
  done
}

@test "refuses a title with a second line" {
  run "$scripts/check-commit.sh" title $'feat: add a thing\n\nSigned-off-by: Eve <eve@example.com>'
  refused "one line"
}

@test "a title is never run as a command" {
  # shellcheck disable=SC2016 # The commands must arrive as text.
  run "$scripts/check-commit.sh" title 'feat: add $(touch run) `touch run`; touch run'
  accepted
  [ ! -e run ]
}

@test "accepts a title without a sign-off, also with a mark for a breaking change" {
  for title in "feat: add a thing" "feat(api)!: remove a thing" "chore(deps): update a thing (#12)"; do
    run "$scripts/check-commit.sh" title "$title"
    accepted
  done
}

@test "nothing is accepted if the check itself breaks" {
  # shellcheck disable=SC2016 # The copy must read the variable, not this test.
  sed 's/^check_subject() {$/& : "$not_set"/' "$scripts/check-commit.sh" >broken.sh
  chmod +x broken.sh
  printf 'feat: add a thing\n\n%s\n' "$signoff" >message
  git commit -q --allow-empty --file message
  for mode in "message message" "range HEAD" "title title"; do
    # shellcheck disable=SC2086 # Two words.
    run ./broken.sh $mode
    [ "$status" -ne 0 ]
    [[ $output == *not_set* ]]
  done
}
