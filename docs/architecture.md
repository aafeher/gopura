# Architecture

## Components

```mermaid
flowchart LR
  user([Browser]) --> proxy
  app([Connected application]) --> proxy
  subgraph server[One installation]
    proxy[proxy<br/>TLS, path filter] --> gopura
    proxy --> keycloak
    gopura[gopura<br/>portal, API, jobs] --> keycloak[keycloak<br/>sign-in engine]
    gopura --> db[(postgres)]
    keycloak --> db
  end
  gopura --> mail([Mail server])
  keycloak --> mail
```

| Service    | Task                                                                                                                         | Data on disk |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------- | ------------ |
| `proxy`    | Only entry point. TLS, certificates, path filter.                                                                            | Certificates |
| `gopura`   | One Go binary: interface, API, migrations and background jobs.                                                               | None         |
| `keycloak` | Passwords, passkeys, second factors, sessions, tokens. Own image: official release, prepared for PostgreSQL, with our theme. | None         |
| `postgres` | One server, two databases, separate owners: `gopura` and `keycloak`.                                                         | All data     |

Two more containers do their work at every start and end: `databases` creates what is missing in `postgres`, then `migrate` updates the tables. Only then do `keycloak` and `gopura` start.

## Who owns what

| Data                                                                   | Owner    |
| ---------------------------------------------------------------------- | -------- |
| Password, passkey, second factor, sign-in session                      | Keycloak |
| Access in effect: group membership and token content                   | Keycloak |
| People, applications, roles, requests, decisions, approved access, log | Gopura   |

Gopura is the source of what **should** be true, Keycloak of what **is** true. A daily job compares the two.

## Reachable paths

Everything runs on one host name. The proxy normalizes the path first, then applies an allowlist. Everything else is answered with 404, and so is a path that a service could read differently: with dot segments, double slashes, `;`, backslashes, or an encoded dot, slash, `;`, backslash, percent sign or NUL. The rules are in [`deploy/proxy/Caddyfile`](../deploy/proxy/Caddyfile).

| Path                                                 | Goes to    |
| ---------------------------------------------------- | ---------- |
| `/realms/gopura/protocol/`                           | `keycloak` |
| `/realms/gopura/login-actions/`                      | `keycloak` |
| `/realms/gopura/.well-known/`                        | `keycloak` |
| `/resources/`                                        | `keycloak` |
| Everything outside `/realms`, `/admin`, `/resources` | `gopura`   |

Never reachable from outside: the admin console and admin API, the `master` realm, the account console, client registration, metrics and health endpoints. `gopura` answers health checks on a second, internal address that the proxy does not know. For emergencies `emergency.sh` opens the admin console on the server itself, in a second engine that the proxy does not reach.

`scripts/proxy.bats` walks through encoded and `..` variants to prove the list tight, over HTTP/1.1, HTTP/2 and HTTP/3. Requests for another host name are answered with 421. `web/e2e/sign-in.spec.ts` walks through the sign-in pages behind the proxy to prove it complete, and names the pages that nobody can reach yet.

## Main flows

**Sign in.** The portal redirects to the sign-in engine (code flow, PKCE), gets the tokens on the server side and sets an opaque session cookie. The browser never holds a token. The language is passed along, and the browser remembers the theme for both, so the pages look like one product.

**Change the password or add a second factor.** A button in the settings starts the same redirect with the parameter `kc_action`, which opens exactly that page and returns to the settings afterwards. The portal allows three tasks: password, authenticator app and passkey. They run through a complete sign-in, so the portal gets a new session. The settings say how the task ended, but only in the tab that began it. The account console is not needed.

**Add an application.** The portal saves the application with its roles, the log entries and the job in one transaction. The job makes the client in the engine, with a role and a group for each role of the application. If it stops halfway, it continues where it was. Until it has succeeded, the application is not ready. Every later change takes the same way.

**Show or renew a client secret.** The portal asks the engine while the administrator waits, because only the engine has the secret. The log entry is written first. It stays if the engine does not answer, because a new secret may exist all the same.

**Request to access**

1. The person picks a role, a reason and an end date.
2. Gopura checks the rules: requestable, longest duration, exclusions.
3. The approval steps follow each other. Each one notifies its approver.
4. The final approval writes the assignment, the work item, the log entry and the job **in one transaction**.
5. The job adds the person to the role's group. It is repeatable and retries until it succeeds.
6. At the next sign-in the application finds the role in the token.

**Expiry.** Every quarter of an hour, and at the start of the portal, a job ends each assignment whose last day is over in the time zone of the organization. The end, the work item, the log entry and a job for the person are one transaction. That job takes the person out of the group, and then ends all their sessions in the sign-in engine, the one of the portal too. So the next token no longer has the role. If the person has the role again by then, they keep it.

