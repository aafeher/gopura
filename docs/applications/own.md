# Your own web application

For a web application that you write yourself, with a server of its own. An application without one, where everything runs in the browser, cannot be connected: it could not keep the client secret.

The [example application](../../examples/app/README.md) shows the sign-in, its checks and the session in Go. Start from it, or read it next to your own code. Three things it leaves to you: it accepts every role because it gives them no rights, it does not store people, and it does not keep what somebody has typed.

## 1. Use a library

Take a maintained OpenID Connect library for your language. It needs four values from the page of your application in the portal:

| Value         | Meaning                                                                               |
| ------------- | ------------------------------------------------------------------------------------- |
| Issuer        | The library finds all other addresses and the keys from it                            |
| Client ID     | The key of the application                                                            |
| Client secret | Comes from a file that only the application can read. Never in the code, never in Git |
| Algorithm     | ES256. Accept no other one                                                            |

Ask for the scopes `openid`, `profile` and `email`. The redirect address is a path of your application that only takes the answer, such as `/callback`.

## 2. Check every sign-in

Good libraries do most of it if you switch it on. Look at each point, because a missing check breaks nothing that you would see:

| Check                                                 | Without it                                                      |
| ----------------------------------------------------- | --------------------------------------------------------------- |
| `state` belongs to this browser                       | Somebody can sign a person in to an account that is not theirs  |
| PKCE with `S256`                                      | The engine refuses the sign-in                                  |
| `iss` in the answer is the issuer                     | An answer from elsewhere is taken for one of the sign-in engine |
| ID token: signature, issuer, expiry, `nonce`          | A forged or an old token gets in                                |
| ID token: `aud` is your client ID                     | The token of another application gets in, with the roles there  |
| The claim `roles` has at least one role that you know | **Everybody with an account gets in**                           |

Take name and roles from the ID token. To recognize a person again, keep its claim `sub`: a username or an address can go to somebody else one day.

## 3. Decide what each role may do

- **Name roles after the work,** such as `viewer`, `editor` and `admin`, not after teams or people. Three are often enough. What they are called in the portal can change, the key cannot.
- **Check the role on the server at every request,** and refuse what no rule allows. A hidden button is no protection.
- **Keep no list of rights of your own.** Whoever gets more or less rights gets another role in the portal. Only there somebody approves it, and only there a review finds it.
- **A new role** first gets its meaning in the code, and then goes into the portal. An unknown role means nothing.

## 4. Keep the session short

- The browser gets a random ID in a cookie with `Secure`, `HttpOnly` and `SameSite=Lax`. Tokens and the secret stay on the server.
- **End the session after a fixed time, also while it is used.** This time is how long somebody stays in after their access has ended. 5 minutes are a good start: whoever is still signed in at the engine notices nothing, and comes back with the roles of that moment.
- Before you send people to the sign-in, keep what they have typed. Otherwise a form that they send after the end of the session is lost.
- Signing out ends the session in the application, and leads to the `end_session_endpoint` of the engine.

## 5. Connect and test it

[Connect it](README.md#connect-an-application) like any other application, also on your own computer: there the redirect address may begin with `http://localhost`. Use an application of its own for each environment, so that nobody has rights in the real one because of a test.

Then go through [the tests](README.md#test-it). Put the first one, somebody without a role, into the automated tests of your application too.
