# Plan 69 — After-save record-triggered flows

Issue: [#117](https://github.com/occupysaas/salescompel/issues/117)

## Track and dependencies

- **Track:** G — Order of execution and Flow. Only one non-independent item in this track is in progress at a time.
- **Size:** Short
- **Needs:** [Plan 68](plan-68-before-save-flows.md)
- **Roadmap:** §5 item 2 ([#86](https://github.com/occupysaas/salescompel/issues/86)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

After-save flows create and update related records, which is how most small orgs automate follow-up work. With Plan 68 they make up the common Flow the roadmap item names.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Record-triggered flows after save on create, update and delete, with entry conditions.
- Changes to related records through the full pipeline, so they in turn run their own automation, with Plan 65's recursion rules.
- Bulk behavior: one interview per record, with record elements batched as documented.
- Errors that roll back the triggering save, with the documented message to the client.
- The dry run stops reporting `flow-inactive` for flows the runtime accepts.

## Out of scope

- Scheduled paths (Plan 70).

## Code areas

Likely to touch:

- `internal/flow`, `internal/records`, `internal/dryrun`
- `docs/compat/plan-69-after-save-flows.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- None known.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-69-after-save-flows-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-69-after-save-flows.md`
5. OpenSpec change: `openspec/changes/plan-69-after-save-flows/`
6. Branch on your fork: `plan-69-after-save-flows`. The pull request says `Closes #<issue>`.
