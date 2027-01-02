# Security

Gopura decides who gets into other systems. Its own compromise is the worst case, so security has priority over convenience and features.

## Threats

| Threat                                      | Main protection                                                                                                      |
| ------------------------------------------- | -------------------------------------------------------------------------------------------------------------------- |
| Stolen password                             | Passkey or second factor, brute force protection. No password that a person chose ever reaches the portal            |
| Stolen session cookie                       | `__Host-` cookie, `HttpOnly`, short lifetime, new session at every sign-in, fresh sign-in to approve a critical role |
| Approving one's own access                  | [Data rules](data-model.md#rules-the-code-must-keep) 1–3, enforced in the domain code and tested                     |
| Somebody grants access directly in Keycloak | Admin console closed from outside, [daily drift check](data-model.md#control) that tells every administrator         |
| Administrator covers tracks                 | Insert-only table, hash chain, signed checkpoints sent to the log stream                                             |
| Stolen backup or database copy              | Secrets encrypted with a key that is not in the database, encrypted backups                                          |
| Cross-site scripting or request forgery     | Strict content security policy, no HTML from data, origin check on every change                                      |
| Tampered release or dependency              | Signed tags and images, pinned versions, provenance                                                                  |

## Sign-in and sessions

- **OIDC authorization code flow with PKCE (S256).** `state`, `nonce` and issuer are always checked. Redirect addresses match exactly. What the portal must remember until the answer waits in an encrypted cookie for one hour, so only the browser that asked can use the answer.
- **No password form in the portal.** Password change and second factor setup open the sign-in engine and return. If the last sign-in is older than 5 minutes, the engine first asks for the password and the code, or a passkey, again.
- **Critical roles need a fresh sign-in.** An administrator can mark a role as critical. Whoever approves a request for it, in any step, must have proved who they are within the last 5 minutes. Otherwise the portal refuses, and the interface leads to the sign-in engine, which asks for the password and the code, or a passkey, again. To choose a deputy needs the same, whatever the roles are: otherwise a stolen session could hand the decisions to somebody with a fresh sign-in of their own. A rejection, the confirmation in a review and the end of an access need none, because they give nobody anything new. An administrator can also take the mark away, which the log shows. So the rule helps against a stolen session of somebody who decides, but not fully against that of an administrator.
- **Portal and service accounts prove themselves with a signed token** (`private_key_jwt`), not with a shared secret. At the very first start the portal uses a temporary access once, tries its own account, and removes the temporary one.
- **Passwords** have 12 to 128 characters and are neither the user name nor the e-mail address. No rules about kinds of characters. After 10 mistakes every further one makes the pause a minute longer, up to 15 minutes. Nobody is locked out for good.
- **The first administrator** gets a random start password of 96 bits from `setup.sh`, which the portal passes on to the sign-in engine. It is the only password that the portal ever holds, and it only leads to a second factor and a new password. See [operations](operations.md#the-first-administrator).
- **An invitation** is a link by e-mail that works for 3 days and until the account is set up. With it the person confirms the address, sets up an authenticator app and chooses a password. Whoever reads the mailbox first gets the account, so the interface shows who has not signed in yet. The engine cannot take back a link that it has sent. So an invitation that is sent again gets a new account, and the earlier links open nothing. The portal looks right before that, and does not replace an account that somebody can already sign in to. Two gaps remain. Whoever sets up the account through "Forgot your password?" instead leaves the link of the invitation open until its 3 days are over. And whoever has opened the link before the account was set up can still finish on that page afterwards, and replace the password. An unused page expires after 5 minutes. The person notices, because their password no longer works.
- **Only administrators change an address,** because a forgotten password is replaced through it, and an application can recognize people by it. The sign-in engine lets nobody change their own name or address either. The new address counts as not confirmed. Whoever is still invited gets a new account and a new invitation there, also if somebody has set up the earlier account from the wrong mailbox. The first sign-in counts only with the address of the invitation. If somebody has signed in from the wrong mailbox, a new address does not lock them out. Deactivate them.
- **Whoever is deactivated is out of the portal at once.** Every session there ends in the same transaction, and the portal refuses a new one, whatever the engine says. A job then disables the account in the engine and signs the person out there, usually within a second. If the engine does not answer, the job tries again, with pauses of up to 5 minutes. Until it succeeds, the person can still sign in to applications. The log of the portal has a warning for every attempt that failed. An application may keep its own session a little longer. Nobody deactivates themselves, and whoever comes back has no access and is no administrator any more. The link of an earlier invitation opens nothing while somebody is deactivated. If they come back within its 3 days, it works again until a new one is sent.
- **A forgotten password** is replaced through a link by e-mail, which works once and for 15 minutes. It replaces the password only: afterwards the person signs in with it and the second factor. Otherwise a stolen mailbox would be enough to get in, as it is for an account that has no second factor. The answer says the same whether an account exists or not. Its time can tell the difference, because the engine sends the mail before it answers: the slower the mail server, the clearer. Use one that is close.
- **Applications sign people in the same way:** authorization code flow with a client secret, exact redirect addresses, and HTTPS except on the own computer (`localhost`, `127.0.0.1`). PKCE is required and tokens are signed with ES256. For an old application an administrator can accept a sign-in without PKCE, or choose RS256. The engine makes the client secret and keeps it, the portal does not store it. Administrators can see it and renew it. The log notes who asked for it, never the secret itself. The earlier secret stops working at once.
- **An application can hear that a session has ended.** If it has an address for back-channel logout, the engine sends a signed message there when somebody signs out, is deactivated or loses a role in any application. The message names the person and the session, nothing else. The engine sends it once, and only while it still knows the session itself. Otherwise the application hears nothing: see [D-41](decisions.md#d-41-a-message-about-an-ended-session-is-an-extra).
- **Nobody can sign in to a retired application.** The engine disables it, usually within a second. An application may keep a session that is already open. This does not hold for an application whose access people set up by hand: there everybody keeps what they have until it ends.
- **An application learns only its own roles** of a person, never those in another application. The portal takes over nothing in the engine that somebody made there by hand: a group with the name of ours could have members whom nobody approved. The portal corrects the settings of an application in the engine at every start and with every change of the application. Until then a change that somebody made there by hand stays.
- **Two accounts in the sign-in engine, each with its own key:** the portal signs people in with one that has no rights, and manages the realm with the other, which signs nobody in. The engine sends people back only to one exact address of the portal, and refuses a sign-in without PKCE.
- **Tokens stay on the server**, encrypted. The browser gets a random 256-bit session ID, of which the database keeps only the SHA-256 hash.
- **Cookie:** `__Host-` prefix, `Secure`, `HttpOnly`, `SameSite=Lax`.
- **Lifetime:** 30 minutes idle, 10 hours in total. Both can be shortened.
- **Sign-out** ends the portal session and the sign-in session. If the engine does not answer within 5 seconds, also because several applications with an address for back-channel logout are out of reach, only the portal session ends, and the interface says so: closing the browser ends the other one. The same is true if the portal session has run out before the person signs out.
- **The interface never asks on a timer** who is signed in, because every request counts as use and would keep the session alive. Only the page of an application that is being set up looks again by itself, for two minutes at most. It notices the end with the next request, or when the person comes back to the tab. Then it hides the page, also if somebody else has signed in in the meantime. A tab that stays in view shows what it had until then.
- **The engine decides whether a session lives on.** While it is used, the portal renews it there once a minute. If the engine says that it is over, for example because the person was disabled, it ends at once. If the engine does not answer, the session goes on. The engine also tells the portal by itself when somebody signs out elsewhere (back-channel logout). Only its signature counts there, because the address is open to everybody.
- **Second factor:** a passkey, or a password with a one-time code. Mandatory for everybody, also in an application that sends the password itself. Whoever has none sets up an authenticator app at the next sign-in, before every other task there. A passkey counts as both factors, because the device checks who holds it. The rule belongs to the usual ways to sign in. SAML ECP would go around it, so it is switched off for every application, and so is a flow of its own that an application gets in the engine by hand. What somebody changes there by hand lasts until the portal corrects it at its next start or with the next change of the application. An application that somebody makes in the engine, without the portal, can go around the rule.
- **Nobody can remove the own second factor.** If somebody has only a passkey left, their password alone would be enough to set up a new authenticator app. So an administrator who removes the app of a person sets a new password too.

## Authorization

- Denied unless allowed. Every route declares the permission it needs. A route without one fails the build.
- Checks happen on the server, in the domain code, for the specific object. The interface only hides what would be refused anyway.
- Missing permission to see an object answers 404, not 403.
- Portal roles: everyone, approver (through an approval step), deputy of an approver (for the days that the approver has chosen), application owner, auditor (read only), administrator. Nobody approves in the place of an approver without a log entry that says so.
- An administrator can make others administrators or auditors, but only people who have signed in, and can end the role of others. Nobody ends their own. The portal reads the role from the database with every request, so the end takes effect at once.
- An auditor reads the log and the report, which name everybody, and nothing else of the administration. Every operation that auditors may call only reads. Besides that, an auditor is an ordinary person, who can request access and can be chosen to decide.
- The service account may manage only the `gopura` realm, with the smallest set of rights that works.

## Cryptography

Only the Go standard library and Keycloak, and go-oidc to check the tokens of Keycloak. No own algorithms, no own protocols.

| Purpose                         | Choice                                                                                                                                                                          |
| ------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Public traffic                  | TLS 1.3 only, with hybrid post-quantum key exchange (X25519MLKEM768). TLS 1.2 is an explicit setting for old applications. Early data is refused, because it can be sent twice. |
| Traffic to an external database | TLS with full certificate check                                                                                                                                                 |
| Secrets at rest                 | AES-256-GCM, random nonce, bound to table, row and column. Key ID stored next to the data, so keys can be rotated.                                                              |
| Encryption keys                 | From a file with restricted rights, never from the database. Purpose keys, also the one with which the portal signs, are derived with HKDF-SHA-256.                             |
| Passwords                       | Argon2id, in Keycloak                                                                                                                                                           |
| Portal tokens                   | ES256                                                                                                                                                                           |
| Tokens for applications         | The strongest algorithm the application supports. RS256 with at least 3072-bit keys as fallback.                                                                                |
| SAML                            | Answer and assertion are signed, with RSA-SHA-256 and the keys of at least 3072 bits. Never SHA-1.                                                                              |
| Log chain                       | SHA-256, checkpoint every hour signed with Ed25519                                                                                                                              |
| Backups                         | [age](https://github.com/FiloSottile/age), with post-quantum keys: ML-KEM-768 and X25519 together. The private key is not kept on the server.                                   |
| Random values                   | `crypto/rand`                                                                                                                                                                   |

Algorithms are chosen in one place per purpose, so that they can be replaced. AES-256-GCM is preferred over ChaCha20 because it also works in FIPS mode.

## Browser

- **Content security policy:** everything from our own origin, no inline script, no `unsafe-inline`, no `unsafe-eval`, no framing, `object-src 'none'`, `base-uri 'none'`.
- The interface library would write one style block at run time. The build leaves it out, and our style sheet sets the same colors, so the policy has no exception. Its drawer and its resizable panels write style blocks too: the policy blocks them, so these two are not used.
- Icons, fonts and all other files are bundled. **The interface never contacts another host.** Icons that are not bundled would be fetched from a public service, so a test fails on any outside request.
- The theme is set before the first paint by a small separate script file, not by inline script.
- HSTS, `nosniff`, `Referrer-Policy: no-referrer`, `Cross-Origin-Opener-Policy` and `Cross-Origin-Resource-Policy: same-origin`, and an empty `Permissions-Policy` except for passkeys.
- Only files are compressed, never pages or answers. Their compressed size would tell something about the secrets in them.
- State-changing requests must come from our own origin. `GET` never changes anything, except for the return from the sign-in page, which begins a session. There `state` takes the place of the origin.

Trusted Types cannot be enforced yet, because the interface library does not support them. Check again with each major version.

## Input and output

- Every request is checked against its schema. Unknown fields are refused. Sizes are limited.
- SQL only through generated, parameterized queries.
- Texts from users are always escaped. No Markdown and no HTML in version 1.
- Outgoing addresses (mail server, application URL) are checked. The server does not fetch addresses that users enter, with one exception: the engine sends its message about an ended session to the address that an administrator has entered for an application. That is always HTTPS, never `localhost` or an IP address that leads to the server itself or only to its direct neighbors, and the portal learns nothing about the answer. Where a name leads is not checked.
- **Rate limits.** Too many requests are refused with 429, and `Retry-After` says for how long. Somebody who is signing in sees a page instead. Signing out always works.

  | Counted                                         | At once | Then, per second |
  | ----------------------------------------------- | ------- | ---------------- |
  | Per session: everything                         | 600     | 10               |
  | Per session: changes, which can send e-mails    | 120     | 2                |
  | Per address: the start and the end of a sign-in | 600     | 10               |

  A whole office can share one address, so the pages of the portal are counted by session only. A change of the password or the second factor begins like a sign-in, and counts by address. Of an IPv6 address the network counts (`/64`), as far as the proxy [sees it](operations.md#settings-of-the-installation). Requests with a wrong session are refused but not counted, so the limits do not replace protection against a flood of requests in front of the server. The sign-in engine protects its own pages against guessed passwords. The counters are in the memory of the portal, and a restart clears them.

## Containers and network

- Runs as an ordinary user, read-only file system, no capabilities, `no-new-privileges`.
- `gopura` image without shell or package manager.
- E-mails go only over an encrypted connection with a checked certificate, unless the installation chooses `none`. A password is never sent without encryption. A message about a request names the person, the application, the role and the last day, and to a deputy also whom they stand in for. The reason and the comment are only in the portal.
- Separate networks: the proxy cannot reach the database. Only the proxy has ports on the server, normally 80 and 443. [Emergency access](#emergency-access) opens one more, for the server itself.
- Traffic between services on one server stays on internal networks. Between servers it is always TLS.
- Secrets are mounted as files, not passed as environment variables. There are two exceptions: the repair in [operations](operations.md#the-portal-is-refused) and the password of the [emergency administrator](#emergency-access). Both secrets are useless again afterwards, and only who may use Docker can see them. The sign-in engine reads them from its configuration file. Each container gets only its own. On the server only the owner of the installation may enter the folder.
- `scripts/install/install.bats` proves these rules on a running installation.

## Logging

- Never logged: passwords, tokens, cookies, keys, personal data beyond an ID.
- The sign-in engine does not write down failed sign-ins, because its line holds what was typed as the name, sometimes a password. Only the engine of the [emergency access](#emergency-access) names who came.
- Secret values have their own type that prints as `[redacted]`.
- The operational log and the audit log are separate.

## The audit log

- **Only administrators and auditors read it in the portal.** It holds IDs, and the portal adds the names when it shows an entry.
- **Every entry is part of a [chain](data-model.md#control).** If somebody changes, removes or adds one in the database, the later links are wrong.
- **The portal signs the chain** with a key that is not in the database. Once an hour it checks the whole log, and signs its end if something is new. If something is wrong, it signs nothing more, and its own log says so once an hour.
- **Who owns the database can still make a new chain,** remove the signatures, and wait until the portal signs the new one. Nothing inside of the database can prevent that. The lines about the signatures in the log of the portal can prove it, if they are [kept on another server](operations.md#check-the-log).
- What happened since the last signature can be cut off at the end without a trace. That is one hour at most, if the lines are kept elsewhere.
- Who can read the key of the installation can sign whatever they like. Only the kept lines help then too.

## Supply chain

- Dependencies pinned by lockfile, CI actions by commit, base images by digest.
- New versions wait 3 days before they are accepted. Security fixes do not wait. pnpm enforces the wait for the packages of the interface; a security fix is listed with its version under `minimumReleaseAgeExclude` in `web/pnpm-workspace.yaml` until it is old enough.
- Install scripts of packages are blocked unless listed.
- Every release has an SBOM, a signature and provenance. No stored key signs the images: the signature names the workflow and the tag. So whoever can push a tag `v*` can publish, and a rule on GitHub leaves that to the maintainer. The workflow also wants the signature of the maintainer on the tag. See [D-34](decisions.md#d-34-the-release-workflow-signs-the-images-and-the-maintainer-the-tag).
- Vulnerability scan on every pull request and every night. A finding blocks every merge until it is fixed or has an exception in `osv-scanner.toml`, with a reason and an end. In Go code only what the code reaches counts, and there an exception is not possible.

## Emergency access

Nobody has all rights in the sign-in engine in normal operation. `./emergency.sh` makes an administrator with a random password, starts a second engine that listens only on `127.0.0.1` of the server, and removes both when it ends. The proxy cannot reach that engine. Its log names every sign-in.

Whoever may use Docker on the server can do this, and could do it without the script. A command that was killed, or could not clean up, leaves the account behind. It cannot be used from outside then either, and the next completed run removes it. The steps are in [`docs/operations.md`](operations.md#no-administrator-can-sign-in).
