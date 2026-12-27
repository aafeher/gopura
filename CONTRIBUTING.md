# Contributing

Issues and pull requests are welcome. For anything larger than a fix, open an issue first.

## Before you start

- [AGENTS.md](AGENTS.md) is the short version of all project rules, for people and tools alike.
- [Development](docs/development.md) explains the setup, conventions and tests.
- [Decisions](docs/decisions.md) lists what is settled. To change one, open an issue.
- Vulnerabilities go through [SECURITY.md](SECURITY.md), never through a public issue.

## Commits

[Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/), in English, in the imperative: `feat(access): expire requests without a decision`

| Type                                               | Use                                 | Release |
| -------------------------------------------------- | ----------------------------------- | ------- |
| `feat`                                             | New behavior for users or operators | minor   |
| `fix`                                              | Bug fix                             | patch   |
| `perf`                                             | Faster, same behavior               | patch   |
| `refactor`, `test`, `docs`, `build`, `ci`, `chore` | No change in behavior               | none    |

- **Scopes:** `access`, `api`, `audit`, `auth`, `config`, `db`, `deploy`, `i18n`, `jobs`, `keycloak`, `mail`, `theme`, `ui`, `deps`.
- **Subject:** at most 72 characters, no period at the end. The number that GitHub adds when merging, such as `(#12)`, does not count.
- **Body:** only if the reason is not obvious. Explain why, not what.
- **Breaking change:** `!` after the scope and a `BREAKING CHANGE:` footer that tells operators what to do.
- **Footers:** only `Signed-off-by`, `Fixes`, `Refs` and `BREAKING CHANGE`. The check rejects everything else.
- **Author:** the person who submits the change and answers for it. Author and sign-off are the same.

Sign off every commit with `git commit -s`. It certifies the [Developer Certificate of Origin](https://developercertificate.org/). There is no contributor license agreement.

`mise run setup` installs a Git hook that checks these rules when you commit. Git skips the hook for some commands, such as `git revert`. Before a push, `scripts/check-commit.sh range main..HEAD` checks the whole branch. CI checks the branch and the title of the pull request.

## Pull requests

- One topic per pull request, from a short-lived branch named `type/short-description`.
- The title is a Conventional Commit: it becomes the commit on `main` (squash merge).
- All checks are green, new behavior has a test, and the documentation is updated in the same pull request.
- Interface changes come with screenshots in dark and light.

## Licenses

Contributions are accepted under the [Apache License 2.0](LICENSE). You must have the right to submit what you submit. Do not copy code from projects under the GPL, AGPL, EUPL or a source-available license. New dependencies follow the [license rules](docs/development.md#dependencies).
