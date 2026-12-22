# Plan 81 — Collaborative forecasting: sources, decisions and gaps

Status: 2026-12-20. Sources (Task 1), decisions, gaps and evidence of
[Plan 81](../superpowers/plans/2026-12-20-plan-81-forecasting.md).
Design: [spec](../superpowers/specs/2026-12-20-plan-81-forecasting-design.md).
Issue [#143](https://github.com/occupysaas/salescompel/issues/143).
Builds on [Plan 38](plan-38-opportunities.md) (opportunities and forecast
categories) and [Plan 34](plan-34-sharing.md) (the role hierarchy).

## Summary

SalesCompel forecasts opportunity revenue. A forecast item is the sum of the
opportunity amounts of one user and everyone in a role below, for one month
and one forecast category. Managers adjust the Commit and Best Case forecasts
of the people below them, and quotas give attainment. The numbers are
calculated when they are read, so they are right after any change to an
opportunity, an owner or a role. The app has a Forecasts page.

No authorized org with collaborative forecasts was available for this plan,
so nothing here is `observed`. Every row is one of:

- `documented`: a public page states it (paraphrased; sources below).
- `design`: SalesCompel's own choice.
- `assumed`: inferred. A gap says what would settle it.

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md).

## Sources (read 2026-12-20)

| Ref | Page | Used for |
| --- | --- | --- |
| S1 | Object Reference: `ForecastingItem` | The amount fields and what each includes; `ForecastingItemCategory` values and which are adjustable; `HasAdjustment` is true only for a reader who can read the adjustment; items are read-only; users without View All Forecasts read the items of their subordinates |
| S2 | Object Reference: `ForecastingQuota` | Fields; a quota is per user and period; `StartDate` is stored as the first day of its month; `QuotaOwnerId` defaults on create |
| S3 | Object Reference: `ForecastingAdjustment` | Fields; a manager's adjustment of a subordinate's forecast through an item; `StartDate` as for quotas; a note of up to 255 characters; only managers and those above read and write adjustments |
| S4 | Object Reference: `ForecastingType` | Fields; the type identifies whose records are whose when several types are enabled; `RoleType` `R` is the role-based type; `DateType` `OpportunityCloseDate` |
| S5 | Object Reference: `Period` | Fields; periods are of type Month, Quarter, Week or Year |

The pages for `ForecastingItem` and `ForecastingAdjustment` list no field for
the forecast's owner (G81-03).

## Decisions

