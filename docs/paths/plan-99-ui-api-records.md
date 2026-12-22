# Plan 99 — UI API object info and records

Issue: [#195](https://github.com/occupysaas/salescompel/issues/195)

## Track and dependencies

- **Track:** I — Integration surfaces (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Full (needs its own design first)
- **Needs:** none open
- **Roadmap:** §5 item 9 ([#93](https://github.com/occupysaas/salescompel/issues/93)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Lightning components, mobile apps and many newer tools read and write through the UI API, which adds layouts, picklists and permissions to records in one call.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `/ui-api/object-info` and picklist values by record type.
- `/ui-api/records` get, create, update and delete, and `/ui-api/record-ui` with layouts.
- Field-level security and sharing applied as in REST.

## Out of scope

- Lists and related lists (Plan 100).
- Lightning Data Service in the browser (roadmap item 11).

## Code areas

Likely to touch:

- `internal/platform`, `internal/layout`, `internal/records`
- `api/candidate-openapi.yaml`
- `docs/compat/plan-99-ui-api-records.md`

## Risks

- The UI API's shapes are large; the design picks the fields clients actually read.

## Decisions needed

- Which `record-ui` and layout modes are served in the first cut.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Share one tenant for the response-shape checks and compare the shapes as subtests.
- REST tests already prove field-level security and sharing. Check one denied field and one hidden record per endpoint here.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-99-ui-api-records-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-99-ui-api-records.md`
5. OpenSpec change: `openspec/changes/plan-99-ui-api-records/`
6. Branch on your fork: `plan-99-ui-api-records`. The pull request says `Closes #<issue>`.
