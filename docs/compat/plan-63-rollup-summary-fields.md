# Plan 63 — Roll-up summary fields: sources, decisions and gaps

Status: 2026-12-14 (UTC), implemented on branch
`plan-63-rollup-summary-fields`: Tasks 1-18 of the
[implementation plan](../superpowers/plans/2026-12-13-plan-63-rollup-summary-fields.md)
are done. The client acceptance step and the browser step are written and
run in CI only. Still documentation only: no Salesforce org was contacted,
because no org is authorized for this plan. The decisions (D63-01…14) are
now in this record, under "Decisions", copied from the
[spec](../superpowers/specs/2026-12-13-plan-63-rollup-summary-fields-design.md),
"Calls made in this design"; the spec keeps its list as written at design
time. The deviations from the spec, the final test names and counts and the
upgrade notes follow below.

## Plan-time corrections

Two points of the spec were corrected while the plan was written. First,
`IsDeleted` is a system audit field too: the spec names five audit fields
that cannot be summarized or filtered on, but `metadata.IsAuditField` lists
six, `CreatedDate`, `CreatedById`, `LastModifiedDate`, `LastModifiedById`,
`SystemModstamp` and `IsDeleted`, and every record object carries
`IsDeleted`. The checks use `IsAuditField`, so all six are refused (D63-10,
G63-13). Second, the wording of G63-08: validation rules are enforced since
Plan 62, but the roll-up value is a direct write, so a detail write runs no
rule of the master; a test pins that. Where roll-ups sit in the order of
execution is left to Plan 65.

A third point came during implementation, when Plan 58 was merged into
this branch. The catalog now carries the per-user view dates
`LastViewedDate` and `LastReferencedDate` on every searchable object, and
the `RecentlyViewed` view. No detail column
holds a view date, so neither can be summarized or filtered on, and
`RecentlyViewed` has no table to alter, so it cannot be a master. A filter
on a view date with a relative date value stays stored, as one on an audit
date does (G63-09).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). Every statement comes from
public Salesforce documentation. No Salesforce code, client source, template
or product text was used; the statements below are in our own words, apart
from a few words quoted and marked as quotes.

- `documented`: on the named public page, read in full on the date given.
- `extract`: from a search extract of a page that was not read in full.
- `assumed`: a candidate choice. A gap says what would settle it.
- `observed`: none in this plan.

## Sources

| Id | Page | Read |
|---|---|---|
| H1 | Salesforce Help, "Roll-Up Summary Field", `help.salesforce.com/s/articleView?id=platform.fields_about_roll_up_summary_fields.htm&type=5` | in full, 2026-12-14, in a browser |
| H2 | Salesforce Help, "Create a Roll-Up Summary Field", `help.salesforce.com/s/articleView?id=platform.fields_defining_summary_fields.htm&type=5` | in full, 2026-12-14, in a browser |
| M1 | Metadata API Developer Guide, "CustomField", `developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-customfield.html` | in full, 2026-12-14, in a browser; the summary members and `FilterItem` also in the page's `.md` form |
| T1 | Tooling API, `FieldDefinition` | not read; search extract of 2026-12-13; no longer relied on |
| K1 | Knowledge article 000386702 (roll-up summary field limits) | not read; search extract of 2026-12-13 |

On 2026-12-13 an automated reader got only a loading shell from H1 and H2
and HTTP 403 from M1. That refusal was a stop; no other fetcher, proxy or
mirror was used.

## What the pages say

To build or decided in this plan:

