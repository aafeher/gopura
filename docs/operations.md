# Operations

> [!NOTE]
> This is the specification the scripts are built to. It becomes the manual as the roadmap items are finished. Until then the commands do not exist, except for the program `gopura` with the settings listed below.

## Requirements

|         |                                                                         |
| ------- | ----------------------------------------------------------------------- |
| System  | 64-bit Linux, amd64 or arm64                                            |
| Docker  | Current Docker Engine with the Compose plugin                           |
| Size    | 2 cores, 4 GB memory, 20 GB disk. To be confirmed by measurement in M2. |
| Network | One host name, ports 80 and 443, an SMTP server                         |

## Install

1. Clone the repository at the latest release tag.
2. Run `./setup.sh`. It asks for host name, time zone, default language, certificate type, mail server, and name and e-mail of the first administrator.
3. Start with Docker Compose.
4. Open the invitation e-mail and set a passkey, or a password with a second factor.

`setup.sh` generates all secrets, never overwrites an existing configuration, can be run again to add what is missing, and accepts every answer as an option for automated installation.

## Files

| Path                    | Content                                           | Changed by                   |
| ----------------------- | ------------------------------------------------- | ---------------------------- |
| `.env`                  | Settings that are not secret, each with a comment | You, `setup.sh`, `update.sh` |
| `secrets/`              | Keys and passwords, readable by the owner only    | `setup.sh`                   |
| `compose.override.yaml` | Your own additions to the services                | You                          |
| `data/`                 | Certificates and state of the scripts             | Services                     |
| `backups/`              | Encrypted archives                                | Backup script                |

Everything else belongs to the release. Local changes to it stop the update. None of the paths above is tracked by Git.

## Settings of the portal

The `gopura` program reads its settings from environment variables. Instead of `NAME`, `NAME_FILE` can point to a file that contains the value. Secrets are accepted from files only. With a wrong or unknown setting the program does not start, and names every problem.

| Variable                        | Default          | Meaning                                                            |
| ------------------------------- | ---------------- | ------------------------------------------------------------------ |
| `GOPURA_DATABASE_URL`           | required         | `postgres://user@host:5432/database?sslmode=…`, without a password |
| `GOPURA_DATABASE_PASSWORD_FILE` | required         | File with the password of that user                                |
| `GOPURA_LISTEN`                 | `127.0.0.1:8080` | Address for the proxy                                              |
| `GOPURA_INTERNAL_LISTEN`        | `127.0.0.1:8081` | Address for health checks. Must not be reachable from outside.     |
| `GOPURA_LOG_LEVEL`              | `info`           | `debug`, `info`, `warn` or `error`                                 |

The command `gopura migrate` creates or updates the tables and then ends. It can be repeated, and it refuses a database that a newer release has changed. It does not use the two addresses.

`gopura health` asks the running portal on `GOPURA_INTERNAL_LISTEN` whether it is ready, and fails if it is not. It needs no other setting. The image uses it as its health check, because it contains no other program.

`gopura serve` runs the portal. It does not start if the database belongs to another release, or if its role has more rights than `gopura_app` gets.

In the image `GOPURA_LISTEN` is `:8080`, and the health checks stay on `127.0.0.1` inside the container. The program runs as the user 65532, needs no right and no writable folder, and must be able to read the files with secrets.

The database:

- `sslmode` is `verify-full`, or `disable` if the database runs on the same server. Other modes are refused, and so are the variables of PostgreSQL clients, such as `PGPORT`. `sslrootcert` can name a file with the certificate authority.
- `migrate` signs in as the owner of the database, `gopura`. `serve` uses `gopura_app`, which cannot change tables. [`deploy/postgres/init.sh`](../deploy/postgres/init.sh) creates both, and the role and database `keycloak` for the sign-in engine. No role can enter the database of the other service. If the script fails, a restart does not repair the databases. Its message says how to continue.
- On a database server of your own, create the databases and roles in the same way. The name `gopura_app` is fixed, because migrations grant rights to it.

Health checks on the internal address:

| Path            | Answers 200 if                                                                  |
| --------------- | ------------------------------------------------------------------------------- |
| `/health/live`  | The program responds                                                            |
| `/health/ready` | It takes requests and reaches the database. Otherwise, and while stopping, 503. |

The log names the reason once when the program stops being ready, and says when it is ready again.

On `SIGTERM` the program waits up to 8 seconds for running requests and open connections. A second signal ends it at once.

## Certificates

| Type            | When                                                                                                            |
| --------------- | --------------------------------------------------------------------------------------------------------------- |
| Automatic       | The server is reachable from the internet                                                                       |
| Own certificate | Internal networks with their own authority                                                                      |
| Behind a proxy  | An existing reverse proxy handles TLS. Its address must be configured, otherwise forwarded headers are ignored. |

The proxy reads its settings from environment variables. If a required setting is missing it does not start.

