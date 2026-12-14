# Plan 74 — Process Builder

Issue: [#122](https://github.com/occupysaas/salescompel/issues/122)

## Track and dependencies

- **Track:** H — Other automation (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 69](plan-69-after-save-flows.md)
- **Roadmap:** §5 item 3 ([#87](https://github.com/occupysaas/salescompel/issues/87)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Process Builder processes are also retired but still active in older orgs. They are stored as flows (`processType` `Workflow`), so they can run on the Flow runtime instead of a separate engine.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Running active processes (`Flow` with `processType` `Workflow`) on the Flow runtime, with their criteria nodes and immediate actions.
- Scheduled actions through Plan 70's scheduler.
- Their documented place in the order of execution, which differs from record-triggered flows.
- Activation and the dry run for processes the runtime accepts.

## Out of scope

- Actions that need Apex, platform events or Quip.

## Code areas

Likely to touch:

- `internal/flow`, `internal/dryrun`
- `docs/compat/plan-74-process-builder.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- None known.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-74-process-builder-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-74-process-builder.md`
5. OpenSpec change: `openspec/changes/plan-74-process-builder/`
6. Branch on your fork: `plan-74-process-builder`. The pull request says `Closes #<issue>`.
