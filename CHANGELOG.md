# Changelog

All notable changes are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.3.0] - 2027-01-02

Applications with SAML can be connected too, and guides show how to do it with widely used ones.

Nothing has to be done before the update. Applications that exist already stay as they are, with one exception:

- **What somebody has changed by hand in the sign-in engine at an application is removed,** for example an address for back-channel logout or an additional role. Enter such an address again in the settings of the application in the portal.

### Added

- **Applications with SAML** can be connected. [How to do it](https://github.com/aafeher/gopura/blob/main/docs/applications/README.md#with-saml).
- **Guides** for Grafana, Jenkins, GitLab, Gitea, Nextcloud and for web applications of your own. [They are here](https://github.com/aafeher/gopura/blob/main/docs/applications/README.md#guides). Each says how long somebody can stay in after their access has ended, and what has to be done by hand.
- **Back-channel logout:** an application with OpenID Connect can have an address where it hears at once that somebody has signed out or lost access, as long as they are still signed in. If the application understands that, enter the address in its settings.
- **The usual roles** of an application, such as viewer, editor and administrator, are filled in with one click when it is added.

### Changed

- **API:** the `connection` of an application can be `saml`, and then it needs an `entityId`. `logoutUrl` is new and optional: whoever writes an application without it removes the address. `GET /api/v1/saml-certificate` is new.

## [0.2.0] - 2027-01-02

Several people decide one after the other, access is confirmed regularly, and an auditor finds the answers without help.

Nothing has to be done before the update. It changes what people notice:

- **Whoever is deactivated loses every access for good.** Until now it came back when the person did. Whoever is deactivated already loses what is left at the first start of this version.
- **Messages can go out right after the update.** Whoever has to decide about a request that has waited for 3 days or more gets a reminder. After 7 days the owner of the application can decide too, and that person and the administrators get a message. Administrators also get one if the first comparison finds access that differs from what is approved.
- **Applications that exist already are not reviewed.** Set a schedule in the settings of each one. For a new application the form suggests 12 months.
- **Without a mail server a review still ends access** that nobody has confirmed, and only the portal tells about it.

### Added

- **Approval:** up to five people decide about a request for a role, one after the other. Whoever is away chooses a deputy in the settings. Whoever does not decide gets a reminder, and later the owner of the application can decide too.
- **Critical roles:** whoever approves a request for one has to have signed in within the last 5 minutes, and can do so again on the way. Choosing a deputy needs the same.
- **Exclusions:** administrators can say that nobody may have two certain roles together. Whoever has one cannot get the other, and reads why. Whoever has both already keeps them until their last day, and is named on the page of the application.
- **Last day of a person:** when it is over, the portal deactivates them.
- **Reviews:** the owner of an application confirms every 3, 6 or 12 months who still needs their access. What nobody confirms within three weeks ends. Administrators can also begin a review at any time.
- **Comparison:** once a day the portal compares the approved access with the one that people really have in the sign-in engine. Administrators decide on the page "Status" what should happen with the differences.
- **Applications without OpenID Connect:** after an approval, and when access ends, their owner gets a task to do by hand, and says when it is done.
- **Report:** who had access on any past day, who approved it, and when it was last confirmed. It can be saved as CSV and, with the print dialog of the browser, as PDF.
- **Auditors:** administrators can give somebody this role. It reads the log and the report and manages nothing.

### Changed

- **Monitoring:** there is a metric `gopura_access_differences`, and `gopura_problem` has the new check `drift`.
- **Health:** the container of the portal is healthy only when people can sign in, so its first start takes as long as the one of the sign-in engine.
- **API:** the deciders of a role are the list `approvers`, and the decisions about a request the list `decisions`. A decision says which step it is about. A role needs `critical`, and an application that is written without `reviewMonths` has no schedule. Approving a critical role or choosing a deputy can answer 403 with `session.not_fresh`.

## [0.1.0] - 2026-12-31

The first release. People ask for access to an application, the right person decides, and the access ends on its day.

**It is an early version.** Use it for applications that can live without it for a while. The [roadmap](https://github.com/aafeher/gopura/blob/main/ROADMAP.md) shows what is missing, for example several steps of approval, deputies, access reviews and SAML.

### Before you update

There is no earlier release. Whoever has installed an earlier state of the repository must do this once, in this order:

1. Update Docker Engine to 28 or newer, and the Compose plugin to 2.31 or newer.
2. Run `docker compose down`, because the outer network is made anew, now with IPv6. Containers of others in this network must be detached first. The data stays.
3. Run `./setup.sh`. It asks for what is new: the mail server, the first administrator, the time zone and the key for backups.
4. If your mail server has an authority of your own, mount it into `gopura` too, see "An authority of your own" in the [guide](https://github.com/aafeher/gopura/blob/main/docs/operations.md).
5. Run `docker compose up --detach --wait`.

### Added

- **Access:** a catalog of applications and roles, requests with a reason and a last day, decisions by a manager or the owner of an application, more time on request, and an end that comes by itself.
- **People:** invitations by e-mail, administrators, and deactivation, which signs a person out and closes the sign-in to every application.
- **Applications:** connected through OIDC, with their roles in the token. There is an example application and a guide.
- **Sign-in:** a password and a code of an authenticator app, or a passkey, for everybody. Emergency access from the server if no administrator can sign in.
- **Proof:** a log that only grows, is signed, and can be checked and searched.
- **Interface:** English and Hungarian, dark and light, usable with the keyboard alone, with a command palette.
- **Operation:** installation with two commands, certificates that renew themselves, an encrypted backup every night that is restored for a trial each time, a check that says what is wrong, metrics for a monitoring, and updates that go back by themselves if the new version does not work.
- **Images** for amd64 and arm64, signed and with a list of their parts.

[Unreleased]: https://github.com/aafeher/gopura/compare/v0.3.0...main
[0.3.0]: https://github.com/aafeher/gopura/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/aafeher/gopura/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/aafeher/gopura/releases/tag/v0.1.0
