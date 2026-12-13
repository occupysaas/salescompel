# Plan 62 — Validation rules: observation and decisions

Status: 2026-12-13. Task 1 (observation, record and OpenSpec change) of
[Plan 62](../superpowers/plans/2026-12-13-plan-62-validation-rules.md); design
in the [spec](../superpowers/specs/2026-12-13-plan-62-validation-rules-design.md).
Task 10 adds final decisions, gaps and counts.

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
| D62-03 | Message text | The REST sObject body carries the message HTML-escaped: `&`, `<`, `>`, `"` become `&amp;`, `&lt;`, `&gt;`, `&quot;` (observed). Storage and retrieve keep it raw (observed). Collections, Bulk and the other composite APIs escape it the same way, and the rules page shows it raw as text (both assumed; only plain messages went through Collections and Bulk, G62-11). Plan Task 4's `TestMessageVerbatim` must expect the escaped form on the REST wire. | observed (error-message-markup, retrieve-order); Collections, Bulk and page assumed |
| D62-04 | `ISNEW`, `ISCHANGED` | `ISNEW()` is true only on create. `ISCHANGED` is false on create; on update it compares old and new with blank and empty text equal and text case-sensitive; picklists compare directly. | observed |
| D62-05 | `PRIORVALUE` on create | Returns the new value (as if nothing changed). | observed (priorvalue-on-create, priorvalue-on-create-blank) |
| D62-06 | `PRIORVALUE` on a picklist | Accepted in `TEXT()` and `ISPICKVAL()`. A bare `PRIORVALUE(picklist) = "x"` deploys on Salesforce but never fired; SalesCompel refuses it with the picklist message, so a rule that never fires can't be written by mistake. A deployed one is stored but not enforced, and the dry run reports it. | observed; refusal assumed (G62-08) |
| D62-07 | Write functions outside a rule | `ISNEW`, `ISCHANGED` and `PRIORVALUE` outside the validation context are refused with "Function <NAME> may not be used in this type of formula". | observed (isnew-in-field*) |
| D62-08 | Blank handling | Rules compile with blank-as-blank (no option exists). A comparison or arithmetic with a blank number is blank, `NOT` of blank is blank, and a rule whose result is blank passes. Blank text equals `""`. A blank lookup gives blank parent fields. This is the engine's `BlankAsBlank` (D60-11), plus: a rule fires only when its value is exactly true. | observed (blank-*) |
| D62-09 | Runtime error | The rule fails. Message `Validation Formula "<RuleName>" Invalid (<reason>)`, the rule's error field, its normal place in the order; other rules still run. `<reason>` is `Division by zero` for division by zero; other engine errors use the engine's reason text (G62-13). Not a 500, and the transaction survives. | observed (runtime-*) |
| D62-10 | No-op updates | Rules run on every update, including an empty body and unchanged values. | observed (noop-update, noop-update-empty) |
| D62-11 | Collections | Per-row results with HTTP 200. With `allOrNone: true`, passing rows get `ALL_OR_NONE_OPERATION_ROLLED_BACK` with the observed message and `fields: []`; failing rows keep their rule errors. Failing create rows have no `id`; update rows keep theirs. | observed (collections-allornone-*) |
| D62-12 | Bulk 2.0 | Failing rows go to `failedResults`; `sf__Error` is each error as `CODE:message:field --` joined with nothing between, the field empty for top of page. | observed (bulk-insert-two-failing) |
| D62-13 | Deploy errors | Rule syntax and type errors fail the component with problem type `Error`, the engine's message where it matches the observed texts above, and nothing is stored. Inactive rules are checked too. A bad error field fails with "In field: fieldName - no CustomField named <Object>.<Field> found". Positions are SalesCompel's own (G62-06). Globals deploy on Salesforce; SalesCompel stores the rule but doesn't enforce it until Plan 64 (G62-01). | observed (deploy-*) |
| D62-14 | Field changes under a rule | Deleting a referenced field is refused. Deploy uses the observed text, "This custom field is referenced elsewhere in salesforce.com. : Validation Rule - <Rule>." (one rule observed; several are listed comma-separated, assumed). The Metadata deploy returns no error code. The admin API's `FIELD_INTEGRITY_EXCEPTION`, with the rules named as `Object.Rule`, is SalesCompel's own choice, not observed behavior. A type change that breaks the rule is refused; deploy uses the observed text "Cannot change type due to existing data". A compatible change (scale) is allowed. | observed (deploy-delete-referenced, deploy-retype-*); admin API code is SalesCompel's choice |
| D62-15 | Retrieve order | `validationRules` children sorted by full name; children of each rule in the order `fullName`, `active`, `description` (assumed, G62-14), `errorConditionFormula`, `errorDisplayField`, `errorMessage`. | observed (retrieve-order) |

## Gaps

| ID | Gap | Status |
|---|---|---|
| G62-01 | Global variables (`$User`, `$Profile`, `$Permission`, `$Setup`, …) wait for Plan 64. Salesforce deploys such a rule (observed, deploy-global-user); that it enforces it at save time is general knowledge, not observed here (assumed); SalesCompel stores them, doesn't enforce them, and the dry run reports them as blockers. Bypass rules like `$Profile.Name <> "System Administrator"` are common. | open (Plan 64) |
| G62-02 | No Customize Application permission. Rules are managed by users with Modify All Data. Adding it needs a migration, permission-set and profile deploy and retrieve, and describe output. | open |
| G62-03 | The org setting "Require Validation for Converted Leads" is missing. Lead convert never runs rules (Salesforce's default, setting off). Lead convert was not probed. | open |
| G62-04 | Formula fields wait for Plan 61. A rule that reads a formula field is refused until Plan 61 stores them. | open (Plan 61) |
| G62-05 | Public documentation was not read: `developer.salesforce.com` returned 403 to the fetcher and `help.salesforce.com` serves a page shell (as in G60-01). Every decision rests on observation. | open |
| G62-06 | The Metadata API gives no position inside a formula (line 3, column 22 is the metadata element). SalesCompel's line and column are its own. | open |
| G62-07 | Name ordering was observed with ASCII names that differ in the first letter. Case sensitivity and non-ASCII order are unobserved; SalesCompel sorts case-insensitively by name, then by exact name. | open (assumed) |
| G62-08 | A bare `PRIORVALUE(picklist) = "text"` deploys on Salesforce but did not fire; why is unobserved. SalesCompel refuses it (D62-06). | open |
| G62-09 | Only Number→Text was observed for a type change, and Salesforce's message talks about data rather than the rule. Other type pairs follow the engine's recompile. | open |
| G62-10 | No custom objects in this edition. Behavior on custom objects is assumed identical to Contact and Opportunity. | open |
| G62-11 | Composite (`/composite`), Composite Graph, sObject Tree, the Bulk 1.0 API and the Lightning UI were not probed. Their per-row bodies are assumed to carry the same errors as REST and Collections. Escaping in Bulk `sf__Error` for a message with markup is unobserved. | open |
| G62-12 | The Opportunity custom fields `P62_Ref__c` and `P62_Ref2__c` stay in the deleted-fields list for about 15 days, using two slots. | open |
| G62-13 | Runtime-error reason texts beyond the three observed. The engine's other error kinds use its own reason text in the same frame. `SQRT` of a negative gives a Java-like number-format message on Salesforce; SalesCompel's engine gives its own reason. | open |
| G62-14 | No probed rule had a description, so the position of `<description>` in retrieve output is assumed (after `active`, as in the source-format files). | open |
| G62-15 | Rules on delete and undelete were not probed. Salesforce runs rules on create and update only; undelete is exempt per the spec. | open (assumed) |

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
