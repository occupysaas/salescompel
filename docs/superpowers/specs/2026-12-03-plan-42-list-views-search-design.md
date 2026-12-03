# SalesCompel — Design: Plan 42, list views and search

Issue: [#32](https://github.com/occupysaas/salescompel/issues/32). Brief:
[plan-42-list-views-search.md](../../paths/plan-42-list-views-search.md).
Roadmap: [§3, Plan 42](2026-11-04-salescompel-first-release-roadmap-design.md#3-plans).
Status: draft for maintainer approval, 2026-12-03.

## Intent

A small team moving to SalesCompel needs to find records. They need to find
them in two ways: a saved list that shows "my open opportunities this
quarter" every morning, and a search box that finds "acme" wherever it
lives. Today each object has one fixed list built from its layout columns,
with a temporary sort and no filters. There is no search at all (G36-10).
Plan 42 adds:

- saved list views with filters, columns and sorting;
- global search in the application header;
- a SOSL subset and the Salesforce search and list-view REST resources;
- Recently Viewed records.

Unmodified clients (`sf data search`, JSforce, simple-salesforce) work
against these resources. Plan 42 is the last blocker of Plan 43 (reports),
which can reuse its filter model.

## Goals

1. **Saved list views.** Users create, edit, clone, rename and delete their
   own views in the browser. A view has filter rows (field, operator,
   value), an owner scope (all records or my records), up to 15 columns and
   one sort field. Views are private to their creator by default. A user
   with the new *Manage Public List Views* permission can make a view
   visible to everyone, and can edit or delete such views.
2. **Built-in views.** Every queryable object has built-in *All {plural}*,
   *My {plural}* and *Recently Viewed* views, visible to everyone. They
   can't be deleted.
3. **Global search.**
   - A search box in the application header shows the top matches across
     objects as you type. Enter opens a results page grouped by object.
   - Focusing the empty box shows recently viewed records.
4. **SOSL subset.**
   - `GET /search?q=` accepts the subset below.
   - `GET /parameterizedSearch` accepts the same subset in query-parameter
     form (the POST form is a gap).
   - `sf data search`, JSforce `conn.search()`, and simple-salesforce
     `search()`/`quick_search()` work unmodified.
5. **List-view REST resources.**
   - `GET sobjects/{o}/listviews`, `listviews/{id}`, `listviews/{id}/describe`
     and `listviews/{id}/results` match Salesforce's shapes.
   - JSforce `sobject().listviews()` and `listview(id).results()/describe()`
     work.
6. **Recently viewed.**
   - SOQL `FOR VIEW` records a view for the queried records.
   - `GET /recent` and JSforce `conn.recent()` return them, newest first.
   - The web record page uses `FOR VIEW` itself, so browsing in the app
     fills the list.
7. **Security parity with queries.**
   - Search and list views apply the same object, field, sharing and
     tenant rules as SOQL. Results always go through the Plan 29 engine.
   - A field the user can't read never makes a record match.
8. **Predictable ranking.** Ranking is our own documented relevance order,
   not a claim of Salesforce parity (maintainer decision, 2026-12-03).

## Non-goals

- Reports and dashboards (Plan 43).
- ListView Metadata API deploy and retrieve. That is Plan 35's (claimed)
  job; storage here uses Metadata ListView vocabulary so it can map
  directly.
- Sharing views with specific groups or roles. Views are private or
  everyone (maintainer decision, 2026-12-03); group sharing is a gap.
- Custom filter logic such as `1 AND (2 OR 3)`. Filters are ANDed only;
  this is a gap.
- Inline editing in list views, list view charts, Kanban, split view.
- SOSL features outside the subset (below).
- A dedicated search backend (Elasticsearch, OpenSearch, Meilisearch),
  unless the performance test fails (see Tests).
- Search suggestions (`/search/suggestions`), scope order
  (`/search/scopeOrder`) and search layouts. The header box uses the SOSL
  path directly.
- `FOR REFERENCE` and `LastReferencedDate`.

## Anti-goals

These would make the plan a failure even if every test passed:

- **Search leaking hidden data.** A record appears, or a count or ranking
  changes, because of a field the user can't read, a record they can't
  see, or another tenant's data.
- **Search drifting from saved data.** A record saved a moment ago is
  missing, or a deleted record still appears.
- **List views drifting from queries.** A list view showing records that
  the same SOQL query wouldn't return to that user. List views compile to
  SOQL; they never query tables directly.
- **Claiming Salesforce ranking.** The compat page states plainly that
  ranking is ours.
- **Echoing values in errors.** As with SOQL, error messages never echo
  search terms or filter values.

## Constraints

- Plan shape (roadmap §1): changelog review, Task 1 observation in the
  trial org under `CLEAN_ROOM.md`, forward-only migration with an upgrade
  test, OpenAPI entries with `x-source`, runtime with tenant isolation and
  permissions, localized UI, unmodified-client acceptance, documentation.
- Migrations are immutable once merged; the new one takes the next number
  at merge time.
- No source file over 500 lines.
- Candidate acceptance and Playwright run only in CI.
- PostgreSQL 17, pgx v5, row-level security on every new tenant table.
- The web app follows Plan 36's conventions: vue-i18n catalogs, keyboard
  access, RTL, light and dark themes.
- Plan 30 (record lifecycle, claimed) is changing the record write and
  delete paths, adding the recycle bin and undelete. Plan 42's index
  maintenance hooks into the same paths. Undelete must reindex; the spec
  for Plan 30 is told through the issue (see Coordination).

## Approaches

Decided with the maintainer, 2026-12-03:

**Search ranking.**

- **(a) chosen:** our own documented ranking. Text rank, then a Name-field
  boost, then last modified date, then Id. Tests check the result set and
  that the order is stable.
- **(b) rejected:** approximating Salesforce. Its ranking signals (recent
  views, ownership, activity) aren't public and are hard to observe. It
  costs more and the claim would be weaker.

**Who creates list views.**

- **(1) chosen:** users build views in the browser; views are private, or
  shared to everyone by permitted users; plus built-in views.
- **(2) rejected:** built-in views only. "Saved views" would really be
  presets.
- **(3) rejected:** group and role sharing of views. A large permission
  surface that small teams rarely need.

**Search storage.**

- **A chosen:** one shared index table.
  - It holds one row per searchable field per record, updated in the
    record's own transaction.
  - A search filters out unreadable fields, then loads results through the
    SOQL engine.
  - Custom objects and fields work without per-table schema changes.
- **B rejected:** a full-text column and index on every object table.
  Excluding unreadable fields needs one index per field. Every catalog
  change would have to manage them.
- **C rejected:** `ILIKE` or trigram matching with no index. It's slow at
  real sizes and gives no relevance order.

## Design

### Searchable objects

A new catalog flag, `Searchable`, decides which objects search covers and
which get built-in list views.

- **True:** Account, Contact, Opportunity, every custom object, and the
  later track C objects as they land.
- **False:** setup and sharing objects (Organization, User, Profile,
  permission objects, groups, shares, roles), OpportunityStage,
  OpportunityHistory and OpportunityContactRole.
- Setup writers therefore need no index upkeep. Describe reports the flag
  as `searchable`.
- "Every searchable object" and "every queryable object" below both mean
  `Searchable` objects.

### Search index

A new table, `sc_search.field_terms`:

| Column | Holds |
| --- | --- |
| tenant_id | tenant; RLS key |
| object_id | catalog object |
| record_id | record ID |
| field_id | catalog field |
| field_class | `name`, `email`, `phone` or `other`, for `IN … FIELDS` |
| terms | `tsvector` built with the `simple` configuration |

- Primary key `(tenant_id, record_id, field_id)`, with a GIN index on
  `terms`.
- **Text search configuration.** `simple`: no stemming and no stop words.
  The app is multilingual, and Salesforce-style search matches words and
  prefixes rather than stems.
- **Phone values** are also indexed as digits only, so `5551234` finds
  `(555) 123-4…`.
- **Email values** are indexed whole and split at `@` and `.`.
- **Name fields:**
  - Contact's generated `Name` is indexed as one `name`-class row,
    recomputed from the stored row after every write that changes its
    parts.
  - `FirstName` and `LastName` are also indexed, as `name`-class rows of
    their own.
  - A match counts only through a row whose field the user can read. The
    Name boost applies when any readable `name`-class field matched.
- **Searchable field types:** Name fields, `string`, `textarea` (not long
  or rich text), `email`, `phone`, `url` and `picklist` (stored value).
  Task 1 observation confirms or adjusts this list, and the decision is
  recorded.
- **Not indexed:** encrypted and stored-not-enforced definitions,
  formulas, numbers and dates. Number search is a gap.

**Maintenance.**

- Every record create and update replaces that record's rows for the
  changed searchable fields, in the same transaction. Deletion removes
  the rows.
- **Master-detail cascades.** Children are removed by PostgreSQL
  `ON DELETE CASCADE`, so the delete path first collects the descendants
  of the deleted record through master-detail fields. It then removes
  their index rows in the same transaction.
- **Plan 30 undelete** must reindex the restored record and its restored
  descendants (see Coordination).
- The work lives in the generic write path (`insertRecord`,
  `updateRecord`, delete), not in per-object hooks. Every object then gets
  it, including Composite, Collections and the future Bulk ingest.
- Catalog changes:
  - Adding a searchable field indexes that field's existing values.
  - Removing a field, or changing its type away from searchable, deletes
    its rows.
  - Field-level security changes need no reindex, because the filter
    applies at query time.
- **Backfill.**
  - The migration creates the table.
  - Startup fills it for every tenant whose `sc_search.backfill` row is
    missing, in batches, before the server accepts requests. Completion is
    recorded per tenant.
  - A partial index is therefore never served, and clients never need a
    "still indexing" error.
  - Startup time grows with data size once, at the upgrade. The startup
    log reports progress.
  - The upgrade test proves existing records are found after the upgrade.

### Search execution

Given a parsed search (from SOSL or the header box):

1. For each requested object the user can read, take the searchable fields
   the user can read.
   - `IN NAME/EMAIL/PHONE FIELDS` narrows them by `field_class`.
   - `IN ALL FIELDS` is the default.
2. Match the `tsquery` against `field_terms` rows for those fields only.
   - Rank each record by the best text rank over its matching rows, plus a
     fixed boost when a Name field matched.
   - Ties order by last modified date (newest first), then Id.
3. Load the matches through the Plan 29 engine as the searching user, with
   `SELECT <fields> FROM <object> WHERE Id IN (<matches>) [AND <WHERE>]`.
   - Sharing and field security apply here.
   - Rows the engine doesn't return are dropped.
4. **No candidate cap.** Every index match the user could see is
   considered, so a visible record is never lost below an arbitrary
   cutoff.
   - **Without `ORDER BY`:** the engine loads matches in rank order, in
     batches, until the object's limit and offset are satisfied or the
     matches run out.
   - **With `ORDER BY`:** the match set is passed to the engine as a
     set-valued predicate (for example `id = ANY($n)` or a join to the
     match query), so the engine sorts and limits in one statement.
   - The builder chooses the mechanism. The performance test covers both
     paths.
5. Overall `LIMIT` and per-object `LIMIT` apply after security filtering,
   so hidden records never use up a limit.
   - Defaults: 2,000 overall and 200 per object for API requests.
   - The header box asks for 5 per object.

**Term syntax (shared by SOSL and the header box).**

- Words, which match whole words or, with a trailing `*`, prefixes.
- `"quoted phrases"`, which must match adjacent words.
- `AND`, `OR` and `AND NOT`, with parentheses.
- Adjacent words mean AND.
- A term shorter than 2 characters (ignoring `*`) is an error.
- Matching is case-insensitive and does not fold accents, consistent with
  Plan 29's SOQL text equality (simple case mapping, no normalization).
  No PostgreSQL extension is required. Accent folding is a gap.

### SOSL subset

```
FIND {terms} [IN ALL FIELDS | NAME FIELDS | EMAIL FIELDS | PHONE FIELDS]
  [RETURNING Object [(field, … [WHERE soql-condition]
                       [ORDER BY field [ASC|DESC] [NULLS FIRST|LAST]]
                       [LIMIT n] [OFFSET n])], …]
  [LIMIT n]
```

- `FIND` also accepts the quoted form `FIND 'terms'`, which REST clients
  use.
- `WHERE` and `ORDER BY` inside `RETURNING` reuse the Plan 29 parser and
  validation for that object.
- **Without `RETURNING`**, every searchable object the user can read is
  searched, and each result carries only `Id` and `attributes`.
- **Response:** `{"searchRecords": [{"attributes": {"type", "url"}, "Id", …}]}`
  in rank order across objects. Task 1 observes and records whether
  Salesforce groups results by object.
- **Errors:**
  - Malformed searches return `MALFORMED_SEARCH`.
  - Unknown objects and fields return `INVALID_TYPE` and `INVALID_FIELD`,
    as in SOQL.
  - Task 1 captures the exact codes and messages before they are fixed.
  - Messages never echo terms.
- **Not supported** (each recorded as a gap):
  - `WITH DIVISION`, `WITH DATA CATEGORY`, `WITH SNIPPET`, `WITH HIGHLIGHT`,
    `WITH NETWORK`, `WITH PricebookId`, `WITH METADATA`, `WITH
    SPELL_CORRECTION`, `USING ListView`;
  - `toLabel()`, `convertCurrency()`, `FORMAT()`, `UPDATE TRACKING` and
    `UPDATE VIEWSTAT`;
  - `IN SIDEBAR FIELDS`;
  - SOSL inside Apex.

  Using one of these returns `MALFORMED_SEARCH` with a message naming the
  unsupported clause.

**`parameterizedSearch`.**

- GET only; POST is a gap.
- Parameters: `q`, `in`, `sobject` (repeatable), `<sobject>.fields`,
  `<sobject>.limit`, `overallLimit` and `defaultLimit`.
- These map onto the same search structure.

### List views

**Storage:** a new table, `sc_ui.list_views`, in tenant scope with RLS.

| Column | Holds |
| --- | --- |
| id | 18-character ID with prefix `00B` |
| object_id | catalog object |
| developer_name, label | unique developer name per object |
| owner_user_id | creator; NULL for built-ins |
| visibility | `Private` or `Everyone` |
| builtin | `All`, `Mine`, `Recent` or NULL |
| filter_scope | `Everything` or `Mine` (Metadata `filterScope`) |
| filters | JSON array of `{field, operation, value}` |
| columns | JSON array of field API names, 1–15 |
| sort_field, sort_direction | one sort key |
| created/modified date and user | audit |

**Filters.**

- Up to 10 filters, ANDed.
- Operations use the Metadata ListView names: `equals`, `notEqual`,
  `lessThan`, `greaterThan`, `lessOrEqual`, `greaterOrEqual`, `contains`,
  `notContain`, `startsWith`, `includes` and `excludes`.
  - `includes` and `excludes` are for multi-select picklists only.
  - Comparison operators are not allowed on text areas.
- Values:
  - Text values are strings.
  - Picklist values are comma-separated, meaning "any of".
  - Dates accept ISO dates and the Plan 29 date literals (`TODAY`,
    `LAST_N_DAYS:30`, …).
  - Checkboxes take `true` or `false`; lookups take an Id.

**Compiling.**

- A view compiles to one SOQL query:
  `SELECT <columns, Id> FROM <object> WHERE <filters> [AND OwnerId = :me]
  ORDER BY <sort> NULLS LAST, Id`.
- That query runs through the engine as the viewing user, so sharing and
  field security apply automatically.
- If the user can't read a filter field, the view fails clearly. It
  doesn't silently drop the filter: dropping it would widen the result.
- Columns the user can't read are left out of the results.
- The compiled SOQL is what `describe` returns as `query`.

**Built-ins.**

- All, Mine and Recent exist for every queryable object, including custom
  objects created later.
- They are stored rows with deterministic IDs, created by the seed and by
  object creation.
- Their columns come from the object's layout list columns, as in today's
  list page.
- *My {plural}* exists only for objects with an `OwnerId`.
- *Recently Viewed* lists the user's viewed records of that object, newest
  first.

**Who can do what.**

| Action | Allowed for |
| --- | --- |
| See a view | `Everyone` views and built-ins: anyone who can read the object. `Private` views: their owner only. |
| Create a view | any user who can read the object |
| Edit, rename or delete a view | its owner for `Private` views; *Manage Public List Views* holders for `Everyone` views |
| Change a view to `Everyone`, or back | *Manage Public List Views* holders |
| Delete or rename built-ins | nobody; Manage Public List Views holders may change their columns, filters and sort |

*Manage Public List Views* (`PermissionsManagePublicListViews`) joins the
Plan 33 permission set fields. System Administrator has it; other seeded
profiles don't.

**API.**

- **Salesforce-compatible reads** (shapes confirmed in Task 1):
  - `GET sobjects/{o}/listviews` returns `{done, listviews:[{id,
    developerName, label, describeUrl, resultsUrl, soqlCompatible: true,
    url}], nextRecordsUrl: null, size}`.
  - `GET sobjects/{o}/listviews/{id}` returns the same entry.
  - `GET …/describe` returns `{columns:[{fieldNameOrPath, label,
    sortable, sortDirection, sortIndex, type, hidden: false, …}], id,
    orderBy, query, scope, sobjectType, whereCondition}`.
  - `GET …/results?limit&offset` returns `{columns, developerName, done,
    id, label, records:[{columns:[{fieldNameOrPath, value}]}], size}`.
    The defaults are limit 25, max 2,000 and offset max 2,000, matching
    the documented limits.
- **Candidate-only writes:** `POST/PATCH/DELETE
  candidate/sobjects/{o}/listviews[/{id}]`.
  - They're labelled `x-source: candidate` in OpenAPI, because Salesforce
    REST has no list-view write resource.
  - The web app uses them.
  - Plan 35's Metadata ListView support can later call the same store.
- **Web reads:** for its list page, the web app uses the describe and SOQL
  query routes. Server-side paging and query locators keep working.

### Recently viewed

**Storage:** a new table, `sc_ui.recent_views`, with columns `(tenant_id,
user_id, object_id, record_id, viewed_at)`.

- Primary key `(tenant_id, user_id, record_id)`.
- RLS applies.
- Each user keeps at most 200 rows per object; older rows are pruned on
  write.

**Recording views.**

- `FOR VIEW` on a SOQL query upserts a row for each returned record.
- It's allowed only on single-object queries with no aggregates, as in
  Salesforce. Other uses return `MALFORMED_QUERY`.
- The web record page's read adds `FOR VIEW`.

**Reading them.**

- `GET /recent?limit=n` returns the user's recent records across objects,
  newest first.
- Before returning, it rechecks access through the engine, so records that
  are no longer visible drop out.
- The response is a JSON array of `{attributes, Id, Name}` records, as
  JSforce expects.

**Gap:** `LastViewedDate` and the `RecentlyViewed` object are not served.

### Web app

**List page (replaces the single fixed list).**

```
┌ Opportunities ─────────────────────────────────────────────┐
│ [My open opportunities ▾]  ★     [New view] [⚙ Edit view]  │
│ Filters: Stage ≠ Closed Won · Close Date = THIS_QUARTER     │
│ Name ▲        Account     Stage        Close Date   Amount  │
│ …                                                           │
│ [Load more]                                                 │
└─────────────────────────────────────────────────────────────┘
```

- **View picker.** The dropdown lists built-ins first, then *My views*,
  then *Shared views*.
- **Last view used.** The choice is remembered per object in user
  preferences (Plan 36 preferences store).
- **Editor panel:**
  - name;
  - owner scope (All or Mine);
  - filter rows: field select, operator select valid for the field's type,
    and a type-aware value input reusing `FieldInput`;
  - column chooser with ordering;
  - sort field and direction;
  - visibility toggle, shown only with Manage Public List Views;
  - Save, Save as, Cancel and Delete.
- **Header sort.** Clicking a header sorts temporarily. *Save* in the
  editor keeps it.
- **Errors.** Validation errors from the server map to localized messages
  next to the offending row.

**Header search.**

```
┌──────────────────────────────────────────────┐
│ 🔍 acme                                       │
├──────────────────────────────────────────────┤
│ Accounts      Acme Corp · Acme Labs           │
│ Contacts      Jane Roe (Acme Corp)            │
│ Opportunities Acme renewal 2027               │
│ ── Show all results for "acme" ──             │
└──────────────────────────────────────────────┘
```

- **As you type.**
  - Search starts after 2 characters, debounced by 250 ms.
  - Older responses are ignored using the version-guard pattern
    `list-state.ts` uses.
  - The box shows up to 5 matches per object, each using the object's
    Name field and one secondary field from the search layout.
  - **Secondary field.** The secondary field is the first readable list
    column after Name; the builder may refine this.
- **Empty box.** Focusing it shows up to 10 recently viewed records.
- **Results page.** Enter, or "Show all", opens `/search?q=…`, a results
  page with one section per object. Each section has a "load more" that
  raises that object's limit.
- **Keyboard.** Arrow keys and Enter move through and open results;
  Escape closes the box. Screen readers get a combobox role.
- **Localization and layout.** All text is in the catalogs. The layout
  works in RTL.

## Tests and evidence

**Unit tests.**

- SOSL lexer and parser, covering the full subset and each unsupported
  clause.
- Term syntax, translated to `tsquery`, including phrases, prefixes,
  operators and the 2-character rule.
- List-view filter compilation per field type and operator, including
  invalid combinations.
- Ranking order.
- Web: the view picker, editor, search box state and race guard.

**Platform tests (Go, real PostgreSQL).**

- **Index maintenance.** Covers create, update, delete and Composite
  writes, plus field add, remove and type changes. Every case is checked
  inside the same transaction, including rollback leaving no index rows.
- **Security.**
  - A record matched only through an unreadable field doesn't appear.
  - A record hidden by sharing doesn't appear and doesn't change other
    results' limits.
  - Another tenant's rows never appear, enforced by RLS.
  - Each case is checked for SOSL, parameterized search, the header path,
    list-view results and `/recent`.
- **List-view permissions.** Covers private, everyone and built-ins; the
  Manage Public List Views checks; and the unreadable filter field case.
- **`FOR VIEW` and `/recent`.** Includes pruning and revoked access.
- **Upgrade test.** A database at the previous migration with existing
  records is upgraded, backfilled, and then searchable.
- **Performance check.**
  - 50,000 indexed records across three objects.
  - A two-word search with prefix runs in under 300 ms (p95 over 20 runs)
    on the CI runner.
  - If it fails, the plan records the measurement and the maintainer
    decides on the backend before Plan 42 merges.

**Candidate acceptance (CI only, unmodified clients).**

- `sf data search` with a SOSL query, including `RETURNING` fields and
  `WHERE`.
- JSforce: `conn.search()`, `sobject().listviews()`,
  `listview(id).describe()` and `.results()`, `conn.recent()` after a
  `FOR VIEW` query.
- simple-salesforce: `search()`, `quick_search()`, and
  `restful('parameterizedSearch', …)`.
- A restricted user run of the same calls, proving the security cases end
  to end.

**Playwright (CI only).**

- Create, filter, sort and save a view; share it as admin and see it as
  another user; delete it.
- Header search with keyboard navigation, the results page, and recent
  items after opening records.

**Task 1 observation (trial org, admin and the restricted user from
2026-12-03).**

- SOSL response shape, grouping and ordering.
- Error codes and messages for malformed and unsupported searches, and
  for short terms.
- Which field types match.
- Phone and email tokenization.
- Whether hidden-FLS fields match.
- List-view resource shapes and limits.
- `/recent` and `FOR VIEW` behaviour.
- Built-in list view names and IDs as served.

Each finding updates this design's open points before the matching task
runs.

## Coordination

- **Plan 30 (record lifecycle, claimed by another contributor):**
  - Delete must remove index rows; recycle-bin undelete must reindex.
  - Plan 42 puts index maintenance behind one helper, `searchindex.Sync`
    and `searchindex.Remove`, in the generic write path. Plan 30 can then
    call it from undelete.
  - Post on #20 when the plan is written.
- **Plan 35 (metadata subset, claimed):** list-view storage uses Metadata
  ListView field names and operations. Mapping is Plan 35's choice; the
  store exposes create, update and delete functions it can call.
- **Plan 43 (reports):** the filter model (field, operation, value; type
  validation; compile-to-SOQL) lives in its own package so reports can
  reuse it.

## Left to the builder

- Package layout: for example, `internal/search` for the index, terms and
  execution; `internal/soql/sosl` for the parser; and
  `internal/listviews` for the store and filter compile.
- How the match set reaches the engine (batched `IN` lists, `ANY`
  arrays, or a join), within the no-cap rule.
- Exact rank formula constants (ts_rank_cd weights, Name boost), once the
  ordering rules above hold.
- The secondary field in header search results.
- Exact pruning strategy for recent views.
- Wire details Task 1 settles, recorded in the compat page.

## Calls made in this design (check while reading)

These were not discussed; each is my call and can be changed:

1. The `simple` text-search configuration (no stemming), plus digit-only
   phone indexing.
2. The searchable field types listed; number and date search are gaps.
3. Search excludes unreadable fields at match time, not only at display
   time. Task 1 checks what Salesforce does. The candidate stays strict
   either way, because the alternative leaks.
4. Built-ins All, Mine and Recently Viewed, with deterministic IDs.
   Manage Public List Views holders may edit them but not delete them.
5. 10 filters, ANDed only; 15 columns; one sort key.
6. A new *Manage Public List Views* permission, granted to System
   Administrator only.
7. Candidate-only write endpoints for list views under `candidate/`.
8. Recently viewed via SOQL `FOR VIEW` and `/recent`, capped at 200 per
   user per object. `LastViewedDate` is a gap.
9. A performance threshold of 300 ms p95 for 50,000 records decides
   whether a search backend is needed.
10. `parameterizedSearch` GET only.
11. A `Searchable` catalog flag: business and custom objects yes; setup,
    sharing, stage, history and contact-role objects no.
12. No candidate cap: every visible match is considered. Limits count only
    records the user can see.
13. Master-detail cascade deletes clean up descendants' index rows in the
    same transaction.
14. Contact Name is indexed whole and by part. A match needs a readable
    matching field.
15. No accent folding and no PostgreSQL extensions, matching SOQL.
16. Backfill blocks startup until every tenant is indexed, so there's no
    partial-index error state.
