# Plan 62 — Validation rules enforced: design

Issue [#110](https://github.com/occupysaas/salescompel/issues/110). Brief: [docs/paths/plan-62-validation-rules.md](../../paths/plan-62-validation-rules.md). Builds on Plan 60 (`internal/formula`, merged in #126).

## Intent

Active validation rules become real: every save that breaks one is refused with the rule's message, whichever way the record arrives.

The first users are the maintainer's own team, selling SalesCompel, zeroauthy and signxline from a new org rather than a migrated one. They are new to Salesforce. So the rules they rely on will mostly be written in SalesCompel's own admin page, and that page has to be usable by someone who isn't a Salesforce expert. Teams that import a Salesforce org come second. For them, rules deployed from their org must behave as they did there, and a migration must not silently stop enforcing them (a roadmap anti-goal).

Success looks like this: someone writes "Close Date is required when Stage is Closed Won", checks it against existing opportunities, turns it on, and from then on the app, the API and bulk loads all refuse a bad opportunity with that message.

## Goals

1. Active rules run on every create and update a user makes through the record service: REST, Composite, Collections, Bulk and the app. That includes objects with no record hook. `salescompel load` follows "Data loads" below. ("Metadata-driven loads" in the brief means that loader.)
2. `ISNEW()`, `ISCHANGED(field)` and `PRIORVALUE(field)`, which only make sense on a write.
3. Failures use Salesforce's `FIELD_CUSTOM_VALIDATION_EXCEPTION`, with the rule's message and its error location: the top of the page, or a named field.
4. Partial success and all-or-none behave as documented when a rule fails some rows.
5. Deploy and retrieve of `ValidationRule`, including activation, with the formula engine's syntax check at deploy.
6. An admin page to list, create, edit, activate and test rules, with a syntax check as the user types.
7. "Test this rule against my records": before turning a rule on, show how many stored records it would reject, with examples.
8. Data loads skip rules by default, with a flag to run them. The dry run reports, for each active rule, how many exported rows it would reject.
9. The dry run stops reporting `validation-rule-inactive` for rules the engine accepts. Rules it refuses keep a blocker that names the reason.

## Non-goals

- **The full order of execution.** Plan 65 places rules relative to flows, triggers, duplicate rules and the rest. This plan runs rules at the point Salesforce does (after system validation and before-save work, before the row is stored), and leaves the slot for Plan 65.
- **Global variables** (`$User`, `$Profile`, `$Permission`, `$Setup`, …). Those are Plan 64. A rule that uses one is refused by the syntax check, stays stored but not enforced, and the dry run reports it. Bypass patterns like `$Profile.Name <> "System Administrator"` are common, so this gap is listed prominently.
- **Formula fields on records** (Plan 61). A rule can read another formula field through the engine's inlining (`Options.Formula`) once Plan 61 stores them. Until then, a rule that references a formula field is refused.
- Translation of rule messages, and the Tooling API.

## Anti-goals

- A migration that drops rules without saying so.
- A rule that is "active" in the UI but not enforced on some write path.
- A rule failure that aborts the caller's transaction in Postgres. The engine never raises, so a broken formula is a refused save with a clear error, not a 500.
- Historical data rejected on a migration load without the team having chosen it.

## Constraints

- Clean room (CLEAN_ROOM.md): behaviour comes from observing the reference org through public APIs, plus public documentation. The trial org expires 2027-01-03 and is a Base Edition trial (no custom objects). Task 1 observes on standard objects (Contact, Opportunity, Account).
- Plan 60's engine contract: `formula.Compile` at save time of the rule, `Eval` or `TableResolver` at write time, and no caller text in SQL.
- Web work follows `docs/ui-ux.md` (modals, closing rules, structure, accessibility).
- 500-line file limit. Migrations take their number at merge. Every commit is signed off.
- The CI database gate: no `t.Skip`, and no top-level test or fuzz name reused across packages.

## Approaches considered

| | Approach | Trade-off |
|---|---|---|
| **A (chosen)** | Check the record just before it is stored. Build the row as it would be saved (the old row, plus this change, plus what the before-save steps added) and run every active rule for the object in one `Eval` query. | Matches Salesforce's timing, so Plan 65 can put before-save flows in front without moving it. One extra query per save, one per batch for bulk. |
| B | Save first, check the stored row, and roll back to a savepoint on failure. | Sees exactly what landed, including defaults. But every failure costs a write and a rollback, and it runs later than Salesforce does, which Plan 65 would have to rework. |
| C | Compile rules into Postgres triggers. | Nothing could bypass it. But every rule change becomes a schema change, errors are hard to map back to messages and fields, it fits badly with shared tenant tables, and flows can't run in Salesforce's order later. Dropped. |

The maintainer chose A.

## Design

### Storage (my call)

Rules move from stored XML text into a catalog table, `sc_setup.validation_rules`, with row-level security and the same grants as the other catalog tables. Each row holds:

- tenant and object;
- `full_name` (`Object.Rule`);
- `active`, `description`, `formula`;
- `error_message`, and `error_display_field` (null means the top of the page);
- the compiled check's result: `accepted` and the problem text if refused;
- modified by and modified at.

The catalog snapshot (`metadata.Snapshot`) carries each object's active, accepted rules, compiled once per snapshot and not per write.

**Catalog changes (my call, following Salesforce):** deleting a field that any rule references, or changing its type in a way that breaks the rule, is refused with an error naming the rules. This applies to active and inactive rules alike. Renames update nothing automatically, because SalesCompel field API names don't change. The compile in the snapshot is the authority on whether a rule is enforced. The table's `accepted` column is a cache for listing, refreshed whenever the object's catalog changes and when the engine's function set grows. If the two disagree, the snapshot compile wins, and the page shows the refusal.

**Deploy and retrieve (my call, following Salesforce):** deploying a CustomObject is additive for rules. A rule left out of its `validationRules` is kept, and only destructive changes (or the page) delete it. Retrieve returns every rule in the table for the requested objects, including rules created on the page for standard objects that never had stored XML.

**Why a table and not the existing XML:** the admin page edits rules, and retrieve must return those edits. One source of truth means deploy writes the table, retrieve regenerates the `validationRules` children from it, and the page edits it. The stored XML index in `sc_setup.metadata_components` stops holding `ValidationRule` children. A migration copies the existing stored rules into the table, re-checks them, and keeps the ones the engine refuses as inactive-with-reason. Their `active` flag is preserved, so they come back when a later plan makes them valid.

### When rules run

**Which writes run rules (my call, following Salesforce):**
- **They run on:** user-initiated creates and updates of business objects, meaning standard sales objects and custom objects.
- **They don't run on** writes the system makes on its own:
  - lead convert's own update of the Lead;
  - quote sync's mirrored line and opportunity updates;
  - roll-up and total recalculations (`Opportunity.Amount`, campaign totals);
  - undelete;
  - setup objects (User, Group, PermissionSet, CurrencyType and the like).
- **Lead convert:** the Account, Contact and Opportunity it creates skip rules too. Salesforce's default is "Require Validation for Converted Leads" off. A gap records the missing org setting.
- **Where the check lives:** in `create` and `update` (the hooked and plain paths), not inside `insertRecord`/`updateRecord`, so the internal callers above stay exempt. A test lists each exempt path, so a new caller has to choose.

Rules run in the record service's write path, after:

1. field and type validation (`Validate`);
2. the object's before-save hook (system fields it fills in);
3. defaults on create.

and before the insert or update. This holds for every object. The plain path for objects without a hook must run the check too. That is a single shared function, so no write path is missed.

The row passed to `formula.Eval`:
- **Create:** the caller's values plus defaults and hook-added values.
- **Update:** the current row, read with the lock the update already takes, overlaid with the change and the hook-added values.
- **Related-record fields** (`Account.Industry`) are read through the engine's joins, ignoring sharing (D60-06).

All the object's active rules run in one query: one column per rule, and a row fails if any rule's value is `true`. **This extends Plan 60's engine (my call):**
- an `EvalAll` that takes several `*Checked` for one object;
- it accepts the records package's `database` interface (savepoints and nested transactions) as well as `pgx.Tx`.

The engine is SalesCompel's own, and Plan 61 needs the same thing. A runtime error in a rule (the engine's error flag) is a failure with a fixed message, unless Task 1 observes otherwise.

