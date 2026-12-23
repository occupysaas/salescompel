# Plan 85 — Cutover rehearsal: design

Status: approved by the maintainer, 2026-12-22.
Brief: [plan-85-cutover-rehearsal.md](../../paths/plan-85-cutover-rehearsal.md),
issue [#147](https://github.com/occupysaas/salescompel/issues/147).

## Why

Before the real weekend, a team needs to know how long its cutover takes and
what will go wrong. A rehearsal runs the whole sequence into a staging tenant
and reports it, so the real cutover repeats something already done.

## Goals

- One command runs extract, dry run, load, delta extract, delta load and
  reconcile into a new staging tenant, and writes one report.
- A rehearsal never sends email or runs background work for the copied data.
- The staging tenant can be removed completely, and nothing else can be
  removed by that command.

## Not goals

- Automating the real cutover. The report prints its commands.
- Promising a duration. Times are what this run measured.
- A general command that deletes any tenant.

## Approaches

1. **One command that calls the existing Go code (chosen).** It can time each
   object, mark the tenant before any data arrives and report a failed step.
2. **A script around the existing commands.** Less code, but it can't time
   objects or mark the tenant safely.
3. **A second server only.** Cleanup would be dropping a database. Rejected by
   the maintainer: a staging tenant works on whichever server the database URL
   names, so a second server remains possible.

## Commands

```
salescompel cutover rehearse --tenant acme-rehearsal --sf-org prod --out ./rehearsal
salescompel cutover rehearse --tenant acme-rehearsal --out ./rehearsal ./full ./delta
salescompel cutover cleanup  --tenant acme-rehearsal --confirm acme-rehearsal
```

- The source is either an org (`--sf-org`, or `--instance-url` with
  `SALESCOMPEL_SOURCE_TOKEN`) or one full bundle and an optional delta bundle.
- `rehearse` refuses a tenant name that exists, and an output folder that
  already holds a report unless `--force` is given.
- `--accept-blockers` continues past dry-run blockers, as for `import load`.
- `cleanup` needs `--confirm` to repeat the tenant's name.

## The staging tenant

- A migration adds a `rehearsal` column to `public.tenants`. The tenant, its
  mark and its administrator are created in one transaction, so no unmarked
  staging tenant can exist. (The approved draft said a separate table; a column
  is simpler because every worker already reads this table.)
- The administrator gets a random password that is not printed. To look
  around, an operator adds a user with `salescompel user create`.
- The workers that run flows and send mail skip rehearsal tenants. The mail
  gate also refuses every message of a rehearsal tenant, whoever caused it and
  whatever its email access level.
- Workers that only maintain data (roll-ups, recycle bin, search, bulk jobs)
  keep running: they reach nobody, and reconcile needs their results.

## Steps and failures

Full extract, dry run, load, delta extract, delta load, reconcile. Each step
records its state, duration and exit meaning. A step that fails, or blockers
that were not accepted, stops the run. The report is still written, with later
steps marked as not run. The staging tenant stays for inspection until cleanup.

## The report

`rehearsal.md` and `rehearsal.json` in the output folder, beside each step's
own report. They hold counts, names and times, never record values:

- blockers, by code, and failed or skipped rows
- time per step, and per object for loads
- the projected freeze window: delta extract + delta load + reconcile, marked
  as measured on that run. A warning says when the delta covers a short span,
  because the real one will be larger. A step that did not run makes the
  projection incomplete, and the report says so.
- differences found by reconcile
- the commands for the real run, with no secrets in them
- the cutover checklist: freeze, final delta, users, clients, rollback point

## Cleanup

- Refuses a tenant that is not marked as a rehearsal.
- Deletes the tenant's custom object tables and all its rows in one
  transaction. Some foreign keys use `ON DELETE RESTRICT`, so the order is
  explicit: children of such keys go first, in an order read from the database
  catalog.
- A test finds every table with a `tenant_id` column from the database
  catalog and checks that none keeps a row for the deleted tenant, and that a
  second tenant's rows are unchanged. A new table can't be forgotten.
- Usernames are unique across a server, so rehearsal users hold the real
  ones until cleanup. The report says to clean up before the real load.

## Tests

One staging tenant is loaded once; report, difference, worker and cleanup
checks are subtests on it. Timing and freeze-window arithmetic is tested from
made-up durations. No test checks elapsed time.

## Left to the builder

Names of the packages, the span below which a
delta counts as short, and the exit codes, which follow `import load`.

## Changed after the final review

- Cleanup is several transactions, not one. One would hold the catalog lock
  for as long as the rows take, and block every tenant. It can be rerun.
- Cleanup also drops the tenant's custom columns from the shared tables.
- Reports hold no raw error text, and only the origin of the instance URL.
- A delta bundle must name the full bundle as its base.
- The delta's own blockers are reported apart from the full copy's.
