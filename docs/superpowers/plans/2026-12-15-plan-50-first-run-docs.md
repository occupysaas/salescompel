# Plan 50 — First-run documentation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A new team can try SalesCompel with one `docker compose up`, run it
for real from the published image or archives, see its gaps first, migrate an
org, and rely on a written `0.x` stability promise.

**Architecture:** A Compose file at the repository root runs PostgreSQL, the
migrations, a repeatable first-admin step, the server and the metadata worker
from the GHCR image, with an override that builds from source instead. A CI
workflow starts that stack and signs in. Six Markdown pages (README opening,
quickstart, deployment, compatibility, migrating, stability) carry the rest.

**Tech Stack:** Docker Compose v2, postgres:17, the existing distroless image
and `salescompel` CLI, GitHub Actions, Markdown.

**Spec:** [docs/superpowers/specs/2026-12-15-plan-50-first-run-docs-design.md](../specs/2026-12-15-plan-50-first-run-docs-design.md)

## Global Constraints

- The image is `ghcr.io/occupysaas/salescompel`; the default tag comes from `SALESCOMPEL_VERSION`, which `.env.example` sets to `0.1.0`.
- A source build is tagged `salescompel:local`, never with the GHCR name.
- The Compose server publishes only on `127.0.0.1`, over plain HTTP, with `--public-url http://localhost:${SALESCOMPEL_PORT}`; `SALESCOMPEL_PORT` defaults to `8080`.
- Compose refuses to start while a required secret is empty (`${VAR:?message}`); there are no default passwords.
- Database names: groups `salescompel_owner`, `salescompel_records`, `salescompel_identity`; logins `salescompel_operator`, `salescompel_records_login`, `salescompel_identity_login`; grants exactly as docs/compat/plan-27-dynamic-schema.md "Operator setup and upgrade" lists. Runtime logins get no owner membership.
- Passwords are at least 12 characters (`validPassword`).
- Stability promise text is the spec's "Stability promise" section; the `candidate/*` endpoints, the web UI and `internal/` are not covered.
- Pages link to `docs/migration/`, `RELEASING.md` and the per-plan records; they don't copy them.
- Every commit is signed off (`git commit -s`) and ends with the `Co-Authored-By` trailer. No file over 500 lines (`sh scripts/check-file-size.sh`).
- No timing assertions; waits use generous deadlines (minutes) that only a hang reaches.
- Never run `scripts/check-candidate-acceptance.sh` or the Playwright suites locally. Running the Compose stack locally is allowed and required.

## Review Focus

1. **Running `docker compose up` a second time** must succeed and change nothing. Covered by Task 2's `TestUserCreateKeepExisting` and the second `up` in Task 4's script.
2. **Port 8080 already taken.** Setting `SALESCOMPEL_PORT` must move both the published port and the public URL, so sign-in redirects still work. Task 4's script runs with `SALESCOMPEL_PORT=18080`.
3. **A short admin password** must fail with a message that names the 12-character rule, not just "invalid user configuration". Task 2's `TestUserCreateShortPassword` covers it.
4. **No published image yet, or a private package.** `docker compose up` fails to pull. The quickstart's first troubleshooting entry names the error and the source-build command (Task 5).
5. **Reset.** `docker compose down -v` deletes all data. The quickstart says so before the command (Task 5).

---

### Task 1: Observation, record and OpenSpec change

**Files:**
- Create: `docs/compat/plan-50-first-run-docs.md`
- Create: `openspec/changes/plan-50-first-run-docs/proposal.md`, `tasks.md`, `specs/first-run-docs/spec.md`

- [ ] **Step 1: Walk through a first run by hand.** In a scratch directory, start `postgres:17`, create the roles as Global Constraints names them, then run `migrate up`, `user create` (with `SALESCOMPEL_TENANT`, `SALESCOMPEL_USERNAME`, `SALESCOMPEL_PASSWORD`, `SALESCOMPEL_PROFILE="System Administrator"`), `serve --addr 127.0.0.1:8080` and `metadata worker`, all from a local `go build ./cmd/salescompel`. Sign in to the web app and create an Account. Then:
  - Run `sf org login web --instance-url http://localhost:8080` with the pinned CLI in `compat/clients/node`. The client ID `PlatformCLI` is always available (plan-26 record), so no OAuth app should be needed; confirm.
  - Run `user create` again and confirm it fails ("username may already exist").
  - Note every step that needed knowledge the docs don't give.