### `ISNEW`, `ISCHANGED`, `PRIORVALUE`

These become engine functions that are valid only when the formula is compiled for a validation rule (a new `formula.Options` context). They read the prior row, bound as extra columns next to the new values:
- `ISNEW()` is `true` on create.
- `ISCHANGED(f)` compares the old and new values of `f` with the engine's blank rules.
- `PRIORVALUE(f)` returns the old value. On create it returns the new value, if Task 1 confirms that's what Salesforce does.

Elsewhere, such as formula fields and the dry run's stored-record test, `ISNEW` and `ISCHANGED` are refused at compile time with the engine's observed message for a function used in the wrong context. Task 1 captures that message.

### Errors and partial success

- **Code and status:** `FIELD_CUSTOM_VALIDATION_EXCEPTION`, HTTP 400.
- **Message:** the rule's error message.
- **Fields:** the display field, if one is set.
- **Several failing rules:** they return several errors in Salesforce's order; Task 1 observes that order.
- **Collections, Composite and Bulk:** each failing row reports its errors. With all-or-none, every row in the batch is refused as documented. Bulk result files carry the message in the `sf__Error` column, in the format Bulk already uses.

### Data loads (`salescompel load`)

- **Default: rules don't run.** The loader replays an export as the truth (Plan 45), and old records can break today's rules.
- **Flag:** `--validation-rules=run` turns them on, and failing rows are reported like any other refused row.
- **Load guide:** says so, and points to the dry run's per-rule counts.
- **Where the flag lives:** it is load-wide and carried on `Principal` next to `Load` (my call), not on a per-object hook.

