# Working on Gopura

Self-hosted access requests, approvals and access reviews for OIDC and SAML applications. Go backend, Vue interface, PostgreSQL, Keycloak as a hidden sign-in engine, delivered with Docker Compose.

This page is the short version. The documents it points to are the contract.

## Hard rules

1. **Everything in the repository is English,** except translations.
2. **Commits and pull requests follow [CONTRIBUTING.md](CONTRIBUTING.md) to the letter:** form, author, sign-off, and only the listed footers. Branches are named `type/short-description`.
3. **Commit, push, open a pull request, tag or release only when asked.** Being asked once does not cover the next time.
4. **No code from projects under GPL, AGPL, EUPL or source-available licenses.** Their documentation may be read, their code is not copied or paraphrased.
5. **Never read, print or commit secrets.** `.env`, `secrets/`, `backups/`, keys.
6. **Products are named only if Gopura integrates or depends on them.** Never as a model or comparison.

## Before you work

Read what the task touches. Do not load everything.

| Task about                               | Read                   |
| ---------------------------------------- | ---------------------- |
| What comes next                          | `ROADMAP.md`           |
| Components, packages, paths              | `docs/architecture.md` |
| Tables, access rules                     | `docs/data-model.md`   |
| Sessions, secrets, cryptography, headers | `docs/security.md`     |
| Screens, components, keyboard            | `docs/design.md`       |
| Texts, languages                         | `docs/i18n.md`         |
| Install, update, backup                  | `docs/operations.md`   |
| Conventions, tests, dependencies         | `docs/development.md`  |
| Why something is the way it is           | `docs/decisions.md`    |
| Commits, pull requests                   | `CONTRIBUTING.md`      |

If a request or the code contradicts the documents, say so and propose which one should change. Never deviate silently.

## Invariants

Breaking one of these is a bug, however good the reason looks:

- Only `internal/keycloak` talks to Keycloak. `internal/access` knows neither HTTP nor SQL nor Keycloak.
- The portal never receives a password that a person chose, and the browser never receives a token.
- Nobody approves their own access, not even as a deputy.
- A change of access, its log entry and its job are one transaction. External calls come after it.
- Every route declares a permission. Default is refusal.
- The log is insert-only and contains no secrets and no personal data.
- The visible word "Keycloak" never reaches an ordinary user.
- Templates of the sign-in engine are never copied. Style, images and texts only.
- The interface contacts no other host. Icons and fonts are bundled.
- No text, color or address written directly into a component.

## How to work

- **Small steps.** One roadmap item, one topic per branch. If an item is larger than a day of review, split it and say how.
- **Plan first** for anything that touches more than one package: files, tests, risks, in a few lines. Then start. Ask only if the answer changes the result and the documents do not settle it. Bring a recommendation.
- **Do not trust memory for versions, options or APIs.** Look in the lockfile, the installed source or the current official documentation. If you could not check something, say so.
- **Newest stable version, unless held back** in `docs/development.md`. Check the "held back" table when you touch dependencies.
- **Test first for rules and bugs.** The forbidden case comes before the allowed one.
- **Simplest thing that keeps the invariants.** No layer, option or dependency for a future that is not on the roadmap.
- **Finish completely:** code, tests, English and Hungarian texts, documentation, and the tick in the roadmap belong together.
- **Report honestly.** What works, what was checked and how, what is open. A failing or skipped test is named, never hidden.

## Commands

Defined by roadmap items M0.2 and M0.7: `mise run dev`, `gen`, `setup`, `check`, `fmt`, `test`, `build`, `e2e`. Until they exist, creating them is part of the work. Afterwards use them instead of calling tools directly.

Before saying "done": `mise run check` and the tests of what changed. Before a pull request: everything.

## Skills

| Skill             | For                                         |
| ----------------- | ------------------------------------------- |
| `/roadmap-item`   | Take the next item from plan to finished    |
| `/migration`      | Change the database                         |
| `/endpoint`       | Add or change an API operation              |
| `/screen`         | Build or change a screen                    |
| `/language`       | Add or complete a language                  |
| `/application`    | Connect an application and write its guide  |
| `/upgrade`        | Update dependencies, Keycloak or PostgreSQL |
| `/check-security` | Review a change as an attacker would        |
| `/commit`         | Commit and open a pull request              |
| `/release`        | Publish a version                           |

For an independent look at a finished change use the `reviewer` agent.
