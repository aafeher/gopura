# Development

## Stack

Always the newest stable version that works with the rest of the stack. Starting versions, current on 2026-12-26:

| Area            | Choice                                                                                 |
| --------------- | -------------------------------------------------------------------------------------- |
| Backend         | Go 1.27.5, standard library first (`net/http`, `log/slog`, `crypto`, `uuid`)           |
| API             | Huma 2.41.0 on `net/http`, OpenAPI 3.1 generated from code                             |
| API client      | openapi-typescript 7.13.0, openapi-fetch 0.17.0                                        |
| Database        | PostgreSQL 18.7, pgx 5.14.1, sqlc 1.32.0, goose 3.30.2                                 |
| Background jobs | River 0.51.3, in the same database and transaction                                     |
| Sign-in         | Keycloak 26.8.4, go-oidc 3.22.0                                                        |
| Interface       | Vue 3.5.48, TypeScript 6.0.3, Vite 8.4.6, Vue Router 5.7.6                             |
| Interface state | Pinia 4.1.1, Pinia Colada 2.0.4 for server data                                        |
| Components      | Nuxt UI 4.13.3 in Vue mode, Tailwind CSS 4.3.5, bundled Lucide icons                   |
| Translation     | Vue I18n 11.6.0                                                                        |
| Tests           | Go `testing`, testcontainers-go 0.45.0, Vitest 5.1.2, Playwright 1.66.1, axe 4.14.1    |
| Quality         | golangci-lint 2.16.0, ESLint 10.17.0, Prettier 3.10.3, ShellCheck 0.12.0, shfmt 3.15.0 |
| Packages        | pnpm 12.31.0, Node.js 26 for building only                                             |
| Proxy           | Caddy 2.11.9                                                                           |
| Tools and tasks | mise, which pins every tool and runs the project tasks                                 |

After the first commit of code the lockfiles and manifests are the truth. This table then lists choices, not patch versions.

### Held back on purpose

| Held                        | Reason                                                 | Remove when                                 |
| --------------------------- | ------------------------------------------------------ | ------------------------------------------- |
| PostgreSQL 18 instead of 19 | Keycloak 26.8 supports 14 to 18                        | Keycloak lists 19 as supported              |
| TypeScript 6.0 instead of 7 | The type checker for Vue files does not run with 7 yet | `vue-tsc` and `typescript-eslint` support 7 |

openapi-typescript 7.13.0 declares support for TypeScript 5 only. It works with 6.0, which `mise run check` proves by generating the client and checking its types. `web/pnpm-workspace.yaml` allows this one combination. Remove the exception when a version declares support for 6.

Check both holds with every dependency update. The holds are also set in [`.github/renovate.json`](../.github/renovate.json): change both places together.

## Set up

