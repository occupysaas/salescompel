# Cutover Rehearsal Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `salescompel cutover rehearse` runs a whole cutover into a staging tenant and reports it; `cutover cleanup` removes that tenant.

**Architecture:** `internal/cutover` holds the step runner and report and knows no database: the steps are functions passed in. `internal/platform` creates, pauses and deletes rehearsal tenants. `cmd/salescompel` wires both to the existing extract, dry-run, load and reconcile code.

**Tech Stack:** Go 1.26, PostgreSQL 17, pgx.

**Spec:** [design](../specs/2026-12-22-plan-85-cutover-rehearsal-design.md)

## Global Constraints

- Reports and output hold counts, names and times, never record values or secrets.
- No test compares elapsed time with a limit.
- No source file over 500 lines. Commits are signed off.
- The migration takes the next number at merge time (now 0051).
- `cleanup` deletes only tenants marked `rehearsal`, and only when `--confirm` equals `--tenant`.

## Review Focus

- Someone loads real data into a rehearsal tenant: `import load` warns that the tenant is a rehearsal and `cutover cleanup` would delete it. (Task 5)
- Cleanup while a load runs in that tenant: refused with "already running", nothing deleted. (Task 2)
- An administrator of the staging tenant sets email access to All: mail is still refused. (Task 1)
- The org session expires between the full and the delta extract: the report is written, with the delta extract failed and the projection incomplete. (Task 4)
- A path or org alias with a space or quote: the printed commands are shell-quoted. (Task 3)

---

### Task 1: Mark and pause rehearsal tenants

**Files:**
- Create: `internal/migration/migrations/0051_rehearsal_tenants.sql`, `internal/platform/rehearsal.go`, `internal/platform/rehearsal_test.go`
- Modify: `internal/migration/migrate.go`, `internal/platform/oauth_store.go` (CreateUser), `internal/mail/gate/gate.go`, `internal/mail/outbox/worker.go:134`, `internal/flow/schedule/worker.go:100`

**Interfaces:**
- Produces: `func (s *Store) CreateRehearsalTenant(ctx context.Context, tenant string) (username string, err error)`; `var ErrTenantExists`; column `public.tenants.rehearsal boolean NOT NULL DEFAULT false`, readable by the runtime roles that read `id`.

- [ ] **Step 1: Failing tests** in `rehearsal_test.go`: `TestCreateRehearsalTenant` (row has `rehearsal=true`, one active System Administrator named `rehearsal-admin@<tenant>.invalid`, second call returns `ErrTenantExists`, an existing ordinary tenant returns it too and stays `rehearsal=false`); `TestRehearsalMailBlocked` (with `access_level='all'`, `gate.Check` returns `gate.ErrBlocked` for User and System in a rehearsal tenant, nil in an ordinary one); `TestRehearsalWorkersSkip` (a due `sc_flow.scheduled_items` row and a due outbox row stay `pending` after `RunOnce` with `TenantScope` set to the tenant; the same rows in an ordinary tenant are claimed).
- [ ] **Step 2:** Run `go test ./internal/platform -run Rehearsal`; expect compile failure.
- [ ] **Step 3: Implement.** Split `CreateUser` so its transaction body takes a function that inserts the tenant. The rehearsal insert has no `ON CONFLICT`; a unique violation becomes `ErrTenantExists`. The password is `newSecret()` and is dropped. Workers add `AND NOT rehearsal` to their tenant query. `gate.Check` joins `public.tenants`.
- [ ] **Step 4:** Run the same tests, `./internal/mail/...`, `./internal/flow/schedule`, `./internal/migration`; expect PASS.
- [ ] **Step 5:** Commit "Mark rehearsal tenants and pause their flows and mail".

### Task 2: Delete a rehearsal tenant

**Files:**
- Create: `internal/platform/rehearsal_delete.go`
- Test: `internal/platform/rehearsal_test.go`

**Interfaces:**
- Produces: `func (s *Store) DeleteRehearsalTenant(ctx context.Context, tenant string) error`; `var ErrNotRehearsal`.

- [ ] **Step 1: Failing tests** `TestDeleteRehearsalTenant`: two rehearsal tenants hold the same made-up load (accounts, contacts, opportunities with products and lines, quotes, leads, campaigns, tasks, events, notes, attachments, files, a custom object). Delete one. For every table in `pg_class` with a `tenant_id` column, assert 0 rows for the deleted tenant and an unchanged count for the other. Assert its `sc_records`/`sc_bin` custom tables are gone and the other's remain, and that its username can be created again. Subtests: ordinary tenant and unknown tenant return `ErrNotRehearsal` and change nothing; with the load lock held, returns `load.ErrAlreadyRunning`.
- [ ] **Step 2:** Run it; expect compile failure.
- [ ] **Step 3: Implement** in one transaction as `salescompel_owner`: take the load lock (export `load.LockTenant`), `SELECT rehearsal ... FOR UPDATE`, set the tenant, drop the custom object tables named by `sc_catalog.objects` (`physical_schema='sc_records'`) and their bin twins, delete from the child tables of `ON DELETE RESTRICT` keys in topological order read from `pg_constraint`, then delete the tenant. A cycle is an error.
- [ ] **Step 4:** Run it; expect PASS.
- [ ] **Step 5:** Commit "Delete a rehearsal tenant completely".

### Task 3: Timings, projection and report

**Files:**
- Create: `internal/cutover/report.go`, `internal/cutover/report_md.go`, `internal/cutover/timing.go`, and tests beside them

