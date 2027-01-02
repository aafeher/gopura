---
name: application
description: Connect an application to Gopura through OIDC or SAML and write or update its guide in docs/applications.
argument-hint: "[application]"
---

# Connect an application

Application: `$ARGUMENTS`. Read `docs/applications/README.md` first.

1. **Read the current official documentation** of the application for the version you will test. Do not rely on memory. Note the version and the addresses.
2. **Settle the facts:**
   - protocol, redirect addresses, signature algorithm, PKCE support
   - how it reads roles or groups, and what works without a paid license
   - whether it can refuse a person without a role
   - whether it updates roles at every sign-in or only at the first
   - how long its own session lives, and whether it understands back-channel logout
   - the local way in, if single sign-on fails
3. **Run a real instance** next to the development services, with a pinned version.
4. **Configure Gopura** as narrowly as possible: exact redirect address, only the needed claims, roles of this application only, the strongest algorithm it accepts.
5. **Try and record:** each role gives the expected right. No role, no entry. Role removed, then new sign-in. Access expired with the session still open: measure how long it survives.
6. **Write the guide** in the order given in the README, with only what the reader has to do.
7. **Template:** if its roles are usual ones that are missing in `web/src/features/applications/templates.ts`, add them there, without the name of the application.
8. **Automated test** if the instance is light enough for CI. Otherwise state in the guide when it was last checked by hand.

If the application cannot refuse people without a role, or needs a paid license for role mapping, say so before writing the guide.
