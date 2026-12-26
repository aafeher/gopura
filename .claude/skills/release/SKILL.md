---
name: release
description: Prepare and publish a Gopura release.
argument-hint: "[version, for example 0.2.0]"
disable-model-invocation: true
---

# Release

Version: `$ARGUMENTS`. If empty, propose one from the commits since the last tag, following Semantic Versioning.

## 1. Ready?

- `main` is green, and the roadmap items of this release are ticked.
- No known, reachable, fixable vulnerability of high severity.
- Pinned versions are current: Keycloak, PostgreSQL, proxy, base images.
- `/check-security` was done for everything since the last release.
- An update from the previous release, a forced rollback, and a restore on an empty machine were tested with this version.

Name what is missing and stop. Do not work around it.

## 2. Prepare

- Generate the changelog and edit it for readers: what changes for users, what operators must do. Breaking changes and manual steps come first.
- Check the documentation for things that are no longer true.
- Open a pull request `chore(release): X.Y.Z`.

## 3. Publish

Only after the maintainer has merged and explicitly says so:

- Create the signed tag `vX.Y.Z` on `main` and push it. The release workflow builds, signs and publishes.
- The maintainer's key signs. If it is not available, prepare the command to run.

## 4. Check from outside

- Images for both architectures exist, signatures and provenance can be verified.
- A fresh installation and an update with `update.sh` work with the published files.
- The release notes read well.
- Published advisories belong to this release.

If something is wrong, do not move the tag. Publish the next patch version.
