#!/usr/bin/env bash
# Installs the Git hook that checks commit messages. Safe to run again.
set -euo pipefail

if [[ -n $(git config --get core.hooksPath || true) ]]; then
  echo "Git uses its own hooks folder (core.hooksPath), so nothing was installed." >&2
  echo "Call this from its commit-msg hook: scripts/check-commit.sh message \"\$1\"" >&2
  exit 1
fi

hook=$(git rev-parse --git-path hooks)/commit-msg
# shellcheck disable=SC2016
content='#!/usr/bin/env bash
# Installed by "mise run setup".
# A branch from before the check has no script.
[[ -x scripts/check-commit.sh ]] || exit 0
exec scripts/check-commit.sh message "$1"'

if [[ -e $hook && $(cat "$hook") != "$content" ]]; then
  echo "$hook exists already and was not changed." >&2
  echo "Remove it and run this again, or call from it: scripts/check-commit.sh message \"\$1\"" >&2
  exit 1
fi

mkdir -p "$(dirname "$hook")"
printf '%s\n' "$content" >"$hook"
chmod +x "$hook"
echo "Commit messages are now checked when you commit."