1. Install [mise](https://mise.jdx.dev/installing-mise.html), at least the version named in `mise.toml`.
2. Run `mise trust` and `mise install` in the checkout.
3. Run `mise run setup`. It installs a Git hook that checks commit messages.
4. Run `mise run check` and `mise run test`. The Go tests need a C compiler, because the race detector does. They also need a running Docker, because they start a real PostgreSQL and the real sign-in engine.
5. Run `mise run dev` and open `http://localhost:8000`.

`mise.toml` pins every tool by version, `mise.lock` by checksum for Linux (x64, arm64) and macOS (arm64, x64). Only govulncheck has none there: Go builds it from source and compares that with its public checksum database. `mise install` refuses a tool that is missing from the lockfile, and `mise run check` reports it. After changing a version run `mise lock` and commit both files. Packages of the interface, Prettier among them, are pinned in `web/pnpm-lock.yaml`.

The image of the portal is built with the same tools and the same task: `deploy/portal/Dockerfile` installs them from `mise.lock`. Every entry of `.gitignore` must also be in `deploy/portal/Dockerfile.dockerignore`, so that these files do not get into the build. A tracked file must not be listed there. `mise run test:image` needs OpenSSL 3.5. It checks that, and tries one example of every entry: add one for a new entry. The build does see `.git` with its configuration, because Go reads the version there. Only the program gets into the image, but a password in the address of the remote repository would stay in the build cache of your computer. In a linked Git worktree the program does not find its version, and the test fails.

## Development environment

`mise run dev` runs everything until you press `Ctrl C`. The first start takes a few minutes, because it downloads the images.

| Port | Service                        | Runs                        | After a change                                      |
| ---- | ------------------------------ | --------------------------- | --------------------------------------------------- |
| 8000 | Proxy, the address to open     | Caddy on your computer      | Start again                                         |
| 8001 | Portal                         | Go program on your computer | Built and started again, also after a new migration |
| 8002 | Health checks of the portal    | The same program            |                                                     |
| 8003 | Interface                      | Vite on your computer       | Appears at once                                     |
| 8004 | Sign-in engine, administration | Container                   | Start again                                         |
| 8005 | Database                       | Container                   | Start again                                         |
| 8006 | E-mails                        | Container                   |                                                     |
| 8007 | Example application            | Go program on your computer | Start again                                         |
| 8008 | Mail server                    | Container                   |                                                     |

- `GOPURA_DEV_PORT` moves all nine ports: it names the first one. Every checkout has data of its own, and with other ports two of them can run at the same time. One checkout runs only once.
- Everything listens on your computer only. The passwords are generated at the first start and lie in `.dev/passwords/`, which Git ignores.
- Sign in as `jane`, who is an administrator. The start password is in `.dev/passwords/jane`.
- The first start adds demo data: people, their manager, applications, and requests with decisions. `anna`, `ben`, `chloe` and `martin` can sign in, with the start password in `.dev/passwords/demo`. `scripts/dev/demo/demo.go` says who has asked for which role. Whatever you change stays, also after the next start. People and applications that were there before stay as they are.
- The [example application](../examples/app/README.md) at port 8007 lets `jane`, `anna` and `ben` in, and refuses the others.
- The portal sets up the sign-in engine, as in an installation. If its messages say that its key is not known, the data is from before the key: run `mise run dev:reset`.
- No e-mail leaves your computer. Port 8006 shows every message.
- After a change of queries or of the API run `mise run gen`.
- `mise run dev:reset` deletes the data. You need it after switching to a branch with fewer migrations, or after editing a migration that has already run.
- A change in `keycloak/theme` shows after a reload. After a change of colors, fonts or icons in `web/`, or of the e-mails in `locales/`, run `mise run gen`, because the theme has copies of them.
- Vite serves the interface here, not the portal, so the security headers are missing. `mise run e2e` tests the built program with them.
- If one service ends, all of them stop. To end the environment from a script, signal `scripts/dev.sh`, because `mise` does not pass a request to end on.

## Everyday tasks

So far `check` covers the pinned tools, formatting, Go code, generated code, the interface, its texts, the proxy, shell scripts, workflows, links and secrets. The others, and more checks, arrive with the [roadmap](../ROADMAP.md#m0-foundation).

| Task                      | Does                                                                            |
| ------------------------- | ------------------------------------------------------------------------------- |
| `mise run setup`          | Installs the Git hook for commit messages                                       |
| `mise run dev`            | All services with hot reload                                                    |
| `mise run dev:reset`      | Deletes the data of the development environment                                 |
| `mise run gen`            | Database code, OpenAPI file and TypeScript client                               |
| `mise run check`          | Format, lint, types, links, secrets. Under a minute.                            |
| `mise run scan`           | Known vulnerabilities and licenses, needs the internet                          |
| `mise run fmt`            | Formats all files                                                               |
| `mise run test`           | Unit and integration tests                                                      |
| `mise run build`          | Static binary in `bin/`, with the interface                                     |
| `mise run build:example`  | The example application, in `bin/`                                              |
| `mise run build:saml-app` | The application for the test of SAML, in `bin/`                                 |
| `mise run build:image`    | The images `gopura:local` and `gopura-keycloak:local`. Needs Docker.            |
| `mise run test:image`     | Builds the images, and tests them and the proxy as an installation runs them    |
| `mise run test:install`   | Installs a copy of this checkout, stops, breaks and restarts it. Needs Docker.  |
| `mise run test:update`    | Updates the previous release to this checkout and to broken ones. Needs Docker. |
| `mise run test:release`   | Builds and publishes the images like a release, on this computer. Needs Docker. |
| `mise run e2e`            | Browser tests against the full set of services                                  |

## Backend conventions

- Packages and their direction: see [architecture](architecture.md#code-layout). `.golangci.yaml` enforces the direction, and `scripts/import-rules.bats` tests that it does.
- `context.Context` first, errors wrapped with what was attempted, no panic outside start-up, no global state.
- Time, randomness and IDs come through small interfaces, so tests control them.
- Domain rules live in `internal/access` and are tested without a database.
- One transaction per use case, opened in one place. No call to another service while it is open.
- A new dependency needs a reason the standard library does not cover.

## API conventions

- Under `/api/v1`. Plural nouns, `kebab-case` paths, `camelCase` fields.
- Errors follow RFC 9457 with a stable `code`, for example `access.self_approval`. `internal/api/problem.go` lists them. Texts belong to the interface.
- An error that is not such a problem answers 500, and only the log contains it. Wrong input is named by its place, and its value is never repeated.
- Lists use cursors, not page numbers. Only the applications come all at once: they are few, and the interface sorts them in the language of the reader. Filters are explicit parameters.
- Changing an object requires its `version`. A conflict answers 409.
- Every operation declares its permission. Without one the program does not start.
- `mise run gen` writes the OpenAPI file `api/openapi.yaml` and the types of the client in `web/src/api/generated`. Both are committed. `mise run check` fails if they are outdated.

## Database conventions

- Migrations are SQL, forward only, numbered in sequence, and never changed after release.
- A migration must work while the previous version's data is in place. Removing a column takes two releases.
- Long operations are split. Indexes on large tables are created concurrently.
- Queries are SQL files in `internal/store/queries`. `mise run gen` turns them into Go code, which is committed. `mise run check` fails if it is outdated.
- Only `internal/store` talks to the database. A linter enforces it.
- Naming and types: see [data model](data-model.md#conventions).

## Interface conventions

- `<script setup lang="ts">`, strict types, no `any`.
- Server data only through Pinia Colada, except for who is signed in: `web/src/session.ts`. Pinia only for state of the interface.
- Folders by feature: `web/src/features/approvals/`. Shared parts in `web/src/components/`.
- Texts only through `t()`, `plural()` and `errorText()` from `web/src/i18n/`, dates and numbers through `web/src/i18n/format.ts`. Keys are complete in the source, never put together, otherwise the check reports them as unused.
- Colors, sizes and fonts only through tokens, addresses only through named routes.
- Filters and selection live in the address, so that every view can be linked.
- Components of the library are imported by name, for example `@nuxt/ui/components/Button.vue`.
- Only the client in `web/src/api/client.ts` talks to the API. Its types are generated, so a wrong path or field does not compile.
- Shortcuts are registered with `useShortcuts()` from `web/src/shell/shortcuts.ts`, so that they appear in the list and follow the setting.
- Icons must be found at build time. A name put together at run time is not bundled and will be missing.

## Shell scripts

Bash with strict mode, checked by ShellCheck, formatted by shfmt, tested with Bats. Safe to interrupt and to run again. Messages in English say what happens and what to do next. Logic that is not about Docker belongs in the binary, except in `setup.sh`, which runs before there is one.

## Tests

| Level         | Covers                                                   | Tools                          |
| ------------- | -------------------------------------------------------- | ------------------------------ |
| Domain        | Every rule, with the forbidden cases first               | Go, no database                |
| Integration   | Queries, transactions, jobs, migrations                  | Real PostgreSQL in a container |
| Contract      | Our Keycloak client, realm setup, reachable paths, theme | The pinned Keycloak image      |
| Interface     | Logic and components                                     | Vitest                         |
| End to end    | Main paths, in English and Hungarian, dark and light     | Playwright                     |
| Accessibility | Every screen                                             | axe in Playwright              |
| Operations    | Install, update, forced rollback, backup, restore        | Bats on a clean machine        |

- A bug fix starts with a failing test.
- Browser tests import `test` from `web/e2e/test.ts`. It fails on a request to another host, a violation of the content security policy and any message in the console.
- They are signed in as one person that `web/e2e/prepare.ts` creates. For the pages of administrators there is a second session, the one of the first administrator. A test that signs out uses a person of its own. All of them have the same authenticator app, and there a code works more than once.
- `mise run e2e` starts a whole installation with Docker: database, sign-in engine, portal, proxy and a mail server that keeps every message. It uses the ports 28481 to 28485 and 28487, 28486 for the [example application](../examples/app/README.md) and 28488 for a small one that uses SAML, `scripts/saml-app`. `E2E_PORT` moves them. It downloads its browser into the cache of Playwright in your home folder.
- `web/e2e/sign-in.spec.ts` opens every sign-in page. A new page of the engine makes it fail until the page is visited, or named there with the reason why nobody can reach it. With `SHOTS=<folder>` it saves pictures of all of them, and of the e-mails.
- Each permission has a test that it is refused without it.
- A browser test waits until the page is ready before it presses something. A visible button is not enough: its script can still be on the way, and then the click is lost. On the sign-in pages wait for the load, in the portal for the title inside of `#content`.
- No sleeping in tests, no dependence on order, no outside network.
- Coverage is a hint, not a goal. In `internal/access` every branch is covered.

## CI gates

A pull request can be merged only if all pass. The workflows only call `mise run` and the scripts of this repository, so everything can be repeated on your computer:

1. Format, lint, types
2. Generated code is current
3. Unit, integration and contract tests, with the race detector
4. End-to-end and accessibility tests
5. Migrations from the previous release
6. Known vulnerabilities, secrets in the diff, licenses of dependencies
7. Images build for both architectures, and the installation runs
8. Title and commits follow [the rules](../CONTRIBUTING.md#commits): type, footers, sign-off, and an author who matches the sign-off
9. No untranslated English or Hungarian text, no unused text
10. Links in the documentation work

Number 5 updates an installation of the newest release before the commit, see `mise run test:update`. Until there is one, it begins with the same version.

- The rule for `main` requires two checks: "All checks", which waits for the others, and "Title and commits". A new job in `check.yml` must be listed in `needs` of "All checks".
- Gate 10 covers links between our documents. Links to other sites are checked once a week, because a failure there is rarely ours.
- The search for secrets reads every commit of the branch. If it is wrong about a line, end that line with a comment `gitleaks:allow`.
- A package whose content ends up in the built interface belongs to `dependencies`, not `devDependencies`: the license check skips the latter.
- The interface carries the license texts of everything in the program: `scripts/licenses` collects them after the interface is built, and the settings link to them. The build stops if a package has no text.
- Known vulnerabilities are looked up every night too, on `main`. GitHub stops such runs after 60 days without a commit.
- Workflows get no secret and may only read, except the one for a release. `mise run check` checks them with actionlint and zizmor.
- After a merge everything except "Title and commits" runs on `main` again. Only there the tests of the scripts also run on macOS, with the Bash 3.2 that it ships and on Intel, because these machines are scarce and those with ARM even more so. Look at the result after changing a script. A pull request does not have to be based on the newest `main`.

## Dependencies

- **Allowed in the product:** Apache-2.0, MIT, BSD, ISC, MPL-2.0, PostgreSQL, Unicode, and OFL for fonts. Anything else needs a decision.
- **Tools** that only build or test may have any open source license. This includes packages that a library of the interface needs, but that are not in the built interface. Each of them is listed in `osv-scanner.toml`: before adding one, check the built files.
- Updates arrive as pull requests from Renovate: minor, patch and digest updates grouped weekly, major versions and lock file maintenance separately. Security updates come alone and at once. Keycloak, PostgreSQL, Caddy and Go have no automatic security alerts here, so each of their updates comes alone and at once.
- **Keycloak** updates run the full contract, theme and end-to-end tests, with a comparison of every sign-in page before and after. Its release and upgrade notes are read each time.

## Versions and releases

- [Semantic Versioning](https://semver.org/). Before 1.0 a minor release may break things, with instructions in the changelog.
- One `main` branch, always releasable. A release is a signed tag on `main`. There are no release branches.
- The changelog is generated from the commits, then edited for readers. What operators must do before an update stands under `### Before you update` in the section of the version: `update.sh --yes` stops there.
- `deploy/update-from` names the oldest release that can be updated directly to this one. Raise it when a migration or a key of the maintainer needs a release in between.
- `update.sh` starts in the installed release and continues in the new one. What the old part hands over must stay as it is: the variable `GOPURA_UPDATE_TO`, the options, and the files in `data/update`.
- A release contains the source, images for both architectures, SBOM, signatures and provenance.
- A pushed tag `vX.Y.Z` starts `.github/workflows/release.yml`. It stops unless a key in `deploy/release-signers` has signed the tag, the commit is on `main` with all checks passed, and the changelog has a section for the version. Then it builds each image on its own architecture, signs both, checks the signatures as a server does, and publishes the notes. A published release is never replaced. The steps are in `scripts/release/release.sh`.
- Images: `ghcr.io/aafeher/gopura` and `ghcr.io/aafeher/gopura-keycloak`, with the same version number.
- A security release of Keycloak, PostgreSQL or the proxy is followed by a Gopura release. Target: 3 working days for critical, 14 days for other vulnerabilities.

## Documentation

English, short sentences, present tense. Write only what the reader needs to act or decide. Say a thing in one place and link to it. Tables for facts, lists for steps, prose for reasons. A change in behavior and its documentation are in the same pull request.
