# Change: plan-62-validation-rules

## Why

Validation rules deployed from an org, or written by a team new to Salesforce, are stored today but not enforced. A rule that looks active but lets bad records through on some write path breaks the trust the rest of the product depends on, and a migration must not silently stop enforcing rules.

## What Changes

Store rules in a catalog table and check them with the Plan 60 formula engine. Run every active rule on user creates and updates through REST, Composite, Collections, Bulk and the app, just before the row is stored, and refuse a failing save with `FIELD_CUSTOM_VALIDATION_EXCEPTION` and the rule's message and error location. Add `ISNEW`, `ISCHANGED` and `PRIORVALUE` for rules. Deploy and retrieve `ValidationRule` through the table, refuse field changes that would break a rule, report rules in the dry run, let data loads opt in, and add a Setup page to write, check, test and activate rules. The [compatibility record](../../../docs/compat/plan-62-validation-rules.md) holds the observed behavior, decisions D62-01… and gaps G62-01….

## Capabilities

### New Capabilities

- `validation-rules` stores, checks and enforces validation rules on record writes, and manages them through deploy, retrieve, the dry run, the loader and an admin page.

## Impact

Adds a migration (`sc_catalog.validation_rules`), the `internal/validation` package, write-function support and `EvalAll` in `internal/formula`, a check in the records write path, metadata deploy/retrieve changes, dry-run codes, a loader flag, internal API routes and a Setup area in the web app. Global variables (Plan 64), formula fields on records (Plan 61) and the full order of execution (Plan 65) stay out of scope.
