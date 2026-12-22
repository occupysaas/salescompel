# Plan 109 — Apex execution core

Issue: [#205](https://github.com/occupysaas/salescompel/issues/205)

## Track and dependencies

- **Track:** X — Apex
- **Size:** Full (needs its own design first)
- **Needs:** [Plan 108](plan-108-apex-type-checker.md) ([#204](https://github.com/occupysaas/salescompel/issues/204))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

This turns Plan 19's experiment into the production runtime: the statements, expressions, objects and exceptions every Apex program uses.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Execution of every statement and expression form, classes and objects, static state per transaction, interfaces and virtual dispatch.
- Lists, sets and maps with Apex's equality and hashing, including sObjects as keys.
- Exceptions: built-in and custom exception classes, `try`, `catch`, `finally`, and uncatchable limit exceptions.
- Metering of steps, CPU time and heap, with Salesforce's limit errors, and cancellation.

## Out of scope

- Database access (Plan 110).
- Most of the standard library (Plans 112, 113).

## Code areas

Likely to touch:

- `internal/apex`
- `docs/compat/plan-109-apex-interpreter.md`

## Risks

- Plan 19 found no aggregate heap budget: the design must say how heap is counted, or record it for Plan 122.

## Decisions needed

- How CPU time is measured so that it is fair across machines (see AGENTS.md, Timing in tests).

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Every language case runs in memory, in parallel. `internal/apex` must not import `internal/platform`, so a change to the platform never reruns the Apex tests.
- Tests set small step, CPU and heap budgets. No loop runs up to Salesforce's real limits.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-109-apex-interpreter-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-109-apex-interpreter.md`
5. OpenSpec change: `openspec/changes/plan-109-apex-interpreter/`
6. Branch on your fork: `plan-109-apex-interpreter`. The pull request says `Closes #<issue>`.
