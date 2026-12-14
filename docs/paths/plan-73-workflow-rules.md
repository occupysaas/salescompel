# Plan 73 — Workflow Rules

Issue: [#121](https://github.com/occupysaas/salescompel/issues/121)

## Track and dependencies

- **Track:** H — Other automation (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 65](plan-65-order-of-execution.md), [Plan 70](plan-70-scheduled-flows.md)
- **Roadmap:** §5 item 3 ([#87](https://github.com/occupysaas/salescompel/issues/87)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Workflow Rules are retired for new automation but still run in many older orgs, and the dry run reports them as `automation-inactive`. Running them lets those orgs move without first migrating to Flow.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Workflow Rules with their evaluation criteria (created; created and every edit; created and edited to meet criteria) and rule criteria or formulas.
- Immediate actions: field updates (with re-evaluation as documented), tasks and email alerts (through Plan 52).
- Time-dependent actions through Plan 70's scheduler.
- Running in Plan 65's documented workflow slot, including the one re-run of before and after automation after a field update.
- Deploy, retrieve and activation of `Workflow` metadata.

## Out of scope

- Outbound messages (roadmap item 8); they stay stored, not enforced.

## Code areas

Likely to touch:

- a new `internal/workflow` package or `internal/flow`, `internal/records`, `internal/metadeploy`, `internal/dryrun`
- `docs/compat/plan-73-workflow-rules.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- If Plan 52 (outbound email) hasn't merged, email actions stay stored, not enforced, and the record lists the gap.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-73-workflow-rules-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-73-workflow-rules.md`
5. OpenSpec change: `openspec/changes/plan-73-workflow-rules/`
6. Branch on your fork: `plan-73-workflow-rules`. The pull request says `Closes #<issue>`.