- [ ] **Step 2: Write the record**, `docs/compat/plan-50-first-run-docs.md`, in the per-plan record shape (see `docs/compat/plan-63-rollup-summary-fields.md`). It holds:
  - the observations from Step 1, as D50-xx decisions;
  - the spec's calls: Compose, image source, stability coverage, compatibility page shape;
  - a gaps section (G50-xx) that starts with "the clean-machine test by a second person is pending".
- [ ] **Step 3: Write the OpenSpec change.** Follow the plan-63 change's shape. Use the capability `first-run-docs`. The spec states the requirements as SHALLs:
  - one-command start;
  - a repeatable `up`;
  - loopback only;
  - no default secrets;
  - the source-build override;
  - every page in the spec's table;
  - the stability promise.
- [ ] **Step 4: Commit.**

```bash
git add docs/compat/plan-50-first-run-docs.md openspec/changes/plan-50-first-run-docs
git commit -s -m "docs(plan-50): observation record and OpenSpec change"
```

### Task 2: Repeatable `user create`

**Files:**
- Modify: `cmd/salescompel/admin.go` (the `user create` case)
- Modify: `internal/platform/oauth_store.go`
- Test: `cmd/salescompel/admin_user_test.go` (create), using the package's existing operator-store test setup (copy the pattern from `cmd/salescompel/schema_rollup_test.go`)

**Interfaces:**
- Produces: env `SALESCOMPEL_IF_EXISTS=keep` on `salescompel user create`. When a user with that username, compared case-insensitively, already exists in `SALESCOMPEL_TENANT`, the command prints that user's id, exits 0 and changes nothing: password and profile stay as they are. Any other value except empty is an error: `SALESCOMPEL_IF_EXISTS must be keep or empty`. If the username exists in another tenant, the command still fails.
- Produces: `func (s *Store) UserIDInTenant(ctx context.Context, tenant, username string) (string, error)`. It returns `"", nil` when no such user exists.
- Produces: `CreateUserWithProfile` returns `errors.New("password must be at least 12 characters")` for a password that `validPassword` refuses only for its length. Other invalid input keeps today's message.

- [ ] **Step 1: Write the failing tests.**
  - `TestUserCreateKeepExisting`: create `admin@quick.test` in tenant `quick`. A second create with `SALESCOMPEL_IF_EXISTS=keep` and a different password exits 0 and prints the same id, and `VerifyLogin` with the first password still succeeds.
  - `TestUserCreateKeepOtherTenant`: the same username in another tenant with `keep` fails.
  - `TestUserCreateIfExistsInvalid`: `SALESCOMPEL_IF_EXISTS=yes` fails with the exact message above.
  - `TestUserCreateShortPassword`: an 11-character password fails with `password must be at least 12 characters`.
- [ ] **Step 2: Run the tests and confirm they fail.** Run `go test -p 1 ./cmd/salescompel -run 'UserCreate'` with the local `TEST_DATABASE_URL`. Expected: FAIL.
- [ ] **Step 3: Implement** `UserIDInTenant` by reading `users` by `username_canonical` and `tenant_id` through the identity pool, the same way `VerifyLogin` reads, then the `keep` branch in `admin.go` and the length message.
- [ ] **Step 4: Run the tests and confirm they pass.** Also run `go test -p 1 ./internal/platform -run 'User|Login|OAuth'`. Expected: ok.
- [ ] **Step 5: Run `gofmt -l`, `go vet ./cmd/... ./internal/platform`, and commit:** `feat(cli): user create can keep an existing user`.

### Task 3: Compose stack

**Files:**
- Create: `compose.yaml`, `compose.build.yaml`, `.env.example`, `deploy/compose/init-db.sh`
- Modify: `.gitignore` to add `.env`
- Modify: `.dockerignore` if it exists, to add `.env`

