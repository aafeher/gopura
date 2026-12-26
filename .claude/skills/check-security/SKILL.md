---
name: check-security
description: Review a Gopura change as an attacker would. Use for changes in sessions, sign-in, permissions, approvals, secrets, cryptography, the proxy, containers, scripts or CI, and before every release.
argument-hint: "[branch, path or empty for the current change]"
---

# Security check

Scope: `$ARGUMENTS`, otherwise the difference against `main`. Read `docs/security.md` first.

Ask for every changed entry point: **who can call this, with what, and what is the worst they get?** Then go through what applies:

- **Access:** own request approved through a detour (deputy, manager of oneself, a changed request)? Foreign objects by ID? Permission checked for the object, not only the role? Two decisions at once?
- **Session:** fixation, lifetime, sign-out, reuse of an old cookie, language or redirect parameters that lead elsewhere?
- **Sign-in:** `state`, `nonce`, issuer, audience, exact redirect address, algorithm fixed by us?
- **Proxy:** can encoded characters, `..`, double slashes or another method reach a closed path? Are forwarded headers trusted only from the configured proxy?
- **Input:** size, type, unknown fields, SQL, headers and addresses in e-mails, file names, formulas in CSV exports?
- **Output:** secrets, personal data, stack traces, differences that reveal whether somebody exists?
- **Browser:** policy unchanged, no HTML from data, no request to another host?
- **Secrets:** at rest, in memory dumps of errors, in process lists, in images and CI logs? Can the key be rotated?
- **Log:** entry in the same transaction, complete, without personal data? Can the application change it?
- **Containers and scripts:** rights, mounts, quoted variables, temporary files, downloads without a check?
- **Dependencies:** new one needed, maintained, licensed? Install scripts?

For each finding: how to exploit it, the damage, the fix, and a test that fails now. Show it working in the development environment if possible. No findings without a path to damage.

End with what you checked, what you could not check, and the remaining risk in one sentence.

A real vulnerability in a released version is reported privately, as described in `SECURITY.md`. Never into a public issue, branch name or commit message before the fix is released.
