# Nextcloud

Tested on 2027-01-02 with Nextcloud 35.0.4, its app OpenID Connect user backend (`user_oidc`) 8.13.0, and Gopura shortly before 0.3.0. Nothing here needs a paid license.

## 1. Add it in Gopura

[Add the application](README.md#connect-an-application) with OIDC, and with these values:

| Field                       | Value                                                                                                         |
| --------------------------- | ------------------------------------------------------------------------------------------------------------- |
| Address                     | `https://cloud.example.org/`                                                                                  |
| Redirect addresses          | `https://cloud.example.org/apps/user_oidc/code` and `https://cloud.example.org/index.php/apps/user_oidc/code` |
| Back-channel logout address | `https://cloud.example.org/index.php/apps/user_oidc/backchannel-logout/company`                               |
| Roles                       | `user` and `admin`                                                                                            |

`company` in the last address is the name that the provider gets in Nextcloud below. Leave PKCE and ES256 as they are. Nextcloud supports both.

## 2. Set up Nextcloud

Run these commands as the user of the web server, in the folder of Nextcloud. Replace the host name, the client ID and the secret with yours:

```bash
php occ app:install user_oidc
php occ user_oidc:provider company \
  --clientid=nextcloud \
  --clientsecret='the client secret' \
  --discoveryuri=https://access.example.org/realms/gopura/.well-known/openid-configuration \
  --scope="openid profile email" \
  --unique-uid=0 \
  --mapping-uid=preferred_username \
  --mapping-display-name=name \
  --mapping-email=email \
  --mapping-groups=roles \
  --group-provisioning=1 \
  --group-whitelist-regex='/^(user|admin)$/' \
  --group-restrict-login-to-whitelist=1
php occ config:system:set user_oidc soft_auto_provision --type=boolean --value=false
php occ config:app:set user_oidc store_login_token --type=string --value=1
php occ config:app:set user_oidc allow_multiple_user_backends --type=string --value=0
```

While the command runs, other people on the server can see the secret in the list of processes, and afterwards it is in the history of the shell. If that matters, enter a wrong one here and the right one in the administration settings under "OpenID Connect".

- **`--group-restrict-login-to-whitelist` refuses people without a role.** It needs the two lines above it. Every role has to be in the expression.
- **`store_login_token` makes Nextcloud ask again** while somebody works there.
- **`soft_auto_provision=false` protects the accounts that exist already.** `--unique-uid=0` uses the user name as it is. Without this line, whoever has the same user name in Gopura gets the local account, also the one of the administrator.

So somebody who has a local account already is refused as long as it exists. Save the files, delete that account, and let the person sign in. Do not switch the protection off instead: the local account would keep its password, and that works without a role.

If Gopura has a private address, Nextcloud refuses to call it, and says that it cannot reach the provider. Then `php occ config:system:set allow_local_remote_servers --type=boolean --value=true` is needed. It allows Nextcloud to call every address in your network, also for other apps.

## 3. Roles

| Role in Gopura | Right in Nextcloud                                     |
| -------------- | ------------------------------------------------------ |
| `user`         | Ordinary account, in the group `user`                  |
| `admin`        | Administrator, in the group `admin`                    |
| none           | No entry: "You do not have permission to log in [...]" |

Nextcloud sets these groups again at every sign-in. What people share, and other groups, are decided in Nextcloud. Another role becomes another group, if you add it to the expression.

## 4. Test it

Go through [the tests](README.md#test-it) with each role, without any, and with a role in another application only.

## How long an open session survives

**Usually a few seconds, and at most about 5 minutes while it is used.** Two things work together:

- The sign-in engine tells Nextcloud at the address for back-channel logout. In the test the person was out with the next click.
- If that message does not arrive, Nextcloud still asks for a new token about every 5 minutes, and does not get one.

With neither of them, a session in use was still open when the test ended after 7 minutes, also with a `session_lifetime` of 5 minutes.

**Sync clients and app passwords go on working,** on computers and on phones, and keep everything up to date there. So when an access ends, disable the account by hand with `php occ user:disable <user name>`, or in the list of accounts. This stops them at once. If the person gets a role again later, enable it.

## What Nextcloud does not do

- It keeps the account and the files of somebody whose access has ended.
- It does not delete what a sync client has copied to a device.

## If single sign-on fails

Open `https://cloud.example.org/login?direct=1` and sign in with the local administrator from the installation. Give it a long password.
