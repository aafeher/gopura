---
name: upgrade
description: Update dependencies, tools, base images, Keycloak, PostgreSQL, Go or Node in Gopura, including security releases.
argument-hint: "[component, or empty for all]"
---

# Update dependencies

1. **List** what is outdated, with current and newest stable version, from the registries, not from memory. Check the "held back" table in `docs/development.md`: can a hold be removed?
2. **Read the release notes** of every version in between. Note changes that touch us, security fixes and license changes.
3. **Group:** security fixes alone and first, then patch and minor versions together, each major version separately.
4. **Update** lockfiles, digests and checksums, never by hand if a tool does it.
5. **Check** everything, including end-to-end tests. Look at screens if a library of the interface changed.

## Keycloak

1. Read the release notes and the upgrade guide completely: removed features, changed defaults, theme, database, supported PostgreSQL versions.
2. Compare the bundled theme and texts between the versions. Remove texts of ours that now exist upstream.
3. Run contract tests and the path test: did a sign-in page start to need another path?
4. Take screenshots of every sign-in page and e-mail, before and after, both themes. Look at the differences.
5. Test the update from the previous Gopura release with data, and the rollback.
6. Write into the changelog what operators will notice.

## PostgreSQL

Minor versions like any other update. A major version needs support from Keycloak first, a tested dump and restore in `update.sh`, and a decision.

## Security release

Find out whether we are affected and how. If yes, update only this, test, and propose a release right away. Do not describe the attack in the pull request before the release is out.

Report as a table: component, from, to, why it matters. Name what you did not update, and why.
