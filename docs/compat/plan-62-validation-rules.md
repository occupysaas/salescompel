# Plan 62 — Validation rules: observation and decisions

Status: 2026-12-13, final. Task 1 of
[Plan 62](../superpowers/plans/2026-12-13-plan-62-validation-rules.md) observed
the reference org and wrote D62-01…15 and G62-01…15; Tasks 2–9 built the
feature; Task 10 added D62-16…26, G62-16…21, the deviations, the tests and the
counts. Design in the
[spec](../superpowers/specs/2026-12-13-plan-62-validation-rules-design.md).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). Behavior was observed through
the Metadata API (deploy, destructive deploy, retrieve), the REST API
(sObject rows, Collections) and Bulk API 2.0, all with unmodified Salesforce
CLI commands. No CLI, plugin or library source was read.

- `observed`: captured from the reference org on 2026-12-13. The case id is
  in [`internal/validation/testdata/observed.json`](../../internal/validation/testdata/observed.json).
- `assumed`: a candidate choice. A gap says what would settle it.

## How it was observed

| Item | Value |
|---|---|
| Org | Reference trial org (`salescompel-reference-admin-fresh`), Base Edition, no custom objects |
| Client | `@salesforce/cli` 2.160.6: `sf project deploy start` (source format, API 65.0), `sf project retrieve start` (metadata format), `sf api request rest -i` (REST and Bulk 2.0 at `/services/data/v65.0`), `sf data delete record` |
| Running user | System Administrator profile |
| Probe | [`compat/probes/plan-62/`](../../compat/probes/plan-62/): scripts `s1`–`s8`, `cleanup.py`, `export.py` |
| Cases | 75, in `observed.json` (scrubbed; the raw captures stay private). `status` is the HTTP status for REST and Collections cases and null for deploy, retrieve and Bulk cases; deploy and retrieve cases carry the Metadata API result in `outcome` (`Succeeded`/`Failed`). The Bulk case's result-download statuses were not saved in this capture; the probe now records them in `body.resultStatus`. |

Each scenario deployed its rules as
`objects/<Object>/validationRules/<Name>.validationRule-meta.xml`, ran its
requests, and removed the rules with a destructive deploy. Rules were
deployed one per deploy where creation order mattered. Fixture records were
created before the rules, so an update could start from a row that already
broke a rule. Rules live on Contact and Opportunity; the probe uses standard
fields only, except two short-lived Opportunity fields for the field-change
cases (Contact has no free custom-field slot after Plan 60, G60-12).

## Observations

