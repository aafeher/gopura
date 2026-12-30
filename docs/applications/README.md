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

For any application that supports OIDC. You need to be an administrator of the portal, and of the application. The portal cannot give anybody a role yet: that arrives with [M1.6](../../ROADMAP.md#m1-one-application-end-to-end), and until then nobody gets in.

1. **Find the redirect address** in the settings or the documentation of the application. It often ends with `callback`.
2. **Decide the roles.** One for each level of rights that the application knows. Their keys arrive in the token and never change afterwards, like the key of the application. For each of them say who decides about a request, and for how long somebody may have it.
3. **Add the application** in the portal under "Applications". The redirect address must be exactly the one that the application uses. Leave the settings for old applications alone, unless the application cannot sign in without them.
4. **Copy the values** from "What to set in the application" into the application. The log notes who looks at the client secret. Never send it by e-mail or chat.
5. **Map the roles.** The claim is `roles`, a list of keys. If the application can ignore the claim, or gives people without it a default role, switch that off.
6. **Refuse people without a role**, and set the session of the application as short as its users can bear: a change of access arrives only at the next sign-in.
7. **Keep one account in the application** that works without single sign-on, with a long password in a safe place.
8. **Test it** as below, before you tell people about it.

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
| The application reports an error, before or after the sign-in | It asks for another scope, does not know PKCE, has the wrong secret or issuer, or expects another signature algorithm |
| People get in, but with no or the wrong rights                | The application looks for another claim, or takes the roles only at the first sign-in                                 |

## Guides

None yet. The first ones arrive with [M4](../../ROADMAP.md#m4-applications). [Ask for an application](https://github.com/aafeher/gopura/issues/new?template=application.yml): the most wanted come first.

The [example application](../../examples/app/README.md) shows in code what an application of your own has to do.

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