**Interfaces:**
- Produces:
  - `type Step struct { Name, State string; Seconds float64; Exit int; Error string; Objects []ObjectTime }`; states `done`, `done-with-losses`, `blocked`, `failed`, `not-run`; names `extract`, `dry-run`, `load`, `delta-extract`, `delta-load`, `reconcile`.
  - `type ObjectTime struct { Phase, Object string; Seconds float64 }`
  - `type Window struct { Seconds float64; Complete bool; Missing []string; DeltaSpanSeconds float64; ShortDelta bool }`
  - `func Project(steps []Step, deltaSpan time.Duration) Window`; a span under 24 hours is short.
  - `type Clock struct{...}`, `func NewClock(now func() time.Time) *Clock`, `func (c *Clock) Observe(phase, object string)`, `func (c *Clock) Objects() []ObjectTime`: time since the previous event belongs to the observed object.
  - `type Report struct` with format `salescompel-cutover-rehearsal`, version 1, `WriteJSON(io.Writer) error`, `WriteMarkdown(io.Writer) error`, `ExitCode() int`.

- [ ] **Step 1: Failing tests:** `TestProject` (made-up 60 s + 120 s + 30 s = 210 s, complete; a `not-run` reconcile gives `Complete=false`, `Missing=["reconcile"]`; 1 hour span is short, 72 hours is not); `TestClock` (fake now; two chunks of one object add up); `TestReportMarkdown` (blockers by code, freeze window text "measured on this run", short-delta warning, checklist headings Freeze, Final delta, Users, Clients, Rollback point, cleanup command, commands with a path `my dir/it's` shell-quoted); `TestExitCode` (0 clean; 4 losses or differences; 2 blocked; 3 invalid; 1 failed).
- [ ] **Step 2:** Run `go test ./internal/cutover`; expect compile failure.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run; expect PASS.
- [ ] **Step 5:** Commit "Report a rehearsal's timings and freeze window".

### Task 4: Run the steps

**Files:**
- Create: `internal/cutover/rehearse.go`, `internal/cutover/rehearse_test.go`
- Modify: `internal/load/loader.go` (`Options.Observe func(phase, object string)`), and the five places in `internal/load` that print "rows committed" or "parents committed"

**Interfaces:**
- Consumes: Task 3 types.
- Produces: `type Steps struct` with functions `Extract(ctx, out string) error`, `DryRun(ctx, input, out string) (dryrun.Report, error)`, `Load(ctx, input, out string, observe func(string, string)) (load.Result, error)`, `DeltaExtract(ctx, base, out string) error`, `Reconcile(ctx, base, delta, out string) (reconcile.Result, error)`; `type Options struct { Tenant, Out, Full, Delta, SourceArgs string; AcceptBlockers bool; Now func() time.Time }`; `func Rehearse(ctx context.Context, s Steps, o Options) (Report, error)`.

- [ ] **Step 1: Failing tests** with fake steps: order of a live run; given bundles skip both extracts and, without a delta, `delta-load` is `not-run`; unaccepted blockers stop before `load`, later steps `not-run`; a failed `delta-extract` still returns a report and stops; load exit 4 continues as `done-with-losses`; a cancelled context marks the running step failed. In `internal/load`, one existing load test asserts `Observe` saw `records Account`.
- [ ] **Step 2:** Run; expect compile failure.
- [ ] **Step 3: Implement.** The report is written after every step, so a killed run leaves one.
- [ ] **Step 4:** Run `./internal/cutover ./internal/load`; expect PASS.
- [ ] **Step 5:** Commit "Run a cutover rehearsal step by step".

### Task 5: The commands

**Files:**
- Create: `cmd/salescompel/cutover.go`, `cmd/salescompel/cutover_test.go`, `internal/platform/rehearsal_run_test.go`
- Modify: `cmd/salescompel/main.go`, `cmd/salescompel/extract.go` (share the credential lookup), `cmd/salescompel/import_load.go` (warning)

- [ ] **Step 1: Failing tests:** flag rules (`--tenant` required; exactly one of an org or 1–2 bundles; `--confirm` must equal `--tenant`; an existing `rehearsal.json` is refused without `--force` before a tenant is created); no token or password in any output. `TestRehearsalEndToEnd`: extract from one SalesCompel tenant as in `TestDeltaLoadEndToEnd`, rehearse into a new tenant, then as subtests: every step done, no unexplained differences, `import load` warns for this tenant, cleanup removes it.
- [ ] **Step 2:** Run; expect failure.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** Run `./cmd/salescompel` and the end-to-end test; expect PASS.
- [ ] **Step 5:** Commit "Add the cutover rehearse and cleanup commands".

### Task 6: Documentation and record

**Files:**
- Create: `docs/migration/cutover.md` (guide and checklist), `docs/compat/plan-85-cutover-rehearsal.md` (decisions, gaps, test map), `openspec/changes/plan-85-cutover-rehearsal/`
- Modify: `docs/migration/README.md`, `docs/migrating-from-salesforce.md`, `docs/compatibility.md`, `docs/compat/README.md`, `docs/packages.md`, `docs/paths/README.md`, `CHANGELOG.md`

- [ ] **Step 1:** Write them. Say that times are measured on one machine and org, that flows and mail are paused, and to clean up before the real load because usernames are unique across a server.
- [ ] **Step 2:** Run the file-size, migration-order, DCO, `gofmt -l .`, `go vet ./...` and `npm --prefix compat/clients/node run check` checks; expect no findings.
- [ ] **Step 3:** Commit "Document the cutover rehearsal".
