# Gitea

Tested on 2027-01-02 with Gitea 29.0.0 and Gopura shortly before 0.3.0. Nothing here needs a paid license.

## 1. Add it in Gopura

[Add the application](README.md#connect-an-application) with OIDC, and with these values:

| Field            | Value                                                    |
| ---------------- | -------------------------------------------------------- |
| Address          | `https://gitea.example.org/`                             |
| Redirect address | `https://gitea.example.org/user/oauth2/company/callback` |
| Roles            | `user` and `admin`                                       |

`company` in the redirect address is the name that the source gets in Gitea below.

Open "For old applications" and switch off "Refuse a sign-in without PKCE": Gitea does not use it. Leave ES256 as it is.

## 2. Set up Gitea

Add this to `app.ini` and restart Gitea:

```ini
[service]
DISABLE_REGISTRATION = false
ALLOW_ONLY_EXTERNAL_REGISTRATION = true

[oauth2_client]
ENABLE_AUTO_REGISTRATION = true
USERNAME = preferred_username
OPENID_CONNECT_SCOPES = profile email
ACCOUNT_LINKING = login

[cron.sync_external_users]
ENABLED = true
SCHEDULE = @every 1m
```

`ACCOUNT_LINKING = login` means that somebody who has an account in Gitea already confirms it with its password. Do not set it to `auto`: then the same e-mail address would be enough.

Put the client secret into a file that only Gitea can read, and add the source. Run this as the user of Gitea, in a container as `git`, and replace the host name and the client ID with yours. If your `app.ini` is not where Gitea looks by itself, begin with `gitea --config /etc/gitea/app.ini`.

```bash
gitea admin auth add-oauth \
  --name company \
  --provider openidConnect \
  --key gitea \
  --secret-file /run/secrets/gitea-client-secret \
  --auto-discover-url https://access.example.org/realms/gopura/.well-known/openid-configuration \
  --full-name-claim-name name \
  --required-claim-name roles \
  --group-claim-name roles \
  --admin-group admin \
  --skip-local-2fa
```

Then sign in as an administrator, open the source in the admin settings under "Identity & Access", "Authentication Sources", select **"Enable User Synchronization"** and save. The command has no option for that.

- **`--required-claim-name roles` refuses people without a role.** Without it everybody with an account gets in.
- **The synchronization ends open sessions, tokens and keys.** It needs both the schedule and the checkbox.

### Accounts that existed before

**The synchronization does not touch an account that somebody has connected.** It stays a local account: its session, tokens and keys go on after the access has ended, and its own password works without Gopura. There are two ways:

- Deactivate it by hand when the access ends, and activate it again with a new role.
- Or move it to the source once, after the person has connected it. Then it behaves like all others. As an administrator, change the user through the API of Gitea (`PATCH /api/v1/admin/users/<user name>`) with the body `{"source_id": 1, "login_name": "<external ID>"}`. `gitea admin auth list` shows the number of the source. The external ID is in the database of Gitea, in the table `external_login_user`.

## 3. Roles

| Role in Gopura | Right in Gitea                   |
| -------------- | -------------------------------- |
| `user`         | Ordinary account                 |
| `admin`        | Administrator of the whole Gitea |
| none           | No entry: "Sign-In Prohibited"   |

Gitea checks this at every sign-in. What somebody may do in an organization or repository is decided in Gitea. It can also put people into teams by their role, under "Map claimed groups to Organization teams". That was not part of the test.

## 4. Test it

Go through [the tests](README.md#test-it) with each role, without any, and with a role in another application only.

## How long an open session survives

**About 5 minutes with the synchronization,** 6 in the test. Gitea then asks the sign-in engine for a new token, does not get one, and deactivates the account. That ends the open session, and **personal tokens and SSH keys stop working too**. Whoever gets a role again signs in, and everything works as before.

Without the synchronization nothing ends by itself: the session goes on while it is used, and "remember me" keeps it for 31 days. Tokens and keys go on working until somebody deactivates the account.

The synchronization has a price. The sign-in engine ends every session after 10 hours at the latest, and then Gitea deactivates the account until the next sign-in. It does the same when the person signs out of Gitea or the portal, or loses any other access. So **tokens and SSH keys work only as long as the person is signed in, and for 10 hours at most.** The next sign-in brings them back. For programs that run unattended use deploy keys or a local account.

## What Gitea does not do

- It keeps the account of somebody whose access has ended, with everything that belongs to it.
- It does not take back what somebody has copied.

## If single sign-on fails

Sign in with a local administrator on the same page. Create one with `gitea admin user create --admin`, give it a long password, and leave the form for passwords switched on.
