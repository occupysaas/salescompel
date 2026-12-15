# Plan 81 — Collaborative forecasting

Issue: [#143](https://github.com/occupysaas/salescompel/issues/143)

## Track and dependencies

- **Track:** C — CRM objects (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Full (needs its own design first)
- **Needs:** none open
- **Roadmap:** §5 item 4 ([#88](https://github.com/occupysaas/salescompel/issues/88)). Scheduled on 2026-12-15 by maintainer decision ([design](../superpowers/specs/2026-12-15-sales-cutover-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Sales managers run their week from forecasts: what each rep expects to close this period, against quota, rolled up the role hierarchy. Orgs that use them report `object-absent:ForecastingItem` and `ForecastingQuota` in the dry run.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Forecast settings and forecast types over Opportunity amount (and quantity if the design finds it small), by forecast category.
- `ForecastingItem` calculated from opportunities, rolled up the role hierarchy, by month or quarter.
- `ForecastingQuota` and attainment, and `ForecastingAdjustment` for manager adjustments.
- A forecasts page in the app: the hierarchy, periods, categories, and the opportunities behind each number.
- SOQL and REST over the forecasting objects; the dry run and load for them.

## Out of scope

- Forecasts by territory (needs Plan 82; a later plan).
- Product family and split forecasts, and custom fiscal years beyond what Plan 43 records.

## Code areas

Likely to touch:

- `internal/records`, `internal/metadata`, `internal/soql`, `internal/policy`
- `internal/reports` if the rollups share code
- `internal/load`, `internal/dryrun`
- `web/src/`, `locales/messages/`
- `docs/compat/plan-81-forecasting.md`
- a migration (it takes its number at merge)

## Risks

- Rollups follow the role hierarchy and sharing: the design must say who sees which numbers, and recalculation must stay correct when opportunities, owners or roles change.

## Decisions needed

- Whether forecast items are calculated on write (like roll-ups) or on read.
- Which period types (monthly, quarterly) the first plan supports.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-81-forecasting-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-81-forecasting.md`
5. OpenSpec change: `openspec/changes/plan-81-forecasting/`
6. Branch on your fork: `plan-81-forecasting`. The pull request says `Closes #<issue>`.
