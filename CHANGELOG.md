# Changelog

All notable changes are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- Up to five people can decide about a request for a role, one after the other.
- Whoever is away can choose a deputy in the settings, who decides in their place.
- Whoever does not decide for 3 days gets a reminder. After 7 days the owner of the application can decide too, and that person and the administrators get a message. After the update this happens at once for requests that wait that long already.
- Administrators can say that nobody may have two certain roles together. Whoever has one cannot get the other, and reads why. Whoever has both already keeps them until their last day, and is named on the page of the application.
- A person can have a last day. When it is over, the portal deactivates them.
- The owner of an application confirms every 3, 6 or 12 months who still needs their access. What nobody confirms within three weeks ends. Applications that exist already have no schedule: set it in the settings of each one. Administrators can also begin a review at any time.
- Once a day the portal compares the approved access with the one that people really have in the sign-in engine. Administrators get a message about what differs, and decide on the page "Status" what should happen.
- Applications without OpenID Connect. After an approval, and when access ends, their owner gets a task to do by hand, and says when it is done.
- A report for auditors: who had access on any past day, who approved it, and when it was last confirmed. It can be saved as CSV and, with the print dialog of the browser, as PDF.
- Administrators can mark a role as critical. Whoever approves a request for it has to have signed in within the last 5 minutes, and can do so again on the way. Choosing a deputy needs the same.
- Administrators can make somebody an auditor, who reads the log and the report and manages nothing.

### Changed

- Deactivating somebody ends every access for good. Until now it came back when the person did. Whoever is deactivated already loses what is left at the first start of this version.
- The API names the deciders of a role as the list `approvers`, and the decisions about a request as the list `decisions`. A decision says which step it is about.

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

[Unreleased]: https://github.com/aafeher/gopura/compare/v0.1.0...main
[0.1.0]: https://github.com/aafeher/gopura/releases/tag/v0.1.0