| Statement | Status | Plan 63 |
|---|---|---|
| A roll-up sits on the master of a master-detail relationship and shows a value calculated from the detail records. | documented (H1, H2) | to build |
| COUNT totals the related records. SUM totals a number, currency or percent field. MIN and MAX show the lowest and highest value of a number, currency, percent, date or date-time field over the directly related records. | documented (H1, H2) | to build |
| An auto number field cannot be aggregated. | documented (H1) | to build: auto number is none of the kinds the spec names for `BuildField` |
| Filter criteria select the detail records that count. | documented (H1, H2) | to build |
| Not allowed as a filter field: long text area, multi-select picklist, Description fields, system fields "like Last Activity", cross-object formula fields, lookup fields. | documented (H1) | to build for the kinds SalesCompel has; a custom detail object has no Description or Last Activity field; system audit fields are refused (D63-10) |
| A master can be a custom object, or a standard object whose detail is a custom object. | documented (H1) | to build |
| Roll-ups also exist on Opportunity over its products, on Account over opportunities and on Campaign over campaign members. | documented (H1) | not in this plan (Q63-01) |
| After creation the detail object cannot be changed and no field the definition names can be deleted. | documented (H1) | to build |
| Once a roll-up exists the master-detail relationship cannot be turned into a lookup. | documented (H1) | holds today: `updateField` in `internal/metadeploy` refuses any change of kind, which stays for fields that are not roll-ups; the new dependency check stops deleting the foreign key to recreate it as a lookup |
| A changed definition, a changed formula it reads, replaced picklist values, changed record type picklists, changed conversion rates, changed price book entries and the forced mass recalculation each cause a mass recalculation. It can take up to 30 minutes. | documented (H1) | to build for a changed definition and on request; the others have no counterpart here or are G63-12 |
| A mass recalculation does not run workflow rules or field validations. | documented (H1) | to build: the job writes directly |
| With multiple currencies the roll-up is in the master's currency; a detail value in another currency is converted. | documented (H1) | to build |
| A detail field hidden from the user by field-level security is still calculated. | documented (H1) | to build: the calculation checks no permission of the caller |
| A roll-up is not shown on edit pages. | documented (H1) | differs: the edit form shows every field of the layout and shows a roll-up read-only, as it does every field that is not updateable |
| `summarizedField`, `summaryFilterItems` (`FilterItem[]`), `summaryForeignKey` and `summaryOperation` define the roll-up in a `CustomField`; `summarizedField` may be null only for count. | documented (M1) | to build |
| A `FilterItem` has `field` and `operation` (required), `value` and `valueField`. `FilterOperation` has eleven comparison values and `within` for distance criteria. | documented (M1) | to build without `valueField` and `within` (D63-14) |
| An object has 25 roll-up summary fields by default, 40 at most. | extract (K1) | 25 to build |

Documented and not built:

| Statement | Source | Why not |
|---|---|---|
| A formula field can be aggregated unless it reads another object or uses a function whose value changes on its own (`NOW`, `TODAY`, `DATEVALUE` are named). A formula that ends in an error is left out of SUM, MIN and MAX, counted by COUNT, and matches no filter. | H1 | formula operands need Plan 61 (G63-03) |
| A detail write that changes a roll-up can fail on a validation rule of the master; a changed roll-up can run assignment rules. | H1 | master validation built in Plan 65 (G63-08 closed) |
| A changed conversion rate recalculates roll-ups. | H1 | Plan 54 recalculates nothing then (G63-12) |
| With advanced currency management some currency roll-ups are invalid. | H1 | SalesCompel has no advanced currency management |
| A roll-up that would hold an invalid value (29 February in a non-leap year is the example) is not recalculated and is marked invalid. | H1 | no such state here: a value is always the aggregate |
| In a list view or report a roll-up field cannot be filtered with starts with, contains, does not contain, includes, excludes or within. | H1 | holds today: list view and report filters both use `listviews.ValidFilter`, which gives the result kinds here (number, currency, percent, date, date-time) none of these |
| Deleting a roll-up through the Metadata API purges it at once, whatever `purgeOnDelete` says. | H1 | field deletion is unchanged by this plan |
| Campaign roll-ups are not recalculated when a lead or contact is deleted. | H1 | campaign roll-ups are Q63-01 |
| Filter values are entered and stored in the org's default language. | H2 | one language per stored value here; nothing to do |
| Viewing a definition needs View Setup and Configuration, editing it Customize Application. | H2 | the CLI and deploy have their own existing checks |

## Decisions

Copied from the spec, "Calls made in this design".

- D63-01 The value is a real column of the result's kind (approach A).
- D63-02 Always the full aggregate per master, never a delta (cost: G63-11).
- D63-03 Empty set: COUNT and SUM 0, also on a new master; MIN and MAX null (G63-02).
- D63-04 Masters are locked first, by an earlier statement, sorted by table and id; a cascade locks the surviving masters of junction rows with its root. Since Plan 73 the level comes before the table (G63-10).
- D63-05 Existing records are always calculated by the job, never in the deploy's transaction.
- D63-06 Unsupported definitions stay stored; `rollup-not-live` stays the code.
- D63-07 Relative date filter values are unsupported (G63-09).
- D63-08 The master's `LastModifiedDate` is untouched (G63-06).
- D63-09 No automatic conversion of stored artifacts on upgrade.
- D63-10 System audit fields cannot be summarized or filtered on (G63-13).
- D63-11 A changed conversion rate recalculates nothing, like Plan 54 (G63-12).
- D63-12 `schema rollup recalculate` is added beyond the brief, as the way to repair or refresh values.
- D63-13 `summaryOperation` is read without regard to case and written in lower case (G63-16).
- D63-14 A filter item with `valueField` is unsupported and stays stored; the operation `within` is invalid.

