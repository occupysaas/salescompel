# Change: plan-63-rollup-summary-fields

## Why

A roll-up summary field deployed from an org is kept today as a stored artifact: it has no column and no value, describe does not show it, and the dry run reports `rollup-not-live` as a blocker. Roll-ups are common in real orgs, and a master record that shows a wrong total, or none, breaks trust in every list view and report built on it.

## What Changes

Make a `COUNT`, `SUM`, `MIN` or `MAX` roll-up, with filters, over a custom master-detail relationship a real, read-only column on the master, of its result's kind (Number, Currency, Percent, Date, DateTime), with its definition in the field's options. `internal/metadata` derives and checks the definition. A new package `internal/rollup` sorts definitions into supported, unsupported (stored as today, with a reason) and invalid, checks filters with the list view's rules, and runs the recalculation job. `internal/records` locks the masters before a detail row is touched and writes the aggregate in the detail write's transaction, on create, update, upsert, reparent, delete, undelete and data loads, through REST, Collections, Composite and Bulk. A migration adds `sc_setup.rollup_jobs` with row-level security for job state, and the metadata worker runs job batches in turn with deploy jobs. A candidate endpoint `GET /services/data/v65.0/candidate/sobjects/{object}/rollups` reports each roll-up's definition and status. Deploy and retrieve handle `Summary` custom fields, `schema field create` and `schema inspect` handle roll-ups, the new `salescompel schema rollup recalculate` repairs or refreshes values, the dry run reports `rollup-not-live` only for roll-ups SalesCompel does not calculate, and the app shows the field read-only with a "Calculating" note. The [compatibility record](../../../docs/compat/plan-63-rollup-summary-fields.md) holds the documented statements and gaps G63-01…; the decisions D63-01… are in the [design](../../../docs/superpowers/specs/2026-12-13-plan-63-rollup-summary-fields-design.md) until the plan's last task moves them to the record.

## Capabilities

### New Capabilities

- `rollup-summary-fields` calculates roll-up summary fields on master records, keeps them right on every detail write, calculates existing records in a background job, and handles them in deploy, retrieve, the CLI, the dry run and the app.

## Impact

Adds a migration (`sc_setup.rollup_jobs`, numbered at merge), the `internal/rollup` package, roll-up code in `internal/metadata`, `internal/records`, `internal/metadeploy`, `internal/dryrun` and `cmd/salescompel`, a route and a runtime privilege entry in `internal/platform`, an operation in `api/candidate-openapi.yaml` and the Node contract, a note in the web app and its text in every locale catalog. `internal/soql`, `internal/reports` and `internal/policy` do not change, and no dependency is added. Roll-ups over a formula (Plan 61) or another roll-up, relative date filters, recalculation on a changed conversion rate and the order of execution (Plan 65) stay out of scope.

Open questions, taken as the design recommends until the maintainer confirms them in the pull request: Q63-01, the standard parent-child pairs (Account and Opportunity, Opportunity and its line items, Quote and its line items, Campaign and its members) stay out of this change; Q63-02, the existing opportunity roll-up (`rollUpOpportunity`) moves later, with Q63-01; Q63-03, the app gets no field editor, only the read-only field and the "Calculating" note.
