# Spec: forecasting

## ADDED Requirements

### Requirement: Forecast items

The system SHALL serve `ForecastingItem` through SOQL and REST as a read-only object with one item per user, calendar month and single-category rollup (`PipelineOnly`, `BestCaseOnly`, `CommitOnly`, `ClosedOnly`) that has an opportunity or an adjustment in the user's part of the role hierarchy. An item's `OwnerOnlyAmount` SHALL be the sum of the amounts of the owner's opportunities that close in the month in that forecast category, and its `AmountWithoutAdjustments` that sum over the owner and every user in a role below, in the corporate currency. Items SHALL reflect the opportunities, their owners and the role hierarchy as they are when the item is read.

#### Scenario: an opportunity changes owner

- **WHEN** an opportunity in the Commit category moves from one rep to a rep under another manager
- **THEN** the next query shows the amount in the new owner's item and the new manager's item, and no longer in the old ones.

### Requirement: Quotas and manager adjustments

The system SHALL store `ForecastingQuota` per user and month and `ForecastingAdjustment` per manager, forecast owner, month and adjustable category (`BestCaseOnly`, `CommitOnly`), with `StartDate` moved to the first day of its month. The highest visible manager's adjustment SHALL replace the target's `ForecastAmount` and roll up to the adjusting manager and users above that manager, where the adjustment nearest the item's owner replaces everything below it. A user who can read the numbers SHALL be able to adjust the forecast of a user in a role below theirs and to change or delete the adjustments they made; a quota SHALL need Manage Users or Modify All Data.

#### Scenario: adjustments at two levels

- **WHEN** a manager adjusts a rep's Commit forecast from 200 to 500, and the manager's own manager then adjusts the manager's Commit forecast to 2000
- **THEN** the manager's `AmountWithoutManagerAdjustment` is 300 higher than without adjustments, the manager's `ForecastAmount` is 2000 for those above, and the top manager's item counts 2000 for everything at and below the manager.

### Requirement: Who reads which numbers

A user without View All Data or Modify All Data SHALL read only the items and quotas of themselves and of users in roles below theirs, and only the adjustments they made or that users below them made. Reading their own item, a user SHALL see `ForecastAmount` without the adjustment a manager made to it and `HasAdjustment` false. A user without Read on Opportunity and on its `Amount` field SHALL read no item, quota or adjustment and SHALL NOT write an adjustment. An item's ID SHALL be a valid record ID by which the item can be retrieved.

#### Scenario: a rep and a peer

- **WHEN** a manager has adjusted rep A's forecast and rep A and rep B, in the same role, each query `ForecastingItem` and `ForecastingAdjustment`
- **THEN** each reads only their own items, rep A's item shows the unadjusted amount, and neither reads an adjustment.

### Requirement: Forecast data in the dry run and the load

The dry run SHALL NOT report the forecasting objects as absent and SHALL report a `ForecastingItem` or `Period` file as `object-calculated`. A load SHALL map the source's forecast type by `DeveloperName`, load the quotas and adjustments of a mapped type with the manager who made each adjustment, skip items and periods, and report a forecast type without a match as `forecast-type-unmapped`.

#### Scenario: an org with two forecast types

- **WHEN** the input holds quotas of the opportunity revenue type and of a quantity type
- **THEN** the revenue quotas are loaded, the quantity quotas are not, and the report counts `forecast-type-unmapped` once.