## Deviations from the spec

Departures 1-30 were decided while the plan was written or while a task
was built; they keep the plan's numbers. 31 and 32 were found during
implementation.

1. `IsDeleted` is a system audit field too, so the checks refuse all six names of `metadata.IsAuditField`, not the spec's five.
2. G63-08 is reworded: validation rules are enforced since Plan 62, but the roll-up value is a direct write, so a detail write runs no rule of the master.
3. `write.go`, `admin_tx.go` and `http.go` were larger than the spec said; they got call lines only, and the new code is in new files.
4. `storedOnly` lives in `internal/fieldtype/kind.go` and does not change: `RollupSummary` stays a stored-only kind for unsupported definitions, and a live roll-up has its result's kind.
5. The runtime privilege matrix lists `sc_setup.rollup_jobs` as metadata-read (forced row-level security, `SELECT` only for the records role); the job runs as the owner.
6. The dry run takes its verdict from the deploy check, which decides supported, unsupported or invalid once, after it has collected the bundle's formula and `Summary` fields.
7. `Components` ranks a `Summary` custom field after the other custom fields, so one bundle can carry the master, the detail, its fields and the roll-ups.
8. Retrieve is in `generateObject`, writes `type` `Summary` also without a remainder, and the live side owns the four summary members.
9. A detail delete uses the junction path: the delete's lock step locks the root's masters and the surviving masters of every cascaded row, and they are calculated after the rows are removed.
10. The undelete step locks the live masters itself before it calculates; it runs after the opportunity and quote work and before the campaign counts.
11. A job row keeps the definition it was queued for: a batch that finds another definition ends the job as `Done`; a batch that fails marks it `Failed` with the error text.
12. The list-view equality test lives in `internal/rollup`, because `internal/records` cannot import `internal/listviews`.
13. The delete guards sit inside `DeleteFieldTx` and `DeleteObjectTx`, and destructive deploy calls them while it validates, so each component gets its own message.
14. A `FilterItem`'s `field` is accepted qualified or bare and retrieved qualified (G63-18).
15. A `RollupSummary` JSON definition without summary members stays a stored artifact in the CLI, as before; with members it is classified like a deploy. That includes a detail that is a standard object SalesCompel lacks: both keep it as unsupported.
16. `RunOnceTenant` runs no roll-up batch: it serves one tenant's export only.
17. An overflow keeps the existing `NUMBER_OUTSIDE_VALID_RANGE` (400) shape without `fields`.
18. The filter builder has no `includes` or `excludes`: they apply only to multi-select picklists, which cannot be filter fields.
19. `Snapshot.RollupsOver` is indexed in `LoadSnapshot`; the guards, `Classify` and the 25-per-object limit scan every object instead, because a deploy changes its working snapshot.
20. A master's own currency change is calculated after the master's `UPDATE`; a change between `COUNT`/`SUM` and `MIN`/`MAX` sets or drops the column's `DEFAULT 0`.
21. The delete's lock step sits after `checkDelete` and before `hookDelete`, not before `cascadeSet`, because `hookDelete` already takes row locks.
22. An upsert locks the matched row's masters before `matchKey` locks the row (`lockUpsertRollup`), then checks again; the spec did not name upsert.
23. A roll-up over a detail that a cascade from `PricebookEntry` reaches is unsupported, because `binAlong` deletes such rows outside the root's cascade set; a later reference that would make a live roll-up's detail reached is refused.
24. A changed roll-up is checked as if the old field were gone, so the same name and the 25-per-object limit do not refuse it.
25. A data load runs deploy jobs only (`Engine.RunOnceDeploy`), so it does not run other tenants' roll-up batches.
26. The job retries a batch that fails with `40P01`, `40001` or `55P03`; other errors mark it `Failed`. `Done` job rows are deleted after 30 days.
27. The endpoint is registered in the Node OpenAPI contract as well (`candidate-openapi-rollups.ts`), because that contract refuses an unregistered candidate path.
28. The migration is `0032_rollup_jobs.sql` (renumbered from 0031 at the merge of upstream Plan 52); a job names its field by `(tenant_id, field_id)`, and the migration adds `UNIQUE (tenant_id, id)` to `sc_catalog.fields` for that key.
29. A load's derived phase runs an object's own arm before its roll-ups, so the Quote arm locks the opportunity before the quote.
30. `GuardRollupReference` takes the object name, because `Field` carries none.
31. A roll-up filter value is checked the way the calculation types it (`records.CheckRollupFilter`, called from `rollup.CheckFilters`): an Id of another object, a number past the field's precision, a date outside 1700-4000, or a date-time in another form (a comma before the fraction, a one-digit hour) is invalid, although the list-view check accepts it. Otherwise such a roll-up would fail every write under its masters. Test: `TestRollupClassifyFilterValues`.
32. A `Summary` field whose `summaryForeignKey` is missing or not written as the detail object and its master-detail field fails the deploy instead of being stored as an artifact. Test: `TestRollupDeployInvalid` (rows "no foreign key" and "bare foreign key").

