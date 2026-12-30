# Example application

A small web application that signs people in through Gopura, shows the roles that they have here, and lets nobody in without one. The browser tests use it, and it is a starting point for applications of your own.

## Try it

`mise run dev` runs it with demo data, see [development environment](../../docs/development.md#development-environment). To connect it to another installation:

1. In the portal add an application with the address `http://localhost:9000/`, the redirect address `http://localhost:9000/callback` and at least one role.
2. Save the client secret, which the page of the application shows, in a file that only you can read.
3. Start the example with the other values from that page:

   ```sh
   APP_ISSUER=https://access.example.org/realms/gopura \
   APP_CLIENT_ID=example \
   APP_CLIENT_SECRET_FILE=$HOME/example-secret \
   APP_URL=http://localhost:9000 \
   go run ./examples/app
   ```

4. Open `http://localhost:9000`. You are refused, because you have no role yet.

The portal cannot give roles yet, that arrives with [M1.6](../../ROADMAP.md#m1-one-application-end-to-end). Until then only the demo data has people with roles.

## Settings

| Variable                 | Meaning                                                                                    |
| ------------------------ | ------------------------------------------------------------------------------------------ |
| `APP_ISSUER`             | Issuer, exactly as the portal shows it                                                     |
| `APP_CLIENT_ID`          | Client ID                                                                                  |
| `APP_CLIENT_SECRET_FILE` | File with the client secret                                                                |
| `APP_URL`                | Address in the browser, without a path. HTTPS, except for `localhost`.                     |
| `APP_LISTEN`             | Where the program listens, `127.0.0.1:9000` by default. It speaks HTTP: put a proxy ahead. |
| `APP_SESSION`            | After which time the roles are asked for again, `5m` by default                            |

The sign-in engine must answer when the program starts, otherwise the program ends.

## How long an open session survives

**At most as long as `APP_SESSION`, so 5 minutes.** The application knows nothing of a change in between: whoever loses their role, is deactivated or signs out elsewhere stays in until then. Afterwards the next click leads to the sign-in engine and back. Whoever is still signed in there notices nothing, but the roles are new. Without a role the page says that there is no access.

`web/e2e/example.spec.ts` tests this limit: after a role is removed, no page opens later than the set time.

A shorter time takes effect sooner, but asks the sign-in engine more often.

## What to keep in an application of your own

- **Refuse people without a role** before anything else. The sign-in engine lets in everybody who has an account.
- Every page begins with the check that `home` in `app.go` makes.
- Take the roles from the ID token, after checking signature, issuer, audience, expiry and nonce.
- Use PKCE and `state`, and compare `iss` in the answer with the issuer.
- Keep tokens and the secret on the server. The browser gets only a random session ID, in a cookie that scripts cannot read.
- End the session after a fixed time, also while it is used.

What this example leaves out: the sessions are only in memory. After a restart people are signed in again without noticing, but a second copy of the program would not know them. A form that is sent after the end of the session loses its content.
