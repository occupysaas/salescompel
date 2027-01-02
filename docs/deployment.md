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

Each release is tagged with its version (`0.1.0`). A stable release also moves
its minor line (`0.1`), and the newest one is `latest`; a prerelease has only its
version tag. Pin the version:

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

Use PostgreSQL 17 and a UTF-8 database; other encodings are refused. We
recommend a linguistic default collation, such as ICU `en-US` or glibc
`en_US.UTF-8`. Byte-order collations (`C`, `POSIX`, `C.UTF-8`) work, but some
lists, such as reports and dashboards, then put `Zebra` before `apple`. With
`C` and `POSIX`, some searches by name in Setup and Analytics also treat `É`
and `é` as different letters. Queries and record lists sort the same way on
every collation.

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

`--assets` names the web app's files. In the image they are at the path above.
From an archive, pass the path of its `web/dist` folder, or leave `--assets` out
and start `salescompel` from the unpacked folder.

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
  `--user-burst`, default 100). A rate of `0` turns that throttle off. A burst
  must be at least 1.
- **Token lifetime.** OAuth access tokens last 2 hours; `--access-token-ttl`
  changes it, for example `--access-token-ttl=30m`.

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
their own records pool (`DATABASE_URL`) and identity pool (`AUTH_DATABASE_URL`),
so a flow's callout can open its credential's secrets with the credential keys
`serve` reads. Without a worker, the work waits in the database and
runs once a `serve` process with a worker starts.

### Mail workers

Email is off until the server knows a mail relay. Set these for `serve`:

| Variable | Meaning |
| --- | --- |
| `SALESCOMPEL_SMTP_URL` | The relay. `smtp://user@mail.example.com:587` requires STARTTLS (default port 587); `smtps://user@mail.example.com:465` uses TLS from the start (default port 465). `?tls=none` allows plain text, for tests only |
| `SALESCOMPEL_SMTP_PASSWORD` | The password of that user |
| `SALESCOMPEL_SMTP_ENVELOPE_FROM` | Optional envelope sender, in place of the sending user's address |

A bad value stops `serve` at its start. See the
[email operator guide](compat/plan-52-activity-email.md) for time limits and log
messages.

