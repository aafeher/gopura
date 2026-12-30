# Applications

Gopura connects applications through OIDC or SAML. The application asks who the person is, and reads the person's roles from the token.

## How rights arrive

1. Every role in Gopura has a group in the sign-in engine.
2. The client of the application puts the person's roles **for that application only** into the tokens and the user information, as the claim `roles`, a list of their keys. For somebody without a role the claim is missing.
3. The application maps each role to its own permission.
4. **No role, no entry.** The application refuses people without a role, not the sign-in engine: see [D-30](../decisions.md#d-30-the-application-refuses-people-without-a-role). Where it can, that setting is mandatory in the guide. Where it cannot, the guide says so.

An application checks that the ID token is for itself (`aud`), and takes the roles from there. An access token carries the roles too, but names its application only as `azp`. Whoever accepts one must compare that with their own client ID, otherwise the roles of another application would count.

Besides `openid`, an application may ask for the scopes `basic`, `profile` and `email`, and gets them without asking. Every other one is refused, also `offline_access`.

## Guides

None yet. The first ones arrive with [M4](../../ROADMAP.md#m4-applications). [Ask for an application](https://github.com/aafeher/gopura/issues/new?template=application.yml): the most wanted come first.

Until then the general steps above work with any application that supports OIDC. The [example application](../../examples/app/README.md) shows them in code, for applications of your own.

## Points to settle for each application

- Can it refuse people without a role?
- Does it map roles to its own groups, teams or projects, or only to a few fixed levels?
- Does it update roles at every sign-in, or only at the first?
- Which of these work without a paid license?
- Does it understand back-channel logout?

Check every point against the current documentation of the application, not from memory.

## A guide contains

1. Tested versions of Gopura and the application, and the date.
2. What to enter in Gopura, and what to set in the application.
3. The mapping from roles to permissions, as a table.
4. How to test it: with each role, and without any role.
5. **How long an open session survives** after access has ended, and how to shorten it.
6. What the application cannot do, for example removing accounts.
7. How to get in if single sign-on fails.

Guides are named after the application, in lower case: `docs/applications/<name>.md`.
