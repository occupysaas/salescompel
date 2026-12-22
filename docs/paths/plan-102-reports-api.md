# Plan 102 — Reports and Dashboards REST API

Issue: [#198](https://github.com/occupysaas/salescompel/issues/198)

## Track and dependencies

- **Track:** I — Integration surfaces (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** none open
- **Roadmap:** §5 item 9 ([#93](https://github.com/occupysaas/salescompel/issues/93)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Tools that pull report data, and dashboards embedded elsewhere, use `/analytics`. SalesCompel's reports have only candidate routes (G43-01).

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `/analytics/reports` list, describe and run (synchronous and as instances), with filters.
- `/analytics/dashboards` list, describe, results and refresh, with the running user.
- Report and dashboard folders and their sharing.

## Out of scope

- Report types and joined reports beyond what Plan 43 supports.

## Code areas

Likely to touch:

- `internal/reports`, `internal/dashboards`, `internal/platform`
- `api/candidate-openapi.yaml`
- `docs/compat/plan-102-reports-api.md`

## Decisions needed

- How Plan 43's candidate routes relate to the real ones: kept, redirected or removed.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- The report engine has its own tests. Cover the JSON shapes and instance states here, on one tenant with one report of each format.
- Finish asynchronous instances by calling the worker directly instead of waiting for it.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-102-reports-api-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-102-reports-api.md`
5. OpenSpec change: `openspec/changes/plan-102-reports-api/`
6. Branch on your fork: `plan-102-reports-api`. The pull request says `Closes #<issue>`.
