# Formula fields calculated

## Why

A formula field's definition is stored but its value is never served, and the dry run reports `formula-not-live` as a blocker. An org with formula fields can't move.

## What Changes

Calculate a formula field's value on every read with the formula engine: record reads, SOQL SELECT, WHERE and ORDER BY, parent paths, Composite, Bulk query, search results, list views and record pages. Describe it as a calculated, read-only field. Check formulas on deploy and on a new Setup page. Refuse deleting a field a formula field reads. Stop reporting `formula-not-live` for formulas the engine accepts; keep the others stored with a reason.

## Impact

No migration: a formula field stays a stored definition and its value is computed in the query. Existing stored formula fields become calculated on upgrade when the engine accepts them. New endpoints under `candidate/formulaFields`; their writes are applied by the metadata worker. The reference review, decisions and gaps are in the [compatibility record](../../../docs/compat/plan-61-formula-fields.md).
