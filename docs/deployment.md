# Deployment

How to run SalesCompel for your team. To try it on your own machine first,
use the [quickstart](quickstart.md); its Compose file is for a local trial
only.

A deployment has four parts: a PostgreSQL 17 database, the migrations, the
server (`salescompel serve`) and the metadata worker
(`salescompel metadata worker`). The server and the worker run from the
same binary or image.

## Choose an install

- **Container image:** `ghcr.io/occupysaas/salescompel`, for linux/amd64
  and linux/arm64, with an SBOM and build provenance.
- **Archives:** the binary with its web assets, for Linux amd64, Linux
  arm64 and macOS arm64, attached to each
  [GitHub release](https://github.com/occupysaas/salescompel/releases).

Both carry the same version. Pick a release and keep to it; see
[Stability](stability.md) for what changes between versions.

### The image

Each release is tagged with its version (`0.1.0`) and its minor line
(`0.1`), and the newest stable release is also `latest`. Pin the version:

```sh
image=ghcr.io/occupysaas/salescompel:0.1.0
docker pull "$image"
docker run --rm "$image" version
```

The image holds the binary at `/salescompel` and the web assets at
`/usr/share/salescompel/web`. It runs as a non-root user.

### The archives

Download the archive for your platform and `SHA256SUMS` into one
directory, then check them before you unpack:

```sh
sha256sum -c SHA256SUMS --ignore-missing
gh attestation verify salescompel_0.1.0_linux_amd64.tar.gz --repo occupysaas/salescompel
```

## Database

Use PostgreSQL 17. The database needs a linguistic default collation, such
as ICU `en-US` or glibc `en_US.UTF-8`; byte-order collations (`C`, `POSIX`,
`C.UTF-8`) are refused.

SalesCompel uses three logins, each with only the rights it needs:

| Login | Member of | Used by |
| --- | --- | --- |
| Operator | `salescompel_owner` | `migrate`, the metadata worker and the admin commands (`MIGRATION_DATABASE_URL`) |
| Records | `salescompel_records` | `serve` (`DATABASE_URL`) |
| Identity | `salescompel_identity` | `serve` (`AUTH_DATABASE_URL`) |

A DBA creates the groups and logins once. The SQL, and the grants for a
fresh database, are in the
[operator setup guide](compat/plan-27-dynamic-schema.md#operator-setup-and-upgrade).
Never give a runtime login owner rights: `serve` refuses to start if it has
them. Keep each password private.

Add `options=-c%20role%3Dsalescompel_owner` to the operator URL you
use for `migrate`, so that the schemas it creates belong to the owner group.
The worker and the admin commands use the operator URL without it.

## Migrations

Run the migrations with the new version before you start it, every time:

```sh
export MIGRATION_DATABASE_URL='postgres://operator:…@db.example.com/salescompel?options=-c%20role%3Dsalescompel_owner'
salescompel migrate status
salescompel migrate up
```

With the image, pass the variable through:
`docker run --rm -e MIGRATION_DATABASE_URL "$image" migrate up`.

Migrations are forward-only. To undo an upgrade, restore the backup you
took before it (see [Backups, upgrade and rollback](#backups-upgrade-and-rollback)).

## The first administrator

Create the first user with the operator URL. This also creates the tenant:

```sh
SALESCOMPEL_TENANT=acme SALESCOMPEL_USERNAME=admin@acme.example \
SALESCOMPEL_PASSWORD='…' SALESCOMPEL_PROFILE='System Administrator' \
  salescompel user create
```

Passwords need 12 or more characters. Add `SALESCOMPEL_IF_EXISTS=keep` to
leave an existing user of that tenant unchanged and exit successfully, for
example in a setup script that runs on every deploy.

## The server

`serve` needs `DATABASE_URL`, `AUTH_DATABASE_URL`, a TLS certificate and
the public URL your users open:

```sh
salescompel serve --addr :8443 --public-url https://crm.example.com \
  --tls-cert /etc/salescompel/tls/tls.crt --tls-key /etc/salescompel/tls/tls.key \
  --assets /usr/share/salescompel/web
```

With the image, mount the certificate and replace the default command as a
whole:

```sh
docker run -d --name salescompel -p 8443:8443 \
  --mount "type=bind,src=$PWD/tls,dst=/etc/salescompel/tls,readonly" \
  -e DATABASE_URL -e AUTH_DATABASE_URL "$image" \
  serve --addr :8443 --public-url https://crm.example.com \
  --tls-cert /etc/salescompel/tls/tls.crt --tls-key /etc/salescompel/tls/tls.key \
  --assets /usr/share/salescompel/web
```

- **TLS.** The server accepts plain HTTP only on a loopback address. On any
  other address it needs `--tls-cert` and `--tls-key`.
- **Public URL.** `--public-url` is the origin users and OAuth clients use:
  HTTPS, or HTTP on loopback. Sign-in redirects and client instance URLs
  are built from it.
- **Throttles.** Sign-in and token requests are limited per client address
  (`--auth-rate`, default 300 a minute; `--auth-burst`, default 100), and
  API requests per user (`--user-rate`, default 50 a second;
  `--user-burst`, default 100). `0` turns a throttle off.

### Behind a reverse proxy

`salescompel serve` throttles sign-in and token requests by client address.
Behind a reverse proxy or load balancer it sees only the proxy's address,
so all clients share one bucket, and a few junk requests per second can
keep every tenant from signing in. Name the proxy's range with
`--trusted-proxy` (repeatable), for example `--trusted-proxy 10.0.0.5/32`:
the server then takes the client from the proxy's `X-Forwarded-For`. The
range must hold only your proxies, never clients, because whoever is in it
chooses the address it is counted as. Without the flag the server logs one
line when a request carries that header.

The connection from the proxy to the server needs TLS too, unless the proxy
reaches the server over loopback on the same host. See the
[security operator guide](compat/plan-48-security-review.md#operator-guide).

## Workers

### Metadata worker

The server accepts Metadata API deploy and retrieve requests (SOAP
`/services/Soap/m/65.0` and REST `/services/data/v65.0/metadata/deployRequest`)
and queues them, but it never applies a deployment: it has no owner
credentials. Run `salescompel metadata worker` beside `salescompel serve`,
with `MIGRATION_DATABASE_URL` set to the operator URL. Run one worker per
database: a second one exits with "metadata worker is already running".

The worker listens on the `sc_metadata_jobs` channel, polls every second as
a fallback, applies jobs per tenant in arrival order, and marks a job it
finds left in progress as Failed ("The deployment was interrupted").
Without a worker, jobs stay Pending. The Validation Rules Setup page saves
through the same queue and waits for the worker; without one, a save
answers 503 when the request runs out of time, and the change applies once
a worker starts. The worker also recalculates roll-up summary fields after
one is created or changed.

### Bulk API workers

`salescompel serve` runs Bulk API 2.0 workers itself: `--bulk-workers=N`
sets how many (default 2, `0` turns them off). They use their own database
pool of 2N+2 connections, plus up to 2 more once flows in their jobs send
email. To run them in a separate process, start
`salescompel bulk worker [--workers N]` with the same `DATABASE_URL`. For
flows that send email in Bulk jobs, also give it the same
`SALESCOMPEL_SMTP_URL`, `SALESCOMPEL_SMTP_PASSWORD` and
`SALESCOMPEL_SMTP_ENVELOPE_FROM` as `serve`. It prints whether email is on at
its start.
Leases last 2 minutes on the app clock, so keep host clocks in sync. See
the [Bulk API operator guide](compat/plan-32-bulk-api.md#operator-guide).

### Scheduler workers

Scheduled flow paths, schedule-triggered flows, the time-dependent actions of
workflow rules and the scheduled actions of processes run in scheduler workers inside `salescompel serve`:
`--scheduler-workers=N` sets how many (default 1, `0` turns them off). They use
their own database pool. Without a worker, the work waits in the database and
runs once a `serve` process with a worker starts.

### Mail workers

Email that flows queue (Send Email actions and flow error emails) is sent by
mail workers inside `salescompel serve`: `--mail-workers=N` sets how many
(default 1, `0` turns them off). They don't start when email is off
(`SALESCOMPEL_SMTP_URL` unset) and use their own database pool of at least one
connection per worker. A message is sent only after the flow's transaction
commits. The first attempt is immediate. Retries follow after 1, 5, 15 and
40 minutes, so a message gets five attempts. Leases last 2 minutes on the
app clock, so keep host clocks in sync. A message from a Send Email action
that fails for good is logged in the flow's run log with the failure
category. A failed flow error email appears only in the server log.
With email on and `--mail-workers=0`, flows still queue mail, and it waits
until a `serve` process with a mail worker runs. With email off, a Send Email
action fails with "Email sending is not turned on for this SalesCompel
deployment.", and failed flows are logged without an error email. The run log
is in Setup → Failed flow interviews, where an administrator also chooses who
gets the error emails.
Sent rows are kept for 24 hours and failed rows for 30 days.

The run log keeps entries for 30 days, at most 10,000 for each tenant. The
scheduler worker enforces both limits, so with `--scheduler-workers=0` the
log isn't pruned.

The scheduler worker also deletes stale screen flow runs: a running one after a
day, a finished or failed one after a day, and a paused one after 90 days. A
resumed run that has been idle for a day goes back to paused. With
`--scheduler-workers=0` they stay.

Once flows send email, the request, bulk and scheduler pools each open up to
2 more connections to `DATABASE_URL`. Allow for them in the database's
connection limit.

## Backups, upgrade and rollback

Back up the database regularly with your usual PostgreSQL tools, and always
before an upgrade. Every release's changelog has an "Upgrading" section; read
it first.

To upgrade: stop the server and the worker, take and verify a backup, run
`migrate status` and `migrate up` with the new version, then start the new
server and worker. Don't run old and new versions against one database at
the same time.

To roll back, restore the backup and start the previous version. The full
steps are in [Upgrade and rollback](../RELEASING.md#upgrade-and-rollback).

Older catalog layouts from before Plan 27 are adopted without rewriting
business or OAuth data; see the
[operator setup guide](compat/plan-27-dynamic-schema.md#operator-setup-and-upgrade).

## Production checklist

- The runtime logins have no owner rights, and every password is private.
- The server has a real certificate, and `--public-url` is the address
  users open.
- One metadata worker runs beside the server.
- Behind a proxy, `--trusted-proxy` names only the proxy's addresses.
- Backups run on a schedule, and you have restored one to test it.