## Unsupported definitions

These definitions are stored as an artifact, as before this plan, and the
dry run reports them with the code `rollup-not-live` (D63-06).

| Definition | Why | Reference |
|---|---|---|
| The summarized field or a filter field is a formula. | Formula operands need Plan 61. | G63-03 |
| The summarized field or a filter field is a roll-up. | Not built; whether Salesforce allows it is not on the pages read. | G63-04 |
| The detail is a standard object. | The standard parent-child pairs stay out of this plan. | Q63-01 |
| A cascade from `PricebookEntry` reaches the detail. | A hook's `binAlong` could delete its rows outside the root's cascade set. | departure 23 |
| A filter value is a relative date. | A stored value cannot follow the calendar. | D63-07, G63-09 |
| A filter item has `valueField`. | Comparing with another field is not built. | D63-14 |
| A filter field is kept only as a stored definition (a Time field, a picklist on a global value set). | The detail table has no column for it to filter on. | G63-23 |

The operation `within` is invalid, not unsupported: the definition is
refused and nothing is stored (D63-14).

## Gaps

| Gap | What is assumed or missing | What would settle it |
|---|---|---|
| G63-01 | Filter items combine with AND; a roll-up filter takes the list view's operations with the list view's meaning (`notEqual` matches null, text without case, comma-separated picklist values). | An authorized org: one roll-up per operation. |
| G63-02 | With no matching detail record COUNT and SUM are 0, MIN and MAX are null. | An authorized org. |
| G63-03 | A roll-up whose summarized field or filter field is a formula stays a stored artifact. | Plan 61, then a later plan. |
| G63-04 | A roll-up that summarizes another roll-up stays a stored artifact. | A later plan; whether Salesforce allows it is not on the pages read. |
| G63-05 | Describe: the result's type, `calculated: true`, `createable: false`, `updateable: false`, `nillable: true`. | An authorized org: describe of each of the four types. |
| G63-06 | A changed value leaves the master's `LastModifiedDate` and `LastModifiedById` and moves `SystemModstamp`. | An authorized org. |
| G63-07 | Detail records the user cannot see are counted. H1 says it only for hidden fields. | An authorized org with a restricted user. |
| G63-08 | **Closed by Plan 65.** A detail write can fail when its master’s final roll-up breaks a validation rule. | [Order of execution and partial-success attribution](plan-65-order-of-execution.md). |
| G63-09 | A filter value that is a relative date (`TODAY`, `LAST_N_DAYS:n`) is unsupported: a stored value cannot follow the calendar. | A scheduled recalculation, in a later plan. |
| G63-10 | At the known exceptions to the lock order two transactions can deadlock, and a 409 `UNABLE_TO_LOCK_ROW` can come without a real conflict; see "G63-10: lock order and its exceptions" below. | Accepted; Bulk retries, the other paths report it. |
| G63-11 | Every detail write aggregates all detail rows of its master. | A measurement on a dedicated server; delta arithmetic was refused (D63-02). |
| G63-12 | A changed conversion rate recalculates nothing. | With G54-13. |
| G63-13 | System audit fields cannot be summarized or filtered on: they change without passing the write step. H1 excludes system fields from filters and names only Last Activity. | An authorized org, for MIN and MAX of `CreatedDate`. |
| G63-14 | A sum that no longer fits the column fails with `NUMBER_OUTSIDE_VALID_RANGE` (400); the code is assumed. | An authorized org. |
| G63-15 | The limit of 25 comes from an extract; raising it to 40 is not built. | K1 read in full; a setting, if it is ever needed. |
| G63-16 | The spelling of `summaryOperation` in a file: M1 lists `Count`, `Min`, `Max`, `Sum` and writes `count` in running text. Deploy reads any case, retrieve writes lower case. | A retrieve from an authorized org. |
| G63-17 | One paragraph of H1 says a lookup field must forbid deleting its target "to be used in" a COUNT or SUM roll-up. H1 and H2 otherwise define roll-ups only over master-detail; the paragraph is not understood and nothing is built from it. | An authorized org, or a clearer page. |
| G63-18 | The form of a `FilterItem`'s `field` in a roll-up: M1 does not show it. Deploy accepts `Detail__c.Field__c` or a bare `Field__c`; retrieve writes the qualified form, as for `summarizedField`. | A retrieve from an authorized org. |
| G63-19 | A load's derived phase that touches an object whose last roll-up was removed before that phase fails with `INVALID_TYPE`, on every rerun. It fails closed. | A later change to the load's derived phase. |
| G63-20 | `schema field create` and `schema rollup recalculate` keep the CLI's 30-second limit. A longer calculation outlives the command, which says so, and the worker finishes the job. | Nothing needed unless a longer wait is asked for. |
| G63-21 | `metadata.DecodeDefinition` still accepts `Options.Summary` on a field whose kind is not a roll-up result kind. Nothing reads it there. | A later change that refuses it, to match the strict decode elsewhere. |
| G63-22 | A roll-up whose job ended `failed` shows its last value in the app with no note; only `calculating` shows one (`web/test/rollup-calculating.test.ts` pins it). The roll-ups endpoint reports `failed`. | A note for `failed`, with its text in every locale, in a later change. |
| G63-23 | A filter on a detail field that SalesCompel keeps only as a stored definition (a Time field, a picklist on a global value set) makes the roll-up unsupported, not invalid: the reference is valid, but the detail table has no column to filter on. Assumed from the field kinds SalesCompel stores, not observed. | The filter is calculated once those field kinds are live. |

