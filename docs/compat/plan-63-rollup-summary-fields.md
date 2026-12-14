# Plan 63 — Roll-up summary fields: sources, decisions and gaps

Status: 2026-12-14 (UTC), planned: the
[implementation plan](../superpowers/plans/2026-12-13-plan-63-rollup-summary-fields.md)
is written; implementation has not started. Documentation only: no
Salesforce org was contacted, because no org is authorized for this plan.
The decisions (D63-01…14) are in the
[spec](../superpowers/specs/2026-12-13-plan-63-rollup-summary-fields-design.md),
"Calls made in this design"; they move here in the plan's last task
(Task 18). Final test names, counts and deviations follow with the
implementation.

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
| A detail write that changes a roll-up can fail on a validation rule of the master; a changed roll-up can run assignment rules. | H1 | the order of execution is Plan 65 (G63-08) |
| A changed conversion rate recalculates roll-ups. | H1 | Plan 54 recalculates nothing then (G63-12) |
| With advanced currency management some currency roll-ups are invalid. | H1 | SalesCompel has no advanced currency management |
| A roll-up that would hold an invalid value (29 February in a non-leap year is the example) is not recalculated and is marked invalid. | H1 | no such state here: a value is always the aggregate |
| In a list view or report a roll-up field cannot be filtered with starts with, contains, does not contain, includes, excludes or within. | H1 | holds today: list view and report filters both use `listviews.ValidFilter`, which gives the result kinds here (number, currency, percent, date, date-time) none of these |
| Deleting a roll-up through the Metadata API purges it at once, whatever `purgeOnDelete` says. | H1 | field deletion is unchanged by this plan |
| Campaign roll-ups are not recalculated when a lead or contact is deleted. | H1 | campaign roll-ups are Q63-01 |
| Filter values are entered and stored in the org's default language. | H2 | one language per stored value here; nothing to do |
| Viewing a definition needs View Setup and Configuration, editing it Customize Application. | H2 | the CLI and deploy have their own existing checks |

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
| G63-08 | The master's validation rules (enforced since Plan 62) and automation do not run when a roll-up value changes: the value is a direct write, so a detail write runs no rule of the master, although H1 says a master's rule can refuse the detail write. | Plan 65 places roll-ups and validation in the order of execution. Until then a master rule that reads a roll-up is skipped by the detail write and refuses the next edit of the master whose value breaks it. |
| G63-09 | A filter value that is a relative date (`TODAY`, `LAST_N_DAYS:n`) is unsupported: a stored value cannot follow the calendar. | A scheduled recalculation, in a later plan. |
| G63-10 | Two transactions that write detail rows of two different masters in opposite order can deadlock. | Accepted; Bulk retries, the other paths report it. |
| G63-11 | Every detail write aggregates all detail rows of its master. | A measurement on a dedicated server; delta arithmetic was refused (D63-02). |
| G63-12 | A changed conversion rate recalculates nothing. | With G54-13. |
| G63-13 | System audit fields cannot be summarized or filtered on: they change without passing the write step. H1 excludes system fields from filters and names only Last Activity. | An authorized org, for MIN and MAX of `CreatedDate`. |
| G63-14 | A sum that no longer fits the column fails with `NUMBER_OUTSIDE_VALID_RANGE` (400); the code is assumed. | An authorized org. |
| G63-15 | The limit of 25 comes from an extract; raising it to 40 is not built. | K1 read in full; a setting, if it is ever needed. |
| G63-16 | The spelling of `summaryOperation` in a file: M1 lists `Count`, `Min`, `Max`, `Sum` and writes `count` in running text. Deploy reads any case, retrieve writes lower case. | A retrieve from an authorized org. |
| G63-17 | One paragraph of H1 says a lookup field must forbid deleting its target "to be used in" a COUNT or SUM roll-up. H1 and H2 otherwise define roll-ups only over master-detail; the paragraph is not understood and nothing is built from it. | An authorized org, or a clearer page. |
| G63-18 | The form of a `FilterItem`'s `field` in a roll-up: M1 does not show it. Deploy accepts `Detail__c.Field__c` or a bare `Field__c`; retrieve writes the qualified form, as for `summarizedField`. | A retrieve from an authorized org. |

