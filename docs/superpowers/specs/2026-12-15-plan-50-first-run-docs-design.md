# Plan 50 — First-run documentation: design

Issue: [#40](https://github.com/occupysaas/salescompel/issues/40) ·
Brief: [plan-50-first-run-docs.md](../../paths/plan-50-first-run-docs.md) ·
Roadmap: [§3, Plan 50](2026-11-04-salescompel-first-release-roadmap-design.md#3-plans)

## Intent

Plan 50 is the last plan before the first release, `0.1.0`. A team that has
never seen SalesCompel should be able to try it on their own machine, run it
for real, see what it can't do yet before they commit, and move an org over.
The roadmap's exit criteria make this testable: "A clean-machine quickstart
passes, run by someone other than the docs' author", and "The compatibility
page and every stored-not-enforced item are accurate on the release commit."

Readers are the first release's audience: new teams and simple orgs trying an
early preview. They know Salesforce and Docker; they don't know this repo.

## Goals

1. **Quickstart.** One `docker compose up` on a clean machine brings up
   PostgreSQL, the migrations, the server and the metadata worker, then the
   reader signs in to the web app as an admin and makes a record.
2. **Deployment guide.** Running SalesCompel for real: the released GHCR image
   or the binary archives, database roles, TLS and the public URL, the
   workers, reverse proxies, backups, upgrades and rollback.
3. **Compatibility page.** What doesn't work comes first, then what does.
4. **"Migrating from Salesforce."** One path from an org to a reconciled
   tenant, over the existing migration tools.
5. **Stability promise** for `0.x`.

## Non-goals

- Versioned documentation for later releases (brief, out of scope).
- A documentation website. Pages stay Markdown in the repo.
- A rolling `main` image. Images stay release-only (maintainer, 2026-12-15:
  "leave it for later").
- Production orchestration (Kubernetes, Helm, systemd units).

## Anti-goals

- The Compose file must not pass for a production setup. It listens on
  loopback over plain HTTP and says so at the top of the file and in the
  quickstart.
- The compatibility page must not oversell. A feature that's stored but not
  enforced is listed as a gap, never as supported.
- No page repeats another. The guides link to `docs/migration/`,
  `RELEASING.md` and the per-plan records instead of copying them.

## Constraints

- **Image.** `release.yml` already pushes `ghcr.io/occupysaas/salescompel`
  (linux/amd64 and arm64, with SBOM and provenance) tagged with the version,
  the minor line and, from `release`, `latest`. Nothing is published before
  `0.1.0`, and the package is private until the one-time step in
  `RELEASING.md` makes it public. Release notes already append
  `.github/release-docker.md`.
- **Database.** PostgreSQL 17 with a linguistic default collation, three
  NOLOGIN groups (`salescompel_owner`, `salescompel_records`,
  `salescompel_identity`), an operator login in the owner group and two
  runtime logins (docs/compat/plan-27-dynamic-schema.md, "Operator setup and
  upgrade"). Runtime logins must not have owner rights; `serve` refuses to
  start if they do.
- **Processes.** `migrate up` uses `MIGRATION_DATABASE_URL` (owner).
  `serve` uses `DATABASE_URL` and `AUTH_DATABASE_URL` and runs the Bulk
  workers itself. `metadata worker` is a separate process with the owner URL;
  without it, Metadata API deploys and Setup saves (validation rules) don't
  apply.
- **Public URL.** It must be HTTPS, or HTTP on loopback
  (`platform.ResolvePublicURL`). In a container `serve` listens on `:8080`, so
  the Compose file passes `--public-url http://localhost:8080`.
- **Docs-only changes** select no CI groups (D49-08); the Compose file and
  its CI check are not docs-only.
- Repo rules: every commit signed off, no file over 500 lines.

## Approaches

**Quickstart path.** Considered: a Compose file in the repo, or the binary
plus the reader's own PostgreSQL (about a dozen manual steps). The maintainer
picked **Compose** (2026-12-15): it gives the clean-machine test the best
chance, at the cost of a file to keep working.

**Image source.** Considered: pull the released image by default with an
opt-in source build, or always build from source. The maintainer picked
**released image by default, source build as the option** (2026-12-15):
readers don't wait for a Go and web build, and the source build covers `main`
and the clean-machine test before `0.1.0` exists.

## The design

### Compose quickstart

- **Files.** `compose.yaml` at the repository root, `.env.example`, and
  `deploy/compose/init-db.sh`, the database's init script.
- **Services.**
  - `db`: postgres:17, data in a named volume, healthcheck. The init script
    creates the three groups and three logins (`salescompel_operator`,
    `salescompel_records_login`, `salescompel_identity_login`) with the
    passwords from `.env`, plus the grants the operator setup lists.
  - `migrate`: one-shot `migrate up` with the operator URL. It starts after
    `db` is healthy.
  - `setup`: one-shot. It creates the first tenant and admin user from
    `.env` with the existing CLI. A second run must succeed and change
    nothing, so `docker compose up` stays safe to repeat. The builder
    verifies the right commands in Task 1 (`org`, `user create`).
  - `server`: `serve --addr :8080 --public-url http://localhost:8080
    --assets /usr/share/salescompel/web`. The port is published on
    `127.0.0.1:8080` only.
  - `metadata`: `metadata worker` with the operator URL.
  - `server` and `metadata` start after `migrate` and `setup` complete
    successfully.
- **Secrets.** `.env.example` lists every variable. Compose refuses to start
  while a required one is empty (`${VAR:?}`), so nothing runs with a default
  password. The quickstart tells the reader to fill them in.
- **Image.**
  - By default: `ghcr.io/occupysaas/salescompel:${SALESCOMPEL_VERSION}`,
    with `.env.example` pinning the current release.
  - Build from source: `compose.build.yaml`, an override that builds the
    repo's `Dockerfile` and tags the result `salescompel:local`, so a local
    build is never mistaken for a release. Command:
    `docker compose -f compose.yaml -f compose.build.yaml up --build`.
    The quickstart's "Before 0.1.0 / on main" note uses it.
- **CI check.** A workflow job builds with the override, runs `up`, waits
  for the server, signs in with the admin from a test `.env`, reads
  `/services/data`, and runs `up` a second time to show it's repeatable.
  It runs when `compose*.yaml`, `deploy/compose/**`, `Dockerfile`,
  `cmd/salescompel/**` or `internal/migration/**` change, and in the release
  workflow's full suite. Generous waits only, with no timing assertions.

### Pages

| Page | Content |
| --- | --- |
| `README.md` | Opens for users: what SalesCompel is, the `0.x` preview status, links to the quickstart, deployment, compatibility, migrating and stability pages. The operator sections (Catalog upgrades, Metadata API worker, reverse proxy, Bulk API worker) move into the deployment guide; contributor material stays below. |
| `docs/quickstart.md` | Prerequisites (Docker with Compose v2), `.env`, `docker compose up`, sign in, make a record, connect a client (`sf org login` against `http://localhost:8080`), stop and reset. Plus "Before 0.1.0 / on main" for the source build. |
| `docs/deployment.md` | The image from GHCR (the `.github/release-docker.md` steps, which stay the release-notes source and link here) and the binary archives with `SHA256SUMS` and attestation checks; database setup; TLS and `--public-url`; the metadata worker and Bulk workers; `--trusted-proxy`; throttles; backups, upgrade and rollback (links to `RELEASING.md#upgrade-and-rollback`). |
| `docs/compatibility.md` | Gaps first, then what works, grouped by area (client APIs, data model, security, sales app, reports, metadata, migration, automation). It names what's not in the first release at all (Apex, Flow, custom UI), then the gaps a simple org is likely to hit, and every stored-not-enforced item. Each line links to its per-plan record and gap ID for detail. It doesn't copy every gap from every record. From now on, every plan's docs step updates this page; CONTRIBUTING.md says so. |
| `docs/migrating-from-salesforce.md` | Choose a way in (connected extraction or your own export), dry run and read its report, fix blockers, load, reconcile, cut over. Each step links to its `docs/migration/` page. Ends with what doesn't come across. |
| `docs/stability.md` | The promise, below. `CHANGELOG.md` and `RELEASING.md` link to it. |

### Stability promise

Under `0.x`, these change only in a new minor version (`0.y.0`), with a
changelog entry and an upgrade path:

- the Salesforce-compatible APIs: REST, SOAP, Bulk API 2.0, Composite,
  Metadata API, OAuth endpoints;
- the CLI's commands, flags and exit codes;
- environment variables and configuration;
- the database upgrade path: forward-only migrations from the previous
  release, with backup and restore as the rollback.

Not covered: the web UI, Go packages under `internal/`, and the
`candidate/*` endpoints (the web app's own API, which changes with the UI).
Patch releases (`0.y.z`) carry only fixes. Every release's changelog has an
"Upgrading" section, even when it says "nothing to do".

### Clean-machine test

`docs/quickstart.md` is the test script. The plan ends with a checklist issue
for a tester who isn't the docs' author: their OS and Docker version, each
step's result, and anything they had to guess. A step they had to guess fails
the test and gets fixed in the docs. The test runs against the source build
before `0.1.0`, and again against the published image after the GHCR package
is public.

## Left to the builder

- The exact CLI commands for the first tenant and admin, and how `setup`
  stays repeatable.
- Whether connecting `sf` or JSforce to the quickstart needs an OAuth app
  first. If it does, `setup` creates one and the quickstart says so (Task 1
  checks).
- The CI job's trigger wiring in `platform.yml` or a new workflow, and how it
  fits D49-08's selector table.
- The grouping and wording of the compatibility page, within the rules above.
- Whether `.github/release-docker.md` is shortened to point at
  `docs/deployment.md`, as long as the release notes still carry working
  image commands.