| Fact | Evidence |
|---|---|
| A failing rule gives HTTP 400 with a one-element array: `message` (the rule's message), `errorCode` `FIELD_CUSTOM_VALIDATION_EXCEPTION`, `fields` `["Phone"]` for a field-located rule and `[]` (present, empty) for top of page. Create and update look the same. | error-field, error-top, error-field-update, error-top-update |
| Every failing rule is reported, not just the first. | multi-all-fail, multi-some-fail, multi-update |
| Order: rules with an error field first, then top-of-page rules; within each group, by rule name. Not by creation order, message or field. | multi-order (six rules separating the four candidate orders), multi-all-fail, blank-closed-won |
| The REST message is HTML-escaped: `<b>Close</b> & date "quoted"` comes back as `&lt;b&gt;Close&lt;/b&gt; &amp; date &quot;quoted&quot;`. Retrieve returns the message as stored, unescaped. | error-message-markup, retrieve-order |
| Rules run on every update, including an empty body and one that sets a field to its stored value. A row that already breaks a rule can't be saved again. | noop-update, noop-update-empty |
| `ISNEW()` is true on create and false on update. | isnew-create, isnew-update |
| `ISCHANGED` is false on create; false for same value, blank→blank and blank→`""`; true for value→other, value→blank, blank→value, and a change of letter case only (`Buyer`→`BUYER`). Works on picklists directly. | ischanged-* |
| `PRIORVALUE(f)` gives the stored value on update, and **the new value on create** (`PRIORVALUE(Title) = "X"` refuses a new contact with Title X; `ISBLANK(PRIORVALUE(Title))` passes it). | priorvalue-update, priorvalue-on-create, priorvalue-on-create-blank, priorvalue-update-from-blank |
| `TEXT(PRIORVALUE(LeadSource)) = "Web"` and `ISPICKVAL(PRIORVALUE(LeadSource), "Web")` work. `PRIORVALUE(LeadSource) = "Web"` deploys, but did not fire when the stored value was Web. | priorvalue-picklist, priorvalue-picklist-ispickval, deploy-priorvalue-picklist-bare, priorvalue-picklist-bare |
| In a formula field, `ISNEW`, `ISCHANGED` and `PRIORVALUE` are refused: "Function ISNEW may not be used in this type of formula" (same text with the function name). | isnew-in-field, isnew-in-field-ischanged, isnew-in-field-priorvalue |
| Blank `Amount`: `Amount < 0`, `NOT(Amount >= 0)`, `Amount = 0`, `Amount + 1 = 1` and `Amount <> 5` all pass (do not fire). `ISBLANK`, `ISNULL` and `BLANKVALUE(Amount, -1) < 0` fire. Zero is a value (`Amount = 0` and `Amount + 1 = 1` fire). Blank text: `NextStep = ""`, `LEN(NextStep) = 0` and `NextStep <> "x"` fire. | blank-amount-blank, blank-amount-zero, blank-amount-five, blank-closed-won |
| A related field through a blank lookup reads blank (`ISBLANK(Account.Name)` fires with no AccountId). A parent picklist works in `ISPICKVAL(Account.Industry, …)`; `Account.Industry = "Banking"` is refused at deploy with the picklist message. | blank-lookup, crossobject-parent-field |
| A runtime error fails the rule: `FIELD_CUSTOM_VALIDATION_EXCEPTION`, message `Validation Formula "<RuleName>" Invalid (<reason>)`, `fields` the rule's error field. Other rules still run and report; the error takes the rule's place in the order. | runtime-div-zero, runtime-literal, runtime-with-other-rule, runtime-sqrt-negative, runtime-value-text |
| Reasons seen: `Division by zero`; for `SQRT(-4)`, `Character N is neither a decimal digit number, decimal point, nor "e" notation exponential mark.`; for `VALUE("abc")`, `The value 'null' is not a valid number.` Division by a blank number is blank, so the rule passes. `1/0 > 0` deploys and fails every save. | runtime-* |
| Collections, `allOrNone: false`: HTTP 200; each row reports alone; failing rows carry `errors[]` with `statusCode` (not `errorCode`), `message`, `fields`, in the same order as REST; a failing create row has no `id`, a failing update row keeps its `id`. | collections-allornone-false-create, collections-allornone-false-update |
| Collections, `allOrNone: true`: HTTP 200; failing rows keep their rule errors; every passing row gets `ALL_OR_NONE_OPERATION_ROLLED_BACK`, "Record rolled back because not all records were valid and the request was using AllOrNone header", `fields: []`. Nothing is saved. | collections-allornone-true-create, collections-allornone-true-update |
| Bulk 2.0: the job completes (`JobComplete`, 3 processed, 2 failed). `sf__Error` holds each error as `CODE:message:field --`, concatenated with no separator; a top-of-page error has an empty field (`CODE:message:--`). | bulk-insert-two-failing |
| Deploy errors are component failures with problem type `Error` and verbatim text: "Syntax error.  Missing ')'" (two spaces), "Syntax error. Extra ')'", "Field NoSuchField__c does not exist. Check spelling.", "Unknown function FOO. Check spelling.", "Formula result is data type (Text), incompatible with expected data type (true or false).", "Incorrect parameter type for operator '>'. Expected Text, received Number", "Incorrect parameter type for function 'ISPICKVAL()'. Expected Picklist, received Text", the picklist message, and "In field: fieldName - no CustomField named Contact.NoSuchField__c found" for a bad error field. Line and column point at the metadata element (3:22), not into the formula. | deploy-* |
| An inactive rule with a syntax error is refused the same way. A rule using `$User` deploys. | deploy-inactive-invalid, deploy-global-user |
| Deleting a custom field a rule reads is refused: "This custom field is referenced elsewhere in salesforce.com. : Validation Rule - P62_Ref_Rule." No error code. | deploy-delete-referenced |
| Changing a referenced Number field to Text is refused with "Cannot change type due to existing data", even with no records. The same change succeeds once the rule is gone. A scale change (Number(10,0) to Number(12,2)) is allowed. | deploy-retype-referenced, deploy-retype-referenced-empty, deploy-retype-unreferenced, deploy-rescale-referenced |
| Retrieve lists `validationRules` by full name (Alpha, Mid, Zeta; created Zeta, Alpha, Mid), between `sharingModel` and `webLinks`. Child order: `fullName`, `active`, `errorConditionFormula`, `errorDisplayField`, `errorMessage`. | retrieve-order |

## Decisions

| ID | Question | Decision | Basis |
|---|---|---|---|
| D62-01 | Error body | HTTP 400, array of `{message, errorCode: "FIELD_CUSTOM_VALIDATION_EXCEPTION", fields}`. `fields` is `[display field]`, or `[]` for top of page (never omitted). Same on create and update. Collections use `statusCode` in place of `errorCode`. | observed (error-field, error-top) |
| D62-02 | Several failing rules | Report all of them. Order: rules with an error field, then top-of-page rules; each group sorted by rule name. The sort is by name only; case and non-ASCII ordering are G62-07. | observed (multi-*) |
| D62-03 | Message text | The REST sObject body carries the message HTML-escaped: `&`, `<`, `>`, `"` become `&amp;`, `&lt;`, `&gt;`, `&quot;` (observed). Storage and retrieve keep it raw (observed). Collections, Bulk and the other composite APIs escape it the same way, and the rules page shows it raw as text (both assumed; only plain messages went through Collections and Bulk, G62-11). Plan Task 4's `TestMessageVerbatim` must expect the escaped form on the REST wire. Built: one escaper (`contract.APIError.WireMessage`) serves REST, Collections, sObject Tree and Bulk `sf__Error`; runtime-error messages are not escaped. The internal rules API and the Setup page carry the message raw. | observed (error-message-markup, retrieve-order); Collections, Tree, Bulk and page assumed |
| D62-04 | `ISNEW`, `ISCHANGED` | `ISNEW()` is true only on create. `ISCHANGED` is false on create; on update it compares old and new with blank and empty text equal and text case-sensitive; picklists compare directly. | observed |
| D62-05 | `PRIORVALUE` on create | Returns the new value (as if nothing changed). | observed (priorvalue-on-create, priorvalue-on-create-blank) |
| D62-06 | `PRIORVALUE` on a picklist | Accepted in `TEXT()` and `ISPICKVAL()`. A bare `PRIORVALUE(picklist) = "x"` deploys on Salesforce but never fired; SalesCompel refuses it with the picklist message, so a rule that never fires can't be written by mistake. A deployed one is stored but not enforced, and the dry run reports it. | observed; refusal assumed (G62-08) |
| D62-07 | Write functions outside a rule | `ISNEW`, `ISCHANGED` and `PRIORVALUE` outside the validation context are refused with "Function <NAME> may not be used in this type of formula". | observed (isnew-in-field*) |
| D62-08 | Blank handling | Rules compile with blank-as-blank (no option exists). A comparison or arithmetic with a blank number is blank, `NOT` of blank is blank, and a rule whose result is blank passes. Blank text equals `""`. A blank lookup gives blank parent fields. This is the engine's `BlankAsBlank` (D60-11), plus: a rule fires only when its value is exactly true. | observed (blank-*) |
| D62-09 | Runtime error | The rule fails. Message `Validation Formula "<RuleName>" Invalid (<reason>)`, the rule's error field, its normal place in the order; other rules still run. Built: `<reason>` is always `Error evaluating formula`, because the engine reports only that an error happened, not which one; Salesforce's `Division by zero` and the other reasons are not reproduced (G62-13). Not a 500, and the transaction survives. | observed (runtime-*); reason text SalesCompel's |
| D62-10 | No-op updates | Rules run on every update, including an empty body and unchanged values. | observed (noop-update, noop-update-empty) |
| D62-11 | Collections | Per-row results with HTTP 200. With `allOrNone: true`, passing rows get `ALL_OR_NONE_OPERATION_ROLLED_BACK` with the observed message and `fields: []`; failing rows keep their rule errors. Failing create rows have no `id`; update rows keep theirs. Built: rules run once per row (one `Enforce` call and one query per row), not once per batch (D62-18). | observed (collections-allornone-*) |
| D62-12 | Bulk 2.0 | Failing rows go to `failedResults`; `sf__Error` is each error as `CODE:message:field --` joined with nothing between, the field empty for top of page. | observed (bulk-insert-two-failing) |
| D62-13 | Deploy errors | Rule syntax and type errors fail the component with problem type `Error`, the engine's message where it matches the observed texts above, and nothing is stored. Inactive rules are checked too. A bad error field fails with "In field: fieldName - no CustomField named <Object>.<Field> found". Positions are SalesCompel's own (G62-06). Globals deploy on Salesforce; SalesCompel stores the rule but doesn't enforce it until Plan 64 (G62-01). Built: a rule refused only for a later-plan feature (a global, a formula field, a function the engine lacks) is stored with an `Info` problem; any other compile error fails the component (D62-19). | observed (deploy-*) |
| D62-14 | Field changes under a rule | Deleting a referenced field is refused. Deploy uses the observed text, "This custom field is referenced elsewhere in salesforce.com. : Validation Rule - <Rule>." (one rule observed; several are listed comma-separated, assumed). The Metadata deploy returns no error code. The admin API's `FIELD_INTEGRITY_EXCEPTION`, with the rules named as `Object.Rule`, is SalesCompel's own choice, not observed behavior. Built: there is no admin HTTP route that deletes a field or object, so the only production path is destructive deploy, which fails the component with the observed text; `validation.GuardFieldDelete` returns it as `FIELD_INTEGRITY_EXCEPTION` with short rule names (not `Object.Rule`), several in case-folded name order, comma-separated. Type changes: SalesCompel's deploy already refuses every change to an existing field's type, length, precision or scale, referenced or not, with "SalesCompel cannot change <property> on an existing field yet". That is stricter than Salesforce, which allowed the scale change (D62-22, G62-09). | observed (deploy-delete-referenced, deploy-retype-*); refusal texts and admin code SalesCompel's |
| D62-15 | Retrieve order | `validationRules` children sorted by full name; children of each rule in the order `fullName`, `active`, `description` (assumed, G62-14), `errorConditionFormula`, `errorDisplayField`, `errorMessage`. | observed (retrieve-order) |
| D62-16 | Where rules run | Inside `insertRecord` and `updateRecordFrom`, the two functions every create and update reaches, plain or hooked: after field validation, defaults and before-save hooks, on the merged row (old row + change + hook values), just before the row is stored. Only the fields the rules read are passed to the engine. Every system write opts out: lead convert, quote sync and mirror, undelete and setup-object writes run under `withoutRules`; hook-made writes (roll-ups, totals, line items, files) are marked `systemWriteKey`, which implies it. Loads skip rules unless `--validation-rules run` (D62-23). | spec placed the check in `Create`/`Update` (deviation 1) |
| D62-17 | Storage | `sc_catalog.validation_rules` (tenant, object, name, active, description, formula, message, display field, modified by/at), row-level security, readable by the records role. Whether a rule is accepted is computed by compiling against the current catalog snapshot when rules are read, and cached per tenant and catalog revision; it is not a column. Description ≤ 1000 and formula ≤ 3900 characters (D60-10). Names are unique per object case-insensitively. | spec said `sc_setup` and an `accepted` column (deviations 2, 3) |
| D62-18 | Rule evaluation per write | One query per row evaluates every active rule of the object (`formula.EvalAll`). Collections, Composite and Bulk call it once per row, so a batch of N rows costs N rule queries. | plan asked for one call per batch (deviation 4) |
| D62-19 | Deploy | `ValidationRule` members (embedded `validationRules` in `objects/<Object>.object`) and `CustomObject` deploys go through the rule table. A CustomObject deploy adds and updates rules and never deletes them; destructive changes delete them, and a missing member only warns. A missing `<active>`, a bad API name, an empty message or an over-long field fails the component. Rules refused only for later-plan features are stored with `Info`; other compile errors fail the component and store nothing. Field and object deletes are rechecked against a fresh snapshot inside the apply transaction, so a rule saved after preflight still protects its field. Deleting an object removes its own rules and is refused when another object's rule reads its fields. | Tasks 5, 6 |
| D62-20 | Retrieve and list | Retrieve rebuilds the `validationRules` children from the table, sorted by full name, children in D62-15 order, honouring member selection; stale rule children left in an object's stored text are dropped. `listMetadata` reads the table (G62-18). | Task 6 |
| D62-21 | Migration 0026 | Moves stored `ValidationRule` components whose object is in the catalog into the table, keeping `active` and modification data; malformed components and rules on unmodelled objects stay as stored text (G62-19). Refused rules are kept, not deactivated: the compile decides enforcement. | Task 3 |
| D62-22 | Field changes | Every type, length, precision and scale change of an existing field is refused by deploy, rule or not (an existing Plan 35 restriction). No separate retype guard was added. | stricter than Salesforce (G62-09) |
| D62-23 | Loads | `salescompel load --validation-rules` takes `skip` (the default) or `run`; any other value is a usage error. `run` sets the principal's `LoadValidationRules`, and refused rows are reported like other row failures. | Task 7 |
| D62-24 | Dry run | Each active rule is compiled against the catalog plus the package's new fields. Refused → `validation-rule-unsupported` blocker with the first problem. Accepted → evaluated over the exported rows in batches of 500 per rule, read-only: rows that fail give `validation-rule-rejects-rows` (Warning) with the count, up to five source ids and a not-evaluated count for rows whose cells the rule reads but can't convert. Inactive rules are `config-stored`, Supported/Info. Untestable rules: G62-20. `validation-rule-inactive` is gone. | Task 7 |
| D62-25 | Internal API | `/services/data/v65.0/candidate/validationRules`: list (by object), get, create, PATCH (merge; a changed name or object renames in one transaction), delete, `/check` (syntax and type problems with line and column, nothing saved) and `/test`. Rules refused only for later-plan features are saved with `accepted: false` and the problem; other problems return 400 `{message, problems}`. `/test` evaluates stored rows visible to the caller (the list-view sharing predicate, plus an object read check), pages of 500, counts runtime errors as failing, returns at most 20 `{id, name}`, refuses `ISCHANGED`/`PRIORVALUE` with 400, and answers 503 `REQUEST_RUNNING_TOO_LONG` after a 30 s whole-run deadline (G62-21). Messages are returned raw. | Task 8 |
| D62-26 | Setup page | A new Setup area lists objects and each object's rules (name, active, error location, modified), with a full-page editor that checks syntax 400 ms after typing stops, shows problems at line and column, tests the rule, and saves through the API. The Setup nav item appears when one probe `GET …/validationRules?object=Account` per session returns 200; a 403 or any error hides it. There is no permissions endpoint to ask instead. | Task 9 |

## Gaps

| ID | Gap | Status |
|---|---|---|
| G62-01 | Global variables (`$User`, `$Profile`, `$Permission`, `$Setup`, …) wait for Plan 64. Salesforce deploys such a rule (observed, deploy-global-user); that it enforces it at save time is general knowledge, not observed here (assumed); SalesCompel stores them, doesn't enforce them, and the dry run reports them as blockers. Bypass rules like `$Profile.Name <> "System Administrator"` are common. | open (Plan 64) |
| G62-02 | No Customize Application permission. Rules are managed by users with Modify All Data: the internal API returns 403 `INSUFFICIENT_ACCESS` without it, and the Setup page is shown only to those users (D62-26). Adding the permission needs a migration, permission-set and profile deploy and retrieve, and describe output. | open |
| G62-03 | The org setting "Require Validation for Converted Leads" is missing. Lead convert never runs rules (Salesforce's default, setting off). Lead convert was not probed. | open |
| G62-04 | Formula fields wait for Plan 61. A rule that reads a formula field is refused until Plan 61 stores them. | open (Plan 61) |
| G62-05 | Public documentation was not read: `developer.salesforce.com` returned 403 to the fetcher and `help.salesforce.com` serves a page shell (as in G60-01). Every decision rests on observation. | open |
| G62-06 | The Metadata API gives no position inside a formula (line 3, column 22 is the metadata element). SalesCompel's line and column are its own. | open |
| G62-07 | Name ordering was observed with ASCII names that differ in the first letter. Case sensitivity and non-ASCII order are unobserved; SalesCompel sorts case-insensitively by name, then by exact name. | open (assumed) |
| G62-08 | A bare `PRIORVALUE(picklist) = "text"` deploys on Salesforce but did not fire; why is unobserved. SalesCompel refuses it (D62-06). | open |
| G62-09 | Only Number→Text was observed for a type change, and Salesforce's message talks about data rather than the rule. Salesforce allowed a scale change under a rule (deploy-rescale-referenced); SalesCompel refuses every type, length, precision and scale change to an existing field, rule or not (D62-22), so neither the observed text nor the allowed rescale is reproduced. Lifting that restriction needs a recompile check against the rules. | open |
| G62-10 | No custom objects in this edition. Behavior on custom objects is assumed identical to Contact and Opportunity. | open |
| G62-11 | Composite (`/composite`), Composite Graph, sObject Tree, the Bulk 1.0 API and the Lightning UI were not probed. Their per-row bodies are assumed to carry the same errors as REST and Collections. Escaping in Bulk `sf__Error` for a message with markup is unobserved. | open |
| G62-12 | The Opportunity custom fields `P62_Ref__c` and `P62_Ref2__c` stay in the deleted-fields list for about 15 days, using two slots. | open |
| G62-13 | Runtime-error reason texts. SalesCompel uses `Error evaluating formula` for every runtime error, including the three observed reasons (`Division by zero`, the `SQRT` number-format text, the `VALUE` text), because the engine evaluates in SQL and reports only an error flag. The frame `Validation Formula "<Rule>" Invalid (…)`, the error field and the order match. The platform tests substitute the reason when comparing with the observed bodies. | open |
| G62-14 | No probed rule had a description, so the position of `<description>` in retrieve output is assumed (after `active`, as in the source-format files). | open |
| G62-15 | Rules on delete and undelete were not probed. Salesforce runs rules on create and update only; undelete is exempt per the spec. | open (assumed) |
| G62-16 | The formula parser stops at the `$` of a global reference. A rule that uses a global is reported only as "Global references are not supported yet", so any other error in the same formula is hidden until Plan 64 parses globals; deploy stores such a rule with an `Info` problem. | open (Plan 64) |
| G62-17 | Retrieve differs from the observed XML in two cosmetic ways. In a retrieve of a whole object that also has `webLinks` from stored text, `validationRules` can follow `webLinks` (Salesforce puts it before). The serializer may write quotes, apostrophes and tabs as numeric character references where Salesforce writes `&quot;` or the raw character. The decoded values are the same, and a retrieved rule redeploys unchanged. D62-15 (rule order and child order) holds. | open |
| G62-18 | `listMetadata` for `ValidationRule` has no rule id and no separate creation data: `id` is empty, and `createdDate` and `createdById` repeat the last modification. | open |
| G62-19 | Rules on standard objects SalesCompel doesn't model (Case, …) are stored as metadata text, like those objects' fields, and are listed, retrieved and deleted, but never enforced (the object has no records). The dry run reports each active one as a `validation-rule-unsupported` blocker naming the missing object. Migration 0026 moves only rules whose object is in the catalog. | open |
| G62-20 | The dry run can't test two kinds of accepted rule against the export: rules using `ISCHANGED` or `PRIORVALUE` (there is no prior row), and rules that read a parent field (exported lookups hold source-org ids, so a parent read is always blank). Both are reported as Supported/Info, "This rule can't be tested against the export". A row the rule errors on counts as rejected. | open |
| G62-21 | The rule test on the Setup page stops after 30 s for the whole run and answers 503 `REQUEST_RUNNING_TOO_LONG`; very large objects can't be tested in one go. | open |
| G62-22 | Rules on setup objects (User, Group, PermissionSet, CurrencyType and the rest of `metadata.IsSetupObject`) aren't enforced, because setup writes are exempt from rules. `validation.Check` adds the deferred problem `setup-object`, "Validation rules on setup objects aren't enforced yet.": deploy stores the rule with that `Info` message, the rules API reports `accepted: false` with it, enforcement never loads the rule, and the dry run reports `validation-rule-unsupported` (Blocker). Salesforce runs rules on User; that is unobserved here. | open |

## Deviations from the plan and the spec

1. **Where rules run.** The spec runs the check in the records service's
   create and update. It runs inside `insertRecord` and `updateRecordFrom`
   instead (D62-16), so no user write path can miss it, plain or hooked. The
   cost is that every system write must opt out explicitly; each exemption has
   a case in `TestSystemWritesExempt`.
2. **Table schema.** `sc_catalog.validation_rules`, not `sc_setup` (the
   records role reads it at save time).
3. **No `accepted` column.** Acceptance is computed from the current snapshot
   when rules are read (D62-17).
4. **One `Enforce` per row** for Collections and Bulk, not per batch (D62-18).
5. **Runtime-error reason** is always `Error evaluating formula`, not the
   observed `Division by zero` (D62-09, G62-13).
6. **Field changes.** The spec allows a compatible type change under a rule;
   SalesCompel refuses every type, length, precision and scale change, and its
   refusal text is its own, not "Cannot change type due to existing data"
   (D62-14, D62-22, G62-09). The admin refusal code `FIELD_INTEGRITY_EXCEPTION`
   exists only in `validation.GuardFieldDelete`; no admin HTTP route deletes
   fields, and rules are named by short name, not `Object.Rule`.
7. **`validation.Save`** takes the snapshot and returns the compile problems
   with the stored rule, so deploy and the API can store rules refused for
   later-plan features and decide the rest themselves.
8. **Rules on unmodelled standard objects** stay as stored text and are not
   enforced (G62-19).
9. **Dry run.** Parent-path and `ISCHANGED`/`PRIORVALUE` rules are reported
   as untestable (G62-20); rules are evaluated per rule, not per object, so
   unread bad cells don't stop a rule.
10. **Rule test.** `/test` runs under its own 30 s whole-run deadline (not the
    15 s request bound) and answers 503 when it runs out (G62-21).
11. **Setup visibility** is a 200/403 probe of the rules list (D62-26).
12. **Messages in the rules API are raw**; D62-03 escaping applies only to
    record-save errors.
13. **Acceptance step placement.** The acceptance step
    `validation-rules/enforced` is registered in the oauth gate (it runs at
    the end of `metadataFlows`), not the api gate the plan named, because
    `candidate-oauth-worker.ts` is at the 500-line limit.
14. **Setup objects.** Rules on setup objects are stored but not enforced
    (G62-22); the spec's exemption of setup writes is kept and made visible.

## Tests

Main tests per area (Go unless marked):

| Area | Tests |
|---|---|
| Formula engine (`internal/formula`) | `TestWriteFunctionsNeedValidationContext`, `TestWriteFunctions`, `TestWriteFunctionsRejectFormulaField`, `TestEvalAllOneQuery`, `TestEvalAllSavepointTx`, `TestEvalAllRejectsTooManyParameters` |
| Storage, compile, cache (`internal/validation`) | `TestSaveListDelete`, `TestSaveBumpsRevision`, `TestCacheFollowsRevision`, `TestCheckRefusesGlobals`, `TestCheckRefusesUnknownField`, `TestReferencing`, `TestValidationRuleNameOrder`, `TestValidationRelationshipReferences`, `TestDeferredFeature`, `TestDeleteReferencedFieldRefused` |
| Migration (`internal/migration`) | `TestValidationRulesMigration` |
| Enforcement (`internal/records`) | `TestPlainPathObjectEnforced`, `TestRuleRunsOnMergedRow`, `TestInactiveAndRefusedRulesIgnored`, `TestRuleRuntimeErrorKeepsTx`, `TestLoadSkipsRulesUnlessAsked`, `TestSystemWritesExempt`, `TestRuleQueryCount`, `TestRuleSeesBeforeHookValues`, `TestRuleHookValueTypes` |
| Wire responses (`internal/platform`) | `TestRuleRefusesCreate`, `TestRuleRefusesUpdate`, `TestRuleBlankLookup`, `TestMessageVerbatim`, `TestNoopUpdate`, `TestMultipleRulesOrder`, `TestCollectionsAllOrNone`, `TestBulkRowFailure`, `TestRuleRuntimeResponses`, `TestTreeRuleMessage`, `TestCollectionsRuleUpsertFailure` |
| Field and object deletes (`internal/metadeploy`) | `TestDeployDeleteReferencedFieldRefused`, `TestTypeChangeBreakingRuleRefused`, `TestTypeChangeKeepingRuleAllowed`, `TestDeployDeleteObjectRuleDependencies`, `TestDeleteUnreferencedFieldAllowed`, `TestDeployDeleteUncompiledRuleLookup`, `TestDeployDeleteFieldRuleSavedAfterPreflight` |
| Deploy and retrieve (`internal/metadeploy`) | `TestDeployCreatesRules`, `TestDeployIsAdditive`, `TestDestructiveDeletesRule`, `TestDeploySyntaxErrorObserved`, `TestDeployUnsupportedStored`, `TestDeployRuleObservationOutcomes`, `TestRetrieveReturnsPageRules`, `TestRetrieveRuleIgnoresMigratedRemainder`, `TestValidationRuleMemberFromObjectFile`, `TestDeployRuleLimitsPerComponent`, `TestStoredCaseValidationRule`, `TestPostDestructiveRemovesNewRule`, `TestRetrieveRoundTrip` |
| Dry run and loads | `TestDryRunUnsupportedRule`, `TestDryRunRejectsRows`, `TestDryRunCleanRuleSupported`, `TestDryRunChangeFunctionsUntestable`, `TestDryRunRuleSkipsInvalidValues`, `TestDryRunParentReadUntestable`, `TestDryRunRuleOnUnmodelledObject`, `TestDryRunRuleIgnoresUnreadCells`, `TestDryRunWritesNothing` (platform); `TestDryRunRuleCells`, `TestDryRunNewParentUnavailable`, `TestDryRunRuleClearsDeployPosition` (dryrun); `TestLoadValidationRulesPrincipal` (load); `TestLoadFlag` (cmd) |
| Internal API (`internal/platform`) | `TestRulesAPIRequiresModifyAllData`, `TestRulesAPICRUD`, `TestRulesAPISyntaxProblems`, `TestRulesAPICheck`, `TestRulesAPITestRefusesChangeFunctions`, `TestRulesAPITestCountsVisibleOnly`, `TestRulesAPITestPagesAndCountsErrors`, `TestRulesAPITestTimeout`, `TestRulesAPITestRunDeadline`, `TestRulesAPITestClientCancel`, `TestRulesAPIRenameCaseAndObject`, `TestOpenAPIDescribesRules` |
| Setup page (web, Node test runner) | `web/test/validation-rules.test.ts` (20 tests: list and editor state, debounced check, stale answers, rename, delete confirmation, access probe, `usesPriorValue`, no `v-html`) |
| Acceptance (Node, oauth gate) | `validation-rules/enforced` in `compat/clients/node/src/candidate-validation-rules-steps.ts`, against the candidate: deploys two rules on Contact through the Metadata API, then checks the REST create refusal (D62-01/02/03), Collections `allOrNone` (D62-11), a Bulk 2.0 ingest (D62-12), retrieve (D62-03, D62-15) and the destructive deploy, and cleans up. Its response checks are unit-tested in `compat/clients/node/test/candidate-validation-rules-steps.test.ts`. |

Coverage of the `observed.json` cases. A case is "by id" when a test loads it
from the corpus and compares with its recorded body or problem; "by behaviour"
when a test asserts the same behaviour with its own fixture.

| Cases | Test | How |
|---|---|---|
| error-field, error-top | `TestRuleRefusesCreate` | by id |
| error-field-update, error-top-update | `TestRuleRefusesUpdate` | by id |
| error-message-markup | `TestMessageVerbatim`, `TestTreeRuleMessage` | by id |
| blank-lookup | `TestRuleBlankLookup` | by id |
| noop-update, noop-update-empty | `TestNoopUpdate` | by id |
| multi-all-fail, multi-some-fail, multi-update, multi-order | `TestMultipleRulesOrder` | by id |
| collections-allornone-{false,true}-{create,update} (4) | `TestCollectionsAllOrNone` | by id |
| bulk-insert-two-failing | `TestBulkRowFailure` | by id |
| runtime-div-blank, runtime-div-control, runtime-div-zero, runtime-literal, runtime-with-other-rule, runtime-sqrt-negative, runtime-value-text | `TestRuleRuntimeResponses` | by id, reason replaced (G62-13) |
| deploy-bad-display-field, deploy-inactive-invalid, deploy-picklist-bare, deploy-syntax-extra-paren, deploy-syntax-missing-paren, deploy-unknown-field, deploy-unknown-function, deploy-unknown-standard-field, deploy-wrong-type-argument, deploy-wrong-type-operand, deploy-wrong-type-result | `TestDeploySyntaxErrorObserved` | by id (every ValidationRule case with a component failure) |
| deploy-global-user | `TestDeployUnsupportedStored` | by id |
| deploy-isnew-in-rule, deploy-priorvalue-picklist-bare | `TestDeployRuleObservationOutcomes` | by id |
| retrieve-order | `TestRetrieveReturnsPageRules` | by id |
| isnew-in-field, isnew-in-field-ischanged, isnew-in-field-priorvalue | `TestWriteFunctionsNeedValidationContext` | by id |
| deploy-delete-referenced | `TestDeployDeleteReferencedFieldRefused`, `TestDeleteReferencedFieldRefused` | by behaviour (same text) |
| deploy-retype-referenced, deploy-retype-referenced-empty, deploy-retype-unreferenced, deploy-rescale-referenced | `TestTypeChangeBreakingRuleRefused`, `TestTypeChangeKeepingRuleAllowed` | by behaviour; SalesCompel refuses all four (D62-22) |
| isnew-create, isnew-update, ischanged-* (10), priorvalue-* (8), noop-update-ischanged | `TestWriteFunctions` | by behaviour (D62-04, D62-05, D62-06) |
| blank-amount-blank, blank-amount-five, blank-amount-zero, blank-closed-won, error-field-pass, crossobject-parent-field, runtime-literal-deploy | none in Plan 62 | not asserted directly: they rest on the Plan 60 engine's blank-as-blank evaluation (D60-11) and picklist refusal, which Plan 62 reuses unchanged; runtime-div-blank (`TestRuleRuntimeResponses`) is the one blank case checked end to end |

## Counts

- Corpus: 75 cases (50 REST and Collections, 23 deploy, 1 Bulk, 1 retrieve).
  42 are asserted by id, 26 by behaviour, and 7 are not asserted directly.
- Decisions D62-01…26; gaps G62-01…21, all open.
- Acceptance: one new required oauth step, `validation-rules/enforced`.

## Cleanup

On 2026-12-13, after each script and at the end, `cleanup.py` deleted every
tracked record, rule and field and printed the org state. Final state:
the state file lists no records, rules or fields; `SELECT COUNT()` is 0 for
Contact, Opportunity and Account; the Tooling query
`SELECT ValidationName FROM ValidationRule` returns no rows; no live custom
field exists on Contact, Account or Opportunity. The probe's Bulk ingest job was
deleted (a later `GET` gives 404); the jobs list shows no ingest job created
on 2026-12-13, and no Contact, Opportunity or Account created that day
remains. Deleted records sit in the recycle bin. The two deleted Opportunity fields are G62-12. The probe
created no permission set and changed no org setting.

## Sources

| ID | Source |
|---|---|
| S1 | Reference trial org, observed 2026-12-13 through the Salesforce CLI 2.160.6 (75 cases, `observed.json`) |
| S2 | Apex Developer Guide, "Triggers and Order of Execution" — `developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_triggers_order_of_execution.htm` (fetch refused with 403, G62-05; not relied on) |
