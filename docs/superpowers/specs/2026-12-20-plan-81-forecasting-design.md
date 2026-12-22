# Plan 81 — Collaborative forecasting: design

Status: 2026-12-20. Issue [#143](https://github.com/occupysaas/salescompel/issues/143),
[brief](../../paths/plan-81-forecasting.md). The decisions, with their
sources and gaps, are in the
[compatibility record](../../compat/plan-81-forecasting.md) (D81-01…10,
G81-01…15). This design was written by the contributor without a review by
the maintainer before the build; the pull request is that review.

## Intent

Sales managers run their week from forecasts: what each rep expects to close
this period, against quota, rolled up the role hierarchy. An org that uses
them reports `ForecastingItem` and `ForecastingQuota` as absent in the dry
run today. After this plan the forecast numbers exist, follow the
opportunities, and can be adjusted by managers.

## Goals

- `ForecastingItem` from opportunities, up the role hierarchy, by month and
  forecast category; quarters as sums.
- `ForecastingQuota` with attainment and `ForecastingAdjustment`.
- Who sees which numbers is stated and enforced on every query.
- SOQL and REST over the objects; the dry run and the load.
- A Forecasts page: the hierarchy, periods, categories and the opportunities
  behind each number.

## Non-goals

- Forecasts by territory, product family, quantity or split; cumulative
  rollups; owner adjustments; custom fiscal years.
- Setting quotas in the app.

## Constraints

- The brief's risk: recalculation must stay correct when opportunities,
  owners or roles change.
- Plan 34 keeps, per active user, the users in the roles below
  (`sc_sharing.user_principals`), rebuilt on every change to roles and users.
- Setup objects are seeded by `internal/metadata` and by the migration for
  existing tenants; record IDs need a three-character prefix and a valid
  18-character form.
- No org was available, so the design follows the public object reference.

## Approaches

### When the numbers are calculated

1. **On write**, like roll-up summaries: store one row per user, month and
   category and update it when an opportunity changes. Every path that
   changes an amount, a close date, a stage, an owner, a user's role, the
   role tree or a currency rate must update the right rows for every user
   above, and a missed path leaves a wrong number that nothing corrects.
2. **On read (chosen)**: a view sums the opportunities through the role
   closure when it is queried. Nothing can go stale and there is no
   recalculation to get wrong. The cost is an aggregation over the tenant's
   opportunities per query, which is acceptable for a page a manager opens a
   few times a day and is recorded as a gap to measure (G81-09).

### Identity of a calculated row

An item needs a stable ID so that it can be retrieved and an adjustment can
point at it. The ID is the prefix plus twelve hexadecimal characters of a
hash of the type, owner, month and category. Hexadecimal digits have no
upper-case letters, so the 18-character suffix depends only on the prefix
(`CAA` for `0Dc`). A stored
adjustment computes the same value in a generated column.

### Adjustments in the rollup

An adjustment says "count this person as X". In a manager's number, X
replaces everything at and below that person. With adjustments at several
levels, the one nearest the manager wins, because it already stands for
everything below. The view computes, for each user, the raw total and a
delta: for each adjusted user below with no other adjusted user in between,
the adjusted amount minus that user's raw total. Users of one role share
what is below the role, so for several adjusted users of a role that part
is taken out once.

### Forecasts by reader

The reference says a reader sees `HasAdjustment` only for adjustments they
can read, and a user can't read the adjustment a manager made to their own
forecast. Each manager can adjust the same item independently. A reader
sees adjustments made by them or by managers below them. The highest
visible manager's adjustment for the target wins. The view calculates
each user's rollup using the adjustments visible to that user. The query
selects the reader's row for each item. System and View All Data queries
select the single unrestricted row with a null reader ID.

## Decisions

See the record. The two decisions the brief asked for:

- Items are calculated on read (D81-03).
- Months, with quarters as sums of months (D81-05).

## Task 1: observation

Not possible: no authorized org has collaborative forecasts. The record
lists the public pages read instead and what an org would settle (G81-01 to
G81-03).

## Testing

- The view's arithmetic directly in SQL: a three-level hierarchy, two
  currencies, an omitted opportunity, adjustments at two levels, an
  adjustment where no opportunity is.
- Through the API: what each of five users reads, before and after
  adjustments; every refused write; Opportunity Read; the type switched off;
  quotas, periods and relationships.
- The load and the dry run; the page's state.
