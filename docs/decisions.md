# Decisions

What was decided, and why. New decisions are added at the end with the next number. A decision that no longer holds stays here, marked with the number that replaced it.

### D-01 Keycloak as the built-in sign-in engine

Sign-in, second factors, passkeys, OIDC and SAML are solved there, tested by many, and under Apache-2.0. Writing them again would be the largest risk of the project.
**Consequence:** Gopura must hide, configure and update it. One package may talk to it.

### D-02 Users never see Keycloak

A second product with its own look would confuse people and double the training.
**Consequence:** own theme, closed admin console, automated test for the visible word. The address `/realms/…`, the names of cookies and the source of the pages remain as technical traces.

### D-03 No password form of our own

Collecting passwords in the portal would bypass passkeys and second factors, and current OAuth security practice (RFC 9700) forbids it.
**Consequence:** a redirect to our own-looking sign-in page.

### D-04 OIDC and SAML only

A connector for every system is what makes such products large and expensive to maintain.
**Consequence:** everything else is a tracked manual task.

### D-05 Go, one binary

Simple to ship, small images, strong standard library for HTTP and cryptography, and possible to run without Docker later.
**Consequence:** interface and migrations are embedded. One Go module, no microservices.

### D-06 Vue for the interface

Mature, readable, small, with first-class TypeScript and an accessible component library that already speaks most European languages.
**Consequence:** a single-page application served by the Go binary. No Node.js on the server.

### D-07 Nuxt UI in Vue mode with our own tokens

Accessible components, command palette, shortcuts and translations under the MIT license. Tested: it builds with the chosen versions and runs under a strict content security policy if icons are bundled and its style block is left out of the build.
**Consequence:** the look comes from our tokens, so the library could be replaced.

### D-08 PostgreSQL only, version 18

One database for data, jobs and Keycloak. Version 19 is out, but Keycloak does not support it yet.
**Consequence:** features of PostgreSQL may be used freely. Move to 19 as soon as Keycloak allows.

### D-09 Always the newest Keycloak that passed our tests

Taking the newest release blindly would break sign-in for every connected application at once.
**Consequence:** each Gopura release pins one Keycloak by digest. New versions arrive as automated pull requests, and `update.sh` delivers them.

### D-10 Jobs in the database

Approval and its execution must not come apart. A queue in the same database makes them one transaction.
**Consequence:** no message broker, no cache server.

### D-11 Tokens stay on the server

A browser that holds no token cannot lose one.
**Consequence:** server-side sessions, cookie instead of a bearer token, origin check on changes.

### D-12 One host name

One certificate, one address to remember, less to configure.
**Consequence:** the proxy separates portal and sign-in by path with an allowlist.

### D-13 Caddy as the proxy

Automatic certificates, TLS 1.3 and post-quantum key exchange without extra work, small configuration.
**Consequence:** an existing reverse proxy in front stays supported.

### D-14 Install from a Git checkout with Docker Compose

Operators see exactly what runs, and an update is a verified tag.
**Consequence:** user files are never tracked. Scripts stay thin, so that Linux packages can use the same binary.

### D-15 Drift is reported, not repaired

Automatic removal could lock people out because of a mistake in our own data.
**Consequence:** a person decides, difference by difference, on the page "Status". Automatic repair may come later, per role, off by default.

### D-16 The log is kept forever by default

Audit duties differ, and deleting is easier than explaining a gap.
**Consequence:** no personal data in the log, configurable limit, anonymization of people who left.

### D-17 Code-first OpenAPI

The description cannot drift away from the code, and the interface gets a typed client for free.
**Consequence:** the generated file is committed and reviewed like code.

### D-18 One main branch

Short-lived branches, squash merge, tags as releases. Enough for a small team, and always releasable.

### D-19 Apache-2.0, sign-off, no contributor agreement

Free for everyone, with a patent grant, and nobody can close it later.
**Consequence:** no code from projects with incompatible licenses.

### D-20 English first

Code, commits, issues and documentation are in English. Only translations are not.

### D-21 Health checks and metrics on an address of their own

The proxy forwards nearly every path to the portal, so one mistake in its configuration could publish them.
**Consequence:** the portal listens on two addresses. The proxy knows only one.

### D-22 Two database roles

A mistake in the portal must not be able to change tables or the log.
**Consequence:** `gopura` owns the database and only migrates. `gopura_app` runs the portal. Each migration grants the rights that its tables need. The portal refuses to start with a role that belongs to another role, owns or creates something, or can empty tables.

### D-23 One key for the portal, with others derived from it

The portal must prove itself to the sign-in engine, and later encrypt secrets. One random file is easier to keep and to restore than several keys, and `setup.sh` can make it without OpenSSL.
**Consequence:** `internal/secret` derives a key for every purpose with HKDF-SHA-256: two ES256 keys for the sign-in engine and one for encryption in the database. The derivations never change, tests guard them. A lost file is replaced as `docs/operations.md` describes.

