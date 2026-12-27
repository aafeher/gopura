#!/usr/bin/env bash
# Checks commit messages against the rules in CONTRIBUTING.md.
#
#   check-commit.sh message FILE    a message about to be committed (Git hook)
#   check-commit.sh range RANGE     the commits of a range, without merges
#   check-commit.sh title TEXT      the title of a pull request, which becomes the commit on main
#   check-commit.sh types|scopes    the allowed values
set -euo pipefail

types="feat fix perf refactor test docs build ci chore"
scopes="access api audit auth config db deploy i18n jobs keycloak mail theme ui deps"
max_length=72

# In variables, because Bash 3.2 cannot parse these inside [[ ]].
subject_pattern='^([a-z]+)(\(([^)]*)\))?(!)?: [^ ]'
number_pattern='^(.*[^ ]) *\(#[0-9]+\)$'
footer_pattern='^(Signed-off-by: |Fixes: |Fixes #|Refs: |Refs #|BREAKING CHANGE: )[^ ]'
# "Word: text" and "Word #12", also behind a "#", but not an address like https://.
footer_like_pattern='^(# *)?[A-Za-z0-9][A-Za-z0-9-]*( *:([^/]|$)| #[0-9])'
footer_address_pattern='^(# *)?[A-Za-z0-9][A-Za-z0-9-]* *:.*<[^>]*@'

contains() {
  [[ $2 != *" "* && " $1 " == *" $2 "* ]]
}

# Characters, not bytes, whatever the locale is.
length() {
  printf '%s' "$1" | LC_ALL=C tr -d '\200-\277' | LC_ALL=C wc -c | tr -d ' '
}