| Variable                        | Default  | Meaning                                                                                                                  |
| ------------------------------- | -------- | ------------------------------------------------------------------------------------------------------------------------ |
| `GOPURA_PROXY_CERTIFICATE`      | required | `automatic`, `own` or `behind-proxy`                                                                                     |
| `GOPURA_PROXY_HOST`             | required | Host name of the installation, without `https://`. Requests for other names are refused.                                 |
| `GOPURA_PROXY_PORTAL`           | required | Host and port of the portal                                                                                              |
| `GOPURA_PROXY_KEYCLOAK`         | required | Host and port of the sign-in engine                                                                                      |
| `GOPURA_PROXY_CERTIFICATE_FILE` | none     | With `own`: the certificate and its intermediates, as PEM                                                                |
| `GOPURA_PROXY_KEY_FILE`         | none     | With `own`: the private key, as PEM                                                                                      |
| `GOPURA_PROXY_TRUSTED`          | none     | With `behind-proxy`: addresses or networks of that proxy, separated by spaces. Without it forwarded headers are ignored. |
| `GOPURA_PROXY_TLS_MIN`          | `tls1.3` | `tls1.2` lets old applications connect                                                                                   |
| `GOPURA_PROXY_BIND`             | all      | Network addresses to listen on, separated by spaces                                                                      |
| `GOPURA_PROXY_HTTP_PORT`        | `80`     | Port for HTTP, for development                                                                                           |
| `GOPURA_PROXY_HTTPS_PORT`       | `443`    | Port for HTTPS, for development. Redirects always lead to 443.                                                           |

- **Automatic:** the certificate comes from Let's Encrypt, which must reach port 80 or 443 under the host name. The host name then appears in public lists of certificates.
- **Own certificate:** the proxy reads the files when it starts. Start it again after replacing them. If the certificate is for another name, no browser accepts it; the proxy does not ask an authority, nor any other host.
- **Behind a proxy:** that proxy must pass on the host name unchanged, set `X-Forwarded-Proto`, and add the address of the visitor to `X-Forwarded-For`. Gopura then listens on HTTP only, so nobody else may reach that port.

Browsers that have visited the installation once use only HTTPS for its host name for a year. Other names below it are not affected.

## Update

`./update.sh` brings the installation to the newest release: portal, sign-in engine, database and proxy together. They are tested as one set, so parts are never updated alone.

| Step            | What happens                                                                                                                      | If it fails               |
| --------------- | --------------------------------------------------------------------------------------------------------------------------------- | ------------------------- |
| 1. Look         | Find the newest release, show the notes and any manual step                                                                       | Stop, nothing changed     |
| 2. Renew itself | If the script changed in the new release, verify it and continue with the new one                                                 | Stop                      |
| 3. Preflight    | Docker version, architecture, free disk space, local changes, health, running jobs, skipped releases that must be installed first | Stop                      |
| 4. Verify       | Signature of the release tag and of every image                                                                                   | Stop                      |
| 5. Prefetch     | Pull all images while the old version is still running                                                                            | Stop                      |
| 6. Back up      | Full encrypted backup, checked by reading it back                                                                                 | Stop                      |
| 7. Configure    | Add new settings with their defaults. Existing values are never changed.                                                          | Restore the configuration |
| 8. Switch       | Stop portal and sign-in engine, run migrations, start the new version                                                             | Roll back                 |
| 9. Check        | Wait until every service is healthy, then run a test sign-in without an account                                                   | Roll back                 |
| 10. Clean up    | Remove images of older releases, keep the previous one                                                                            | Warning only              |

**Rollback** returns to the previous images and configuration, and restores the backup if a migration has already run.

| Option            | Effect                                                              |
| ----------------- | ------------------------------------------------------------------- |
| `--check`         | Only tell whether an update exists                                  |
| `--prefetch`      | Steps 1 to 5, for a short maintenance window later                  |
| `--version X.Y.Z` | A specific newer release. Going back is done by restoring a backup. |
| `--yes`           | No questions, for scheduled runs                                    |
| `--skip-backup`   | Asks for confirmation. Cannot be combined with `--yes`.             |
| `--no-cleanup`    | Keep old images                                                     |

| Exit code | Meaning                                              |
| --------- | ---------------------------------------------------- |
| 0         | Updated, or already current                          |
| 1         | Stopped before any change                            |
| 2         | Failed and rolled back                               |
| 3         | Failed, needs a person. The message says what to do. |
| 10        | With `--check`: an update is available               |

Target: sign-in is interrupted for less than two minutes. Applications with open sessions are not affected.

**Changes of the PostgreSQL major version** are announced in the release notes, and the same script carries them out by dump and restore.

## Backup and restore

A backup contains both databases, `.env`, `secrets/` and `compose.override.yaml`, as one file encrypted with a public key. The matching private key is shown once by `setup.sh`. **Without it no backup can be restored. Keep it away from the server.**

- Scheduled daily by default. Keeps 7 daily, 4 weekly and 12 monthly files.
- The two databases are dumped seconds apart. After a restore the drift check finds and lists any difference.
- Restoring works on an empty server with the same or a newer release. It ends with a check of the log chain.
- Test a restore regularly. A backup that was never restored is only a hope.

## Monitoring

- `gopura doctor` checks configuration, connections, certificates, jobs, log chain and backup age, and says how to fix what it finds.
- Every service has a health check.
- Metrics in Prometheus format, on the internal network only.
- Logs as JSON on standard output.

Worth an alert: a service is unhealthy, the last backup is older than two days, a work item failed five times, the log chain is broken, the certificate ends within 14 days.

## Emergencies

| Situation                                | Way out                                                                                          |
| ---------------------------------------- | ------------------------------------------------------------------------------------------------ |
| No administrator can sign in             | Emergency administrator, from the server only. Steps are printed by `gopura doctor --emergency`. |
| An application cannot use single sign-on | Its guide lists a local way in                                                                   |
| Server lost                              | New server, same release, restore                                                                |