### G63-10: lock order and its exceptions

Assumed and accepted. Outside its exceptions the lock order holds: the
masters are locked before their detail row, sorted by level (a master above
its details), then by table, then by id in byte order (`COLLATE "C"`). Plan 73
added the level, because a save that runs workflow rules can also lock the
masters of a master ([record](plan-73-workflow-rules.md)). The known exceptions, where two transactions can
deadlock:

- (a) The general case: one transaction that writes detail rows under
  several masters (a Collections, Composite or Bulk chunk, or a reparent)
  locks master M2 while it already holds detail row R1.
- (b) A nested cascade whose second master sorts against the order: it has
  the level of a cascaded master, or a deeper one.
- (c) Closed by Plan 73: a root's master that is also a cascaded row's second
  master. Its level puts it before the root, in a delete and in a write of
  the cascaded row.
- (d) A junction's master that carries no roll-up over the junction,
  deleted while a junction writer holds the other master.
- (e) Standard parents that a delete hook locks after the lock step
  (`accountBeforeDelete` locks opportunities).
- (f) An undelete: its roll-up step runs after the restore's other row
  locks.
- (g) A load's derived phase on Campaign masters: `recountCampaigns` locks
  the campaigns in collation order before the roll-up step.
- (h) An upsert: a master the caller sent is locked by the upsert's
  `checkLookups` only after the matched row.

In each case PostgreSQL ends one transaction with `40P01`. REST,
Collections and Composite answer it as 500 `SERVER_UNAVAILABLE`; Bulk
retries. The values stay right, because the losing transaction rolls back.

Separately, the upsert recheck and the delete's changed-row checks can
return 409 `UNABLE_TO_LOCK_ROW` for a row that only arrived in the window
between the unlocked read and the locks, with no real conflict. The caller
may retry.

The unsupported `PricebookEntry` case is not part of G63-10; it is under
"Unsupported definitions".

## Test map

The final names. Every test the plan named exists; tests added while the
tasks were built are in the rows they cover. Client and browser steps run
in CI only.

