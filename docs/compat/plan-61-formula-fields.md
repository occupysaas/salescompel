# Plan 61 — Formula fields: compatibility record

Status: 2026-12-14. Design in the
[spec](../superpowers/specs/2026-12-14-plan-61-formula-fields-design.md), tasks
in the [plan](../superpowers/plans/2026-12-14-plan-61-formula-fields.md).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). Public pages were read in a
browser and are paraphrased. No Salesforce org was used: the contributor has
no access to the reference org (G61-01). S4 was read on 2026-12-15. The formula language itself was
observed in Plan 60 ([record](plan-60-formula-engine.md)).

- `documented`: a public Salesforce page, read on 2026-12-14, states it.
- `observed (Plan 60/62)`: captured from the reference org by that plan.
- `assumed`: a candidate choice. A gap says what would settle it.

## Reference review

| Source | What it states |
|---|---|
| S1, SOAP API Developer Guide, DescribeSObjectResult, Field | `calculated` says whether the field is a custom formula field, and custom formula fields are always read-only. `calculatedFormula` holds the formula as text, is populated only when `calculated` is true, and is null for other fields. `groupable` says whether the field can be used in GROUP BY. |
| S2, Metadata API Developer Guide, CustomField | `formulaTreatBlanksAs` is optional and takes `BlankAsBlank` or `BlankAsZero`. A formula field is a CustomField with a `formula` element; `type` is the return type. |
| S3, SOQL and SOSL Reference, GROUP BY | Says nothing about formula fields. |
| S4, Salesforce Help, "Tips for Building Formulas" | Formulas ignore field-level security, so a formula can expose the data of referenced fields that are hidden from a user. To protect such data, field-level security is applied to the formula field itself. |
| Salesforce Help, "Formula Field Limits and Restrictions" | Read; says nothing about security, describe or deletes. |

## Decisions

| ID | Question | Decision | Basis |
|---|---|---|---|
| D61-01 | Where a value is calculated | In the database, in the query that reads it. An object with formula fields is read from a source that adds one column per formula field, so SELECT, WHERE, ORDER BY, parent paths, child subqueries, search results, Bulk query, list views and reports all read it as they read a stored field. Nothing is stored, so a value is never stale. | design |
| D61-02 | Which formulas are calculated | The ones the Plan 60 engine compiles against the current catalog with the field's return type. The check runs each time the catalog is loaded, so a formula becomes calculated when what it needs appears (a function a later plan adds) and stops when what it reads goes away. A calculated formula is a field in describe; any other stays stored, not enforced, with the engine's message as its reason. | design |
| D61-03 | Describe | `calculated` true, `calculatedFormula` the formula text, `createable` and `updateable` false, `type` and `soapType` of the return type (Number, Currency, Percent, Text, Date, DateTime, Checkbox), `nillable` true except for Checkbox, `filterable` and `sortable` as for a stored field of that type, `groupable` false. Text length is 1,300. Other fields omit `calculatedFormula` instead of sending null. | documented (S1); `groupable`, length and the omitted null assumed (G61-03, G61-07) |
| D61-04 | Writes | A create or update that names a formula field fails with `INVALID_FIELD_FOR_INSERT_UPDATE`, the error every read-only field gives, on REST, Collections, Composite, Bulk and the data load. The load drops the column with `computed-value-dropped`. | documented read-only (S1); error code assumed (G61-02) |
| D61-05 | Wire value | A runtime error reads as null, and as false for a Checkbox formula (D60-01). A number is rounded to the field's scale, half away from zero. A Percent formula of `0.25` reads as 25. Blank text reads as null. | observed (Plan 60) |
| D61-06 | Field-level security | A formula field has its own field permission. A reader with that permission sees the value even when they can't read a field the formula uses, including a parent's field. A reader without it can't select, filter or sort on the field. A parent record's values are read without the reader's sharing or field permissions on the parent. | documented (S4) for field-level security; parent record sharing assumed (G61-05, G60-03) |
| D61-07 | Time | `TODAY()`, `NOW()` and date conversions use the query's instant and the running user's time zone. One statement uses one instant. | observed (Plan 60, D60-05) |
| D61-08 | A formula that reads another formula field | The inner formula is read in place, with its own blank handling, across objects too. A cycle is refused with the Plan 60 message. | observed (Plan 60, D60-15) |
| D61-09 | Relationship limit | The formula fields of one object share 15 unique relationships. The formulas are counted in the catalog's order, which is by field API name within an object (the stored definitions load `ORDER BY` object name, field name), and the one that would pass the limit stays stored with the Plan 60 message. | observed (Plan 60, D60-08); the order assumed |
| D61-10 | Deploy | A formula field deploys as its definition; the XML is kept and returned on retrieve. A formula with a syntax or type error fails the component with the engine's message. One refused only for a feature a later plan adds (a function or global, a field type, cross-object currency, the Time return type) is stored with the reason as an Info message. Formula fields are checked after the other fields of the deploy, and after the formula fields of the same deploy that they name. | design; failure messages observed (Plan 60/62) |
| D61-11 | Deleting a field a formula reads | Refused with `FIELD_INTEGRITY_EXCEPTION`, "This custom field is referenced elsewhere in salesforce.com. : Custom Field - Object.Field.", on deploy, the schema commands and the Setup page. Validation rules that read a formula field block its deletion as they do for a stored field. | wording assumed from the validation rule refusal (G61-04) |
| D61-12 | Dry run | A formula the engine accepts is a supported item. One it refuses for a later feature is `formula-not-live`, a blocker, with the reason in the message. A formula error is `metadata-refused`. The data column is `computed-value-dropped` either way. | design |
| D61-13 | Setup | `candidate/formulaFields` lists, checks, creates, changes and deletes formula fields for people with Modify All Data. The Setup page uses it, with the syntax check while typing. The name and object can't change. An edit keeps the XML elements the page doesn't show. A write is checked read-only as the runtime login, then queued as a Metadata API deploy (a `CustomField` package, or a destructive change for a delete) and applied by the metadata worker, the only process with the owner role; the request waits up to 30 seconds and answers 503 when no worker picks it up. A deploy failure comes back as 400 with the component's problem. | design (SalesCompel's own), following the validation rule writes |
| D61-14 | Search index | A formula field is not indexed for search; it is returned in search results. | design |
| D61-16 | Editing a formula field that others read | Refused when the return type changes while a validation rule or formula field reads the field, and when the new formula would stop a formula field that reads it from being calculated. Applies to deploys and the Setup page. | type refusal follows the Plan 62 observation for stored fields; the rest assumed |
| D61-17 | Cost of the check | The outcome of D61-02 is cached in memory, one entry per tenant, and used when a SHA-256 of the catalog's content (objects, fields and stored definitions) matches. A catalog compiles its formulas once, not on every request. A tenant with no formula field does no work. The catalog revision is not the key: a schema transaction loads the catalog again before it raises the revision, so a revision key could serve a stale outcome inside it. A statement calculates only the formula fields it names. | design |
| D61-15 | Reports | A report can show and filter on a formula field. Grouping by one is refused, as `groupable` is false. | assumed (G61-03) |

