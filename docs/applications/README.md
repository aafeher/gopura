# Applications

Gopura connects applications through OIDC or SAML. The application asks who the person is, and reads the person's roles from the token.

## How rights arrive

1. Every role in Gopura has a group in the sign-in engine.
2. The client of the application puts the person's roles **for that application only** into the tokens and the user information, as the claim `roles`, a list of their keys. For somebody without a role the claim is missing.
3. The application maps each role to its own permission.
4. **No role, no entry.** The application refuses people without a role, not the sign-in engine: see [D-30](../decisions.md#d-30-the-application-refuses-people-without-a-role). Where it can, that setting is mandatory in the guide. Where it cannot, the guide says so.

An application checks that the ID token is for itself (`aud`), and takes the roles from there. An access token carries the roles too, but names its application only as `azp`. Whoever accepts one must compare that with their own client ID, otherwise the roles of another application would count.

Besides `openid`, an application may ask for the scopes `basic`, `profile` and `email`, and gets them without asking. Every other one is refused, also `offline_access`.

## Connect an application

For any application that supports OIDC. With SAML, read [its differences](#with-saml) too. You need to be an administrator of the portal, and of the application.

1. **Find the redirect address** in the settings or the documentation of the application. It often ends with `callback`.
2. **Decide the roles.** One for each level of rights that the application knows. The form fills in the usual ones, such as viewer, editor and administrator. A request for the administrator has two steps: the manager decides, and then the owner of the application. If one is missing, the other or an administrator decides, so it can be the same person twice. Their keys arrive in the token and never change afterwards, like the key of the application. For each of them say who decides about a request, and for how long somebody may have it.
3. **Add the application** in the portal under "Applications". The redirect address must be exactly the one that the application uses. Leave the settings for old applications alone, unless the application cannot sign in without them.
4. **Copy the values** from "What to set in the application" into the application. The log notes who looks at the client secret. Never send it by e-mail or chat.
5. **Map the roles.** The claim is `roles`, a list of keys. If the application can ignore the claim, or gives people without it a default role, switch that off.
6. **Refuse people without a role**, and set the session of the application as short as its users can bear: a change of access arrives only at the next sign-in.
7. **Enter the address for back-channel logout** in the portal, if the documentation of the application names one. Then the application hears at once when somebody signs out or loses access, as long as their session in the sign-in engine is open. [It does not replace a short session](../decisions.md#d-41-a-message-about-an-ended-session-is-an-extra). The message comes from the sign-in engine, so the server of Gopura must reach that address. If its certificate comes from [an authority of your own](../operations.md#an-authority-of-your-own), the engine must know that too.
8. **Keep one account in the application** that works without single sign-on, with a long password in a safe place.
9. **Test it** as below, before you tell people about it. You need a role for that too: request it, and somebody else approves it.

### With SAML

Take OIDC if the application offers both. Otherwise choose SAML when you add the application, and note what is different:

- **The application has a name of its own,** the entity ID. It stands in its settings or its metadata, and has to be the same in the portal. It can be changed later.
- **The redirect address** is called the assertion consumer service, or ACS.
- **Give the application the metadata address** from its page in the portal. If it does not accept one, enter the entity ID and the sign-in address of the sign-in service, and the certificate.
- **The roles** arrive as the attribute `roles` with one value for each key. Without a role the attribute has no value, or is missing. The other attributes have the same names as the claims: `preferred_username`, `email`, `given_name` and `family_name`. The name ID is the username, unless the application asks for another form.
- **The answer and the assertion are signed** with RSA-SHA-256. Let the application check at least one of them, and that the audience is its own entity ID.
- **The sign-in begins at the application.** One that only waits for an answer that it has not asked for cannot be connected: see [D-40](../decisions.md#d-40-with-saml-too-the-application-asks-first).
- **There is no client secret,** and signing out of the application does not end the session in the portal.

### Test it

| Who signs in                                | Must happen                                      |
| ------------------------------------------- | ------------------------------------------------ |
| Somebody without a role                     | The application refuses them                     |
| Somebody with a role in another application | The same                                         |
| Somebody with each of the roles             | They have the rights of that role, and no others |
| Somebody whose role has just ended          | At the latest after the session they are refused |

### If it does not work

| What you see                                                  | Usual reason                                                                                                          |
| ------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| An error page instead of the sign-in                          | The redirect address or the client ID differs                                                                         |
| The same, with SAML                                           | The entity ID or the address for the answer differs                                                                   |
| The application reports an error, before or after the sign-in | It asks for another scope, does not know PKCE, has the wrong secret or issuer, or expects another signature algorithm |
| People get in, but with no or the wrong rights                | The application looks for another claim, or takes the roles only at the first sign-in                                 |

## Guides

- [Gitea](gitea.md)
- [GitLab](gitlab.md)
- [Grafana](grafana.md)
- [Jenkins](jenkins.md)
- [Nextcloud](nextcloud.md)
- [Your own web application](own.md)

Yours is missing? [Ask for it](https://github.com/aafeher/gopura/issues/new?template=application.yml): the most wanted come first.

## Points to settle for each application

- Can it refuse people without a role?
- Does it map roles to its own groups, teams or projects, or only to a few fixed levels?
- Does it update roles at every sign-in, or only at the first?
- Which of these work without a paid license?
- Does it understand back-channel logout?
- Do personal tokens, keys or app passwords outlive the access?
- Can a local password, or an account that existed before, get around the refusal?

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
