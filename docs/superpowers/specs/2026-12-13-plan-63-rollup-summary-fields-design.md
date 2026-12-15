# Plan 63 — Roll-up summary fields: design

Issue: [#111](https://github.com/occupysaas/salescompel/issues/111) ·
Brief: [docs/paths/plan-63-rollup-summary-fields.md](../../paths/plan-63-rollup-summary-fields.md) ·
Roadmap §5 item 1 ([#85](https://github.com/occupysaas/salescompel/issues/85)) ·
Paths design: [2026-12-12-declarative-logic-paths-design.md](2026-12-12-declarative-logic-paths-design.md).

## Intent

A roll-up summary field on a master record shows the count, sum, lowest or
highest value of its detail records. SalesCompel keeps such a definition as
a stored artifact today: no column, no value, never described, and the dry
run reports `rollup-not-live` as a blocker. This plan calculates the value,
keeps it right on every write to a detail record, and serves it everywhere a
field is read.

## Goals

- `COUNT`, `SUM`, `MIN` and `MAX` over the detail records of a custom
  master-detail relationship, with filter criteria.
- The value is right when the transaction that changed a detail record
  commits: create, update, delete, undelete and reparent, through REST,
  sObject Collections, Composite, Bulk and a data load.
- A roll-up that is created or changed is calculated for the records that
  already exist by a background job, outside the deploy's transaction.
- The value is an ordinary field for every read path (REST, SOQL, list
  views, reports, layouts, describe) and is refused on every write path.
- Deploy and retrieve of `Summary` custom fields, `schema field create` for
  them, and no `rollup-not-live` finding for a roll-up this plan calculates.

## Non-goals

- Roll-ups whose summarized field or filter field is a formula field. They
  need Plan 61; the definition stays stored and the dry run says why (G63-03).
- Roll-ups over lookup relationships. H1 and H2 define a roll-up only over
  a master-detail relationship; one paragraph of H1 speaks of a roll-up that
  "pulls data from" a lookup field and is not understood (G63-17).
- A roll-up that summarizes another roll-up field (G63-04).
- Pending Q63-01: roll-ups over the standard parent-child pairs (Account
  and Opportunity, Opportunity and its line items, Quote and its line items,
  Campaign and its members).
- Pending Q63-03: a screen that creates or edits fields. The app has none
  for any field type.
- Recalculation when a conversion rate changes. Plan 54 recalculates nothing
  then (G54-13); roll-ups follow it (G63-12).

## Anti-goals

- No second write path. The roll-up value is written by the record service,
  in the transaction of the detail record's write.
- No change to `internal/soql`. The value is a column of an existing kind.
- No delta arithmetic. A value is always the aggregate over the detail rows
  that exist, so it cannot drift.

## What the documentation says

No Salesforce org was contacted: there is no authorized org for this plan
(brief, "Risks"). On 2026-12-13 the automated reader got only a loading
shell from the `help.salesforce.com` articles and HTTP 403 from
`developer.salesforce.com`. That refusal was a stop; no other fetcher, proxy
or mirror was used. On 2026-12-14 H1, H2 and M1 were read in full in an
ordinary browser (M1 also in its `.md` form, same address). A row marked
`documented` is on the named page; `extract` still comes from a search
extract of a page not read in full; everything else is `assumed` and is a
gap in the [record](../../compat/plan-63-rollup-summary-fields.md), which
lists what else the pages say.

Sources: H1 "Roll-Up Summary Field" and H2 "Create a Roll-Up Summary Field"
(`help.salesforce.com`, ids `platform.fields_about_roll_up_summary_fields`
and `platform.fields_defining_summary_fields`); M1 Metadata API `CustomField`
(`developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-customfield.html`);
T1 Tooling API `FieldDefinition` (not read, no longer relied on); K1
knowledge article 000386702 (not read).

| Statement | Status |
|---|---|
| The four types are COUNT, SUM, MIN and MAX. COUNT totals the related records; MIN and MAX look at the directly related records. | documented (H1, H2) |
| SUM takes number, currency and percent fields. MIN and MAX take those and date and date-time fields. An auto number field cannot be aggregated. | documented (H1, H2) |
| A filter narrows the detail records that count. Long text area, multi-select picklist, Description, cross-object formula and lookup fields, and system fields "like Last Activity", cannot be filter fields. | documented (H1) |
| A changed definition (function or aggregated field; H1 also names the object, which the next row says cannot change) causes a mass recalculation; a forced mass recalculation exists; calculating can take up to 30 minutes. A mass recalculation does not run workflow rules or field validations. | documented (H1) |
| After creation the detail object cannot be changed, no field the definition names can be deleted, and the master-detail relationship cannot become a lookup. | documented (H1) |
| A detail field the user cannot see because of field-level security is still calculated. | documented (H1) |
| An object has 25 roll-up summary fields by default, 40 at most. | extract (K1; not on H1 or H2; G63-15) |
| With multiple currencies the master record's currency is the roll-up's currency, and a detail value in another currency is converted to it. A changed conversion rate recalculates roll-ups. | documented (H1); the last sentence is not built (G63-12) |
| `summarizedField` is the field on the detail row and may be null only for count. `summaryForeignKey` is the master-detail field on the child. `summaryFilterItems` is a `FilterItem[]`; a `FilterItem` has `field` and `operation` (required), `value` and `valueField`. | documented (M1) |
| `summaryOperation` is a `SummaryOperations` value. M1 lists `Count`, `Min`, `Max`, `Sum` and writes `count` in the text of `summarizedField`; the spelling in a retrieved file is not shown. | documented (M1); spelling assumed lowercase (G63-16) |
| `FilterOperation` is one of `equals`, `notEqual`, `lessThan`, `greaterThan`, `lessOrEqual`, `greaterOrEqual`, `contains`, `notContain`, `startsWith`, `includes`, `excludes`, `within` (distance criteria only). | documented (M1), for every `FilterItem`; which of them a roll-up filter takes, and their meaning there, is assumed to be the list view's (G63-01) |
| Several filter items combine with AND. | assumed (G63-01) |
| With no matching detail record COUNT and SUM are 0, MIN and MAX are null. | assumed (G63-02) |
| Describe gives the field the type of its result, `calculated: true`, `createable: false`, `updateable: false`, `nillable: true`. | assumed (G63-05) |
| A changed roll-up value does not change the master's `LastModifiedDate` or `LastModifiedById`; it changes `SystemModstamp`. | assumed (G63-06) |
| The roll-up counts detail records the user cannot see. | assumed (G63-07); H1 says it only for hidden fields |
| A detail write that changes a roll-up runs the master's validation rules, and a rule that fails refuses the detail write. A changed roll-up can also run assignment rules. | documented (H1); not built here: the direct write runs no rule of the master (validation rules exist since Plan 62; their place after a roll-up is Plan 65's, G63-08) |

## Approaches

**A. A real column of the result's kind (chosen).** The roll-up is a field
of kind Number, Currency, Percent, Date or DateTime with `Calculated` set and
its summary definition in the field's options. Every read path already
serves such a column, and every write path already refuses a field that is
neither createable nor updateable (`Validate`, field permissions, data load,
search index). `internal/soql` and `internal/reports` do not change.

**B. A new active kind `RollupSummary`.** One kind would have five value
types, so every switch on the kind in `internal/soql`, `internal/reports`
and the validators would need a second question. More safety-critical code
changes for the same result.

**C. Computed at read time** (a subquery wherever the field is selected).
Nothing to keep in step, but every filter, sort and report on the field
turns into an aggregate per row, and the field could not be indexed. The
roadmap's phrase is "recalculation inside the child's transaction".

## Design

### Scope of a roll-up

- The detail object is a custom object with a MasterDetail field (a
  standard object cannot be the detail side today).
- The master is the object that field points to: a custom object, or a
  standard record object such as Account or Opportunity, where the column
  is added like any custom field. A setup object cannot carry a roll-up.

### Definition and storage

- `metadata.Options` gains `Summary *Summary`: the detail object, the
  master-detail field on it (`ForeignKey`), `Operation`
  (`count|sum|min|max`), `Field` (empty for count) and `Filters` (field,
  operation, value). `FieldInput` gains the same members; its `Type` for a
  roll-up is `RollupSummary`, and `BuildField` turns that into the result's
  kind before its active-kind check. The persisted definition stays version
  2 with the new optional member. An older binary cannot read a catalog
  that holds one (`DecodeDefinition` rejects unknown keys): forward-only,
  said in the upgrade notes.
- `BuildField` derives the rest. Kind and column type: COUNT →
  Number(18,0); SUM → the summarized field's kind with precision 18 and its
  scale; MIN and MAX → the summarized field's kind, precision and scale.
  `Calculated` true, `Nillable` true, `Createable` and `Updateable` false,
  no described default, not unique, not an external id. The live column of
  a COUNT or SUM gets the database default `0`, so a master created later
  starts at 0 (D63-03); the bin twin takes the bare type as for every field.
- Structural checks in `internal/metadata`, each with its own message: the
  master is the object the field is on and is not a setup object;
  `ForeignKey` is a MasterDetail field of the detail object that points to
  it; the operation and the summarized field's kind fit the kinds named
  for `BuildField` above;
  the summarized field and every filter field are real fields of the detail
  object, not calculated, and not a system audit field (`CreatedDate`,
  `LastModifiedDate`, `SystemModstamp`, the two `…ById`: they change
  without passing the write step, G63-13); a filter field is none of long
  text area, multi-select picklist, lookup or master-detail; at most 25
  roll-ups on the object.
- Filter operation and value checks live in a new package
  `internal/rollup`, which may import `internal/listviews` (metadata cannot:
  listviews reaches it through soql). Deploy and the CLI call it before
  `metadata.CreateFieldTx`.
- A definition this plan leaves out (formula operand, roll-up operand,
  standard pair, relative date in a filter, a filter item with `valueField`)
  is unsupported, not invalid:
  deploy and the CLI keep it as a stored artifact of kind `RollupSummary`,
  as today, and say why. `RollupSummary` stays in `storedOnly` for that.
  Any other failed check is invalid and fails the deploy or the command.
- New dependency checks: a detail field named by a roll-up (foreign key,
  summarized field, filter field) cannot be deleted, and the detail object
  cannot be deleted, while the roll-up exists. Deleting the roll-up or its
  master object removes its job rows with it.
- `Snapshot.RollupsOver(object)` answers "which roll-ups summarize this
  object", built once per snapshot.

### Filters

Operations and values follow `listviews.ValidFilter`; relative date values
(`TODAY`, `LAST_N_DAYS:n`) are sorted out before it as unsupported, because
a stored value cannot follow the calendar (G63-09). A filter item with
`valueField` is sorted out the same way; the operation `within` fails
`ValidFilter` and is invalid (D63-14). The list view code
emits SOQL, so the roll-up gets its own builder in `internal/records` that
emits parameterized SQL over the detail alias, with the list view's
meaning: `notEqual` also matches null, text compares without case, a
picklist value list is split on commas, `contains`, `notContain` and
`startsWith` escape the pattern. Several filters combine with AND (G63-01).
A test pins each operation against the result of the same filter as a list
view.

### Calculation

One function in `internal/records` calculates the roll-ups of one master
object over one detail object for a set of master ids. **It requires those
masters locked by an earlier statement**, as `recountCampaigns` does: a
subquery in the statement that waits for the lock would read the snapshot
from before the wait and write a stale value.

```sql
SELECT id FROM <master> WHERE tenant_id=$1 AND id=ANY($2) ORDER BY id FOR NO KEY UPDATE;
UPDATE <master> m SET (<col>, …) = (
  SELECT <agg>, … FROM <detail> d
  WHERE d.tenant_id = m.tenant_id AND d.<fk> = m.id),
  system_modstamp = now()
WHERE m.tenant_id = $1 AND m.id = ANY($2) AND (<col>, …) IS DISTINCT FROM (same subquery);
```

`<agg>` is `count(*)`, `coalesce(sum(x),0)`, `min(x)` or `max(x)`, each
with `FILTER (WHERE <filters>)`. The master-detail column already has an
index. The statement is a direct write like `rollUpOpportunity`: an
ordinary update would refuse the field. It checks no permission of the
caller and covers rows the caller cannot see (G63-07). `LastModifiedDate`
and `LastModifiedById` stay (D63-08). A sum that no longer fits the column
fails the detail write with `NUMBER_OUTSIDE_VALID_RANGE` (400), not a raw
database error (code assumed, G63-14).

Multi-currency (Plan 54): when the tenant has it on and the summarized
field is a currency, each detail amount is converted from the detail
record's currency to the master's with the formula campaign totals use
(`amount * master rate / detail rate`), then aggregated; the result is
rounded to the column's scale. A master whose own `CurrencyIsoCode` changes
is calculated in that update (`updateCurrency` skips the read-only column).
A changed rate recalculates nothing (G63-12).

### Keeping it right on writes

The record service gets one generic step, used by every object that
`RollupsOver` names. It is not a hook (custom objects have none, and
`HookLoadBehaviors` does not list it): its load behaviour is "deferred",
written into the `load_mode.go` comment and the record.

| Write | Where the step sits |
|---|---|
| Create of a detail record | In `insertRecord` after `checkLookups`, so a missing or hidden master keeps its error: lock the masters; after the insert, calculate them. |
| Update | Relevant when the written fields include the foreign key, a summarized field or a filter field, or `CurrencyIsoCode` for a currency roll-up in a multi-currency tenant. Before the row is locked: lock the old and new masters; after the update, calculate both. |
| Delete of a detail record | In `deleteLive` before `cascadeSet`: lock the master; after `removeRecord`, calculate it. |
| Delete of a master | Its detail rows go with it. For junction rows see below. |
| Undelete | A generic step in `runUndeletes`, before the campaign counts: every restored row of an object that carries roll-ups (its bin copy may predate a changed definition) and every live master of a restored detail row. |
| Reparent | An update of the foreign key: both masters, as above. |
| Data load (`p.Load`) | The masters are recorded as touches. `recomputeDerived` first calculates the generic roll-ups of every touched object that has any, then runs the object's own arm (Opportunity, Quote, Campaign) if there is one; an object with roll-ups and no arm ends there instead of `INVALID_TYPE`. |
| Bulk, Collections, Composite | They call the same record functions; nothing of their own. |

**Lock order.** Masters are locked `FOR NO KEY UPDATE` before the detail
row is touched, sorted by master table name and then id when there are
several. That lock does not hold up the foreign-key check of another
detail insert (KEY SHARE). For one master this is the order a master's
delete takes (master, then detail rows), so writes to the detail rows of
one shared master queue behind each other and cannot deadlock. The master
ids of an existing row are read without a lock and checked again once the
locks are held; a row whose master changed meanwhile fails with
`UNABLE_TO_LOCK_ROW` (409), as `activity.go` does.

**Junction rows in a cascade.** A delete that will cascade to detail rows
with a second master that stays would lock that master after its root, the
reverse of a writer's sorted order. So `deleteLive` first reads, without
locks, the surviving masters of the rows the cascade will reach, locks
them and the root in table-then-id order (the root `FOR UPDATE`, the others
`FOR NO KEY UPDATE`), then runs `cascadeSet` and compares: a surviving
master that was not locked fails the delete with `UNABLE_TO_LOCK_ROW`.
`prepareCascade` gets a generic branch that hands those masters to
`cascadeEffects`, and `fx.run` calculates them before the campaigns.

**What remains** (G63-10): two transactions that write detail rows of two
different masters in opposite order can deadlock in PostgreSQL. Bulk
retries the chunk; the other paths report the error as they do today for
opportunity line items. And each detail write aggregates all detail rows
of its master, so a Bulk chunk of 200 rows for one large master does that
200 times (G63-11).

The step costs one map lookup per write on an object without roll-ups.

### Recalculation job

A roll-up is calculated for every master when it is created, when its
operation, field or filters change, and on request
(`salescompel schema rollup recalculate <Object.Field>`, an addition to the
brief). It never runs inside the change's own transaction: that one holds
the catalog lock exclusively, and the lock is global, so every tenant's
writes would wait.

- The change inserts a row in a new table `sc_setup.rollup_jobs` (tenant,
  field id, status `Pending|Running|Done|Failed`, last master id done,
  error, timestamps; foreign key to the field with `ON DELETE CASCADE`;
  row-level security and a tenant-isolation test).
- The metadata worker takes one batch per turn, in rotation with deploy
  claims and across tenants: 200 masters in id order, in a tenant-scoped
  record transaction with the shared catalog lock, through the calculation
  function, the position saved with the batch. No batch takes the exclusive
  lock. At startup a `Running` row goes back to `Pending` and resumes from
  the saved id.
- Detail writes during the job lock and calculate their own master, so the
  job and the writes agree whatever the order.
- A job whose definition changed again ends; that change queued its own.
- `schema field create` and `schema rollup recalculate` run their job to
  the end themselves before they return, with the same batches.
- While a job is pending or running the field is "calculating".
  `GET .../candidate/sobjects/{object}/rollups` lists the object's
  roll-ups with definition and status, and `schema inspect` prints them.
  Like `storedFields` the endpoint answers 404 for an object the caller
  cannot read; it lists only roll-up fields the caller can read and leaves
  out detail and filter field names the caller cannot read. It goes into
  `api/candidate-openapi.yaml` with `x-source`.

The migration takes its number at merge. Its upgrade test shows a tenant
migrated from the previous version equal to a new one.

### Deploy, retrieve, CLI

- Deploy of a `CustomField` of type `Summary`: `field()` in
  `internal/metadeploy` stops sending every `Summary` to `storedField` and
  maps the XML onto `FieldInput` (`summaryForeignKey` `Detail__c.Master__c`,
  `summarizedField` `Detail__c.Amount__c`, `summaryOperation` read without
  regard to case, `summaryFilterItems`). Supported → a real field and a job; unsupported →
  a stored artifact and a deploy warning with the reason; invalid → the
  deploy fails with the check's message.
- A deploy over a stored artifact of the same name, now supported, deletes
  the `sc_catalog.artifacts` row and creates the field in the same step
  (`field()` and `createFieldTx` refuse that name today). Nothing converts
  stored artifacts on upgrade: the conversion needs the deploy's checks, so
  the operator redeploys (in the record and the upgrade notes).
- A deploy over an existing roll-up compares definitions, not `in.Type`
  with the field's kind. Label, operation, summarized field and filters may
  change while the detail object, the foreign key and the result's kind,
  precision and scale stay the same;
  anything else is refused with the existing "cannot change … on an existing
  field yet" message. An unsupported definition deployed over a live roll-up
  is refused the same way; it does not replace the live field.
- Retrieve writes a roll-up from its live definition: `type` `Summary` and
  the four summary members (`summaryOperation` in lower case, G63-16), which the live side owns in the merge with the
  stored remainder (a stale remainder must not bring back old filter
  items). A roll-up made with the CLI has no remainder and retrieves the
  same.
- `salescompel schema field create` accepts the roll-up members in its JSON
  definition, the operation in any case as in a deploy.

### Dry run

`rollup-not-live` stays the one code. A rule sees only its own component,
so the decision uses what the dry run already collects about the bundle
(`Meta.Computed` for formula and roll-up operands): the finding is raised
only for a `Summary` field this plan does not calculate, with the reason in
the message and in `docs/migration/dry-run-codes.md`. An invalid definition
is reported as the deploy would report it. A supported roll-up produces no
finding. A data column that maps to a roll-up keeps `computed-value-dropped`.

### App

- A calculated roll-up is an ordinary read-only field on record pages, list
  views and reports; it leaves the "Stored, not enforced" panel.
- A field that is calculating carries a short "Calculating" note on the
  record page, from the endpoint above, in every locale.

### Tests

- `internal/metadata` and `internal/rollup`: every check, kind and column
  derivation, the default 0, definition round trip, delete refusals, the
  25 limit.
- `internal/records` (database): each row of the write table for each
  operation; a new master reads 0; filters in and out, each operation
  against the list view; a junction object, also under a master's delete;
  reparent; undelete of a detail, of a master, and of a master whose
  roll-up changed while it was in the bin; load mode, also with an
  Opportunity master; a caller without access to the master; multi-currency;
  overflow; a master's validation rule on the roll-up is not run by the
  detail write (G63-08); tenant isolation of the values and of `sc_setup.rollup_jobs`;
  two concurrent writers on one master end with the right value, and a
  writer beside a job batch (waits use generous deadlines, no timing limit).
- The job: resume after a stop, a definition changed mid-job, rotation with
  a deploy, no exclusive catalog lock in a batch.
- `internal/metadeploy`: deploy, redeploy unchanged (also with the
  operation in another case), redeploy over an artifact, change, a refused
  change of the foreign key or the detail object, an unsupported definition
  over a live roll-up, retrieve round trip with and without a remainder
  (the operation in lower case), unsupported definitions (a `valueField`
  item among them) and invalid ones (`within` among them).
- `internal/dryrun`: the rule's two sides and an invalid definition.
- Acceptance (CI): a client step that deploys a master, a detail and four
  roll-ups, writes detail records through REST, Collections and Bulk and
  reads the values with SOQL and describe; a browser step for the read-only
  field.

## Open questions for the maintainer

- **Q63-01 Standard pairs.** The most used roll-ups in real orgs sit on
  Account over Opportunity and on Opportunity over its line items. Those
  detail objects have their own hooks and lock orders (Account, Opportunity,
  Quote, lines). Recommended: this plan does custom master-detail only and
  records the standard pairs as the next step, so the general mechanism
  lands small and reviewed first.
- **Q63-02 The existing opportunity roll-up** (brief, "Decisions needed").
  Recommended: later, with Q63-01. `rollUpOpportunity` also sets
  `HasOpportunityLineItem` and the price book and runs the opportunity's
  after-hook; it is not a plain aggregate.
- **Q63-03 Admin UI.** The brief lists "the admin UI for roll-up fields".
  The app has no screen that creates a field of any type. Recommended: the
  read-only field and the "Calculating" note above, and no field editor in
  this plan.

## Constraints

- Every roll-up write goes through `internal/records`; multi-record work is
  one transaction.
- `internal/records`, `internal/metadata` and `internal/migration` are
  reviewed as safety-critical; no file passes 500 lines (`write.go` is at
  420, `admin_tx.go` at 468: new code goes in new files).
- No test fails because the machine is slow.

## Left to the builder

- The names of the new files and functions.
- How the worker's rotation between deploys and batches is written, within
  the rules above.

## Calls made in this design

- D63-01 The value is a real column of the result's kind (approach A).
- D63-02 Always the full aggregate per master, never a delta (cost: G63-11).
- D63-03 Empty set: COUNT and SUM 0, also on a new master; MIN and MAX null (G63-02).
- D63-04 Masters are locked first, by an earlier statement, sorted by table and id; a cascade locks the surviving masters of junction rows with its root.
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