### D-24 The emergency administrator exists only while it is needed

A permanent account with all rights is a risk every day, and its password would have to wait on the server until the sign-in engine starts for the first time. It would not protect more either: whoever may use Docker on the server can make such an account at any time.
**Consequence:** `emergency.sh` makes the account, opens the admin console on the server itself and removes both at the end. There is no password to keep in a safe. An emergency needs somebody who may use Docker on the server.

### D-25 The second factor uses the sign-in flow of the engine, not one of our own

As delivered, the engine asks only those for a second factor who already have one. A flow of our own could change that, but it would have to follow every new version of the engine.
**Consequence:** the portal corrects the steps of the second factor in the built-in flows at every start, and refuses to start if it does not recognize them. At the first sign-in everybody sets up an authenticator app. A passkey comes afterwards, because the engine offers no choice between the two at that point.

### D-26 The first administrator gets a start password

Somebody must be able to invite the others, also in an installation without a mail server. A link by e-mail would not work there, and a page that makes the first visitor an administrator would be open to everybody.
**Consequence:** `setup.sh` makes a random start password. The portal passes it once to the sign-in engine, which accepts it only to choose another one. This is the only password that the portal ever holds. The settings count only as long as there has never been an administrator, so a restart brings back nobody.

### D-27 An invitation that is sent again gets a new account

The sign-in engine cannot take back a link that it has sent by e-mail. An earlier one would still open the account after somebody has set it up with a later one, and a stolen old message would be enough to take the account over.
**Consequence:** as long as nobody has set up the account, sending again deletes it in the engine and makes a new one. The person in the portal stays the same and points to the new account. The mail goes out while the administrator waits, and not in a job, so they see at once whether it was sent.

### D-28 The portal is the source of names, addresses and managers

If both sides could change them, a sign-in would undo what an administrator has corrected, or the other way round. The portal needs them for approvals and messages, also of people who have not signed in yet.
**Consequence:** a sign-in no longer overwrites names and addresses that the portal knows. The portal passes a change on to the sign-in engine before its own transaction ends, so if the engine refuses it, nothing has changed. This is an exception from the rule that calls to others come after the transaction: no access depends on it, and the administrator sees at once whether an address is taken. If the engine answers too late, or the database fails at the very end, the engine may have the new values already. So every save passes them on again, except one that changes only the manager, or somebody who waits for a new invitation: that one makes the account from what the portal has. A new address of somebody who is still invited is different: the portal saves it first, because the earlier account goes. If the engine fails after that, no invitation counts and it has to be sent again. The user name stays, because applications may know people by it.

### D-29 The job queue makes its own tables, inside our migrations

The queue needs tables that belong to its version. A copy of them in our files would have to be kept equal by hand, and a second tool would be one more step for the operator, with a lock of its own.
**Consequence:** one of our migrations calls the one of the library, up to a fixed version. A test compares that version with the newest one of the library. If they differ after an update, a new migration follows, with the rights for `gopura_app`. The steps of the library are transactions of their own, so a migration that was interrupted continues where it stopped. The queue cannot rebuild its indexes in operation, because that needs the owner of the tables.

### D-30 The application refuses people without a role

The sign-in engine could refuse them itself, but only with a sign-in flow of its own for each application. Such a flow goes around the one of the realm, and with it around the mandatory second factor, and it would have to follow every new version of the engine.
**Consequence:** everybody with an account can sign in at the engine for every active application. The token says which roles they have there, and the application must let nobody in without one. The guide of an application that cannot do this says so.

### D-31 The client secret stays in the sign-in engine

The engine needs the secret to check it, so a copy in the portal would only be a second place from which it can be stolen.
**Consequence:** the portal has to ask the engine whenever an administrator wants to see the secret, and cannot show it while the engine is down.

### D-32 The database adds the chain, and the portal checks it