Email that flows queue (Send Email actions and flow error emails) is sent by
mail workers inside `salescompel serve`. The same workers prepare and send
list email (see [Email access level and bounces](#email-access-level-and-bounces)),
and send single emails with more than 3 MiB of attachments. A worker can spend
up to 6 minutes on one of those with a slow relay, and other queued mail waits
behind it unless there are more workers. One that fails for good appears in the
server log and sets `IsBounced` on its logged email.
`--mail-workers=N` sets how many
(default 1, `0` turns them off). They don't start when email is off
(`SALESCOMPEL_SMTP_URL` unset) and use their own database pool of at least one
connection per worker. A message is sent only after the flow's transaction
commits. The first attempt is immediate. Retries follow after 1, 5, 15 and
40 minutes, so a message gets five attempts. Leases last 2 minutes (12 for a
large single email) on the app clock, so keep host clocks in sync. A message from a Send Email action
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

### Email access level and bounces

**The access level.** Each organization has one email access level:

- `none`: no email leaves the organization.
- `system`: only email the server sends on its own leaves, such as flow error
  emails. Email that users write (the app's Send Email, `emailSimple`), a
  flow's Send Email action and list email are refused.
- `all`: all email leaves.

The level is checked when a message is queued and again right before each
delivery. Queued mail that a lower level refuses fails for good; raising the
level later doesn't send it. Mail already handed to the relay can't be
called back.

New and upgraded organizations start at `all`. A user with Modify All Data
changes the level in Setup → Email access. The operator can set it with the
operator URL:

```sh
SALESCOMPEL_TENANT=acme SALESCOMPEL_EMAIL_ACCESS=none salescompel org set
```

The value must be `none`, `system` or `all`; unset, the level stays as it is.

**Test copies send real mail.** SalesCompel has no sandbox type. If you
restore production data into a test server, its organizations keep their
level, usually `all`, and the test server mails real customers. Lower the
level with `org set` before that server's mail settings let anything out.

**The bounce mailbox.** Without it, nothing is tracked and the server sends
as before. With it, a message to one address that belongs to a logged email,
Contact or Lead leaves with a one-time return address. A bounce report to
that address marks the logged email as bounced, and a permanent failure also
marks the Contact or Lead with the date and the reason. The app then warns
before mail goes to that address. Mail with several recipients and flow mail
aren't tracked.

- `SALESCOMPEL_BOUNCE_ADDRESS` is the base address, for example
  `bounces@example.com`. The part before `@` has at most 25 characters and no
  `+`. Tracked mail leaves as `bounces+<tag>@example.com`, so the mailbox
  must accept such `name+tag` addresses.
- `SALESCOMPEL_BOUNCE_MAILBOX_URL` is the POP3 mailbox that receives them:
  `pop3s://user@host` (TLS, port 995 by default) or `pop3://user@host`
  (port 110 by default), where the server must accept `STLS` before the
  user name is sent. `?tls=none` allows plain text, for tests only.
- `SALESCOMPEL_BOUNCE_MAILBOX_PASSWORD` is the mailbox password.

The address and the URL go together, and both need `SALESCOMPEL_SMTP_URL`.
A missing or bad value stops `serve` at its start; the error names the
variable, never its value. `serve` logs "bounce mailbox: on" when it polls.

Use the mailbox for nothing else. The server polls it once a minute; after
failures in a row it waits 1, 2, 4 and 8 minutes, then 15 minutes, until a
poll works again. One `serve` process polls at a time, and a round is skipped
while another client holds the mailbox; after 15 minutes of that the log says
so, at most once an hour. The server deletes only mail to one
of its tracked return addresses, once it has handled it, also when the
message turned out not to be a failure report. Other mail stays: its number
is logged at most once an hour, and it is never read past its header. Monitor mailbox size and remove unrelated mail regularly. Spam to
the bare bounce address counts toward the limit for all tenants. At more than 100,000 messages the server stops
polling and logs that the mailbox needs emptying. Return addresses are kept
for 30 days; a report that comes later is deleted without a mark.

Before you rely on it, send a test email from the app to a Contact whose
address doesn't exist, and wait until the Contact shows the bounce.

**The relay.** Tracked mail uses the return address as its envelope sender
(`MAIL FROM`). The relay must accept any envelope sender below the bounce
address and pass it on unchanged. A relay that accepts only one sender
refuses all tracked mail. A relay that rewrites the envelope sender sends
it, but the bounces never arrive, and the server can't tell. For DMARC
(RFC 9989), keep the bounce address in the senders' own organizational
domain so that SPF aligns with the From address, or have the relay sign the
mail with a DKIM key of that domain.

`SALESCOMPEL_SMTP_ENVELOPE_FROM` keeps its meaning for mail that isn't
tracked: such mail uses it as the envelope sender when it is set, and the
From address otherwise.

**List email.** A user sends one template to up to 200 Contacts or Leads
chosen in a list view. The mail workers prepare one person at a time and
send each person a message of their own. List mail waits behind all other
due mail. With `--mail-workers=0` lists wait until a `serve` process with a
mail worker runs.

- A person is never sent to twice. A failure the relay reports, or one before
  the whole message was sent, is retried after 1, 5, 15 and 40 minutes.
  When it can't be known whether the relay took the message, for example
  because the connection broke after the end of the message or the process
  stopped during the send, the person ends as `unknown` and isn't sent to
  again. The app explains this state on the list's page.
- A preparation that fails, for example during a short database outage, is
  tried again after 1, 5, 15 and 40 minutes. The fifth failure ends the
  person as failed.
- List email counts against its own daily limit, `MassEmail` in `/limits`:
  5,000 addresses per UTC day by default, apart from `SingleEmail`. Set it
  with `SALESCOMPEL_DAILY_MASS_EMAILS=<n> salescompel org set`; `default`
  restores 5,000. A list that doesn't fit is refused as a whole.
- A list and its people are deleted 90 days after it was created, once no
  person waits for delivery. After that, a repeat of its `requestId` creates
  a new list.

| Variable | Used by | Meaning |
| --- | --- | --- |
| `SALESCOMPEL_EMAIL_ACCESS` | `org set` | The organization's level: `none`, `system` or `all` |
| `SALESCOMPEL_DAILY_MASS_EMAILS` | `org set` | Daily list email limit in addresses (default 5,000; `default` restores it) |
| `SALESCOMPEL_BOUNCE_ADDRESS` | `serve` | Base return address for tracked mail |
| `SALESCOMPEL_BOUNCE_MAILBOX_URL` | `serve` | POP3 mailbox that receives the bounces |
| `SALESCOMPEL_BOUNCE_MAILBOX_PASSWORD` | `serve` | Password of that mailbox |

With a bounce mailbox, `serve` opens 2 more connections to `DATABASE_URL`
for the poll.

### Outbound message workers

Workflow rules and after-save flows queue outbound messages, and workers inside
`salescompel serve` send them to the messages' endpoints:
`--outbound-workers=N` sets how many (default 2, `0` turns them off). They use
their own records database pool of at least one connection per worker. A
message goes out only after its save commits. An attempt takes at most a
minute. Until the endpoint acknowledges the message, the attempts repeat after
1, 2, 4, 8, 16, 32 and 64 minutes and then every 2 hours, for 24 hours. A failed
delivery stays in Setup → Outbound messages for 7 days. Leases last 3 minutes on
the app clock, so keep host clocks in sync, or a message can go out twice.

With `--outbound-workers=0` messages still queue and wait for a `serve` process
with a worker; until one runs, none expires or is removed either. The messages
of time triggers and scheduled or asynchronous paths are queued by a scheduler
worker when they are due.

- **Addresses.** An endpoint has to be a public address with `https`. For an
  internal one, or one with plain `http`, set `SALESCOMPEL_CALLOUT_ALLOW`
  ([Callout addresses](#callout-addresses)). A refused address shows as the
  error of the delivery.
- **After an upgrade or an import.** Messages that were stored before the
  upgrade to this version are off. So are those that `import load`, or a deploy
  that was still queued at the upgrade, creates or gives another endpoint, other
  fields or another user. A message that was on and comes again unchanged stays
  on. Rules and flows queue nothing for a message that is off, so a copy of an
  org doesn't call the systems of the original. Check the endpoint and the user
  of each message in Setup → Outbound messages, then turn it on. A message that a
  later deploy creates is on at once.
- **Shared limits.** A `serve` process has at most 64 callouts in flight, and 20
  for one organization. Outbound messages and the callouts of flows share both.
  Over the organization's limit, a message tries again a few seconds later, but
  a flow's callout fails at once. Over the limit of the process, both wait for a
  place within the time of their call, and a flow's callout fails when it gets
  none. A worker can hold a place for a minute when an endpoint is slow, so keep
  `--outbound-workers` well below 20.

## Credential keys and callouts

Named and External Credentials keep their secrets (a legacy password, a
principal's user name and password, an OAuth client secret) in the database,
encrypted with AES-256-GCM under a key that you provide. The key never goes
into the database. See the
[record](compat/plan-104-named-credentials-callouts.md) for the details.

### Keys

Set the key list in one of two variables, never both:

- `SALESCOMPEL_CREDENTIAL_KEYS` holds the list itself.
- `SALESCOMPEL_CREDENTIAL_KEYS_FILE` names a file that holds the list.
  Spaces and line breaks around the list are ignored.

The list is comma-separated `<id>:<key>` entries, for example
`2:<base64 of 32 random bytes>,1:<base64 of 32 random bytes>`:

- An id is 1 to 32 letters, digits, `_` or `-`, and each id is used once.
- A key is exactly 32 random bytes in standard base64, on one line.
- The first key encrypts new secrets. Every key in the list decrypts.

Make a key file that only its owner can read:

```sh
umask 077
printf '1:%s\n' "$(openssl rand -base64 32)" > /etc/salescompel/credential-keys
```

Give the same list to every process that reads it: `serve`,
`metadata worker`, `import load` and `admin rotate-credential-keys`.
`export` and the import dry run don't read it. A malformed list, a variable
that is set but blank, or both variables set stops the command at start. The
error names the variable and the entry's number, never the key.

Without a key list, `serve`, the metadata worker and `import load` still
start, but no secret can be used:

- Setup refuses to save a secret, and its message names the variable.
- A deploy that carries a legacy `<password>` fails that component.
- A callout through a credential that needs a secret fails.
- Rows stored before this version are still converted into the credential
  tables, but a legacy password stays where it was, and the credential
  can't be used, until a worker or `import load` runs again with a key.
  Until then Setup refuses to change or delete it.

`admin rotate-credential-keys` refuses to run without a key.

### Rotating the key

1. Make a new key and put it first in the list. Keep the old keys after it,
   for example `2:<new key>,1:<old key>`.
2. Restart every process that reads the list, so that new secrets are
   encrypted with the new key.
3. Run `salescompel admin rotate-credential-keys` with
   `MIGRATION_DATABASE_URL` set to the operator URL and the same list. It
   encrypts every secret of every tenant again with the first key, in
   batches of 100, while the server keeps running. It prints the number of
   secrets per key id, and it fails while any secret is still under another
   key, for example one that no key in the list can open.
4. When it succeeds, remove the old key from the list and restart the
   processes again.

### Backups and keys

- A database backup without the keys can't decrypt the secrets. Keep the
  keys apart from the database backups, and back the keys up on their own.
- To restore a backup, you need the keys that encrypted its secrets. Keep a
  retired key as long as you keep backups taken before the rotation.
- Losing every key that encrypted a secret loses that secret: enter it again
  in Setup.
- Before this version, a legacy Named Credential's password was stored in
  plain text with the deployed metadata. The metadata worker and
  `import load` encrypt it and remove the plain text once per tenant.
  Backups taken before the upgrade still hold it: protect them as you
  would the passwords themselves, or delete them when you no longer need
  them.

### Callout addresses

A callout through a credential, or to the endpoint of an outbound message,
reaches only public addresses: after an
IPv4-mapped address is unmapped, it must be global unicast and outside every
IANA special-purpose block. Azure's virtual host address 168.63.129.16 is
refused as well. The address is checked on every connection the callout
opens, after the name is resolved. A callout uses `https` with TLS 1.2 or
later and checked certificates, and the ports 80, 443 or 1024 to 65535. It
ignores `HTTP_PROXY` and `HTTPS_PROXY` and doesn't follow redirects.

`SALESCOMPEL_CALLOUT_ALLOW`, read by `serve`, opens more targets. It is a
comma-separated list of host names, IP addresses and CIDR ranges, for
example `crm-api.internal.example,10.20.0.0/16`. A host name matches only
itself, in any case and with or without a trailing dot, never its
subdomains. An allowlisted host name may resolve to a public address or to a
private one (10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 100.64.0.0/10,
fc00::/7) and may use plain `http`; any other special-purpose address, such
as loopback, link-local (cloud metadata) or 168.63.129.16, is still refused
for it. Only an IP address or CIDR range entry opens such an address, and
plain `http` to it; the same goes for the metadata services that lie in the
private ranges: 100.100.100.200 (Alibaba Cloud), fd00:ec2::/32 (AWS) and
fd20:ce::254 (Google Cloud). A range entry that holds them, such as
`100.64.0.0/10` or `fc00::/7`, opens them too, so leave them out of your
ranges. The port rule applies to every entry. Other metadata services may
lie in the private ranges as well and stay open to a host name, and the
ranges also hold the server's own private addresses, so list a name only if
you control its DNS. A bad entry stops `serve`, and the error names the
entry's position, not its text. Open only the hosts your credentials and
outbound messages must reach.

Flows send callouts through External Service actions and the flow HTTP
Callout action (Plan 105, [record](compat/plan-105-external-services.md)).
`serve` checks the variable at start.

## Administration and maintenance

**Every day,** run `salescompel recyclebin purge` with the operator URL, for
example from cron. It removes records that were deleted more than 15 days ago.
They are already hidden from users, so a missed run costs only disk space.

These commands also use the operator URL (`MIGRATION_DATABASE_URL`):

| Command | What it does |
| --- | --- |
| `user create`, `user set-password`, `user deactivate` | Manage users. They read `SALESCOMPEL_USERNAME` and, except `deactivate`, `SALESCOMPEL_PASSWORD` |
| `auth-provider` | Lets people sign in with zeroauthy or another OpenID Connect provider ([guide](sign-in-providers.md)) |
| `user set-federation-id` | Links a user to their account at an identity provider. Reads `SALESCOMPEL_USERNAME` and `SALESCOMPEL_FEDERATION_ID`; an empty ID removes the link |
| `oauth-app create`, `rotate-secret`, `disable` | Manage OAuth clients ([guide](compat/plan-26-oauth-login.md)) |
| `org set` | Sets an organization's defaults and daily allowances, below |
| `currency enable` | Turns on multiple currencies ([record](compat/plan-54-multi-currency.md)) |
| `person-accounts enable` | Turns on person accounts ([record](compat/plan-78-person-accounts.md)) |
| `sharing` | Sets org-wide defaults and sharing rules ([record](compat/plan-34-sharing.md)) |
| `cutover rehearse`, `cutover cleanup` | Rehearse a move from Salesforce in a staging tenant, and delete that tenant ([guide](migration/cutover.md)) |
| `layout` | Lists, sets and assigns page layouts ([record](compat/plan-36-application-shell.md)) |
| `admin rotate-credential-keys` | Encrypts every credential secret again with the first key of the list ([Rotating the key](#rotating-the-key)) |

`org set` reads `SALESCOMPEL_TENANT` and changes only the values you set:

| Variable | Meaning |
| --- | --- |
| `SALESCOMPEL_TIME_ZONE`, `SALESCOMPEL_LOCALE`, `SALESCOMPEL_LANGUAGE` | The organization's defaults |
| `SALESCOMPEL_DAILY_API_REQUESTS` | API requests a day (default 15,000). Once they are used up, API clients are refused until the next UTC day |
| `SALESCOMPEL_DAILY_BULK_BATCHES`, `SALESCOMPEL_DAILY_BULK_QUERY_JOBS` | Bulk API 2.0 allowances; `default` restores them |
| `SALESCOMPEL_DAILY_SINGLE_EMAILS` | Addresses a day for single email (default 5,000; `default` restores it) |
| `SALESCOMPEL_DAILY_MASS_EMAILS`, `SALESCOMPEL_EMAIL_ACCESS` | See [Email access level and bounces](#email-access-level-and-bounces) |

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
- `salescompel recyclebin purge` runs every day.
- Behind a proxy, `--trusted-proxy` names only the proxy's addresses.
- Backups run on a schedule, and you have restored one to test it.
- `SALESCOMPEL_CREDENTIAL_KEYS` or `SALESCOMPEL_CREDENTIAL_KEYS_FILE` is set
  for `serve`, the metadata worker and `import load`, and the keys are kept
  outside the database backups.
