# Plan 77 — Duplicate and matching rules: design

Brief: [docs/paths/plan-77-duplicate-rules.md](../../paths/plan-77-duplicate-rules.md).
Decisions, gaps and sources: [docs/compat/plan-77-duplicate-rules.md](../../compat/plan-77-duplicate-rules.md).

## Goal

Run duplicate rules when a record is saved: the standard rules a new
Salesforce org has, and the ones an org deploys. A save that matches an
existing record is refused or, for an alert, held until the caller accepts
it. Deploy, retrieve and the dry run treat the rules as applied.

## Shape

```
deploy ──check──▶ sc_setup.metadata_components (as before)
                         │ read once per catalog revision
save ─▶ validate ─▶ duplicate rules ─▶ write
                         │
            internal/duplicates: rules of the object
              ▸ values of the saved record (mapping, parent path)
              ▸ candidates: one SOQL query per matching rule
              ▸ compare each candidate, group by group
              ▸ Block / Alert + allowSave ─▶ DUPLICATES_DETECTED
```

### Storage (D77-01, D77-02)

Nothing new is stored. A deployed rule is already kept as a component and
returned on retrieve; the save path reads those rows. `duplicates.Load`
parses them and adds the standard rules, and keeps the result per tenant for
the catalog revision. Every deploy raises the revision in the transaction
that changes the components, so the cache needs no other invalidation. The
runtime login can already read the table.

The standard rules are code (`standard.go`). Storing them would need a
migration for existing tenants and a seed for new ones, and their criteria
use two comparisons a deployed rule can't name (email and website).

### The check (D77-03 to D77-15)

`records` calls `duplicates` from the `duplicate-rules` stage that Plan 65
left empty, before the stage's slots. The package doesn't import `records`:
the save passes the row and a function that runs SOQL as the user or
without sharing.

For each rule of the object, in order, and each of its matching rules:

1. Read the saved record's value for each item. On an edit, stop unless one
   changed.
2. Build the candidate query (`candidates.go`): one AND group per group of
   the filter logic, with a predicate per item that a duplicate must at
   least meet.
3. Compare each candidate (`check.go`, `methods.go`). A group holds when all
   its items match.
4. The first rule with a match decides (D77-10).

### Matching (D77-13)

`algorithms.go` holds the comparisons: edit distance, a keyboard-weighted
edit distance, Jaro-Winkler, a sound key, initials, acronym, word overlap
and a syllable alignment. `normalize.go` splits phone numbers, streets and
postal codes and strips company and name noise. `names.go` is a short list
of first-name variants. `methods_test.go` pins the examples the public
pages give.

### API (D77-07, D77-08)

`contract.APIError` gains `DuplicateResult`, which the REST and Composite
writers marshal as they do the other members; Collections and Composite Tree
build their error objects by hand and copy it. The request header becomes a
context value in the HTTP handler.

### Deploy and retrieve (D77-16 to D77-18)

`metadeploy/duplicate_rules.go` registers appliers for the three type names.
They parse with the same functions the save path uses, so a rule that
deploys is a rule that runs. `listMetadata`, describe and retrieve add the
standard rules.

### App (D77-20)

`api()` takes request headers and puts the duplicates on `ApiError`.
`FormState.save(allowDuplicates)` sends the header. `RecordForm` opens
`DuplicateDialog` (a `ModalShell` confirmation whose safe choice has focus)
and saves again when the user accepts.

## Not in this plan

Duplicate record sets and jobs, rule conditions, a match-key index, a Setup
page for the rules, and merging. The record lists them as gaps.
