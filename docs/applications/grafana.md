# Grafana

Tested on 2027-01-02 with Grafana 13.4.1, the open source edition, and Gopura shortly before 0.3.0. Nothing here needs a paid license.

## 1. Add it in Gopura

[Add the application](README.md#connect-an-application) with OIDC, and with these values:

| Field            | Value                                             |
| ---------------- | ------------------------------------------------- |
| Address          | `https://grafana.example.org/`                    |
| Redirect address | `https://grafana.example.org/login/generic_oauth` |
| Roles            | `viewer`, `editor` and `admin`                    |

Leave PKCE and ES256 as they are. Grafana supports both.

## 2. Set up Grafana

Put the client secret into a file that only Grafana can read. Add this to `grafana.ini`, and replace the host names and the client ID with yours:

```ini
[server]
root_url = https://grafana.example.org/

[auth.generic_oauth]
enabled = true
name = Company account
client_id = grafana
client_secret = $__file{/run/secrets/grafana-client-secret}
scopes = openid profile email
auth_url = https://access.example.org/realms/gopura/protocol/openid-connect/auth
token_url = https://access.example.org/realms/gopura/protocol/openid-connect/token
use_pkce = true
validate_id_token = true
jwk_set_url = https://access.example.org/realms/gopura/protocol/openid-connect/certs
login_attribute_path = preferred_username
role_attribute_path = contains(roles[*], 'admin') && 'Admin' || contains(roles[*], 'editor') && 'Editor' || contains(roles[*], 'viewer') && 'Viewer'
role_attribute_strict = true
use_refresh_token = true
signout_redirect_url = https://access.example.org/realms/gopura/protocol/openid-connect/logout?post_logout_redirect_uri=https%3A%2F%2Fgrafana.example.org%2F
```

Three of these lines protect you. Do not leave them out:

- `role_attribute_strict` refuses people without a role. Without it everybody with an account gets in, with the default role of Grafana. Keep the end of `role_attribute_path` as it is too: many examples end with `|| 'Viewer'`, which gives everybody that role.
- `validate_id_token` checks the signature of the ID token.
- `use_refresh_token` lets Grafana notice that an access has ended.

Restart Grafana.

## 3. Roles

| Role in Gopura | Right in Grafana                            |
| -------------- | ------------------------------------------- |
| `viewer`       | Viewer of the main organization             |
| `editor`       | Editor of the main organization             |
| `admin`        | Administrator of the main organization      |
| none           | No entry: "IdP did not return a role [...]" |

Who has more than one gets the highest. Nobody becomes administrator of the whole server this way: keep that for the local account. Grafana sets the role again at every sign-in, so a change that somebody makes in Grafana does not last.

## 4. Test it

Go through [the tests](README.md#test-it) with each role, without any, and with a role in another application only.

## How long an open session survives

**At most 5 minutes.** Then Grafana asks the sign-in engine for a new token, does not get one, and signs the person out. Whoever keeps their access notices nothing while they work. They sign in again after 30 minutes without use, and after 10 hours at the latest.

Without `use_refresh_token` Grafana never asks. A session then goes on for up to 30 days, whatever happens in Gopura.

## What Grafana does not do

- It keeps the account of somebody whose access has ended. They cannot sign in, and you can delete the account by hand.
- Service accounts and their tokens belong to the organization, not to a person. Gopura does not know them.
- Putting people into teams by their role needs a paid license.

## If single sign-on fails

Sign in with the local account `admin` on the same page. Give it a long password at the first start, and keep it in a safe place.
