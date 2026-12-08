# Dry-run report

## Why

Someone thinking about moving a Salesforce org to SalesCompel needs to know, before loading anything, what would carry over, what would be kept but not run, and what would be lost. A missed blocker is worse than a missing feature, and the blocker counts are the demand data for the post-release roadmap.

## What Changes

Add `salescompel import dry-run`, which reads a Salesforce Data Export ZIP, a folder of CSV files or a SalesCompel bundle, plus an optional Metadata API ZIP. It validates the input, classifies every item as supported, stored not enforced, absent, inaccessible or unsupported with a severity of blocker, warning or info, and writes `report.json` and `report.md` with a verdict and an exit code. It defines version 1 of the SalesCompel bundle format. It reuses the Plan 35 validation engine in a read-only mode and writes nothing to the tenant.

## Impact

A new operator command, new packages `internal/bundle` and `internal/dryrun`, and a check entry point on the Plan 35 engine. No schema change. Loading data (Plan 45), writing bundles (Plans 46 and 47), connected extraction and an app page are outside this change. The [compatibility record](../../../docs/compat/plan-44-dry-run-report.md) gives the observation of the CLI exports, the decisions D44-01 to D44-21 and the gaps G44-01 to G44-07.