## Test map

Planned names; Task 18 fills in the final names and counts. None of these tests exists yet.

| Statement or gap | Task | Planned tests |
|---|---|---|
| A roll-up sits on the master and shows a value calculated from the detail records. | 2, 5 | `TestRollupCreateFieldColumn`, `TestRollupCalcOperations` |
| COUNT, SUM, MIN and MAX and the field kinds each takes. | 2, 5 | `TestRollupDefinitionKinds`, `TestRollupDefinitionChecks` (sum of Date, min of Text), `TestRollupCalcOperations` |
| An auto number field cannot be aggregated. | 2 | `TestRollupDefinitionChecks` (auto number row) |
| Filter criteria select the detail records that count. | 3, 5 | `TestRollupClassifySupported`, `TestRollupFilterSQL`, `TestRollupCalcOperations`, `TestRollupFilterMatchesListView` |
| Kinds not allowed as a filter field; system audit fields refused. | 2, 3 | `TestRollupDefinitionChecks` (LongTextArea, MultiselectPicklist, Lookup, MasterDetail, the six audit fields), `TestRollupClassifyUnsupported` (formula filter field) |
| The per-user view dates cannot be summarized or filtered on; `RecentlyViewed` cannot be a master. | 2, 3 | `TestRollupDefinitionChecks` (view date and RecentlyViewed rows), `TestRollupClassifyViewDates` |
| A master can be a custom object, or a standard object over a custom detail. | 2, 3, 6, 8 | `TestRollupDefinitionChecks` (setup-object master, detail not custom), `TestRollupClassifyUnsupported` (standard detail, Q63-01), `TestRollupWriteTenantIsolation` (roll-up on Account), `TestRollupLoadOpportunityMaster` |
| The detail object cannot change and no field the definition names can be deleted. | 13, 14 | `TestRollupGuardFieldDelete`, `TestRollupGuardObjectDelete`, `TestRollupGuardDestructiveDeploy`, `TestRollupUpdateTx`, `TestRollupDeployRefusedChange` |
| The master-detail field cannot become a lookup (holds today; the new part is the delete guard). | 13 | `TestRollupGuardFieldDelete` |
| A changed definition, and a request, cause a mass recalculation. | 9, 11, 13, 14 | `TestRollupJobQueuedOnCreate`, `TestRollupJobRunsToEnd`, `TestRollupJobSuperseded`, `TestRollupUpdateTx`, `TestRollupDeployChange`, `TestSchemaRollupRecalculate` |
| A mass recalculation runs no validation: the value is a direct write. | 6, 9 | `TestRollupWriteSkipsMasterRule` (detail write), `TestRollupJobSkipsMasterRule` (job batch) |
| With multiple currencies the value is in the master's currency. | 5, 6 | `TestRollupCalcMultiCurrency`, `TestRollupWriteCurrency` |
| A detail field hidden by field-level security is still calculated. | 5 | `TestRollupCalcHiddenFieldCounted` |
| Edit pages (differs): the edit form shows the roll-up read-only. | 16, 17 | `web/test/rollup-calculating.test.ts` (edit form case), Playwright `connected/rollup-read-only` |
| The four summary members of a `CustomField`; `summarizedField` null only for count. | 2, 11, 14 | `TestRollupDefinitionChecks` (count with a field, sum without), `TestSchemaRollupDefinition`, `TestRollupDeploy`, `TestRollupRetrieveRoundTrip` |
| A `FilterItem` without `valueField` and `within` (D63-14). | 3, 14, 15 | `TestRollupClassifyUnsupported` (`valueField`), `TestRollupClassifyInvalid` (`within`), `TestRollupDeployUnsupported`, `TestRollupDeployInvalid`, `TestDryRunRollupInvalid` |
| 25 roll-ups per object (also G63-15). | 2, 3 | `TestRollupDefinitionLimit`, `TestRollupDefinitionReplace`, `TestRollupClassifyRedeploy` |
| G63-01 filters combine with AND, with the list view's meaning. | 3, 5 | `TestRollupClassifyFilterOperations`, `TestRollupFilterSQL`, `TestRollupFilterMatchesListView` |
| G63-02 empty set: COUNT and SUM 0, MIN and MAX null. | 2, 5, 6 | `TestRollupDefinitionColumnDefault`, `TestRollupCreateFieldColumn`, `TestRollupCalcEmptySet`, `TestRollupWriteNewMasterZero` |
| G63-03 a formula operand stays stored. | 3, 11, 14, 15 | `TestRollupClassifyUnsupported`, `TestSchemaRollupUnsupported`, `TestRollupDeployUnsupported`, `TestDryRunRollupUnsupported` |
| G63-04 a roll-up operand stays stored. | 3, 14 | `TestRollupClassifyUnsupported`, `TestRollupDeployUnsupported` |
| G63-05 describe flags. | 2, 12 | `TestRollupDefinitionKinds`, `TestRollupCreateFieldColumn`, `TestRollupPathsRead` |
| G63-06 `LastModifiedDate` and `LastModifiedById` stay; `SystemModstamp` moves. | 5 | `TestRollupCalcKeepsLastModified` |
| G63-07 detail data the caller cannot see is counted. | 5 | `TestRollupCalcHiddenFieldCounted` (a hidden field), `TestRollupCalcHiddenRowCounted` (a row hidden by sharing) |
| G63-08 a detail write runs no rule of the master. | 6 | `TestRollupWriteSkipsMasterRule` |
| G63-09 a relative date filter value stays stored. | 3, 14 | `TestRollupClassifyUnsupported`, `TestRollupDeployUnsupported` |
| G63-10 accepted; the lock order outside its exceptions, and `UNABLE_TO_LOCK_ROW` for a row that moved. | 5, 6, 7 | `TestRollupLockSortOrder`, `TestRollupWriteConcurrentSameMaster`, `TestRollupWriteUpsertConcurrent`, `TestRollupWriteUpsertMoved`, `TestRollupWriteReparentRace`, `TestRollupDeleteJunctionConcurrent`, `TestRollupDeleteJunctionChanged`, `TestRollupDeleteUpdateSameRow`, `TestRollupDeleteLockOrder`, `TestRollupDeleteRootMoved` |
| G63-12 a changed conversion rate recalculates nothing. | 6 | `TestRollupWriteCurrency` |
| G63-13 system audit fields cannot be summarized or filtered on. | 2 | `TestRollupDefinitionChecks` (the six `IsAuditField` names) |
| G63-14 an overflowing sum fails with `NUMBER_OUTSIDE_VALID_RANGE` (400). | 5, 9, 12 | `TestRollupCalcOverflow`, `TestRollupJobFailed`, `TestRollupPathsWrite` (overflow case) |
| G63-16 `summaryOperation` read in any case, written lower case. | 2, 11, 14 | `TestRollupDefinitionKinds`, `TestSchemaRollupDefinition`, `TestRollupDeployRedeployUnchanged`, `TestRollupRetrieveRoundTrip` |
| G63-18 a filter item's `field`, qualified on retrieve. | 3, 14 | `TestRollupClassifySupported` (bare and qualified forms), `TestRollupClassifyInvalid` (another object's prefix), `TestRollupRetrieveRoundTrip` |

## Open questions for the maintainer

Q63-01 (standard pairs), Q63-02 (the existing opportunity roll-up) and
Q63-03 (no field editor in the app) are in the spec with a recommendation
each.
