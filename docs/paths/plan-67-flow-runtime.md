# Plan 67 — Flow runtime core

Issue: [#115](https://github.com/occupysaas/salescompel/issues/115)

## Track and dependencies

- **Track:** G — Order of execution and Flow. Only one non-independent item in this track is in progress at a time.
- **Size:** Full (needs its own design before planning)
- **Needs:** [Plan 60](plan-60-formula-engine.md), [Plan 66](plan-66-flow-storage-activation.md)
- **Roadmap:** §5 item 2 ([#86](https://github.com/occupysaas/salescompel/issues/86)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Plan 20 designed a bounded Flow experiment and was parked until this item. This plan resumes it as the product runtime: an interpreter for autolaunched flows that the record-triggered plans then call.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Start from [Plan 20's design](../superpowers/specs/2026-11-03-plan-20-flow-execution-feasibility-design.md) and decide what carries over.
- Variables, constants, collections and record variables; assignments, decisions, loops, formulas (through Plan 60's engine) and text templates.
- Get, Create, Update and Delete Records through the record service, with the running user's access or system context as the flow says.
- Fault paths, the documented error when no fault path exists, and rollback.
- Per-interview limits, and bulkification of record elements where Salesforce documents it.
- Running an autolaunched flow through `POST /actions/custom/flow/{name}`.
- Activation (Plan 66) accepts flows whose elements this runtime supports.

## Out of scope

- Record-triggered starts (Plans 68 and 69), screens (Plan 72), scheduled paths (Plan 70).
- Apex actions and external services.

## Code areas

Likely to touch:

- a new `internal/flow` package (not the parked `internal/compat` experiment)
- `internal/records`, `internal/formula`, `internal/platform` (actions endpoint)
- `api/candidate-openapi.yaml`
- `docs/compat/plan-67-flow-runtime.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- How much of Plan 20's experiment to reuse.
- How flow limits relate to the transaction limits from Plan 65.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation. This plan is **Full**: write its design and get it approved before planning.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-67-flow-runtime-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-67-flow-runtime.md`
5. OpenSpec change: `openspec/changes/plan-67-flow-runtime/`
6. Branch on your fork: `plan-67-flow-runtime`. The pull request says `Closes #<issue>`.