**Interfaces:**
- Consumes: Task 2's `SALESCOMPEL_IF_EXISTS=keep`.
- Produces these `.env` variables:
  - `SALESCOMPEL_VERSION=0.1.0`
  - `SALESCOMPEL_PORT=8080`
  - `POSTGRES_PASSWORD`
  - `SALESCOMPEL_OPERATOR_PASSWORD`
  - `SALESCOMPEL_RECORDS_PASSWORD`
  - `SALESCOMPEL_IDENTITY_PASSWORD`
  - `SALESCOMPEL_ADMIN_USERNAME`
  - `SALESCOMPEL_ADMIN_PASSWORD`
  - `SALESCOMPEL_TENANT=default`

  Every one without a default is required (`:?`).
- Produces these service names, which Tasks 4 and 5 use: `db`, `migrate`, `setup`, `server`, `metadata`.

- [ ] **Step 1: Write `deploy/compose/init-db.sh`.** Postgres's entrypoint runs it on first start. It creates the groups and logins from Global Constraints, using the passwords passed through the environment, and makes the grants the plan-27 operator setup lists for a fresh dedicated database. It runs under `set -eu` and starts by checking that the database's collation is not `C`, `POSIX` or `C.UTF-8`. It quotes passwords with `psql`'s `:'var'` variables, never by splicing them into the SQL.
- [ ] **Step 2: Write `compose.yaml`** as the spec's "Compose quickstart" section describes.
  - **Image:** `image: ghcr.io/occupysaas/salescompel:${SALESCOMPEL_VERSION:?…}` on every salescompel service.
  - **Healthcheck:** `db` uses `pg_isready`.
  - **Start order:** `migrate` depends on `db` being healthy. `setup` depends on `migrate` completing successfully. `server` and `metadata` depend on `setup` completing successfully.
  - **`setup`:** runs `user create` with `SALESCOMPEL_PROFILE: System Administrator` and `SALESCOMPEL_IF_EXISTS: keep`.
  - **`server`:**
    - publishes `127.0.0.1:${SALESCOMPEL_PORT:-8080}:8080`;
    - its command replaces the image CMD: `serve --addr :8080 --public-url http://localhost:${SALESCOMPEL_PORT:-8080} --assets /usr/share/salescompel/web`;
    - `restart: unless-stopped`.
  - **`metadata`:** `restart: unless-stopped`.
  - **Header:** a comment at the top says the file is for trying SalesCompel locally and is not a production setup, linking `docs/deployment.md`.
- [ ] **Step 3: Write `compose.build.yaml`.** It overrides the image on every salescompel service with `build: {context: ., dockerfile: Dockerfile}` and `image: salescompel:local`.
- [ ] **Step 4: Write `.env.example`.** Each variable gets a one-line comment, and the passwords are left empty. Add `.env` to `.gitignore`.
- [ ] **Step 5: Verify by hand.** Run `cp .env.example .env`, fill in passwords of 12 or more characters, then run `docker compose -f compose.yaml -f compose.build.yaml up -d --build`. Sign in at `http://localhost:8080` as the admin. Run `up -d` again: `setup` exits 0. Run `docker compose down -v`. Also run `docker compose config` with an empty `.env` and confirm it fails, naming the missing variable.
- [ ] **Step 6: Commit:** `feat(deploy): Compose quickstart stack`.

### Task 4: CI check for the Compose stack

**Files:**
- Create: `scripts/check-compose.sh`, `.github/workflows/compose.yml`
- Modify: `.github/workflows/full.yml`, adding a job that calls `compose.yml` through `workflow_call`

**Interfaces:**
- Consumes: Task 3's files and service names.
- Produces: `scripts/check-compose.sh`, which takes no arguments and exits non-zero on any failed check.

- [ ] **Step 1: Write `scripts/check-compose.sh`.** It writes a throwaway `.env` with random passwords and `SALESCOMPEL_PORT=18080`. Then:
  1. Run `docker compose -f compose.yaml -f compose.build.yaml -p sc-compose-check up -d --build`.
  2. Wait up to 5 minutes for `http://127.0.0.1:18080/services/data` to answer 200.
  3. Sign in with the admin through the password grant the acceptance clients use (`compat/clients/node/src/candidate-acceptance-service.ts` shows how). If the server accepts no such grant, use the web sign-in form the browser uses. Then call `GET /services/data/v65.0/sobjects` with the token.
  4. Run `up -d` again and check that `setup` exited 0.
  5. On exit, always run `down -v` and remove the `.env`.
  6. On failure, print `docker compose logs`.
