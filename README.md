# Gopura

**Self-hosted access requests, approvals and access reviews for every application that speaks OIDC or SAML.**

People ask for access in one portal, the right person approves it, it ends on time, and every step can be proven later.

> [!NOTE]
> **Status: early.** The first release covers one approval step and applications with OIDC. People can be invited, applications can be connected, and access can be requested and approved and ends by itself. Every change is in a log, there is an encrypted backup every night, and one command updates everything. This page describes the goal, the [roadmap](ROADMAP.md) shows the progress.

## What it does

|             |                                                                                                          |
| ----------- | -------------------------------------------------------------------------------------------------------- |
| **Request** | A catalog of applications and roles. Ask for yourself or for a colleague, with a reason and an end date. |
| **Approve** | One or more approval steps, deputies, and roles that nobody may hold together.                           |
| **Grant**   | Approved access takes effect by itself through group membership and the sign-in token.                   |
| **Expire**  | Access ends on its date. When somebody leaves, one action ends everything.                               |
| **Review**  | Owners confirm or remove access on a schedule.                                                           |
| **Prove**   | An append-only log and a report show who had what, who approved it, and when it ended.                   |

Applications without OIDC or SAML are covered too: Gopura opens a task for their administrator and records the result.

## How it works

Gopura is one Go service with a Vue interface and a PostgreSQL database. [Keycloak](https://www.keycloak.org/) is built in as the sign-in engine: it is installed, configured and updated together with Gopura, and its pages wear the same design. Users never have to know it is there.

- **Gopura** decides who should have access, and remembers why.
- **Keycloak** keeps passwords, passkeys and second factors, and issues the tokens. Gopura never sees a password that somebody chose.
- **Applications** read the roles from the token. They keep working when the portal is down.

## Installation

Docker Compose first, native Linux packages later. Clone, run the setup script, start. One update script checks signatures, takes a backup, updates everything together, and goes back to the old version if the new version does not become healthy. See [operations](docs/operations.md).

## Documentation

|                                             |                                                           |
| ------------------------------------------- | --------------------------------------------------------- |
| [Architecture](docs/architecture.md)        | Components, request paths, what happens when a part fails |
| [Data model](docs/data-model.md)            | Tables and the rules the code must keep                   |
| [Security](docs/security.md)                | Threats, sessions, cryptography, supply chain             |
| [Design](docs/design.md)                    | Look, layout, keyboard, accessibility                     |
| [Languages](docs/i18n.md)                   | How translation works, language order                     |
| [Applications](docs/applications/README.md) | How applications are connected                            |
| [Operations](docs/operations.md)            | Install, update, back up, restore                         |
| [Development](docs/development.md)          | Stack, conventions, tests                                 |
| [Decisions](docs/decisions.md)              | What was decided, and why                                 |

## Free software, without an asterisk

Every feature is in this repository under the [Apache License 2.0](LICENSE). No paid edition, no license key, no user limit, no telemetry. Commercial use is free.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Report vulnerabilities privately as described in [SECURITY.md](SECURITY.md).

---

Copyright 2026 The Gopura authors. Licensed under the [Apache License 2.0](LICENSE).

A _gopura_ is the gate tower of a South Indian temple. It also happens to start with Go.

Keycloak is a separate open source project. Gopura is not affiliated with it or endorsed by it.
