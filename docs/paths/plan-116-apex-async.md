# Plan 116 — Asynchronous Apex

Issue: [#212](https://github.com/occupysaas/salescompel/issues/212)

## Track and dependencies

- **Track:** X — Apex (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Full (needs its own design first)
- **Needs:** [Plan 110](plan-110-apex-database.md) ([#206](https://github.com/occupysaas/salescompel/issues/206))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Batch jobs, queueables, future methods and scheduled classes run much of the work in mature orgs.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `@future` methods, `Queueable` (with chaining), `Database.Batchable` (start, execute, finish, `Database.Stateful`) and `Schedulable`.
- `AsyncApexJob`, `CronTrigger` and `System.schedule`, `abortJob` and the Setup pages for apex and scheduled jobs.
- Async limits, and running queued work at `Test.stopTest`.
- Execution on the scheduler worker, with retries and failure emails.

## Out of scope

- Continuations.

## Code areas

Likely to touch:

- `internal/apex`, `internal/flow/schedule`, `internal/platform`
- `web/src/`, `locales/messages/`
- `docs/compat/plan-116-apex-async.md`
- a migration (it takes its number at merge)

## Risks

- Batch jobs over large tables must page with query locators, not load everything.

## Decisions needed

- How async Apex shares workers with scheduled flows.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Drive the scheduler worker by hand with a fake clock. No test waits for a schedule or a retry delay.
- Lower the batch scope size, so a few records make several batches.
- Chaining, states and limits run against a fake queue. One case of each kind of job uses the database.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-116-apex-async-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-116-apex-async.md`
5. OpenSpec change: `openspec/changes/plan-116-apex-async/`
6. Branch on your fork: `plan-116-apex-async`. The pull request says `Closes #<issue>`.