- [ ] **Step 2: Run it locally and confirm the output ends with `compose check: ok`.**
- [ ] **Step 3: Write `.github/workflows/compose.yml`.**
  - **Triggers:** `pull_request` and `push` to `main`, with a `paths` filter on `compose*.yaml`, `.env.example`, `deploy/compose/**`, `Dockerfile`, `cmd/salescompel/**`, `internal/migration/**`, `scripts/check-compose.sh` and `.github/workflows/compose.yml`. It also runs on `workflow_call` with the `sha` input, as `full.yml` uses.
  - **Job:** one job on `ubuntu-24.04` that checks out the commit and runs the script.
  - **Pins:** use the same pinned `actions/checkout` SHA that `platform.yml` uses.
- [ ] **Step 4: Call it from `full.yml`**, so the release's full suite runs it.
- [ ] **Step 5: Commit:** `ci: check the Compose quickstart stack`.

### Task 5: Quickstart page and README opening

**Files:**
- Create: `docs/quickstart.md`
- Modify: `README.md` (opening section only; Task 6 moves the operator sections)

**Interfaces:**
- Consumes: Task 3's variables and commands, Task 1's `sf` login finding.
- Produces: the anchors `docs/quickstart.md#before-010-or-on-main` and `#troubleshooting`, which Task 6 links to.

- [ ] **Step 1: Write `docs/quickstart.md`.** Sections, in order:
  - **Prerequisites:** Docker Engine or Desktop with Compose v2, and a free port.
  - **Get the files:** clone the repo, or download `compose.yaml`, `.env.example` and `deploy/compose/init-db.sh` from the release tag.
  - **Configure:** `.env`.
  - **Start:** `docker compose up -d`.
  - **Sign in:** create an Account.
  - **Connect a client:** the `sf org login web --instance-url http://localhost:8080` command.
  - **Stop and reset:** `down` keeps data, and the warning comes before `down -v`.
  - **Before 0.1.0 or on main:** the `compose.build.yaml` command.
  - **Troubleshooting:** a pull denied or not found, a port in use (`SALESCOMPEL_PORT`), a short password, and `setup` or `migrate` exited non-zero (`docker compose logs setup`).
  - **Next:** links to the deployment, compatibility and migrating pages.
- [ ] **Step 2: Rewrite the README opening.** Before `## UI prototype`, it says:
  - what SalesCompel is, in two sentences;
  - the `0.x` preview status, linking `docs/stability.md`;
  - a "Get started" list linking the quickstart, deployment, compatibility, migrating and stability pages.

  The existing sections stay below it.
- [ ] **Step 3: Check every relative link in the changed files resolves**, by script or by hand, then commit: `docs: quickstart and README opening`.

### Task 6: Deployment guide

**Files:**
- Create: `docs/deployment.md`
- Modify: `README.md` (move "Catalog upgrades", "Metadata API worker", "Behind a reverse proxy" and "Bulk API worker" into the guide, and leave a one-line pointer)
- Modify: `.github/release-docker.md` (end with a link to `docs/deployment.md` at the release tag; keep its working commands)

