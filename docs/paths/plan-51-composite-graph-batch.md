# Plan 51 — Composite Graph and Composite Batch

Issue: [#58](https://github.com/occupysaas/salescompel/issues/58)

## Track and dependencies

- **Track:** W — Composite (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 31](plan-31-composite-collections.md) (merged)
- **Roadmap:** [§4, "If ready, never waited for"](../superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md#4-release-tiers-and-exit-criteria). The first release ships without this item; it merges whenever it is ready.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `POST /composite/graph`: several graphs per request, each all-or-nothing, with references between nodes.
- `POST /composite/batch`: independent subrequests, `haltOnError`.
- The same limits, errors and permission checks as Plan 31's composite requests.
- *E2E:* raw HTTP and an unmodified client that sends these requests.

## Out of scope

- Bulk API (Plan 32).
- Subrequest types Plan 31 doesn't support. Record them as gaps.

## Code areas

Likely to touch:

- `internal/platform/composite.go`, `http_composite.go`
- `api/candidate-openapi.yaml`
- `docs/compat/plan-31-composite-collections.md` (gap R21 becomes implemented)

## Decisions needed

- None known.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-51-composite-graph-batch-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-51-composite-graph-batch.md`
5. OpenSpec change: `openspec/changes/plan-51-composite-graph-batch/`
6. Branch on your fork: `plan-51-composite-graph-batch`. The pull request says `Closes #<issue>`.