The chain must have the order in which the transactions end, and only the database knows that. If the portal added the links, every change of access would have to wait for the one before it from its first step on.
**Consequence:** the database adds the link as the last step of the transaction, with rights that the running portal does not have. Both know how an entry becomes text, and a test compares them. The check never asks the database for that text, because whoever owns it could change the answer. The owner can still make a whole new chain, so the signatures count only together with [lines that are kept elsewhere](operations.md#check-the-log).

### D-33 The program of the portal encrypts the backups

Encryption needs a program that is not on every server. Another tool or image would be one more thing to install, to pin and to trust, on a day on which everything else is broken.
**Consequence:** `backup.sh` and `restore.sh` need only Docker and what every Linux has. The library of age is part of the portal, and its container has no network while it works. `setup.sh` builds the image for the key, so that takes a few minutes already. The content is collected in `backups/` before it is encrypted, readable only for the owner, on the server that has it all anyway. For the trial of a backup it is opened there once more, with a second key that only that run knows. Sessions stay out: otherwise a restore would bring back one that has ended since. A restore removes nothing by itself, not even what an interrupted one has made: it goes on instead, because a script cannot be sure that nobody uses the installation by now.

### D-34 The release workflow signs the images, and the maintainer the tag

A key for the images would have to be stored where the workflow can read it, and whoever steals it could sign anything, everywhere. The signing service accepts a workflow instead of a key: GitHub confirms which one runs, and the signature names the workflow and the tag.
**Consequence:** whoever can push a tag `v*` can publish images, because GitHub runs the workflow as it is in that tag. A rule on GitHub therefore lets only the maintainer create such a tag, and nobody move or delete one. It does not help against somebody who has the account of the maintainer. The signature of the maintainer on the tag is a second proof that does not depend on GitHub: the workflow wants it, and everybody can check it. `setup.sh` checks only the images, because the keys for the tag come from the same checkout. It does that with the image of Cosign, pinned like every other one, so nothing has to be installed, and writes the signed digest into `.env`. Without the internet a release cannot be installed. A checkout that is not a release still builds its images, for development and for whoever wants to build everything.

### D-35 A timer of the server makes the backups

A container could do it on every system, but it would need either the socket of Docker, which is as much as root, or all secrets together with the database. The script needs neither: it runs on the server, as the person who installed it.
**Consequence:** one more command after the installation, once, as root. `setup.sh` never asks for root, so it only names the command. A server without systemd needs a scheduler of its own. The portal says when there was no backup for two days, whoever makes them.

### D-36 An update goes back with a copy of the database volume

A migration cannot be undone, so a failed update needs the database from before it. The encrypted backup cannot serve for that, because its private key is not on the server. A copy of the volume of a stopped database is exact, needs no other tool, and holds the portal and the sign-in engine at the same moment.
**Consequence:** the time without sign-in grows with the size of the database, and the disk needs room for the copy. Everybody waits outside until the new version is checked, because what happens after the copy is lost on the way back. Jobs that wait in the database survive the stop, so the script does not wait for them. What the new version has done before it was given up, for example an e-mail, happens again. The proxy starts for the last check. If that fails, the old version comes back at once. But an update that was interrupted after this start is never undone without a question.

### D-37 Everybody who is signed in can find colleagues by name

Whoever goes away chooses a deputy, so they have to find that person. An administrator could do it for them, but nobody asks for that on the last day before a holiday.
**Consequence:** the search needs at least two letters and shows at most ten people with their names and user names, and nothing else. Only people who are here are found. If somebody is away without a deputy, an administrator can decide in their place anyway, so administrators cannot choose deputies for others.

### D-38 What nobody confirms in a review ends

A review that only counts answers changes nothing if nobody answers. So silence ends the access. Against an accident there are a reminder, a warning to everybody who may decide, and three weeks of time. Existing applications have no schedule after an update. An administrator switches it on for each of them, and a new application begins with 12 months.
**Consequence:** an owner who is away for a month without a deputy can cost others their access, if no administrator acts on the warning. Whoever loses it has to request it again. The portal offers no button that keeps everything at once, because a confirmation without a look proves nothing. Access that nobody else could decide about, such as that of the only administrator, stays.

### D-39 The browser makes the PDF

The access report is a page, and the browser prints it into a PDF. A library on the server would need its own fonts for every language and a second layout of the same content.
**Consequence:** the PDF has the language, the names and the filter of the page, always in light colors. How long lines break depends on the browser. The portal cannot send a report by itself, for example by e-mail.

### D-40 With SAML, too, the application asks first

SAML also knows a sign-in that the application has not asked for: a link of the sign-in engine sends an answer. The application cannot tell such an answer from one that somebody else has obtained, and a stranger can sign people in to an account that is not theirs.
**Consequence:** an application that only accepts such answers cannot be connected, and becomes a manual task. People open every application at its own address. The questions of an application are not signed, because an answer goes only to the addresses that are registered. So a page elsewhere can also sign somebody out with a question in the name of an application. That is a nuisance, and gives nobody access. Every application has its own entity ID, which can be changed, and the key stays what it is.

### D-41 A message about an ended session is an extra

Some applications never ask again while a session is open, but understand back-channel logout. The engine can tell them, so an administrator can enter the address that the documentation of the application names. It is for OIDC only, until an application with SAML needs it.
**Consequence:** the engine sends each message once, waits at most 2 seconds for a connection, gives up when 2 seconds pass without any data, and does not say whether the message arrived. An application that answers very slowly on purpose can still hold up the end of a session: remove its address. It sends none about a session that it has forgotten itself, which happens 30 minutes after the last use and after 10 hours. Whoever works only in one application for longer than that is out of its reach. So the message does not replace a short session, or an application that asks the engine again and again, and a guide never counts on it alone.
