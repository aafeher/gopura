# Operations

## Requirements

|         |                                                                                                    |
| ------- | -------------------------------------------------------------------------------------------------- |
| System  | 64-bit Linux, amd64 or arm64                                                                       |
| Docker  | Docker Engine 28 or newer with the Compose plugin                                                  |
| Size    | 2 cores, 4 GB memory, 20 GB disk. A new installation uses about 1 GB of memory and 1.5 GB of disk. |
| Network | One host name, ports 80 and 443. An SMTP server for e-mails.                                       |

## Install

1. Clone the newest [release](https://github.com/aafeher/gopura/releases) with Git: `git clone --branch vX.Y.Z https://github.com/aafeher/gopura.git`. An archive of it does not work.
2. Run `./setup.sh`. It asks for the host name, the [type of certificate](#certificates), the default language, the time zone, the [first administrator](#the-first-administrator) and the [mail server](#e-mail). Then it checks the [signatures](#images-of-a-release) of the images, downloads them, and shows the [private key for backups](#backup-and-restore) once. At the end it shows the start password of the administrator.
3. Run `docker compose up --detach --wait`. The first time it also downloads the other images. It ends when every service is healthy and the sign-in is set up. If it failed, correct the reason and run it again with `--force-recreate`: Docker does not wait for a service that is unhealthy already.
4. Open `https://` and the host name, and sign in with the start password.

`setup.sh` generates all secrets, never overwrites an existing configuration, can be run again to add what is missing, and accepts every answer as an option for automated installation. `./setup.sh --help` lists them:

```sh
./setup.sh --host gopura.example.org --certificate own --certificate-file full-chain.pem --key-file key.pem
```

Nobody is asked then, so the private key for backups needs a file: `--backup-key-file FILE`. Move that file away from the server.

After an interruption run the same command again. If the very first start is killed in the seconds in which the database is created, the next one can fail. `docker compose logs postgres databases` then says why. As long as the installation has never worked, nothing is lost: run `docker compose down --volumes` and start again.

### Images of a release

A release has two images, for amd64 and arm64: `ghcr.io/aafeher/gopura` and `ghcr.io/aafeher/gopura-keycloak`. In the checkout of a release `setup.sh` checks that our release workflow has signed them for exactly this version, and downloads them. Then it writes their names into `.env`, with the digest that was signed, so Docker runs this content and no other. If something fails, nothing is made. An installation that was built on the server before changes to the images of the release this way.

The server must reach these hosts: `ghcr.io` and `pkg-containers.githubusercontent.com` for the images, `tuf-repo-cdn.sigstore.dev` for the signatures, and Docker Hub for PostgreSQL and the proxy.

A checkout that is not a release, for example of `main`, builds both images on the server instead. This takes a few minutes and needs the internet.

You can repeat the check anywhere, see [verifying a release](../SECURITY.md#verifying-a-release).

### The first administrator

The first administrator signs in with the user name and the start password that `setup.sh` has shown. It is also in `secrets/administrator-password`. The sign-in at once sets up an authenticator app and then asks for a password of their own. After that the start password opens nothing. This works without a mail server.

Sign in soon after the start. Until then whoever knows the start password can become the administrator.

The portal reads these settings only as long as there has never been an administrator. A later change of them has no effect. Leave the lines in `.env`, otherwise `setup.sh` asks for them again. If the user name exists in the sign-in engine already, that account becomes the administrator and keeps its password.

An installation that was made without an administrator, for example an automated one, says so in the log of the portal. Run `./setup.sh` in a terminal, or with the options that begin with `--administrator`, then `docker compose up --detach --wait`.

An installation that is older than these settings needs one run of `./setup.sh` before its next start, because the file with the start password is missing. That run also writes the time zone.

## Everyday commands

| Command                                           | Effect                                                                              |
| ------------------------------------------------- | ----------------------------------------------------------------------------------- |
| `docker compose ps`                               | Shows the services and their health                                                 |
| `docker compose logs --follow gopura`             | Shows the log of a service                                                          |
| `docker compose up --detach --wait`               | Starts everything, also after a change of `.env`                                    |
| `docker compose up --detach --wait --build`       | Not in a release: the same after a change of the checkout, builds both images again |
| `docker compose restart proxy`                    | Reads new certificate files                                                         |
| `./backup.sh`                                     | Makes a [backup](#backup-and-restore) in `backups/`                                 |
| `./update.sh`                                     | Brings everything to the [newest release](#update)                                  |
| `sudo ./backup.sh --schedule`                     | Lets the server make one every night                                                |
| `docker compose run --rm --no-deps gopura doctor` | [Says what is wrong](#find-out-what-is-wrong) and what helps                        |
| `docker compose down`                             | Stops everything and keeps the data                                                 |
| `docker compose down --volumes`                   | **Deletes the database for good**                                                   |

After a restart of the server the services start by themselves. `migrate` and `databases` end after their work, so `exited (0)` is right for them.

## Files

| Path                    | Content                                           | Changed by                   |
| ----------------------- | ------------------------------------------------- | ---------------------------- |
| `.env`                  | Settings that are not secret, each with a comment | You, `setup.sh`, `update.sh` |
| `secrets/`              | Keys and passwords. Only the owner may enter.     | `setup.sh`                   |
| `compose.override.yaml` | Your own additions to the services                | You                          |
| `data/`                 | Certificates and state of the scripts             | Services and scripts         |
| `backups/`              | Encrypted archives                                | `backup.sh`                  |

Everything else belongs to the release. Local changes to it stop the update. None of the paths above is tracked by Git.

The database is in the Docker volume `gopura_database`. It opens only with the passwords in `secrets/`. A [backup](#backup-and-restore) contains both.

The files in `secrets/` are readable for every user, but the folder is not: each service runs as a user of its own and gets only its files. Do not loosen the rights of the folder. `portal-key` is the key of the installation. The portal encrypts its stored sessions with a key made from it, so keep it apart from copies of the database. With it the portal also proves itself to the sign-in engine. `keycloak-setup` opens the temporary access of the very first start and is useless afterwards. `administrator-password` is the start password of the [first administrator](#the-first-administrator), useless after their first sign-in. The file must stay as it is, because Docker and the portal look for it at every start. `mail-password` is the password for the mail server, or empty. `keycloak.conf` is generated: `setup.sh` writes it again if it was changed.

## Settings of the installation

`setup.sh` writes these to `.env`. After a change run `docker compose up --detach --wait`.

| Variable                                               | Default              | Meaning                                                                                                                                                                |
| ------------------------------------------------------ | -------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GOPURA_HOST`                                          | asked                | Host name, without `https://` and port                                                                                                                                 |
| `GOPURA_CERTIFICATE`                                   | asked                | `automatic`, `own` or `behind-proxy`                                                                                                                                   |
| `GOPURA_TRUSTED_PROXY`                                 | asked                | With `behind-proxy`: addresses or networks of that proxy, separated by spaces                                                                                          |
| `GOPURA_TLS_MIN`                                       | `tls1.3`             | `tls1.2` lets old applications connect                                                                                                                                 |
| `GOPURA_HTTP_PORT`                                     | `80`                 | Port on the server, also with an address in front: `192.0.2.1:80`                                                                                                      |
| `GOPURA_HTTPS_PORT`                                    | `443`                | The same for HTTPS. Links always lead to 443, so another port only helps behind a port forwarding.                                                                     |
| `GOPURA_SUBNET`                                        | `198.18.71.0/28`     | Network of the services on this server. Change it if it is already in use, and with a proxy on the same server also `GOPURA_TRUSTED_PROXY`: that is its first address. |
| `GOPURA_PROXY_USER`                                    | who ran `setup.sh`   | User and group of the proxy. They own `data/proxy` and `secrets/certificate`. For root it is 65532.                                                                    |
| `GOPURA_IMAGE`, `GOPURA_KEYCLOAK_IMAGE`, `GOPURA_PULL` | those of the release | See [images of a release](#images-of-a-release)                                                                                                                        |
| `GOPURA_LANGUAGE`                                      | `en`                 | Language for whoever has not chosen one and whose browser asks for none that exists: `en` or `hu`                                                                      |
| `GOPURA_TIME_ZONE`                                     | that of the server   | Time zone of the organization, for example `Europe/Budapest`. A day ends when it ends there. `setup.sh` writes it, and without the line it is UTC.                     |
| `GOPURA_ADMINISTRATOR_USERNAME`                        | asked                | User name of the [first administrator](#the-first-administrator): small letters, digits, dots, hyphens, underscores                                                    |
| `GOPURA_ADMINISTRATOR_GIVEN_NAME`                      | asked                | Their given name                                                                                                                                                       |
| `GOPURA_ADMINISTRATOR_FAMILY_NAME`                     | asked                | Their family name                                                                                                                                                      |
| `GOPURA_ADMINISTRATOR_EMAIL`                           | asked                | Their e-mail address                                                                                                                                                   |
| `GOPURA_MAIL_HOST`                                     | asked                | Name of the mail server. Without it no e-mail is sent, and nobody can be invited.                                                                                      |
| `GOPURA_MAIL_ENCRYPTION`                               | `starttls`           | `starttls`, `tls` or `none`                                                                                                                                            |
| `GOPURA_MAIL_PORT`                                     | by encryption        | 587 with `starttls`, 465 with `tls`, 25 with `none`                                                                                                                    |
| `GOPURA_MAIL_USER`                                     | no user              | User name at the mail server. Not possible with `none`.                                                                                                                |
| `GOPURA_MAIL_FROM`                                     | asked                | Address of the sender                                                                                                                                                  |

The network also has IPv6 addresses, which Docker chooses, so that visitors keep their own address over IPv6 too. The [rate limits](security.md#input-and-output) and the log of the sign-in engine need it. A server without IPv6 needs no change. With a Docker that passes connections on itself, for example without root, all visitors still have one address, and one of them can use up the limits of all.

## Settings of the portal

The `gopura` program reads its settings from environment variables. Instead of `NAME`, `NAME_FILE` can point to a file that contains the value. Secrets are accepted from files only. With a wrong or unknown setting the program does not start, and names every problem.

| Variable                             | Default               | Meaning                                                                                                                                                                                                    |
| ------------------------------------ | --------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GOPURA_DATABASE_URL`                | required              | `postgres://user@host:5432/database?sslmode=…`, without a password                                                                                                                                         |
| `GOPURA_DATABASE_PASSWORD_FILE`      | required              | File with the password of that user                                                                                                                                                                        |
| `GOPURA_KEY_FILE`                    | required              | File with the key of the installation: 64 hexadecimal digits                                                                                                                                               |
| `GOPURA_KEYCLOAK_URL`                | required              | Address of the sign-in engine for the portal, for example `http://keycloak:8080`. Use `https` if it runs on another server.                                                                                |
| `GOPURA_KEYCLOAK_NOTIFY_URL`         | none                  | Address of the portal for the sign-in engine, for example `http://gopura:8080`. There the engine says that a session has ended. Without it the portal notices within a minute of use.                      |
| `GOPURA_KEYCLOAK_SETUP_SECRET_FILE`  | required              | File with the secret of the temporary access that the sign-in engine has at its first start                                                                                                                |
| `GOPURA_ADMINISTRATOR_PASSWORD_FILE` | with an administrator | File with the start password of the first administrator                                                                                                                                                    |
| `GOPURA_URL`                         | required              | Address of the portal in the browser, for example `https://gopura.example.org`, without anything behind the name. The sign-in engine must have the same public address. `http` works only for `localhost`. |
| `GOPURA_LISTEN`                      | `127.0.0.1:8080`      | Address for the proxy                                                                                                                                                                                      |
| `GOPURA_INTERNAL_LISTEN`             | `127.0.0.1:8081`      | Address for health checks and [metrics](#metrics). Must not be reachable from outside.                                                                                                                     |
| `GOPURA_PROXY`                       | none                  | Host name of the proxy for the portal. Only for the [checks](#find-out-what-is-wrong), like the next two. Without them the checks of the entrance, the certificate and the backup are missing.             |
| `GOPURA_CERTIFICATE`                 | with `GOPURA_PROXY`   | The type of certificate, as above                                                                                                                                                                          |
| `GOPURA_STATUS_FOLDER`               | none                  | Folder in which `backup.sh` writes when the last backup was made                                                                                                                                           |
| `GOPURA_LOG_LEVEL`                   | `info`                | `debug`, `info`, `warn` or `error`                                                                                                                                                                         |

`GOPURA_LANGUAGE`, `GOPURA_TIME_ZONE`, the four settings `GOPURA_ADMINISTRATOR_…` and the five settings `GOPURA_MAIL_…` of the installation belong to the portal too, with the same meaning. The four are given together or not at all. The portal passes those for mail on to the sign-in engine. The password for the mail server is in the file that `GOPURA_MAIL_PASSWORD_FILE` names. The portal reads it for every message, and so does the engine, from a file of its own. The setting is required with `GOPURA_MAIL_USER`.

The command `gopura migrate` creates or updates the tables and then ends. It can be repeated, and it refuses a database that a newer release has changed. It does not use the two addresses.

`gopura health` asks the running portal on `GOPURA_INTERNAL_LISTEN` whether it is ready, and fails if it is not. It needs no other setting. The image uses it as its health check, because it contains no other program.

`gopura serve` runs the portal. It does not start if the database belongs to another release, or if its role has more rights than `gopura_app` gets.

At every start it also sets up the sign-in engine and corrects its settings. It works without the engine, and tries again every few seconds until it answers. The log says `the sign-in engine is ready`, or names the reason. What `realmSettings`, `correctPortal`, `clientOf`, `oidcKind` and `samlKind` in the code list is changed back if somebody changed it in the engine by hand. The exception is a disabled realm, because the portal cannot sign in there either.

It also cleans the sessions at the start and every hour: those that ran out lose their tokens, and those that ended 30 days ago are deleted.

In the image `GOPURA_LISTEN` is `:8080`, and the health checks stay on `127.0.0.1` inside the container. The program runs as the user 65532, needs no right and no writable folder, and must be able to read the files with secrets.

The database:

- `sslmode` is `verify-full`, or `disable` if the database runs on the same server. Other modes are refused, and so are the variables of PostgreSQL clients, such as `PGPORT`. `sslrootcert` can name a file with the certificate authority.
- `migrate` signs in as the owner of the database, `gopura`. `serve` uses `gopura_app`, which cannot change tables. [`deploy/postgres/init.sh`](../deploy/postgres/init.sh) creates both, and the role and database `keycloak` for the sign-in engine. No role can enter the database of the other service. In an installation the service `databases` runs it at every start, so the next start makes up for a failure.
- On a database server of your own, create the databases and roles in the same way. The name `gopura_app` is fixed, because migrations grant rights to it.

Health checks on the internal address:

| Path             | Answers 200 if                                                                              |
| ---------------- | ------------------------------------------------------------------------------------------- |
| `/health/live`   | The program responds                                                                        |
| `/health/set-up` | The sign-in has been set up since the start. It stays so if the sign-in engine fails later. |
| `/health/ready`  | It takes requests and reaches the database. Otherwise, and while stopping, 503.             |

`gopura health` asks the last two, and Docker asks it. So the portal is healthy as soon as people can sign in.

The log names the reason once when the program stops being ready, and says when it is ready again.

On `SIGTERM` the program waits up to 8 seconds for running requests and open connections. A second signal ends it at once.

## Certificates

| Type            | When                                                                                                            |
| --------------- | --------------------------------------------------------------------------------------------------------------- |
| Automatic       | The server is reachable from the internet                                                                       |
| Own certificate | Internal networks with their own authority                                                                      |
| Behind a proxy  | An existing reverse proxy handles TLS. Its address must be configured, otherwise forwarded headers are ignored. |

In an installation `compose.yaml` passes the settings of `.env` to the proxy. The proxy itself reads these environment variables. If a required one is missing it does not start.

| Variable                        | Default  | Meaning                                                                                                                                                         |
| ------------------------------- | -------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GOPURA_PROXY_CERTIFICATE`      | required | `automatic`, `own` or `behind-proxy`                                                                                                                            |
| `GOPURA_PROXY_HOST`             | required | Host name of the installation, without `https://`. Requests for other names are refused.                                                                        |
| `GOPURA_PROXY_PORTAL`           | required | Host and port of the portal                                                                                                                                     |
| `GOPURA_PROXY_KEYCLOAK`         | required | Host and port of the sign-in engine                                                                                                                             |
| `GOPURA_PROXY_CERTIFICATE_FILE` | none     | With `own`: the certificate and its intermediates, as PEM                                                                                                       |
| `GOPURA_PROXY_KEY_FILE`         | none     | With `own`: the private key, as PEM                                                                                                                             |
| `GOPURA_PROXY_TRUSTED`          | none     | With `behind-proxy`: addresses or networks of that proxy, separated by spaces. Without it forwarded headers are ignored, and all visitors count as one address. |
| `GOPURA_PROXY_TLS_MIN`          | `tls1.3` | `tls1.2` lets old applications connect                                                                                                                          |
| `GOPURA_PROXY_BIND`             | all      | Network addresses to listen on, separated by spaces                                                                                                             |
| `GOPURA_PROXY_HTTP_PORT`        | `80`     | Port for HTTP, for development                                                                                                                                  |
| `GOPURA_PROXY_HTTPS_PORT`       | `443`    | Port for HTTPS, for development. Redirects always lead to 443.                                                                                                  |

- **Automatic:** the certificate comes from Let's Encrypt, which must reach port 80 or 443 under the host name. The host name then appears in public lists of certificates.
- **Own certificate:** `setup.sh` copies the files to `certificate.pem` and `key.pem` in `secrets/certificate/`. The proxy reads them when it starts. To renew them, replace both files there and run `docker compose restart proxy`. If the certificate is for another name, no browser accepts it; the proxy does not ask an authority, nor any other host.
- **Behind a proxy:** that proxy must pass on the host name unchanged, set `X-Forwarded-Proto`, and add the address of the visitor to `X-Forwarded-For`. Gopura then listens on HTTP only, so nobody else may reach that port. Docker opens it past the ordinary rules of the firewall on the server: give `GOPURA_HTTP_PORT` an address that only the other proxy reaches, or use the chain `DOCKER-USER` or a firewall in front. With the answer `local` it listens on `127.0.0.1:8080`, for a proxy that runs on the same server outside of a container.

Browsers that have visited the installation once use only HTTPS for its host name for a year. Other names below it are not affected.

## E-mail

With a mail server administrators can invite people, and people can replace a forgotten password and confirm their address. Whoever has to decide about a new request gets a message, their deputy too, and so does whoever has asked when it is decided. If somebody else has to decide later, they see the request in the portal. If nobody decides, [more messages](data-model.md#process) follow after 3 and 7 days. An installation works without a mail server, and `setup.sh` then warns. Nobody can be invited in that case, "Forgot your password?" does not appear, and requests, tasks, differences and reviews are visible in the portal only. A review still ends what nobody has confirmed, so give the applications no schedule if nobody looks there regularly.

- **Add it later:** run `./setup.sh` again and answer its questions, then `docker compose up --detach --wait`.
- **Encryption:** `starttls` and `tls` both demand an encrypted connection and a valid certificate for the name of the server. If the server offers none, no mail is sent. `none` is meant for a server in your own network, and never sends a password.
- **Change the password:** empty the file with `: >secrets/mail-password`, then run `./setup.sh` again. It asks for the new one, or takes it from `--mail-password-file`. It counts from the next mail on, without a restart.
- **Go without a user name, or without a mail server:** delete the line `GOPURA_MAIL_USER`, or every line that begins with `GOPURA_MAIL_`, from `.env`. Then run `docker compose up --detach --wait`. A line without a value keeps the portal from starting.
- **Change another setting:** edit `.env`, then run `docker compose up --detach --wait`.
- **Limits:** a link for a new password works for 15 minutes, an [invitation](security.md#sign-in-and-sessions) for 3 days. Whoever asks for a message again within half a minute gets none.

### An authority of your own

If the certificate of the mail server comes from an authority inside of your company, the sign-in engine and the portal must know it. For an application with an address for back-channel logout, only the engine must. Copy the certificate of the authority, not of the server, to `secrets/authority.pem`, and make it readable: `chmod 644 secrets/authority.pem`. Add this to `compose.override.yaml` and run `docker compose up --detach --wait`:

```yaml
services:
  gopura:
    volumes:
      - ./secrets/authority.pem:/etc/ssl/certs/authority.pem:ro
  keycloak:
    volumes:
      - ./secrets/authority.pem:/opt/keycloak/conf/truststores/authority.pem:ro
```

### No message arrives

The page for a forgotten password says the same whether an account exists or not, and also if the sending fails. For an invitation the portal says whether it was sent. `docker compose logs keycloak` names the reason after `Failed to send`:

| Reason                                           | What to do                                                                                                                                               |
| ------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `UnknownHostException`                           | Correct `GOPURA_MAIL_HOST`                                                                                                                               |
| `Connection refused`, `Connect timed out`        | Correct `GOPURA_MAIL_PORT`, or open the firewall between the two servers                                                                                 |
| `Read timed out`                                 | The server probably expects `tls` on this port                                                                                                           |
| `Unsupported or unrecognized SSL message`        | The server expects `starttls` on this port                                                                                                               |
| `STARTTLS is required but host does not support` | The server offers no encryption on this port. Ask for another one.                                                                                       |
| `unable to find valid certification path`        | [An authority of your own](#an-authority-of-your-own)                                                                                                    |
| `AuthenticationFailedException`                  | Correct `GOPURA_MAIL_USER`, or change the password                                                                                                       |
| Nothing                                          | There is no account with this name, it has no address, or the last message is less than half a minute old. Otherwise look at the log of the mail server. |

Messages about requests come from the portal. `docker compose logs gopura` names the reason after `a message could not be sent`. The portal tries again for about three days, less and less often.

### An invitation says that the user name is taken

If nobody in the list has this name, an earlier attempt was interrupted and left an account in the sign-in engine. Send the invitation once more with the same e-mail address as then. If that one was wrong, delete the account with [emergency access](#no-administrator-can-sign-in): choose the realm `gopura`, then "Users".

## Update

`./update.sh` brings the installation to the newest release: portal, sign-in engine, database and proxy together. They are tested as one set, so parts are never updated alone. Run it as the owner of `.env`. If the new version does not work, the old one comes back by itself, with its data.

| Step            | What happens                                                                                                                                                                         | If it fails           |
| --------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------- |
| 1. Look         | Find the newest release and check that the maintainer has signed it. The keys of the installed release count, not those of the new one.                                              | Stop, nothing changed |
| 2. Renew itself | Continue with the script of the new release                                                                                                                                          | Stop                  |
| 3. Notes        | Show the changes since the installed release, and ask                                                                                                                                | Stop                  |
| 4. Preflight    | Docker version, architecture, local changes, health, free disk space, releases that must come in between                                                                             | Stop                  |
| 5. Prefetch     | Check the signatures of the images and pull them while the old version is still running                                                                                              | Stop                  |
| 6. Back up      | Make an encrypted [backup](#backup-and-restore) and try to restore it                                                                                                                | Stop                  |
| 7. Configure    | Check out the release, and add new settings with their defaults. Other settings are never changed.                                                                                   | Go back               |
| 8. Switch       | Stop everything, copy the volume of the database, and start the new version without the proxy, so that nobody reaches it yet                                                         | Go back               |
| 9. Check        | Wait until every service is healthy and the [doctor](#find-out-what-is-wrong) finds no problem in the database and the sign-in engine. Then start the proxy, and check the entrance. | Go back               |
| 10. Clean up    | Remove the copy and the images of older releases, except those of the previous one                                                                                                   | Only a warning        |

**Going back** means the old checkout, the old `.env` and the old images. If the new version has started, the database comes from the copy of step 8. What the new version has done in these minutes is lost. Until the last check of step 9 nobody can sign in, but messages that it has sent can come twice. The backup is not used for this: only your private key opens it, and that is not on the server.

If the script is killed or the server stops in the middle, run `./update.sh` again. It goes back to the old version, and after that you can start the update once more. Only if the new version was already open for everybody, the script starts what is missing, and the version stays if it works. If it does not, the script asks before it goes back, because everything since then would be lost. Until all this is done, there is no backup, and `data/update` must stay as it is.

| Option            | Effect                                                                                                  |
| ----------------- | ------------------------------------------------------------------------------------------------------- |
| `--check`         | Only tell whether an update exists                                                                      |
| `--prefetch`      | Steps 1 to 5, for a short interruption later                                                            |
| `--version X.Y.Z` | A certain newer release. Going back is done by restoring a backup.                                      |
| `--yes`           | No questions, for scheduled runs. It stops if the notes ask somebody to do something before the update. |
| `--skip-backup`   | Asks for confirmation. Cannot be combined with `--yes`.                                                 |
| `--no-cleanup`    | Keep the images of older releases                                                                       |

| Exit code | Meaning                                              |
| --------- | ---------------------------------------------------- |
| 0         | Updated, or already current                          |
| 1         | Stopped before any change                            |
| 2         | Failed, and the old version runs again               |
| 3         | Failed, needs a person. The message says what to do. |
| 10        | With `--check`: an update is available               |

People cannot sign in for less than two minutes. With a large database it takes longer, because its copy is made while everything is stopped. Applications with open sessions are not affected.

For a short time the disk needs room for up to four more copies of the database, and 3.5 GB for images and the rest. The script checks that. The database must be in a volume of Docker, as it is without additions of your own.

It updates only an installation with the [images of a release](#images-of-a-release). An installation that was built on the server is updated with Git: check out a release and run `./setup.sh`, then `docker compose up --detach --wait`. Make a backup before.

## Backup and restore

`./backup.sh` makes one encrypted file in `backups/`, while everything keeps running. It contains both databases, `.env`, `secrets/` and `compose.override.yaml`. **Copy it to another place:** in that folder it is lost together with the server.

`sudo ./backup.sh --schedule` lets the server make one every night at 04:00, and makes the first one at once. After a night in which the server was off, it does so at the next start. This is a timer of systemd, `gopura-backup.timer`, which runs the script as the owner of `.env`. `journalctl --unit gopura-backup` shows what it said, and `sudo ./backup.sh --unschedule` removes it. If `.env` contains `COMPOSE_PROJECT_NAME`, that name stands in place of `gopura`. Without systemd let another scheduler run `./backup.sh`.

Another time goes into `sudo systemctl edit gopura-backup.timer`. The empty line takes back the old one:

```ini
[Timer]
OnCalendar=
OnCalendar=*-*-* 22:00
```

`sudo systemctl revert gopura-backup.timer` removes that again. Do it before `--unschedule`, which leaves it there.

After each new backup the script deletes earlier ones in `backups/`. It keeps the last one of each of the 7 newest days, 4 newest weeks and 12 newest months that have one, and everything of the newest day. In UTC, like the names of the files. A file with another name stays, so rename one that must never go. After a backup that failed nothing is deleted.

If no backup was made for two days, the [doctor](#find-out-what-is-wrong) says so, the page "Status" of the portal and the [metrics](#metrics) too.

The file is encrypted with a public key, which is in `secrets/backup-public-key`. The private key is shown once by `setup.sh`, and it is nowhere on the server. **Without it no backup can be restored. Keep it away from the server,** where more than one person can find it.

Not in a backup:

- Certificates that the proxy has got by itself. It gets new ones.
- Files that your `compose.override.yaml` names outside of `secrets/`. Links in `.env` and `secrets/` are followed.
- Who is signed in. After a restore everybody signs in again, also in applications that ask the sign-in engine.

### Restore

1. If the old server still runs, stop it there: `docker compose down`. Two installations with the same data would both grant and end access, and send every message twice.
2. Clone the repository on a server that has no installation, and check out the same or a newer release.
3. Run `./restore.sh FILE`. It asks for the private key, brings everything back, starts the services, and ends with a [check of the log](#check-the-log).
4. Let the host name point to the new server.

A restore never replaces an installation. If it fails or is interrupted, correct the problem, also in `.env`, and run the same command again: it goes on where it was. Until it is complete, `backups/.restore` holds the content of the backup unencrypted.

`GOPURA_PROXY_USER` is worked out again for the new server, and the images are those of the checkout. Everything else in `.env` stays as it was, also ports and addresses. If they do not fit, the message says so.

The two databases are read at the same moment, except for a fraction of a second. A change of access in exactly that moment can be in only one of them. Until the comparison of M3.5 exists, look at the last entries of the log after a restore.

**Restore only files from a place that nobody else can write to.** The encryption keeps the content secret, but it does not prove who has made the file: the public key is enough for that.

The file has the format of [age](https://github.com/FiloSottile/age). With the private key, version 1.3 or newer of that program opens it too, and what comes out is a `tar` archive.

**Every backup is tried before it counts.** `backup.sh` opens the file again, restores both databases into a container without a network, and checks the log in it, with any key that has signed it. For that the file gets a second key, which exists only while the script runs. If the restore fails, there is no new backup and the exit code is 1. If only the log cannot be confirmed, the file stays, and the exit code is 2: then see [Check the log](#check-the-log), and keep the earlier backups.

This does not show whether you still have the private key, and whether the copy in the other place is complete. **So try a whole restore on another computer once in a while,** and delete it there afterwards. Let the firewall block the way from that computer to your mail server and your applications first: the second installation also sends messages and ends access.

The trial needs room for a second copy of both databases in `backups/` and in the folder of Docker while it runs. If the script is killed, `backups/.part.*` holds the opened backup unencrypted until the next run removes it.

### A new key for backups

If the private key is lost or somebody else has seen it, delete `secrets/backup-public-key` and run `./setup.sh` again. It shows a new one. Earlier backups still need the earlier key, so keep it if you have it. Then make a backup at once.

An installation that is older than this key gets one in the same way, from the next run of `./setup.sh`.

## Check the log

`docker compose exec gopura /usr/local/bin/gopura check-log` goes through the whole log of what happened, and says whether somebody has changed it. The portal does the same once an hour. If something is wrong, it writes `the log of what happened was changed in the database` into its own log.

| Answer                             | Meaning                                                                                                                                                                                                     |
| ---------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `The log is intact`                | Every entry is what it was when it was signed. The next line says up to where that is.                                                                                                                      |
| `Nothing in it is signed`          | Normal in the first hour. Later it means that somebody has removed the signatures.                                                                                                                          |
| `the log was changed`              | Somebody has changed the database around the portal. The text says where. The exit code is 1.                                                                                                               |
| `signatures come from another key` | If the key of the installation was replaced, repeat the command with `--earlier-key` and the public key from before. Without a replaced key it means that somebody has changed the log. The exit code is 1. |

**Send the logs of the portal to another server,** and keep the lines with `the log of what happened is signed` there. The portal writes one every hour in which something has happened. Docker keeps only the newest 50 MB of each service. Only these lines prove what the log looked like against somebody who owns this database. To compare, give the position and the hash of a line:

```sh
docker compose exec gopura /usr/local/bin/gopura check-log --kept 120:5f0c…
```

The kept lines alone say something too: `previous` is the position of the line before. If it is lower than that, for example 0 again, somebody has removed signatures.

Keep the public key that the command prints together with the lines. You need it after the key of the installation was replaced.

If the log was changed, do not repair it. Keep a copy of the database, look for who had access to it, and compare with the last backup in which the log is intact.

## Monitoring

- `gopura doctor` says what is wrong and what helps, see below.
- Every service has a health check. The one of the sign-in engine does not notice a lost database, the one of the portal does.
- [Metrics](#metrics) in the format of Prometheus.
- Logs as JSON on standard output.

Worth an alert: a service is unhealthy, the last backup is older than two days, work has failed five times and for more than ten minutes, the log chain is broken, the certificate ends within 14 days.

### Find out what is wrong

```sh
docker compose run --rm --no-deps gopura doctor
```

It works while the portal is down too. It uses the settings in `.env`, which the running portal has only after `docker compose up --detach`. It checks the settings, the database, the sign-in engine, the mail server, the way through the proxy, the certificate, the background work, the log and the age of the last backup. Each line begins with `ok`, `warning` or `problem`. The exit code is 1 if there is a problem.

Administrators see the same on the page "Status" of the portal, without the reasons.

It does not check whether browsers trust the authority of the certificate, because only they know it. With the type `behind-proxy` it does not see the certificate, because the other proxy has it.

### Metrics

The portal answers `/metrics` on `GOPURA_INTERNAL_LISTEN`, which nobody but itself reaches at first. To let Prometheus in, run it as a container in the network `inside`, and open the address in `compose.override.yaml`:

```yaml
services:
  gopura:
    environment:
      GOPURA_INTERNAL_LISTEN: :8081
```

Prometheus then finds the metrics at `http://gopura:8081/metrics`. The other services of Gopura reach that address too, and visitors do not: the proxy never leads there.

| Metric                                     | Meaning                                                                                                                                |
| ------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------- |
| `gopura_problem{check="…"}`                | 1 if this check of `gopura doctor` finds a problem: `database`, `jobs`, `log`, `drift`, `sign_in`, `certificate`, `entrance`, `backup` |
| `gopura_jobs_failing`                      | Work that has failed five times or more, for more than ten minutes                                                                     |
| `gopura_jobs_given_up`                     | Work of the last days that is not tried any more, such as an e-mail that was not sent. Missing while work fails.                       |
| `gopura_log_checked_timestamp_seconds`     | When the portal last checked the log                                                                                                   |
| `gopura_access_differences`                | How much access differs from what is approved. Missing if it was not compared lately.                                                  |
| `gopura_certificate_end_timestamp_seconds` | When the certificate ends                                                                                                              |
| `gopura_backup_timestamp_seconds`          | When the last backup was made                                                                                                          |
| `gopura_info{version="…"}`                 | Always 1                                                                                                                               |

The values are up to a minute old. What is not known is missing. A check that takes longer than five seconds counts as a problem here, while the doctor waits for ten. The mail server has no metric: an e-mail that cannot be sent is work that fails, and after about three days work that was given up.

## Emergencies

| Situation                                | Way out                                                       |
| ---------------------------------------- | ------------------------------------------------------------- |
| No administrator can sign in             | [No administrator can sign in](#no-administrator-can-sign-in) |
| An application cannot use single sign-on | Its guide lists a local way in                                |
| The portal cannot use the sign-in engine | [The portal is refused](#the-portal-is-refused)               |
| An application does not become ready     | [An application is not ready](#an-application-is-not-ready)   |
| Server lost                              | New server, same release, restore                             |

### No administrator can sign in

`./emergency.sh` opens the administration of the sign-in engine, with an account that exists only while the command runs. It needs somebody who may use Docker on the server. The portal does not have to run.

1. Run `./emergency.sh` on the server and leave it open. It prints an address, a user name and a password. If port 8090 is taken, add `--port`.
2. From another computer, open the tunnel that it prints. The address works only on the server itself.
3. Sign in, choose the realm `gopura`, then "Users" and the person. Under "Credentials" set a new password. Remove a second factor if it is lost: at the next sign-in the person sets up a new authenticator app. Never do that without a new password, because until then the password alone is enough.
4. Press `Ctrl C`. The command removes the account and starts the sign-in engine again, because the engine does not notice what another one has changed. For a few seconds nobody can sign in. If the installation was stopped, only the database keeps running.

The console advises to create a permanent administrator. Do not follow it: nothing would remove that account. Settings that the portal manages get their old value back when the portal starts.

If the command was killed, the account and the engine stay, and `docker compose down` does not stop that engine. Run `docker compose stop emergency`, then `./emergency.sh` again: it removes the account when it closes.

Additions to `keycloak` in `compose.override.yaml` do not apply to the service `emergency`. Repeat them there if you need them, for example the [authority of the mail server](#e-mail) or another database.

`docker compose logs emergency` shows who signed in and when, until an update or another port replaces the container.

### An application is not ready

The portal passes on a new or changed application to the sign-in engine in the background, and repeats that until it succeeds. The log of the portal says `an application could not be set up in the sign-in engine`, with the reason:

- **The engine does not answer:** wait. The portal continues by itself within 5 minutes after the engine is back.
- **`the sign-in engine has something else with this name`:** somebody has made a client with the key of the application, or a group named after it and one of its roles, such as `wiki:editor`. Open the engine with `./emergency.sh`, look at what it is for, then rename or remove it. The portal continues by itself.

### The portal is refused

The log of the portal says `the sign-in engine refuses the portal`. People, passwords and applications are not affected. Look for the cause in this order:

1. **Address:** `GOPURA_KEYCLOAK_URL` must lead to the sign-in engine. In an installation it does.
2. **Clock:** if the engine runs on another server, the two clocks may differ by a few seconds only.
3. **Key:** `secrets/portal-key` was lost or replaced. Without the file the portal does not even start again, and Docker names the missing file. Bring it back from a copy, then run `docker compose up --detach --wait --force-recreate gopura`.
4. **Realm:** somebody disabled the realm `gopura` in the engine.

As long as the portal is refused, `docker compose up --wait` does not end for some minutes and then calls the portal unhealthy. The log tells the reason at once.

If the key is lost for good, or the realm is disabled, the portal needs temporary access. With a new key everybody must sign in again, because the portal cannot read its stored sessions any more:

1. Run `./setup.sh`. It makes a new key if there is none.
2. Create the access:

   ```sh
   SETUP=$(cat secrets/keycloak-setup) docker compose run --rm --env SETUP keycloak \
     bootstrap-admin service --optimized --no-prompt --client-id gopura-setup --client-secret:env SETUP
   ```

3. Run `docker compose up --detach --wait --force-recreate gopura`. The portal repairs the realm, registers its key and removes the temporary access. The log then says `the sign-in engine is ready`. Do not stop before that: until then the temporary access has all rights.

If the command says that the client exists, an earlier attempt was not finished, and step 3 is enough. It works only with the `secrets/keycloak-setup` of that attempt.
