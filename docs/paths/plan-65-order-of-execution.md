# Plan 65 — Order of execution

Issue: [#113](https://github.com/occupysaas/salescompel/issues/113)

## Track and dependencies

- **Track:** G — Order of execution and Flow. Only one non-independent item in this track is in progress at a time.
- **Size:** Full (needs its own design before planning)
- **Needs:** [Plan 62](plan-62-validation-rules.md), [Plan 63](plan-63-rollup-summary-fields.md)
- **Roadmap:** §5 item 2 ([#86](https://github.com/occupysaas/salescompel/issues/86)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Salesforce runs a save in a fixed order: system validation, before-save flows and triggers, custom validation, duplicate rules, the save itself, after-save automation, roll-ups, then commit. Every later automation plan needs a slot in that order. Building it once, on the single record write path the roadmap kept for this (§6), keeps Flow, Workflow Rules, approvals and later Apex from each inventing their own.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- One ordered save pipeline in the record service, with named stages and slots that later plans fill. Existing per-object hooks move into the right stages without behavior changes.
- Validation rules (Plan 62) and roll-ups (Plan 63) placed at their documented points.
- Re-entry and recursion: when an after-save step updates the same or another record, how many times the pipeline runs and what stops it, as documented.
- Per-transaction limits that automation counts against (queries, DML rows, CPU-time equivalent), with documented errors when exceeded.
- The same order on every write path: REST, Composite, Collections, Bulk, the app and data load (with load mode's documented skips).

## Out of scope

- Any automation that fills the slots (Plans 68–77).

## Code areas

Likely to touch:

- `internal/records` (`hooks.go`, write and delete paths), `internal/policy`
- `docs/compat/plan-65-order-of-execution.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- How limits are measured without Apex, and which limits apply before Apex exists.
- Whether bulk writes run the pipeline per chunk of 200 as Salesforce does.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation. This plan is **Full**: write its design and get it approved before planning.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-65-order-of-execution-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-65-order-of-execution.md`
5. OpenSpec change: `openspec/changes/plan-65-order-of-execution/`
6. Branch on your fork: `plan-65-order-of-execution`. The pull request says `Closes #<issue>`.
