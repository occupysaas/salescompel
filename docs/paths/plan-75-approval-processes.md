# Plan 75 — Approval processes

Issue: [#123](https://github.com/occupysaas/salescompel/issues/123)

## Track and dependencies

- **Track:** H — Other automation (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Full (needs its own design before planning)
- **Needs:** [Plan 65](plan-65-order-of-execution.md)
- **Roadmap:** §5 item 3 ([#87](https://github.com/occupysaas/salescompel/issues/87)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Approval processes (discounts, contracts, expenses) are a core sales workflow, and orgs that use them can't move without them.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `ApprovalProcess` deploy and retrieve, entry criteria, steps, approvers (user, manager, queue) and initial, final and rejection actions (field update, record lock, email alert, task).
- Submit, approve, reject, recall and reassign in the app and through `POST /process/approvals`.
- Record locking while a record is in approval, enforced on every write path.
- The `ProcessInstance`, `ProcessInstanceStep`, `ProcessInstanceWorkitem` and `ProcessInstanceHistory` objects through SOQL.
- An approvals list and approval history on record pages in the app.

## Out of scope

- Approvals from email replies, and parallel approvals unless the design shows they are cheap.

## Code areas

Likely to touch:

- a new `internal/approvals` package, `internal/records` (locking), `internal/metadeploy`, `internal/platform`
- `web/src/`, `api/candidate-openapi.yaml`
- `docs/compat/plan-75-approval-processes.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- Which approver types and actions are in scope.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation. This plan is **Full**: write its design and get it approved before planning.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-75-approval-processes-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-75-approval-processes.md`
5. OpenSpec change: `openspec/changes/plan-75-approval-processes/`
6. Branch on your fork: `plan-75-approval-processes`. The pull request says `Closes #<issue>`.
