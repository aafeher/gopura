# GitLab

Tested on 2027-01-02 with GitLab 19.7.0, installed on an own server from the package of the Enterprise Edition without a license, and Gopura shortly before 0.3.0.

> [!WARNING]
> **Take the package `gitlab-ee`, not `gitlab-ce`.** The settings that refuse people without a role cost nothing, but only the Enterprise Edition has them. The Community Edition ignores them without a word, and **everybody with an account gets in**.

This guide uses SAML, because with OIDC the same settings need a paid license.

## 1. Add it in Gopura

[Add the application](README.md#with-saml) with SAML, and with these values:

| Field                        | Value                                                 |
| ---------------------------- | ----------------------------------------------------- |
| Address                      | `https://gitlab.example.org/`                         |
| Entity ID                    | `https://gitlab.example.org`                          |
| Address for the answer (ACS) | `https://gitlab.example.org/users/auth/saml/callback` |
| Roles                        | `user` and `admin`                                    |

## 2. Set up GitLab

Copy the certificate from the page of the application in the portal into the file `/etc/gitlab/gopura.crt`. Add this to `/etc/gitlab/gitlab.rb`, and replace the host names with yours:

```ruby
gitlab_rails['omniauth_allow_single_sign_on'] = ['saml']
gitlab_rails['omniauth_block_auto_created_users'] = false
gitlab_rails['omniauth_sync_profile_from_provider'] = ['saml']
gitlab_rails['omniauth_sync_profile_attributes'] = ['name', 'email']
gitlab_rails['omniauth_providers'] = [
  {
    name: 'saml',
    label: 'Company account',
    groups_attribute: 'roles',
    required_groups: ['user', 'admin'],
    admin_groups: ['admin'],
    args: {
      assertion_consumer_service_url: 'https://gitlab.example.org/users/auth/saml/callback',
      issuer: 'https://gitlab.example.org',
      idp_sso_target_url: 'https://access.example.org/realms/gopura/protocol/saml',
      idp_cert: File.read('/etc/gitlab/gopura.crt'),
      name_identifier_format: 'urn:oasis:names:tc:SAML:2.0:nameid-format:persistent',
      attribute_statements: {
        nickname: ['preferred_username'],
        email: ['email'],
        first_name: ['given_name'],
        last_name: ['family_name']
      },
      security: { want_assertions_signed: true }
    }
  }
]
```

Then run `sudo gitlab-ctl reconfigure`.

- **`required_groups` refuses people without a role.** List every role there, and keep the three lines with groups outside of `args`: inside GitLab ignores them.
- People who have an account in GitLab already connect it themselves, in the settings of their account. GitLab can also do that by the e-mail address, with `omniauth_auto_link_saml_user`. Use it only if nobody can have the address of somebody else in either of the two.

When the certificate in the portal changes, replace the file and run the command again.

**Then switch off passwords for these people.** Sign in as an administrator, open "Settings", "General", "Sign-in restrictions" in the admin area, and select "Disable password and passkey authentication for users with an SSO identity". Otherwise somebody can set a password in GitLab and still sign in with it after their access has ended.

This counts for everybody who has signed in through Gopura once. An older account that is not connected keeps its password: connect it, or block it.

## 3. Roles

| Role in Gopura | Right in GitLab                   |
| -------------- | --------------------------------- |
| `user`         | Ordinary account                  |
| `admin`        | Administrator of the whole GitLab |
| none           | No entry                          |

GitLab checks this at every sign-in. What somebody may do in a group or project is still decided in GitLab. Filling groups by role needs a paid license.

## 4. Test it

Go through [the tests](README.md#test-it) with each role, without any, and with a role in another application only.

## How long an open session survives

**By default for 7 days after the last use,** whatever happens in Gopura: GitLab does not ask again while a session is open. Shorten that in the admin area under "Settings", "General", "Account and limit":

1. Set "Session duration (minutes)", for example to 60.
2. Select "Expire session from creation date". Otherwise a session that is used never ends.
3. Restart GitLab.

Then a session lasts at most that long. In the test with 5 minutes it ended after 5 minutes.

**Personal access tokens go on working,** because GitLab blocks an account only when somebody without a role tries to sign in. Treat SSH keys the same. So when an access ends, block the account by hand, in the admin area under "Users". If the person gets a role again later, unblock it. A block that GitLab has set itself goes away at the next sign-in with a role.

## What GitLab does not do

- It deletes no accounts.
- Signing out of GitLab does not end the session in the portal.

## If single sign-on fails

Sign in with the local account `root` on the same page. Give it a long password and a second factor, do not connect it with Gopura, and leave the sign-in with a password switched on for the web interface.
