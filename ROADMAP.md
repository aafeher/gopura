# Roadmap

One milestone at a time, in order. An item is done when its tests pass in CI and the documentation matches. Dates are not promised.

| Milestone                                                         | Release | Result                                                   |
| ----------------------------------------------------------------- | ------- | -------------------------------------------------------- |
| [M0 Foundation](#m0-foundation)                                   | –       | Empty application, all quality gates on                  |
| [M1 One application, end to end](#m1-one-application-end-to-end)  | 0.1.0   | Request, approval, access and expiry for one application |
| [M2 Install and update](#m2-install-and-update)                   | 0.1.0   | Safe to run and update on a real server                  |
| [M3 Governance](#m3-governance)                                   | 0.2.0   | Reviews, exclusions, leavers, audit report               |
| [M4 Applications](#m4-applications)                               | 0.3.0   | SAML and guides for common applications                  |
| [M5 Languages and accessibility](#m5-languages-and-accessibility) | 0.4.0   | All official EU languages, WCAG 2.2 AA                   |
| [M6 Ready for 1.0](#m6-ready-for-10)                              | 1.0.0   | Reviewed, stable, documented                             |

## M0 Foundation

- [x] **M0.1 Repository.** Protected `main`, squash merge only with the pull request title as the message, private vulnerability reporting, automated dependency updates (Renovate).
- [x] **M0.2 Toolchain.** Pinned tools, project tasks, formatter, linter for shell scripts, commit message check. Tools are pinned by version and checksum.
- [x] **M0.3 Backend skeleton.** One binary with `serve` and `version`. Configuration from environment and files, structured logs, health endpoints, graceful shutdown. Linter for Go, including the direction of imports.
- [x] **M0.4 Database.** Command `migrate` with embedded migrations, generated queries, separate database roles for migrating and running.
- [x] **M0.5 API skeleton.** OpenAPI 3.1 generated from the code, error format, permission declared on every route, generated TypeScript client.
- [x] **M0.6 Interface skeleton.** Application shell, design tokens, dark, light and system theme, English and Hungarian, command palette. A text for every error code of the API. Embedded in the binary. Linter and type check for the interface.
- [x] **M0.7 Development environment.** All four services start with one command, with hot reload for backend and interface.
- [x] **M0.8 CI.** Every gate listed in [development](docs/development.md#ci-gates), except those that need the sign-in engine, own images or a release.

**Done when** a fresh clone builds, tests and starts with the documented commands, and the empty shell runs in both themes and both languages under the strict content security policy, with no violation and no request to another host.

## M1 One application, end to end

A colleague asks for a role in an application, their manager approves, they sign in with the right permission, and on the end date the permission is gone. They never see a Keycloak page.

- [x] **M1.1 Setup.** Setup script, configuration and secrets, four services from pinned images. CI builds the image of the portal for both architectures. A clean server runs after one command and one start.
- [x] **M1.2 Built-in sign-in.** Realm configured automatically and repeatably. Own theme for every sign-in page and e-mail. Only the needed paths reachable from outside. Missing Hungarian texts added. CI builds the image of the sign-in engine for both architectures and runs the contract tests. The development environment gets a mail catcher. Setup asks for the mail server. A command makes an emergency administrator for as long as it runs. The sign-in engine gets a read-only file system.
- [x] **M1.3 Portal sign-in.** Code flow with PKCE, server-side session, sign-out, password change and second factor started from the portal.
- [x] **M1.4 People.** Invite, edit and deactivate people, set their manager. Setup asks for the default language and creates the first administrator.
- [x] **M1.5 Connect an application.** A form creates the client, roles and groups of an OIDC application, and shows exactly what to configure on its side. A small example application in this repository shows the roles it receives. The development environment gets demo data.
- [x] **M1.6 Request and approve.** Catalog, request with reason and end date, one approval step, e-mail notification, granting with retry. Setup asks for the time zone.
- [x] **M1.7 Expiry.** A job every quarter of an hour removes expired access and closes the person's sessions.
- [x] **M1.8 Audit log.** Append-only, hash-chained, searchable.
- [x] **M1.9 Backup and restore.** One encrypted archive, one command each way. Setup shows the private key once.

**Done when**

- the whole path works, and nothing is lost if Keycloak is down at the moment of approval;
- an automated test finds no trace of the word "Keycloak" in the visible text or title of: sign-in, forgotten password, password change, second factor setup and prompt, sign-out, expired session, error page, e-mails;
- without a role nobody can enter the example application, and it is documented how long a session that was already open survives;
- a backup restored on another machine has an intact log chain.

## M2 Install and update

M2.7 and M2.2 come first: release 0.1.0 needs both, and an update needs a published release.

- [x] **M2.1 Update script** as specified in [operations](docs/operations.md#update), including rollback.
- [x] **M2.2 Signed releases.** Images for amd64 and arm64, signatures, SBOM and provenance. License notices of everything in the binary.
- [x] **M2.3 Deployment variants.** Automatic certificate, own certificate, behind an existing reverse proxy.
- [x] **M2.4 Health.** `doctor` command, status page for administrators, Prometheus metrics on the internal network.
- [x] **M2.5 Scheduled backups** with retention and an automatic restore test.
- [x] **M2.6 Upgrade tests** in CI: previous release to current, plus a forced failure that must roll back.
- [x] **M2.7 Rate limits** per session and per address, also for the open addresses of the sign-in.

**Done when** an installation of 0.1 updates to 0.2 with one command, and a deliberately broken release leaves the server running the old version with its data intact.

## M3 Governance

- [x] **M3.1 Approval chains.** Several steps, deputies, reminders, escalation.
- [x] **M3.2 Role exclusions.** Roles nobody may hold together, checked at request and at final approval.
- [x] **M3.3 Leavers.** One action, or a leaving date, ends all access.
- [x] **M3.4 Reviews.** Periodic confirmation by the owner of the application, reminders, automatic result.
- [x] **M3.5 Drift.** Daily comparison of approved and real access. Reports by default, people decide.
- [x] **M3.6 Manual tasks** for applications without OIDC or SAML.
- [x] **M3.7 Audit report.** Access at any past date, export as CSV and PDF, mapped to ISO/IEC 27001 Annex A (5.15, 5.16, 5.18, 8.2) and NIS2 Article 21(2)(i).
- [x] **M3.8 Fresh sign-in** required before approving a critical role.
- [x] **M3.9 Auditors.** An administrator gives and ends the role. It reads the log and the reports, and changes nothing.

**Done when** an auditor account can answer, without help: who had access to application X on a given day, who approved it, and when it was last confirmed.

## M4 Applications

- [x] **M4.1 SAML** clients, with signed assertions.
- [x] **M4.2 Templates.** The form for a new application fills in the usual roles, and who decides about them. A guide adds what is special about its application.
- [x] **M4.3 Guides** for widely used applications, in the order people ask for them, each tested against a real instance. See [applications](docs/applications/README.md).
- [x] **M4.4 Own applications.** Short guide for in-house web applications, built on the example application.

## M5 Languages and accessibility

- [ ] **M5.1 Languages** in the order given in [languages](docs/i18n.md#order).
- [ ] **M5.2 Translation platform** connected, so that people without Git can contribute.
- [ ] **M5.3 Accessibility audit** against WCAG 2.2 AA with keyboard and screen reader.

## M6 Ready for 1.0

- [ ] **M6.1 External security review**, findings fixed and published.
- [ ] **M6.2 Stable API** and configuration, with a deprecation policy.
- [ ] **M6.3 Upgrade path** tested from every 0.x release since 0.2.
- [ ] **M6.4 Portal client on the FAPI 2.0 security profile** of the built-in sign-in engine.
- [ ] **M6.5 Load test** with 5,000 people, 200 applications and 1 million log entries. Lists answer within 200 ms at the 95th percentile.

## After 1.0

- **Linux packages:** `deb` and `rpm` with systemd units, for servers without Docker. The [rules that keep this possible](docs/architecture.md#ready-for-linux-packages) apply from day one.
- Existing directories (LDAP, Active Directory) as a source of people.
- More than one portal instance.
- Right-to-left languages.

## Not planned

- Connections other than OIDC and SAML. Everything else is a manual task.
- A sign-in form of our own, or storing passwords for other systems.
- Paid features.
