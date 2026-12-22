# Plan 114 — Apex tests and code coverage

Issue: [#210](https://github.com/occupysaas/salescompel/issues/210)

## Track and dependencies

- **Track:** X — Apex (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Full (needs its own design first)
- **Needs:** [Plan 110](plan-110-apex-database.md) ([#206](https://github.com/occupysaas/salescompel/issues/206))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Salesforce won't deploy Apex to production without tests passing and 75% coverage, and every team runs `sf apex run test`. Orgs bring their test classes with their code.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `@isTest` classes and methods, `Test.startTest` / `stopTest`, `Test.isRunningTest`, `@testSetup`, `System.runAs` and test data isolation (`SeeAllData`).
- Running tests through the Tooling API (`runTestsSynchronous`, `runTestsAsynchronous`, `ApexTestQueueItem`, `ApexTestResult`) and `sf apex run test`.
- Code coverage per class and trigger, and test levels on deploy (`RunLocalTests`, `RunSpecifiedTests`).
- Test results and coverage in Setup.

## Out of scope

- Mocks for callouts (Plan 119).
- Async tests beyond `stopTest` running queued work (Plan 116).

## Code areas

Likely to touch:

- `internal/apex`, `internal/metadeploy`
- `internal/platform`, `web/src/`, `locales/messages/`
- `docs/compat/plan-114-apex-tests.md`
- a migration (it takes its number at merge)

## Risks

- Test isolation needs a rollback of everything a test did, including automation.

## Decisions needed

- Whether SalesCompel enforces the coverage minimum on deploy or only reports it.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Keep the Apex test classes used as fixtures to a few lines. Coverage counting runs in memory.
- Test isolation needs the database: one tenant, and one Apex test that touches every kind of record and automation.
- Drive the asynchronous test queue directly instead of waiting for its worker.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-114-apex-tests-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-114-apex-tests.md`
5. OpenSpec change: `openspec/changes/plan-114-apex-tests/`
6. Branch on your fork: `plan-114-apex-tests`. The pull request says `Closes #<issue>`.