| Statement or gap | Task | Tests |
|---|---|---|
| A roll-up sits on the master and shows a value calculated from the detail records. | 2, 5 | `TestRollupCreateFieldColumn`, `TestRollupCalcOperations` |
| COUNT, SUM, MIN and MAX and the field kinds each takes. | 2, 5 | `TestRollupDefinitionKinds`, `TestRollupDefinitionChecks` (sum of Date, min of Text), `TestRollupCalcOperations` |
| An auto number field cannot be aggregated. | 2 | `TestRollupDefinitionChecks` (auto number row) |
| Filter criteria select the detail records that count. | 3, 5 | `TestRollupClassifySupported`, `TestRollupFilterSQL`, `TestRollupCalcOperations`, `TestRollupFilterMatchesListView` |
| Kinds not allowed as a filter field; system audit fields refused. | 2, 3 | `TestRollupDefinitionChecks` (LongTextArea, MultiselectPicklist, Lookup, MasterDetail, the six audit fields), `TestRollupClassifyUnsupported` (formula filter field) |
| The per-user view dates cannot be summarized or filtered on; `RecentlyViewed` cannot be a master. | 2, 3 | `TestRollupDefinitionChecks` (view date and RecentlyViewed rows), `TestRollupClassifyViewDates` |
| A master can be a custom object, or a standard object over a custom detail. | 2, 3, 6, 8 | `TestRollupDefinitionChecks` (setup-object master, detail not custom), `TestRollupClassifyUnsupported` (standard detail, Q63-01), `TestRollupWriteTenantIsolation` (roll-up on Account), `TestRollupLoadOpportunityMaster` |
| The detail object cannot change and no field the definition names can be deleted. | 13, 14 | `TestRollupGuardFieldDelete`, `TestRollupGuardObjectDelete`, `TestRollupGuardDestructiveDeploy`, `TestRollupUpdateTx`, `TestRollupChangeWords`, `TestRollupDeployRefusedChange` |
| The master-detail field cannot become a lookup (holds today; the new part is the delete guard). | 13 | `TestRollupGuardFieldDelete` |
| A changed definition, and a request, cause a mass recalculation. | 9, 11, 13, 14 | `TestRollupJobQueuedOnCreate`, `TestRollupJobRunsToEnd`, `TestRollupJobSuperseded`, `TestRollupUpdateTx`, `TestRollupDeployChange`, `TestSchemaRollupRecalculate` |
| A mass recalculation runs no validation: the value is a direct write. | 6, 9 | `TestRollupJobSkipsMasterRule` (job batch) |
| With multiple currencies the value is in the master's currency. | 5, 6 | `TestRollupCalcMultiCurrency`, `TestRollupWriteCurrency` |
| A detail field hidden by field-level security is still calculated. | 5 | `TestRollupCalcHiddenFieldCounted` |
| Edit pages (differs): the edit form shows the roll-up read-only. | 16, 17 | `web/test/rollup-calculating.test.ts` (edit form case), Playwright `connected/rollup-read-only` |
| The four summary members of a `CustomField`; `summarizedField` null only for count. | 2, 11, 14 | `TestRollupDefinitionChecks` (count with a field, sum without), `TestSchemaRollupDefinition`, `TestRollupDeploy`, `TestRollupRetrieveRoundTrip` |
| A `FilterItem` without `valueField` and `within` (D63-14). | 2, 3, 11, 14, 15 | `TestRollupClassifyUnsupported` (`valueField`), `TestRollupClassifyInvalid` (`within`), `TestRollupDefinitionRoundTrip` (a stored `valueField` fails the load), `TestSchemaRollupInvalid`, `TestRollupDeployUnsupported`, `TestRollupDeployInvalid`, `TestDryRunRollupInvalid` |
| A filter value the calculation cannot type is invalid (departure 31). | 3 | `TestRollupClassifyFilterValues` |
| 25 roll-ups per object (also G63-15). | 2, 3 | `TestRollupDefinitionLimit`, `TestRollupDefinitionReplace`, `TestRollupClassifyRedeploy` |
| The definition is stored and read back strictly; `RollupsOver` is indexed (departure 19). | 2 | `TestRollupDefinitionRoundTrip`, `TestRollupFieldInputMembers`, `TestRollupsOver`, `TestRollupIndexCopies`, `TestRollupIndexFoldsLikeObject` |
| Right at commit on create, update, reparent, delete and undelete (departures 9, 10, 20). | 6, 7, 8 | `TestRollupWriteCreate`, `TestRollupWriteUpdate`, `TestRollupWriteReparent`, `TestRollupDeleteDetail`, `TestRollupDeleteMasterJunction`, `TestRollupDeleteNestedCascade`, `TestRollupUndeleteDetail`, `TestRollupUndeleteMaster`, `TestRollupUndeleteMasterStaleBinCopy`, `TestRollupUndeleteJunction` |
| Right on REST, Collections, Composite and Bulk; read by SOQL and describe; refused as a written value on every path. | 12, 17 | `TestRollupPathsWrite`, `TestRollupPathsRead`, `TestRollupPathsRefuseWrite`, Node `candidate-rollup-steps.test.ts`, acceptance step `rollup-summary/calculated` (CI only) |
| A master the caller cannot use answers as a missing one and is never waited for. | 6 | `TestRollupWriteHiddenMaster`, `TestRollupWriteUpsertHiddenMaster` |
| A load defers the calculation to its derived phase, which runs an object's own arm first (departure 29). | 8 | `TestRollupLoadDefers`, `TestRollupLoadOpportunityMaster`, `TestRollupLoadQuoteLockOrder` |
| The job table: columns, keys, cascades, row-level security and tenant isolation, upgrade (departure 28). | 4 | `TestRollupJobsMigration`, `TestRollupJobsTenantIsolation`, `TestRollupJobsUpgrade` |
| The job: batches, resume, status, retries of passing errors, failure, cleanup, tenants in turn, writers beside a batch (departures 11, 26). | 9 | `TestRollupCalcBatch`, `TestRollupJobResume`, `TestRollupJobRetriesPassingError`, `TestRollupJobPassingErrorLimit`, `TestRollupJobRunBatchFailed`, `TestRollupJobCleanDone`, `TestRollupJobTenantRotation`, `TestRollupJobStatus`, `TestRollupJobRunToEndBesideWorker`, `TestRollupJobRunToEndLooksAgain`, `TestRollupJobNoExclusiveCatalogLock`, `TestRollupJobWriterBesideBatch` |
| The metadata worker runs batches in turn with deploys; a tenant export and a load run none (departures 16, 25). | 10 | `TestRollupWorkerRotation`, `TestRollupWorkerResetsRunning`, `TestRollupWorkerTenantOnly`, `TestRollupWorkerDeployOnly`, `TestRollupWorkerCleansDone` |
| The CLI waits for the calculation, inspect shows each roll-up and its state. | 11 | `TestSchemaRollupCreate`, `TestSchemaRollupInspect` |
| The roll-ups endpoint: status per field, unknown object, nothing unreadable named, OpenAPI contract. | 12 | `TestRollupsEndpoint`, `TestRollupsEndpointNotFound`, `TestRollupsEndpointHidesUnreadable`, `TestOpenAPIDescribesRollups` |
| Changes and conversion: a stored artifact becomes live by a supported redeploy; an unsupported redeploy over a live roll-up fails and keeps the live definition (departure 24, D63-09); a plain field of the roll-up's result kind over a live roll-up is refused as a change of type. | 13, 14 | `TestRollupConvertStored`, `TestRollupDeployOverArtifact`, `TestRollupDeployUnsupportedOverLive`, `TestRollupDeployRefusedChange` |
| One bundle carries master, detail and roll-ups (departure 7). | 14 | `TestRollupDeployBundleOrder` |
| A detail that a cascade from `PricebookEntry` reaches is unsupported, and a reference that would make it reached is refused (departure 23). | 3, 13 | `TestRollupBinAlongReaches`, `TestRollupClassifyUnsupported`, `TestRollupGuardReference`, `TestRollupGuardReferenceDeploy` |
| The dry run reports `rollup-not-live` only for unsupported roll-ups; a supported one's data column is still dropped. | 15 | `TestDryRunRollupSupported`, `TestDryRunRollupUnsupported`, `TestDryRunRollupInvalid`, `TestDryRunRollupDataColumn` |
| G63-01 filters combine with AND, with the list view's meaning. | 3, 5 | `TestRollupClassifyFilterOperations`, `TestRollupFilterSQL`, `TestRollupFilterMatchesListView` |
| G63-02 empty set: COUNT and SUM 0, MIN and MAX null. | 2, 5, 6 | `TestRollupDefinitionColumnDefault`, `TestRollupCreateFieldColumn`, `TestRollupCalcEmptySet`, `TestRollupWriteNewMasterZero` |
| G63-03 a formula operand stays stored. | 3, 11, 14, 15 | `TestRollupClassifyUnsupported`, `TestSchemaRollupUnsupported`, `TestRollupDeployUnsupported`, `TestDryRunRollupUnsupported` |
| G63-04 a roll-up operand stays stored. | 3, 14 | `TestRollupClassifyUnsupported`, `TestRollupDeployUnsupported` |
| G63-05 describe flags. | 2, 12 | `TestRollupDefinitionKinds`, `TestRollupCreateFieldColumn`, `TestRollupPathsRead` |
| G63-06 `LastModifiedDate` and `LastModifiedById` stay; `SystemModstamp` moves. | 5 | `TestRollupCalcKeepsLastModified` |
| G63-07 detail data the caller cannot see is counted. | 5 | `TestRollupCalcHiddenFieldCounted` (a hidden field), `TestRollupCalcHiddenRowCounted` (a row hidden by sharing) |
| G63-08 closed by Plan 65. | 6 | `TestMasterRuleFailsDetailCreate` |
| G63-09 a relative date filter value stays stored. | 3, 14 | `TestRollupClassifyUnsupported`, `TestRollupDeployUnsupported` |
| G63-23 a filter on a stored-only detail field stays stored. | 3 | `TestRollupClassifyUnsupported` |
| G63-10 accepted; the lock order outside its exceptions, and `UNABLE_TO_LOCK_ROW` for a row that moved. | 5, 6, 7 | `TestRollupLockSortOrder`, `TestRollupWriteConcurrentSameMaster`, `TestRollupWriteUpsertConcurrent`, `TestRollupWriteUpsertMoved`, `TestRollupWriteReparentRace`, `TestRollupDeleteJunctionConcurrent`, `TestRollupDeleteJunctionChanged`, `TestRollupDeleteUpdateSameRow`, `TestRollupDeleteLockOrder`, `TestRollupDeleteRootMoved`, `TestRollupDeleteTwiceAtOnce`, `TestRollupDeletePlanMissingRoot` |
| G63-12 a changed conversion rate recalculates nothing. | 6 | `TestRollupWriteCurrency` |
| G63-13 system audit fields cannot be summarized or filtered on. | 2 | `TestRollupDefinitionChecks` (the six `IsAuditField` names) |
| G63-14 an overflowing sum fails with `NUMBER_OUTSIDE_VALID_RANGE` (400). | 5, 9, 12 | `TestRollupCalcOverflow`, `TestRollupJobFailed`, `TestRollupPathsWrite` (overflow case) |
| G63-16 `summaryOperation` read in any case, written lower case. | 2, 11, 14 | `TestRollupDefinitionKinds`, `TestSchemaRollupDefinition`, `TestRollupDeployRedeployUnchanged`, `TestRollupRetrieveRoundTrip` |
| G63-18 a filter item's `field`, qualified on retrieve. | 3, 14 | `TestRollupClassifySupported` (bare and qualified forms), `TestRollupClassifyInvalid` (another object's prefix), `TestRollupRetrieveRoundTrip` |
| G63-19 a removed roll-up's object in a load's derived phase is `INVALID_TYPE`. | 8 | `TestRollupLoadInvalidType` |