| ID | Topic | Decision | Basis |
| --- | --- | --- | --- |
| D81-01 | Objects | Five setup objects: `ForecastingType`, `ForecastingQuota` and `ForecastingAdjustment` are stored; `ForecastingItem` and `Period` are views. All are read with SOQL and REST. | documented (S1–S5) for the fields |
| D81-02 | Forecast type | Every tenant has one forecast type, `OpportunityRevenue`: opportunity `Amount` by `CloseDate`, up the role hierarchy. It is active from the start; an admin can rename it and switch it off, which removes every item. Types can't be created or deleted. | design |
| D81-03 | Calculated on read | An item is not stored. `sc_setup.forecasting_items` computes it from the opportunities, the role closure of Plan 34 and the adjustments each time it is queried. So a change to an opportunity's amount, close date, stage or owner, to a user's role or to the role hierarchy needs no recalculation and can't be missed. | design (the brief's first decision) |
| D81-04 | What an item is | One item per user, calendar month and single-category rollup (`PipelineOnly`, `BestCaseOnly`, `CommitOnly`, `ClosedOnly`) that has an opportunity or an adjustment in the user's part of the hierarchy. It sums `Opportunity.Amount` where `ForecastCategoryName` is that category; `Omitted` opportunities are in no item. A user's part of the hierarchy is the user and every user, active or not, in a role below the user's; an inactive user has no item of their own. Amounts are in the corporate currency, converted with the current rate of the opportunity's currency. | documented (S1) for the categories; design for the rest |
| D81-05 | Periods | Items, quotas and adjustments are per calendar month. `Period` lists the months, quarters and years from 2000 to 2059; fiscal periods equal calendar periods, as in SOQL's date functions. A month's ID is `026000000` + `YYYYMM` + `AAA`. A quarter is the sum of its months, which the Forecasts page adds up. A `StartDate` is moved to the first day of its month. | documented (S2, S3, S5); design for the ID (the brief's second decision: monthly, with quarters as sums) |
| D81-06 | Adjustments | A manager's adjustment replaces one user's number for one month in the Commit or Best Case rollup. Each manager has at most one adjustment per item. The highest visible manager's adjustment wins, with the lowest manager ID breaking ties between peers. In the items above, the adjustment nearest to the item's owner counts and replaces everything below it; when several users of one role are adjusted, what is below that role is replaced once. `AmountWithoutAdjustments` ignores adjustments; `AmountWithoutManagerAdjustment` includes those made by the owner or managers below them; `ForecastAmount` also includes the one made to the owner. | documented (S1, S3) for the fields; design for the arithmetic (G81-04) |
| D81-07 | Who reads which numbers | A user reads the items and quotas of their part of the hierarchy, and the adjustments made by themselves or users below them, never the one made to their own forecast. Reading their own item, a user sees it as they forecast it: `ForecastAmount` without the manager's adjustment and `HasAdjustment` false. View All Data or Modify All Data reads everything, and Manage Users every quota. Without Read on Opportunity and on its `Amount` field a user reads none of the numbers. Periods and the forecast type are readable by every API user. | documented (S1, S3); design for the Opportunity rule |
| D81-08 | Who writes | A user with Read on Opportunity and its `Amount` adjusts the forecast of any user in a role below theirs, and changes or deletes the adjustments they made; Modify All Data writes any. An update changes the amount and the note only. Quotas and the forecast type are written with Manage Users or Modify All Data. | documented (S3); design (G81-06) |
| D81-09 | Dry run and load | The dry run no longer reports the forecasting objects as absent; a `ForecastingItem` or `Period` file is `object-calculated`. A load maps the source's forecast type by `DeveloperName`, loads quotas and adjustments as records with their IDs and the manager who made each adjustment, and skips items and periods. A type without a match is `forecast-type-unmapped`. | the brief |
| D81-10 | App | Forecasts shows the signed-in user and the roles below, by month or quarter: quota, the four categories and quota attainment. A number opens the opportunities behind it. A manager sets, changes and removes an adjustment there. | the brief |

## Gaps

| ID | Gap | Settles it |
| --- | --- | --- |
| G81-01 | Nothing was observed on an org. Error codes and messages of refused writes are SalesCompel's own. | an org with collaborative forecasts |
| G81-02 | The key prefixes are assumed (`026`, `0Db`, `0J9`, `0Ja`, `0Dc`). Period, item and (for tenants that existed before this plan) forecast type IDs are derived, not random; they are valid 18-character IDs. | a describe of each object on an org |
| G81-03 | The fields that say whose forecast an item or an adjustment is (`ForecastingItem.OwnerId`, `ForecastingAdjustment.ForecastOwnerId` and `OwnerId`) are not on the pages read; their names are assumed. | the same org |
| G81-04 | Salesforce has owner adjustments (`ForecastingOwnerAdjustment`, `AmountWithoutOwnerAdjustment`, `HasOwnerAdjustment`), which don't exist here. | a later plan |
| G81-05 | Only single-category rollups. Cumulative rollups (`OpenPipeline`, `BestCaseForecast`, `CommitForecast`), the Most Likely category and custom categories don't exist. | a later plan |
| G81-06 | There is no View All Forecasts, Allow Forecasting or Manage Quotas permission, no forecast manager per role and no delegated forecast manager. Every user in a role is forecast for; the role hierarchy decides who is above whom, whatever the opportunity sharing settings say. | a later plan |
| G81-07 | One forecast type. Quantity, product family, split, product date, schedule date and territory forecasts don't exist (territories need Plan 82), and `ForecastQuantity`, `ProductFamily`, `Territory2Id` and the group fields are absent. | later plans |
| G81-08 | Calendar months only: no custom fiscal year, no weekly periods. `Period.FiscalYearSettingsId`, `PeriodLabel` and `QuarterLabel` are absent. | a fiscal year plan |
| G81-09 | Items are calculated on every query, over all of the tenant's opportunities. No run was measured on a large tenant. | a measurement on a dedicated server |
| G81-10 | Amounts are converted with the current rate; dated exchange rates don't exist. Items have no `CurrencyIsoCode` and are in the corporate currency. | none planned |
| G81-11 | `ParentForecastingItemId`, `IsUpToDate`, `SubordinateOverrides`, `ForecastingFact` and the history and share objects are absent. An item is always up to date. | none planned |
| G81-12 | Deleting a user's last opportunity of a month removes the item unless an adjustment keeps it. An adjustment of an inactive user's forecast changes nothing. | none planned |
| G81-13 | The app doesn't set quotas or switch the forecast type; that is done through the API. A user with View All Data sees their own part of the hierarchy on the page, not everyone. The page lists the 200 largest opportunities of a number, of up to 150 owners, each in its own currency. | a later plan |
| G81-14 | The OpenAPI document does not describe the five objects one by one; they are served by the record APIs. | a later change |
| G81-15 | `Period` and `ForecastingItem` are not extracted from Salesforce or loaded. Forecast numbers after a load can differ from the source wherever the gaps above apply. | none planned |

## Evidence

- `internal/migration`: `TestForecastingItemsView` (the arithmetic, with two
  currencies and adjustments at two levels), `TestCatalogSeedParity`,
  `TestSetupTablesForceRLS`.
- `internal/platform`: `TestForecastItemsAndAdjustments` (who reads which
  numbers, the write rules, Opportunity Read, the type switch),
  `TestForecastQuotasAndPeriods`, `TestAccessMatrixNoUnexpectedGrants`.
- `internal/load`: `TestLoadForecasts`. `internal/dryrun`:
  `TestForecastDataClassified`.
- `web/test/forecasts.test.ts`.
