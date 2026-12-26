# Security policy

## Reporting a vulnerability

Report it privately: [open a security advisory](https://github.com/aafeher/gopura/security/advisories/new). Please do not use public issues.

Include the version, what an attacker can achieve, and the steps to reproduce it.

| Step                               | Target         |
| ---------------------------------- | -------------- |
| First answer                       | 3 working days |
| Assessment                         | 7 days         |
| Fix for critical and high severity | 30 days        |

You will be credited in the advisory unless you prefer otherwise. Good faith research on your own installation is welcome.

## Supported versions

Until 1.0 only the latest release gets security fixes. A fix for the built-in Keycloak or PostgreSQL is shipped as a Gopura release.

## Verifying a release

Release tags and container images are signed. The update script checks both. See [operations](docs/operations.md#update).

The security design is described in [docs/security.md](docs/security.md).