Not covered: a changed `summaryForeignKey`, because it needs two
master-detail fields to one master; the deploy tests of Task 14 do not
change it.

Go tests added by this plan, per package:

| Package | Tests |
|---|---|
| `cmd/salescompel` | 6 |
| `internal/dryrun` | 4 |
| `internal/metadata` | 19 |
| `internal/metadeploy` | 17 |
| `internal/migration` | 3 |
| `internal/platform` | 7 |
| `internal/records` | 41 |
| `internal/rollup` | 23 |
| Total | 120 |

Besides the Go tests: the web unit test `web/test/rollup-calculating.test.ts`;
the Node test `compat/clients/node/test/candidate-rollup-steps.test.ts`; the
acceptance step `rollup-summary/calculated`
(`compat/clients/node/src/candidate-rollup-steps.ts`); and the Playwright
step `connected/rollup-read-only` (the roll-up case in
`web/test/field-types.spec.ts`). The acceptance step and the Playwright step
run in CI only.

## Upgrade

- The field definition is forward-only: an older binary cannot read a
  catalog that holds a roll-up.
- Stored roll-up artifacts are not converted on upgrade; redeploy them
  (D63-09).
- Existing records are calculated by the job after a roll-up is created or
  changed. `salescompel schema rollup recalculate` repairs or refreshes the
  values.
- A count or sum roll-up on a standard object adds a `DEFAULT 0` column to
  that object's shared table. Other tenants never see it.
- The migration `0032_rollup_jobs.sql` is renumbered at merge if `main` has
  moved.

## Open questions for the maintainer

Q63-01 (standard pairs), Q63-02 (the existing opportunity roll-up) and
Q63-03 (no field editor in the app) are in the spec with a recommendation
each.
