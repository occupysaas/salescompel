# Design: plan-38-opportunities

The full approved design is
[Plan 38](../../../docs/superpowers/specs/2026-12-02-plan-38-opportunities-design.md).
The [compatibility record](../../../docs/compat/plan-38-opportunities.md)
provides the literal D38 values and evidence limits.

## Maintainer decisions (2026-12-02)

- Stages are fixed and served as read-only OpportunityStage rows. The app
  reads stage metadata and describe instead of embedding values.
- Opportunity hooks run before/after writes inside the records service's
  transaction. Every write surface, including future Bulk routing, must use
  that service. No database business-rule triggers are added.
- An actual stage change sets its probability unless the request explicitly
  supplies Probability. Same-stage writes preserve the current probability.
- IsClosed, IsWon and ForecastCategoryName are derived and read-only. The
  forecast-name restriction is a documented candidate divergence (G38-05).
- History records post-write snapshots on create and tracked changes, with
  the acting user/time. Client writes are forbidden and rollback is atomic.
- Account deletion is restricted while opportunities remain (G38-02,
  Plan 30); Opportunity deletion cascades contact roles and history and drops
  its shares. Contact deletion cascades its contact roles.
- Opportunity OWD falls back to `Edit` (D38-04). Existing NULL opportunity
  levels on shares/rules grant nothing; new rule levels default to `None`.
  D38-07 does not require an explicit OpportunityAccessLevel on share insert.
- Opportunity permissions follow the seeded-profile pattern: Standard User
  full CRUD, Read Only read, Minimum Access none, System Administrator via
  Modify All Data. Later-created profiles/permission sets receive no grants.
- History follows its opportunity's record and field access. Contact-role
  writes need Opportunity Edit and Contact Read. OpportunityStage is readable
  by API-enabled users.
- The path is an application record-page component, separate from stored
  layout JSON. Permission checks gate its actions. All text is localized.

## Sharing and upgrade boundaries

Opportunity's owner-based predicate applies through SOQL roots, relationship
queries, subqueries, semi-joins, aggregates and locators, as well as every
write/read API. AccountShare.OpportunityAccessLevel, account-owner role access
and account owner-rule levels grant child Opportunity access. Opportunity
read through record sharing grants implicit Account read. Delete retains
owner-level checks; Edit alone is insufficient. Contact roles/history follow
the parent; history also respects the parent field's read permission.

Upgrade tests compare new and pre-plan tenants: catalog, layout, grants,
stages and sharing column must converge without changing Account/Contact
access. Plan 30 also changes writes; the second plan to merge rebases. Plan
35 owns future editable stages. Plan 32 must route Bulk writes through the
service; Plan 37 can consume Opportunity for conversion.

## Validation and evidence

Tasks 2–7 add focused tests for migration, hook invariants, sharing, UI and
client assertion helpers. Full candidate acceptance and browser journeys run
only in GitHub Actions after the finished plan. Task 1 is docs only and runs
file-size and DCO checks. G38-03 requires later maintainer re-authentication
and observation; G38-04 records incomplete changelog access. No provisional
value is presented as an observed Salesforce contract.
