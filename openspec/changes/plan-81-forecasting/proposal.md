# Change: plan-81-forecasting

## Why

Sales managers run their week from forecasts: what each rep expects to close this period, against quota, rolled up the role hierarchy. SalesCompel has no forecast objects, so an org that uses them sees `ForecastingItem` and `ForecastingQuota` reported as absent in the dry run and loses the numbers after a move.

## What Changes

Add `ForecastingType`, `ForecastingQuota` and `ForecastingAdjustment` as stored setup objects, and `ForecastingItem` and `Period` as calculated ones. A forecast item sums opportunity amounts per user, calendar month and single forecast category over the user and everyone in a role below, in the corporate currency, and is calculated when read. A manager's adjustment replaces one user's Commit or Best Case number for a month in the forecasts above. Users read the numbers of their part of the role hierarchy and need Read on Opportunity. The dry run and the load know the objects. The app gets a Forecasts page. The [compatibility record](../../../docs/compat/plan-81-forecasting.md) holds the sources, decisions D81-01…10 and gaps G81-01…15.

## Capabilities

### New Capabilities

- `forecasting` calculates revenue forecasts and stores quotas and manager adjustments.

## Impact

Adds migration `0037_forecasting.sql` (three tables and two views in `sc_setup`), `internal/metadata/seed_forecast.go`, `internal/records/setup_write_forecast.go`, `internal/load/forecast.go` and `web/src/forecasts/`. Changes the access predicate, setup object access, the runtime's table check, the load's natural keys, the dry run's data classification and the app's navigation. Quantity, product family, split and territory forecasts, cumulative rollups, owner adjustments and custom fiscal years stay out of scope.
