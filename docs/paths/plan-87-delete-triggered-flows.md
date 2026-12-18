# Plan 87 — Delete-triggered flows

Issue: [#159](https://github.com/occupysaas/salescompel/issues/159)

## Track and dependencies

- **Track:** G — Order of execution and Flow (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 69](plan-69-after-save-flows.md). Custom Error in delete flows follows [Plan 86](plan-86-flow-custom-errors.md) if it has merged.
- **Roadmap:** §5 item 2 ([#86](https://github.com/occupysaas/salescompel/issues/86)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

A record-triggered flow can run when a record is deleted (start `triggerType` RecordBeforeDelete). Admins use it to clean up related records, to log deletions, or to block a delete with a Custom Error. Plan 69 kept these flows refused with `runtime-missing` (maintainer, 2026-12-17), and none of Plans 70–77 picks them up, so an org that uses them can't activate them here.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Activation accepts AutoLaunchedFlow with a RecordBeforeDelete start: object, entry conditions and trigger order as in Plan 68, and the elements Task 1 shows Salesforce allows. `$Record` holds the record being deleted and is read-only.
- At run time, the flows run in Plan 65's `before-delete-flows` stage (`records.StageBeforeDeleteFlows`). That covers every delete path that runs the stage: REST, Collections, Composite, Bulk hard and soft delete, and the app. They run in D68-02a order, in system context. Their record elements write through the full save pipeline and are charged once per chunk (D69-04).
- Faults and limits fail the delete with the shape Task 1 observes, and roll back what the flows wrote.
- With Plan 86 merged, a Custom Error blocks the delete.
- The dry run stops reporting accepted delete flows as `flow-inactive`.

## Out of scope

- Undelete and merge triggers, which Salesforce doesn't offer to flows. Task 1 confirms this.
- Cascade deletes of detail records running their own delete flows, unless Task 1 shows Salesforce does this and it is cheap.

## Code areas

Likely to touch:

- `internal/flow` (checker), `internal/flow/run` (a slot beside the before-save and after-save slots, and the shared listing in `triggered_list.go`), `internal/records` (delete pipeline), `internal/dryrun`
- `docs/compat/plan-87-delete-triggered-flows.md`

## Risks

- The reference trial org expires on 2027-01-03, and its five AutoLaunchedFlow slots hold Plan 65–69 probes. Task 1 needs an org with Flow. If none is available, follow the documentation and log the gap.
- Delete paths differ (soft delete, Bulk hard delete, cascades), so the plan has to show which of them run the stage.

## Decisions needed

- Which elements Salesforce allows in before-delete flows, and whether cascade-deleted detail records run their own flows.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-87-delete-triggered-flows-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-87-delete-triggered-flows.md`
5. OpenSpec change: `openspec/changes/plan-87-delete-triggered-flows/`
6. Branch on your fork: `plan-87-delete-triggered-flows`. The pull request says `Closes #<issue>`.
