# Plan 100 — UI API lists, related lists and lookups

Issue: [#196](https://github.com/occupysaas/salescompel/issues/196)

## Track and dependencies

- **Track:** I — Integration surfaces (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 99](plan-99-ui-api-records.md) ([#195](https://github.com/occupysaas/salescompel/issues/195))
- **Roadmap:** §5 item 9 ([#93](https://github.com/occupysaas/salescompel/issues/93)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

List and lookup resources complete the UI API for tools that show lists of records.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `/ui-api/list-ui` and `/ui-api/list-records` on the Plan 42 list views.
- `/ui-api/related-list-info` and `/ui-api/related-list-records`.
- `/ui-api/lookups` and the recently-used lists (Plan 58).

## Out of scope

- Favorites and actions, unless small.

## Code areas

Likely to touch:

- `internal/platform`, `internal/listviews`, `internal/recentviews`
- `docs/compat/plan-100-ui-api-lists.md`

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Lower the page size through a seam to test paging with a few records.
- Plan 42's tests cover list-view filters. Test here only how the UI API presents the results, on one tenant.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-100-ui-api-lists-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-100-ui-api-lists.md`
5. OpenSpec change: `openspec/changes/plan-100-ui-api-lists/`
6. Branch on your fork: `plan-100-ui-api-lists`. The pull request says `Closes #<issue>`.