## Gaps

| ID | Gap | Status |
|---|---|---|
| G61-01 | Nothing in this plan was observed on an org. Describe properties, the write error and the delete refusal follow the documentation and Plans 60 and 62. | open |
| G61-02 | The exact error for a write to a formula field was not observed. | open |
| G61-03 | Whether Salesforce reports formula fields as groupable, and for which return types, was not read or observed. SalesCompel reports false. | open |
| G61-04 | The text Salesforce gives when a field that a formula field reads is deleted was not observed. | open |
| G61-05 | Field-level security of formula fields is documented (S4) but was not observed. Whether a cross-object formula shows a parent record the reader can't see was not read or observed (G60-03). | open |
| G61-13 | The delete guard counts only calculated formula fields. A stored one (for example one waiting for `$User`) doesn't stop the field it reads from being deleted; it then stays stored with a new reason. | open |
| G61-14 | Once a tenant has a formula field, each catalog load hashes the catalog to check the cached outcome (D61-17). | open |
| G61-06 | A formula field made with `salescompel schema` has no stored XML, so retrieve doesn't return it. One made by a deploy or on the Setup page is returned. | open |
| G61-07 | Describe omits `calculatedFormula` on fields that are not formula fields; Salesforce sends null. | open |
| G61-08 | A referenced formula's scale is not applied before another formula uses it, and an outer blank-as-zero does not replace an inner formula's blank result (G60-18, G60-19). | open |
| G61-09 | Each formula field a query uses is evaluated per row at read time. A WHERE or ORDER BY on a formula field can't use an index. | open |
| G61-10 | The German, French, Portuguese and Hebrew Setup strings were not reviewed by native speakers. | open |
| G61-11 | The Setup page was checked by unit tests and the build only, not in a running browser. | open |
| G61-12 | The page asks for decimal places only; precision is 18. A deployed field keeps its own precision. | open |

## Operator guide

- Existing stored formula fields become calculated on upgrade when the engine
  accepts them. No migration runs and nothing is backfilled.
- `GET /services/data/v65.0/candidate/sobjects/{object}/storedFields` lists
  the formula fields that are not calculated, each with its `reason`.
- `salescompel schema inspect` lists a calculated formula field as an active
  field and the others as `stored-not-enforced` with the reason.
- A non-administrator needs a field permission on the formula field itself
  to read it. Grant it with a profile or permission set deploy.
- **A formula field can show data its readers can't otherwise see.** It
  shows what it calculates from the fields it reads, including fields hidden
  from the reader by field-level security and fields of a parent record the
  reader has no access to. Salesforce behaves the same way for field-level
  security (S4). Only people with Modify All Data can create or change a
  formula. Review who has read permission on each formula field that uses
  sensitive fields, and remove the permission where the result shouldn't be
  seen.
- The Setup page needs the metadata worker running: it applies each change.

## Evidence

- Go: `internal/platform/formula_fields_test.go` (record, SELECT, WHERE,
  ORDER BY, parent paths, runtime error, describe, write refusal, field
  permissions, Setup endpoints on the operator and the runtime login, validation rule over
  a formula field, search, Bulk query), `internal/platform/http_formula_fields_openapi_test.go`
  (contract), `internal/metadeploy/formula_fields_test.go` (deploy, edit,
  retrieve, problems, delete and its guard), `internal/formula/fields_test.go`
  (which formulas are calculated), `internal/dryrun` and the
  `compat/fixtures/plan-44/formula*` fixtures.
- Web: `web/test/formula-fields.test.ts`.
- Acceptance step `formula/jsforce-formula-field`
  ([candidate-formula-fields.ts](../../compat/clients/node/src/candidate-formula-fields.ts)), CI only.

## Sources

Read 2026-12-14 in a browser.

| ID | Page |
|---|---|
| S1 | `developer.salesforce.com/docs/atlas.en-us.api.meta/api/sforce_api_calls_describesobjects_describesobjectresult.htm` |
| S2 | `developer.salesforce.com/docs/atlas.en-us.api_meta.meta/api_meta/customfield.htm` |
| S3 | `developer.salesforce.com/docs/atlas.en-us.soql_sosl.meta/soql_sosl/sforce_api_calls_soql_select_groupby.htm` |
| S4 | `help.salesforce.com/s/articleView?id=platform.tips_on_building_formulas.htm&type=5` |