**Leaving.** The same job first deactivates everybody whose last day is over. An administrator can do that at any time too. Every access, every session in the portal, the open requests, the portal roles, and the deputies on both sides end, with their log entries and the jobs, in one transaction for each person. The jobs take the person out of the groups and disable the account.

An application may keep its own session a little longer, so every application guide states how long.

## When something fails

| Down        | Effect                                                                                                                                                                                  |
| ----------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `gopura`    | Applications and sign-in work. No requests or approvals. Expiry catches up after the restart.                                                                                           |
| `keycloak`  | Nobody can sign in anew. Open sessions keep working. Approvals, ended access, deactivations and changes of applications are kept and carried out later. Client secrets cannot be shown. |
| `postgres`  | Everything stops except sessions that applications hold themselves.                                                                                                                     |
| Mail server | Messages wait in the queue for about three days. Pending approvals are visible in the portal.                                                                                           |

## Code layout

| Path                                                                               | Content                                                                                |
| ---------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| `cmd/gopura/`                                                                      | Entry point and subcommands                                                            |
| `internal/access/`                                                                 | Domain rules: requests, approvals, assignments, reviews. No HTTP, no SQL, no Keycloak. |
| `internal/api/`                                                                    | Routes, input and output types, sessions, permissions                                  |
| `internal/backup/`                                                                 | Encryption of backups                                                                  |
| `internal/audit/`                                                                  | Check and signature of the log                                                         |
| `internal/config/`                                                                 | Settings from environment and files                                                    |
| `internal/health/`                                                                 | Checks of what the installation depends on                                             |
| `internal/jobs/`                                                                   | Background jobs                                                                        |
| `internal/keycloak/`                                                               | The **only** package that talks to Keycloak                                            |
| `internal/mail/`                                                                   | E-mail                                                                                 |
| `internal/secret/`                                                                 | Encryption at rest                                                                     |
| `internal/ui/`                                                                     | Serves the built interface, security headers                                           |
| `internal/store/`                                                                  | Queries and generated database code                                                    |
| `api/`                                                                             | OpenAPI description, generated from `internal/api`                                     |
| `migrations/`                                                                      | Database migrations, embedded in the binary                                            |
| `locales/`                                                                         | Texts of the portal and the e-mails, one folder per language                           |
| `web/`                                                                             | Vue interface, embedded in the binary                                                  |
| `keycloak/`                                                                        | Image definition and theme                                                             |
| `deploy/`                                                                          | Proxy and database configuration, image of the portal                                  |
| `examples/app/`                                                                    | Small OIDC application for tests, and a starting point for in-house applications       |
| `scripts/`                                                                         | Checks and helpers for development, not needed by operators                            |
| `compose.yaml`, `setup.sh`, `update.sh`, `backup.sh`, `restore.sh`, `emergency.sh` | All an operator needs at the top level                                                 |

Dependencies point inward: `api`, `jobs`, `store` and `keycloak` may import `access`, never the other way round. A linter enforces it.

## The Keycloak boundary

- `internal/keycloak` offers a small interface in our own terms: ensure realm, manage people, groups, membership and clients, end sessions, read events. About ten operations.
- Realm settings are applied by code at every start. They are compared and corrected, never imported from an export file. `realmSettings` in `internal/keycloak/realm.go` lists them, `correctPortal` those of the portal as an application, and `clientOf`, `oidcKind` and `samlKind` in `applications.go` and `saml.go` those of the other applications, which a job for each of them corrects.
- The portal starts without Keycloak and repeats the setup until it succeeds.
- The display name of the realm is "Gopura". It appears in page titles and e-mails.
- The theme extends the bundled one with styles, images and texts. **Page templates are not copied or edited**, because they change between releases.
- Two small scripts belong to the theme: `theme.js` applies the choice between dark and light made in the portal, and `accessibility.js` adds what the pages leave out for people who use a keyboard or a screen reader. For everybody else the pages work without them.
- Its e-mails keep the frame of the engine. Our look is a part of each text, because the frame has no place for a style. `web/scripts/sign-in-mail.ts` puts them together.
- Colors, fonts and icons in the theme are copies from `web/`, and the e-mails are made from `locales/`, because the image is built without the interface. `mise run gen` writes them, and `mise run check` compares them.
- The supported version is the one pinned in this repository. Contract tests run against exactly that image.

## Ready for Linux packages

Packages come after 1.0, but these rules keep them possible from the start:

- `gopura` is a static binary that runs without Docker.
- All settings come from environment variables or files. No path, host name or port is fixed in code.
- Every service address is configurable, including an existing PostgreSQL server.
- Install and update logic that is not about containers lives in the binary, not in shell scripts. `setup.sh` is the exception, because it runs before there is a binary: it checks its answers and makes the passwords itself.
- Services log to standard output.
