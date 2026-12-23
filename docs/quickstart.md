# Quickstart

Try SalesCompel on your own machine in about ten minutes. You'll start it
with Docker Compose, sign in as its administrator, create a record and
connect the Salesforce CLI.

This setup is for trying SalesCompel, not for running it for your team: it
answers only on your own machine, over plain HTTP. To run it for real, see
[Deployment](deployment.md).

## Before you start

- Docker Engine or Docker Desktop, with Compose v2 (`docker compose version`).
- A free port. The quickstart uses 8080; you can change it.
- About 2 GB of free disk space.

## 1. Get the files

Clone the repository, or download `compose.yaml`, `.env.example` and
`deploy/compose/init-db.sh` from the release you want into the same folder
layout:

```sh
git clone https://github.com/occupysaas/salescompel.git
cd salescompel
```

## 2. Configure

```sh
cp .env.example .env
```

Open `.env` and fill in every empty value:

- The four database passwords: 12 or more letters, digits, `-` or `_`.
- `SALESCOMPEL_ADMIN_PASSWORD`: 12 or more characters.
- `SALESCOMPEL_ADMIN_USERNAME`: the username you'll sign in with. It looks
  like an email address.

Compose won't start while a value is empty, and says which one.

## 3. Start

```sh
docker compose up -d
```

The first start downloads the images, creates the database, applies the
migrations and creates your administrator. Check that everything is up:

```sh
docker compose ps -a
```

`migrate` and `setup` show as exited with code 0. `db`, `server`, `port` and
`metadata` show as running.

## 4. Sign in

Open <http://localhost:8080> and sign in with the username and password
from `.env`. Open **Accounts**, select **New record**, give the account a name and
select **Save**.

## 5. Connect a client

SalesCompel answers the Salesforce APIs, so the Salesforce CLI works with
it. Sign in through your browser:

```sh
sf org login web --instance-url http://localhost:8080 --alias quickstart
sf data query --target-org quickstart --api-version 65.0 --query "SELECT Id, Name FROM Account"
```

No connected app is needed: SalesCompel accepts the CLI's own client ID.
SalesCompel serves API version 65.0 only, so pass `--api-version 65.0` to
each command, or set it once with `sf config set org-api-version=65.0`.
Other clients, such as JSforce or simple-salesforce, connect the same way
with `http://localhost:8080` as the instance URL and version 65.0.

## 6. Stop and reset

```sh
docker compose stop    # stop; your data stays
docker compose up -d   # start again
```

Starting again is safe: the administrator already exists, so `setup` keeps
it as it is, even if you changed the password in `.env`.

**This deletes everything**, including your records and the
database accounts. Your `.env` file stays, and the next start uses its
passwords for a new database:

```sh
docker compose down -v
```

## Before 0.1.0 or on main

Until the first release is published, or to run the code in your checkout,
build the image yourself. This takes several minutes the first time:

```sh
docker compose -f compose.yaml -f compose.build.yaml up -d --build
```

The image is tagged `salescompel:local`. Use the same `-f` options with
every other `docker compose` command, for example `ps`, `stop` and `down`.

## Troubleshooting

**`denied`, `unauthorized`, `pull access denied` or `manifest unknown`
for `ghcr.io/occupysaas/salescompel`.** That release isn't published yet,
its package isn't public yet, or `SALESCOMPEL_VERSION` in `.env` names a
version that doesn't exist. Check the
[releases](https://github.com/occupysaas/salescompel/releases), or build
from source as above.

**`port is already allocated`.** Another program uses port 8080. Set
`SALESCOMPEL_PORT` in `.env` to a free port, such as 8090, run
`docker compose up -d` again, and use that port in every address above.

**`setup` exited with code 1.** Read its message with
`docker compose logs setup`. `password must be at least 12 characters`
means `SALESCOMPEL_ADMIN_PASSWORD` is too short.

**`migrate` exited with code 1, or the database won't start.** Read
`docker compose logs migrate db`. If you changed a database password in
`.env` after the first start, it no longer matches the database: either put
the old one back or reset with `docker compose down -v`.

**The sign-in page doesn't load.** Run `docker compose logs server port`.
The server waits for `setup` to finish, so give the first start a minute.

## Next

- [Deployment](deployment.md): run SalesCompel for your team.
- [Compatibility](compatibility.md): what doesn't work yet, then what does.
- [Migrating from Salesforce](migrating-from-salesforce.md): move an org.
- [Stability](stability.md): what may change between releases.