### Dry run

For each `ValidationRule` in the metadata:

- **The engine refuses it:** the item stays a blocker, `validation-rule-unsupported`, and names the engine's reason. Examples: an unsupported global, or a function from a later plan.
- **The engine accepts it, and the export holds rows of its object:** the dry run evaluates the rule over those rows in a read-only transaction with `Eval`. It reports a warning, `validation-rule-rejects-rows`, with the count and up to five example record IDs. If no row fails, it reports `supported`.
- **`validation-rule-inactive` disappears** for accepted rules.
- **Rows that need the prior row:** `ISNEW()` is treated as true, since a load creates records. A rule that uses `ISCHANGED` or `PRIORVALUE` is reported as "can't be tested against the export".

### Admin page (first Setup page in the app)

A Setup area reached from the app's navigation. **Who can manage rules (my call):** users with Modify All Data, the closest existing system permission. `internal/policy` has no Customize Application. A gap records adding it, which means a migration, permission-set and profile deploy and retrieve, and describe output. That is outside this short plan.

```
Setup › Objects › Opportunity › Validation rules
┌──────────────────────────────────────────────────────────────┐
│ [New rule]                                                   │
│ Name                     Active  Error location   Modified   │
│ Close_Date_Required        ✓     Close Date       today      │
│ Amount_Positive            –     Top of page      2026-12-10 │
└──────────────────────────────────────────────────────────────┘

Edit rule
  Name         [Close_Date_Required        ]
  Description  [Closed Won needs a close date ]
  Formula      ┌──────────────────────────────────────────┐
               │ AND(ISPICKVAL(StageName, "Closed Won"),  │
               │     ISBLANK(CloseDate))                   │
               └──────────────────────────────────────────┘
               ✓ Syntax OK   (or the engine's message, at its position)
  Error message  [Close Date is required for Closed Won]
  Show error at  (•) Field [Close Date ▾]  ( ) Top of page
  Active  [✓]
  [Test against records]  → "Would reject 3 of 1,204 opportunities: 006…, 006…, 006…"
  [Save]  [Cancel]
```

- **Syntax check:** runs on a short debounce through a check endpoint, which compiles without saving.
- **Test against records:** evaluates the rule over the object's stored rows with `TableResolver` in a read-only transaction, in pages. **It counts and links only records the admin can see (my call),** using the same sharing filter as list views. That way the test can't reveal records that are hidden from them. Related-field reads inside the formula still ignore sharing (D60-06), as at save time. It returns the total, the failing count, and up to 20 links to failing records, and runs under a time limit. `ISCHANGED` and `PRIORVALUE` can't be tested this way, and the page says so.
- **Save:** goes through the same storage path as deploy, so retrieve returns page edits.

The endpoints follow the app's existing internal API conventions. The builder picks the paths in the plan.

## What Task 1 observes (reference org, standard objects)

Through the Metadata API and REST, on Contact or Opportunity:
1. The error body for one failing rule, field-located and top-of-page: code, message and `fields`.
2. Several failing rules on one save: all reported or only the first, and in what order.
3. `ISNEW`, `ISCHANGED` and `PRIORVALUE` on create and update, including `PRIORVALUE` on create, and the compile error when they're used in a formula field.
4. How rules treat blank numbers: there is no blank option; it's observed through `ISBLANK` and arithmetic on blank fields.
5. A runtime error inside a rule (division by zero): does it pass, fail, or return a different error?
6. Collections with `allOrNone` true and false, and a Bulk 2.0 ingest with one failing row: the results.
7. Deploy-time errors for an invalid rule formula, and the messages for an unknown field and a wrong type.
8. Whether rules run on an update that changes no fields.

Anything not observable on the trial (for example, if Base Edition hides a feature) is recorded as a gap and follows the documentation.

## Left to the builder

Endpoint paths and handler layout; how the snapshot caches compiled rules; batching sizes for the dry run and the record test; the page's component structure within `docs/ui-ux.md`; exact new dry-run codes and texts (keeping the meaning above); the order of tasks in the plan.
