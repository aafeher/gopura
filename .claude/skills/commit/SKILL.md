---
name: commit
description: Commit finished work and open a pull request for Gopura. Use when asked to commit, push or open a pull request.
argument-hint: "[commit | pr]"
---

# Commit and pull request

The rules are in `CONTRIBUTING.md`. Do only what was asked: a commit is not a push, a push is not a pull request.

## Before

1. Look at the whole difference. One topic only, otherwise split it.
2. No debug output, no commented-out code, no secrets, no personal settings.
3. Checks and affected tests pass. If not, say so and do not commit.
4. Never commit on `main`. Branch name: `type/short-description`.

## Commit

- Conventional Commit in English, imperative, at most 72 characters, a scope from the list.
- Body only if the reason is not obvious.
- Sign off with `-s`. Allowed footers: `Signed-off-by`, `Fixes`, `Refs`, `BREAKING CHANGE`. **Nothing else.**
- The author is the person whose Git identity is configured. Do not change the identity.

After committing read the message back with `git log -1 --format=fuller`. Compare author and footers with the rules in `CONTRIBUTING.md`, and amend what differs before anything is pushed.

## Pull request

- Title: a Conventional Commit for the whole change.
- Fill in the template briefly, in English, and in plain sentences. Tick only what is true. Add nothing that the template does not ask for.
- Attach screenshots for changes of the interface, or say that they are missing.
- Read the published text back.

Report the branch, the commit and the address. Merging is left to the maintainer.