# check_paragraph AUTHOR IS_LAST LINE...
# Part of check. Sets its variables signed and breaking_footer.
check_paragraph() {
  local author=$1 is_last=$2 line only_footers=yes
  shift 2
  for line in "$@"; do
    case $line in
    "BREAKING CHANGE: "*) breaking_footer=yes ;;
    "Signed-off-by: "*)
      signed=yes
      if [[ ${line#Signed-off-by: } != "$author" ]]; then
        echo "\"$line\" is not the author, $author"
      fi
      if ((! is_last)); then echo "\"$line\" must be a footer in the last paragraph"; fi
      ;;
    esac
    if ! [[ $line =~ $footer_pattern || $line =~ $footer_like_pattern || $line == " "* ]]; then
      only_footers=""
    fi
  done
  for line in "$@"; do
    # An indented line continues the one before it.
    if [[ $line =~ $footer_pattern || $line == " "* ]]; then continue; fi
    if [[ $line =~ $footer_address_pattern ]] ||
      [[ -n $only_footers && $line =~ $footer_like_pattern ]]; then
      echo "footer not allowed, rephrase it if it is text: \"$line\""
    elif ((is_last)) && [[ -n $signed ]]; then
      echo "not a footer, separate it with an empty line or indent it: \"$line\""
    fi
  done
}

# check_subject SUBJECT: prints one line for each problem. Sets breaking_mark, a variable of check.
check_subject() {
  local subject=$1
  # GitHub adds the number of the pull request to the title when it merges.
  if [[ $subject =~ $number_pattern ]]; then subject=${BASH_REMATCH[1]}; fi

  if [[ $subject =~ $subject_pattern ]]; then
    breaking_mark=${BASH_REMATCH[4]}
    contains "$types" "${BASH_REMATCH[1]}" ||
      echo "unknown type \"${BASH_REMATCH[1]}\", use one of: $types"
    if [[ -n ${BASH_REMATCH[2]} ]]; then
      contains "$scopes" "${BASH_REMATCH[3]:-(empty)}" ||
        echo "unknown scope \"${BASH_REMATCH[3]}\", use one of: $scopes"
    fi
  else
    echo "the subject must look like \"type(scope): what changes\", with a type from: $types"
  fi
  if (($(length "$subject") > max_length)); then
    echo "the subject has $(length "$subject") characters, at most $max_length are allowed"
  fi
  if [[ $subject == *. ]]; then echo "the subject ends with a period"; fi
}

# check MESSAGE AUTHOR: prints one line for each problem.
check() {
  local author=$2 line i count=0
  local breaking_mark="" breaking_footer="" signed=""
  local lines=() paragraph=()
  while IFS= read -r line; do
    lines[count]=$line
    count=$((count + 1))
  done <<<"$1"

  if [[ -z ${lines[0]} ]]; then
    echo "the message is empty"
    return
  fi

  check_subject "${lines[0]}"
  if [[ -n ${lines[1]:-} ]]; then echo "an empty line must follow the subject"; fi

  for ((i = 1; i <= count; i++)); do
    if ((i < count)) && [[ -n ${lines[i]} ]]; then
      paragraph+=("${lines[i]}")
    elif [[ -n ${paragraph[*]:-} ]]; then
      check_paragraph "$author" "$((i == count))" "${paragraph[@]}"
      paragraph=()
    fi
  done

  if [[ -z $signed ]]; then echo "the sign-off is missing, commit with: git commit -s"; fi
  if [[ -n $breaking_mark && -z $breaking_footer ]]; then
    echo "\"!\" needs a footer \"BREAKING CHANGE: what operators must do\""
  fi
  if [[ -z $breaking_mark && -n $breaking_footer ]]; then
    echo "\"BREAKING CHANGE\" needs a \"!\" before the colon of the subject"
  fi
}

check_title() {
  local breaking_mark
  if [[ $1 == *$'\n'* ]]; then echo "a title has only one line"; fi
  check_subject "$1"
}

# refuse WHAT PROBLEMS: fails if there are any.
refuse() {
  local problems=$2 line
  [[ -n $problems ]] || return 0
  {
    echo "$1"
    while IFS= read -r line; do echo "  - $line"; done <<<"$problems"
    echo "The rules are in CONTRIBUTING.md."
  } >&2
  return 1
}

# report NAME MESSAGE AUTHOR
report() {
  local problems
  # Without "return" a check that breaks would count as one without problems.
  problems=$(check "$2" "$3") || return
  refuse "Commit message refused: $1" "$problems"
}

# show FORMAT COMMIT
show() {
  git log -1 --no-show-signature --format="$1" "$2"
}

case "${1:-}" in
message)
  # Git writes the text of a merge itself.
  if git rev-parse -q --verify MERGE_HEAD >/dev/null; then exit 0; fi
  # Without an editor Git sets GIT_EDITOR to ":" and keeps lines that start with "#".
  if [[ ${GIT_EDITOR:-} == ":" ]]; then
    message=$(git stripspace <"$2")
  else
    # Everything below the scissors line is the difference shown by "git commit -v".
    message=$(sed '/^[^ ]* -\{10,\} >8 -\{10,\}$/,$d' "$2" | git stripspace --strip-comments)
  fi
  author=$(git var GIT_AUTHOR_IDENT | sed 's/ [0-9]* [-+][0-9]*$//')
  report "${message%%$'\n'*}" "$message" "$author"
  ;;
range)
  # A single revision means this one commit.
  if [[ $2 == *..* ]]; then
    commits=$(git rev-list --no-merges --reverse "$2")
  else
    commits=$(git rev-parse --verify "$2^{commit}")
  fi
  failed=0
  for commit in $commits; do
    report "$(show '%h %s' "$commit")" "$(show %B "$commit" | git stripspace)" \
      "$(show '%an <%ae>' "$commit")" || failed=1
  done
  exit "$failed"
  ;;
title)
  problems=$(check_title "$2")
  refuse "Title refused: $2" "$problems"
  ;;
types) tr ' ' '\n' <<<"$types" ;;
scopes) tr ' ' '\n' <<<"$scopes" ;;
*)
  echo "Usage: check-commit.sh message FILE | range RANGE | title TEXT | types | scopes" >&2
  exit 2
  ;;
esac
