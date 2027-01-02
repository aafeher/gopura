# Jenkins

Tested on 2027-01-02 with Jenkins 2.580.3 LTS, its plugins OpenID Connect Authentication (`oic-auth`) 4.741, Matrix Authorization Strategy (`matrix-auth`) 3.3.1, Configuration as Code 2166.v72b_0b_61a_8482, and Gopura shortly before 0.3.0. Nothing here needs a paid license.

## 1. Add it in Gopura

[Add the application](README.md#connect-an-application) with OIDC, and with these values:

| Field            | Value                                                   |
| ---------------- | ------------------------------------------------------- |
| Address          | `https://jenkins.example.org/`                          |
| Redirect address | `https://jenkins.example.org/securityRealm/finishLogin` |
| Roles            | `user` and `admin`, or one for each level that you need |

Leave PKCE and ES256 as they are. Jenkins supports both.

## 2. Set up Jenkins

Install the plugins. Then put this into the file for Configuration as Code, and replace the host names and the client ID with yours. Without that plugin you find the same fields under "Manage Jenkins", "Security".

```yaml
unclassified:
  location:
    url: https://jenkins.example.org/
jenkins:
  securityRealm:
    oic:
      serverConfiguration:
        wellKnown:
          wellKnownOpenIDConfigurationUrl: https://access.example.org/realms/gopura/.well-known/openid-configuration
          scopesOverride: openid profile email
      clientId: jenkins
      clientSecret: "${jenkins_client_secret}"
      userNameField: preferred_username
      fullNameFieldName: name
      emailFieldName: email
      groupsFieldName: roles
      logoutFromOpenidProvider: true
      postLogoutRedirectUrl: https://jenkins.example.org/
      properties:
        - pkce
        - escapeHatch:
            username: local
            secret: "${jenkins_local_password}"
            group: admin
  authorizationStrategy:
    globalMatrix:
      entries:
        - group:
            name: admin
            permissions: [Overall/Administer]
        - group:
            name: user
            permissions: [Overall/Read, Job/Read, Job/Build]
```

The two secrets come from the files `/run/secrets/jenkins_client_secret` and `/run/secrets/jenkins_local_password`.

- **Ask only for these scopes.** Without `scopesOverride` Jenkins asks for all that the sign-in engine knows, and Gopura refuses that.
- **Give no rights to "Authenticated Users" or "Anonymous".** This is what keeps people without a role out. The strategies "Logged-in users can do anything" and "Anyone can do anything" let everybody in who has an account.
- **Add the roles as groups,** not as users.
- **Remove every entry for a single user** before you switch, also in folders and jobs. Otherwise whoever has that user name in Gopura gets its rights, also without a role.
- Choose a name for the escape hatch that nobody has in Gopura.

## 3. Roles

| Role in Gopura | Right in Jenkins                                                       |
| -------------- | ---------------------------------------------------------------------- |
| `user`         | Sees the jobs and starts them                                          |
| `admin`        | Everything                                                             |
| none           | No entry: "Access Denied [...] is missing the Overall/Read permission" |

The rights are your choice: every role is a group in the matrix. With the project-based strategy a group can have rights in single jobs too. Jenkins takes the roles again at every sign-in.

## 4. Test it

Go through [the tests](README.md#test-it) with each role, without any, and with a role in another application only.

## How long an open session survives

**About 5 minutes,** 6 in the test. Then Jenkins asks the sign-in engine for a new token, does not get one, and sends the person to the sign-in. Whoever keeps their access notices nothing while they work. They sign in again after 30 minutes without use, and after 10 hours at the latest. Leave the check of the token switched on: `tokenExpirationCheckDisabled` would end this.

**API tokens** of that person stop at the same time. Leave `allowTokenAccessWithoutOicSession` off, otherwise they go on working. They also stop whenever the session of the person ends, so do not use them for scripts that run unattended.

## What Jenkins does not do

- It keeps the entry of somebody whose access has ended. They have no rights, and you can delete it by hand.
- What a job may do does not depend on Gopura. A job that somebody has set up goes on running.

## If single sign-on fails

Open `https://jenkins.example.org/login` and sign in with the user and the password of the escape hatch, in the example `local`. Give it a long password.