- [ ] **Step 1: Write `docs/deployment.md`.** Sections:
  - **Choose an install:** GHCR image or binary archives.
  - **The image:** pull by version, and supported platforms amd64 and arm64.
  - **The archives:** `sha256sum -c SHA256SUMS` and `gh attestation verify`, as in `RELEASING.md`.
  - **Database:** link the plan-27 operator setup, and name the collation rule.
  - **Migrations.**
  - **The server:** TLS, `--public-url`, and the throttle flags with their defaults from `serve.go`.
  - **Workers:** the metadata worker and Bulk workers. The validation rules Setup page needs the metadata worker (#136).
  - **Reverse proxies:** the moved README section.
  - **Backups, upgrade and rollback:** link `RELEASING.md#upgrade-and-rollback`.
  - **Production checklist:** five lines.
- [ ] **Step 2: Move the README sections** and leave `See [Deployment](docs/deployment.md).` where they were.
- [ ] **Step 3: Check the links and run `sh scripts/check-file-size.sh`, then commit:** `docs: deployment guide`.

### Task 7: Compatibility page

**Files:**
- Create: `docs/compatibility.md`
- Modify: `CONTRIBUTING.md` (in "How work is planned and built", one line: a plan's docs step updates `docs/compatibility.md`)

- [ ] **Step 1: Collect the gaps.** Collect every gap and stored-not-enforced item from `docs/compat/plan-2[5-9]*.md` through `plan-63*.md`, by grepping for `G[0-9]+-[0-9]+` rows and "stored", and add the roadmap's exclusions (Apex, Flow, custom UI; `2026-11-04` roadmap §1 and §5). Keep the working list in the SDD workspace, not the repo.
- [ ] **Step 2: Write `docs/compatibility.md`.**
  1. **Not in the first release:** first, as a short list.
  2. **Gaps you're likely to hit:** next, grouped by the spec's areas. Each line is one plain sentence plus the link `[G63-07](compat/plan-63-rollup-summary-fields.md#…)`.
  3. **Stored, not enforced:** every item, each linked.
  4. **What works:** last, one line per area, linking the area's records.
  5. **Footer:** the commit date and how to report a gap (a GitHub issue).
- [ ] **Step 3: Add the CONTRIBUTING line, check the links, and commit:** `docs: compatibility page, gaps first`.

### Task 8: Migrating from Salesforce

**Files:**
- Create: `docs/migrating-from-salesforce.md`
- Modify: `docs/migration/README.md` (one line at the top pointing to the new guide)

- [ ] **Step 1: Write the guide.** Its steps:
  1. Choose a way in: `salescompel extract` (link `migration/extract.md`) or a bundle you build (link `migration/bundle-format.md`).
  2. Run the dry run and read the report (`migration/dry-run.md`, `dry-run-codes.md`).
  3. Fix blockers.
  4. Load (`migration/load.md`).
  5. Reconcile (`migration/reconcile.md`).
  6. Cut over: a checklist of freezing writes, the final delta, users signing in and API clients repointed with `--instance-url`.

  Then "What doesn't come across", which links `docs/compatibility.md`. Show each command once; the linked pages hold the flags.
- [ ] **Step 2: Check the links and commit:** `docs: migrating from Salesforce`.

### Task 9: Stability promise

**Files:**
- Create: `docs/stability.md`
- Modify: `CHANGELOG.md` (under `[Unreleased]`, an entry for the first-run docs and Compose stack, and a link to the promise above the "Upgrading" heading)
- Modify: `RELEASING.md` (in "Long method" step 1, a reminder that a change to anything the promise covers needs a minor version and an "Upgrading" entry, linking `docs/stability.md`)

- [ ] **Step 1: Write `docs/stability.md`** from the spec's "Stability promise" section. Use its lists and its "Not covered" sentence word for word in meaning, and add one example of a change that needs a minor version: renaming a CLI flag.
- [ ] **Step 2: Edit `CHANGELOG.md` and `RELEASING.md`, and commit:** `docs: stability promise for 0.x`.

### Task 10: Close out

**Files:**
- Modify: `docs/compat/plan-50-first-run-docs.md` (test map, gaps, and the clean-machine checklist as a section the tester copies into an issue)
- Modify: `docs/superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md` (an implementation record line under Plan 50)
- Modify: `openspec/changes/plan-50-first-run-docs/tasks.md` (tick the tasks)

- [ ] **Step 1: Write the clean-machine checklist section.** It asks for the OS, the Docker version, whether the build was from source or the image, each quickstart step's result, and anything the tester had to guess. A guess fails the test.
- [ ] **Step 2: Add the roadmap record line and tick the OpenSpec tasks.**
- [ ] **Step 3: Run `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh origin/main HEAD`, `gofmt -l .` and the link check from Task 5, then commit:** `docs(plan-50): record and roadmap`.
