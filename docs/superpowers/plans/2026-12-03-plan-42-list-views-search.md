# Plan 42 — List views and search Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Saved list views, global search, a SOSL subset, the Salesforce
list-view, search and recent REST resources, and Recently Viewed. All of
them go through the Plan 29 engine's security.

**Architecture:**
- **Search index.** A shared table, `sc_search.field_terms`, maintained in
  the record write transaction by a new `internal/search` package.
- **Searches.** A search parses its terms, matches against index rows of
  readable fields only, then loads results through `soql.RunAST`. A new
  `RestrictIDs` option limits the query to the matched IDs.
- **List views.** Views are rows in `sc_ui.list_views`. They compile to
  SOQL in a new `internal/listviews` package, which Plan 43 can reuse.
- **Recently viewed.** `FOR VIEW` records rows in `sc_ui.recent_views`.
- **Web app.** The web app gets a view picker and editor on the list page,
  plus a header search box.

**Tech Stack:** Go 1.25, PostgreSQL 17 with RLS (`simple` text-search
configuration, GIN index), pgx v5, Vue 3 / TypeScript / Vite / Pinia,
vue-i18n, Playwright, JSforce, simple-salesforce 1.12.9, Salesforce CLI
(`sf data search`).

**Spec:** `docs/superpowers/specs/2026-12-03-plan-42-list-views-search-design.md`
(approved 2026-12-03). Brief: `docs/paths/plan-42-list-views-search.md`.
Issue #32.

## Global Constraints

- **Migrations.** Forward-only, with an upgrade test. The number is taken
  at merge time; `00NN` means the next free number, `0012` today. Add the
  manifest entry in `internal/migration/migrate.go` like entry 11.
- **RLS.** Every new table has RLS forced and a tenant policy, like
  `sc_setup.layouts` (migration 0009). Grant the new tables to
  `salescompel_records` the way 0009 does.
- **File size.** No source file over 500 lines
  (`sh scripts/check-file-size.sh`). `internal/records/write.go` is 480
  lines and `internal/platform/http.go` is already long. New logic goes in
  new files; existing files get one-line calls.
- **DCO.** Every commit uses `git commit -s`. The trailer block holds
  `Refs #32` above `Signed-off-by`.
- **OpenAPI.** Every new path goes in `api/candidate-openapi.yaml`, with
  `x-source` provenance. Salesforce-shaped resources cite the docs URL.
  Candidate-only resources say `x-source: candidate`.
- **Localization.** UI strings go in every catalog in `locales/messages/`
  (`en_US`, `de`, `fr`, `pt_BR`, `iw`). Field and object labels come from
  describe.
- **Error messages never echo** search terms or filter values (spec
  anti-goal; same rule as SOQL).
- **Security.** Search, list-view results and `/recent` always load
  records through `soql.RunAST` as the requesting user. Never select
  record rows from search code directly. A field the user can't read
  (`policy.Permissions.FieldRead`) never makes a record match.
- **Ranking.** Our own order: best `ts_rank_cd` over matched readable
  rows, plus a Name boost, then LastModifiedDate DESC, then Id. It is
  never described as Salesforce parity.
- **Limits:**
  - SOSL defaults are 2,000 overall and 200 per object. Header search uses
    5 per object. The minimum term length is 2 characters, ignoring `*`.
  - List views allow up to 10 filters (ANDed) and 1–15 columns, with one
    sort key. Results default to limit 25, with a maximum of 2,000 and an
    offset maximum of 2,000.
  - Recent views keep 200 per user per object. The header shows 10 recent
    records.
- **Acceptance runs in CI only.** Tasks run focused checks:
  - Go unit and platform tests for touched packages, `go vet ./...` and
    `gofmt -l .`;
  - `npm --prefix web run typecheck && npm --prefix web run build`, plus
    web unit tests;
  - `npm --prefix compat/clients/node run check` (typecheck, format,
    tests, validate);
  - file size and DCO.

  Never run `scripts/check-candidate-acceptance.sh` or Playwright locally.
- **Clean room.** Wire details the spec leaves to Task 1 come from Task 1's
  record (`docs/compat/plan-42-list-views-search.md`), never from memory.
  These are error codes and messages, response shapes, searchable field
  types and list-view shapes.
- **Plan 30** (claimed) also edits the record write and delete paths.
  Whichever plan merges second rebases onto the other. Search upkeep stays
  behind the `internal/search` functions, so Plan 30's undelete can call
  them.

## Review Focus

1. **Search under partial permissions.**
   - A user with Read on Contact but no FieldRead on `Contact.Email`
     searches an email address. They get no Contact match.
   - The same search by an admin finds it.
   - (Task 4, `TestSearchHiddenFieldNeverMatches`)
2. **Hidden records and limits.**
   - With `LIMIT 2` and three matches, where the best-ranked one is hidden
     by sharing, the user gets the two visible records, not one.
   - (Task 4, `TestSearchLimitsCountVisibleOnly`)
3. **A view whose filter field becomes unreadable.**
   - A shared view filters on `Opportunity.Amount`. A user without
     FieldRead on Amount opens it.
   - They get a clear error, not the view's results without the filter.
   - (Task 6, `TestListViewUnreadableFilterField`)
4. **Search right after a rollback or a Composite partial failure.**
   - A record whose write rolled back is never found.
   - A record updated in a committed request is found by its new value and
     not its old one.
   - (Task 3, `TestSearchIndexFollowsTransactions`)
5. **Special characters typed into the header box.**
   - Typing `O'Brien`, `{acme}`, `a&b`, `"half quote` or `***` never
     produces a server 500 or a tsquery syntax error.
   - Either a clean result or the localized "search too short / invalid"
     message appears.
   - (Task 4, `TestTermsSpecialCharacters`; Task 9, the
     `search-state.test.ts` invalid-input case)

---

### Task 1: Observation and compatibility record

**Files:**
- Create: `docs/compat/plan-42-list-views-search.md`
- Create: `openspec/changes/plan-42-list-views-search/{proposal.md,design.md,tasks.md,specs/search/spec.md}`
  (same layout as `openspec/changes/plan-38-opportunities/`)

**Interfaces:**
- Produces the D42 record that Tasks 2–10 read values from, under these
  exact headings:
  - **D42-01 SOSL response.** The `searchRecords` shape, whether results
    group by object, and ordering notes.
  - **D42-02 SOSL errors.** Code, message and HTTP status for:
    - a malformed `FIND`;
    - a term shorter than 2 characters;
    - an unknown object or field in `RETURNING`;
    - one unsupported clause (`WITH SNIPPET`).
  - **D42-03 Searchable field types.** Which of Name, string, textarea,
    email, phone, url and picklist matched; phone digit-only matching;
    email part matching; and whether a field hidden by FLS matched for the
    restricted user.
  - **D42-04 parameterizedSearch.** The GET parameters accepted, and the
    response shape.
  - **D42-05 List-view resources.** The shapes for `listviews`,
    `listviews/{id}`, `/describe` and `/results`; the built-in view
    developer names and labels; and the results limit and offset errors.
  - **D42-06 Recent.** The `/recent` shape, `FOR VIEW` restrictions and
    their errors.
  - **D42-07 Changelog.** Salesforce release notes since 2026-12-02 for
    search, list views and recent items.
- Each row is marked `observed`, `documented` or `assumed`, as in
  `docs/compat/plan-38-opportunities.md`.

- [ ] **Step 1:** The controller runs the probes in the trial org
  (authorized by the maintainer). Use the
  aliases `salescompel-reference-admin-fresh` and
  `salescompel-reference-restricted`, with `sf api request rest … --include`
  and `sf data search`.
  - Create test records first; afterwards, restore settings and delete
    them.
  - Publish no IDs or org identifiers.
  - Where no trial is available, record `documented` with the docs URL
    and log the gap. This task never blocks the plan.
- [ ] **Step 2:** Write the compat page: decisions, the D42 tables, gaps
  (G42-xx for every unsupported SOSL clause and the spec's listed gaps)
  and sources.
- [ ] **Step 3:** Write the OpenSpec change. Its requirements are numbered
  `srch-NN` (search), `lv-NN` (list views) and `rv-NN` (recent). Later
  tests cite them in `// spec:` comments, as Plan 29 does.
- [ ] **Step 4:** Commit:
  `git commit -s -m "docs: Plan 42 observation record and OpenSpec change"`.

### Task 2: Catalog flag, permission, storage and migration

**Files:**
- Create: `internal/migration/migrations/0012_search_list_views.sql`
- Modify: `internal/migration/migrate.go` (manifest entry 12, "search and list views")
- Modify: `internal/metadata/model.go` (add `Searchable bool \`json:"searchable"\`` to `Object`)
- Modify:
  - `internal/metadata/seed.go`, `seed_opportunity.go`, `seed_setup.go`
    and `admin.go`, to set the flag;
  - `internal/metadata/seed_setup.go` `systemPermissionFields`, to add the
    permission;
  - `internal/policy/permissions.go` and `load.go`
    (`SystemPerms.ManagePublicListViews`);
  - `internal/records` describe output (`searchable`).
- Test:
  - `internal/migration/search_list_views_test.go`
  - `internal/metadata/seed_searchable_test.go`
  - `internal/policy/permissions_test.go`

**Interfaces:**
- Produces the tables below. All are tenant-scoped with RLS.
  - `sc_search.field_terms(tenant_id, object_id, record_id varchar(18),
    field_id, field_class text CHECK IN ('name','email','phone','other'),
    terms tsvector, PRIMARY KEY(tenant_id, record_id, field_id))`, with
    GIN on `terms` and an index on `(tenant_id, object_id)`.
  - `sc_search.backfill(tenant_id PRIMARY KEY, completed_at timestamptz)`.
  - `sc_ui.list_views(tenant_id, id varchar(18), object_id,
    developer_name, label, owner_user_id NULL, visibility CHECK IN
    ('Private','Everyone'), builtin CHECK IN ('All','Mine','Recent') NULL,
    filter_scope CHECK IN ('Everything','Mine'), filters jsonb, columns
    jsonb, sort_field, sort_direction CHECK IN ('ASC','DESC'),
    created_date, created_by_id, last_modified_date,
    last_modified_by_id)`. Primary key `(tenant_id, id)`; unique on
    `(tenant_id, object_id, developer_name)`.
  - `sc_ui.recent_views(tenant_id, user_id, object_id, record_id,
    viewed_at, PRIMARY KEY(tenant_id, user_id, record_id))`, with an index
    on `(tenant_id, user_id, object_id, viewed_at DESC)`.
- Produces a permission set column, `permissions_manage_public_list_views
  boolean NOT NULL DEFAULT false`.
  - It's true for the System Administrator profile's set in new and
    upgraded tenants.
  - It's described as `PermissionsManagePublicListViews`.
- Produces `metadata.Object.Searchable`:
  - true for Account, Contact, Opportunity and every custom object;
  - false for setup and sharing objects, OpportunityStage,
    OpportunityHistory and OpportunityContactRole.
  - Upgraded tenants get the same values.
- Built-in view rows are **not** created here; Task 6 owns them.

- [ ] **Step 1: Write the failing tests:**
  - **`TestSearchListViewsUpgrade`.** Migrate to 11, create a tenant, then
    migrate to 12. Assert:
    - the four tables exist with RLS forced;
    - another tenant's rows are invisible under the records role;
    - the System Administrator set has
      `permissions_manage_public_list_views = true` and Standard User has
      false.
  - **`TestSearchableFlag`.** Assert the seeded flags listed above, and
    that a custom object created through `admin.go` is searchable.
  - **`TestManagePublicListViewsUnion`.** A permission set grants it, and
    the union carries it.
- [ ] **Step 2:** Run
  `go test ./internal/migration/ ./internal/metadata/ ./internal/policy/ -run 'SearchListViews|Searchable|ManagePublicListViews'`.
  Expected: FAIL.
- [ ] **Step 3:** Implement the migration, the manifest entry, the flag,
  the permission and the describe output.
- [ ] **Step 4:** Run the same tests plus `go test ./internal/...`
  (with `TEST_DATABASE_URL`, `TEST_RECORDS_URL` and `TEST_IDENTITY_URL` set
  as in `.github/workflows/platform.yml`). Expected: PASS.
- [ ] **Step 5:** Commit:
  `feat: search and list view storage, searchable flag, public list view permission`.

### Task 3: Search index maintenance and backfill

**Files:**
- Create:
  - `internal/search/index.go` (field classes, document text, sync and
    remove);
  - `internal/search/backfill.go`;
  - `internal/search/descendants.go`.
- Modify:
  - `internal/records/write.go`: one call after the insert, one after the
    update, and one before and after the remove in `deleteRecord`, via a
    new `internal/records/search_sync.go`;
  - `internal/metadata/admin.go`: field add, remove and type change call
    `search.IndexField` and `search.DropField`;
  - `internal/platform/store.go` or a new `internal/platform/search_backfill.go`
    (`(*Store).BackfillSearch`);
  - `cmd/salescompel/main.go` (`serve` calls `BackfillSearch` before
    `ListenAndServe`).
- Test:
  - `internal/search/index_test.go` (pure);
  - `internal/platform/search_index_test.go` (database).

**Interfaces:**
- Consumes: Task 2's tables and `Object.Searchable`.
- Produces (package `search`):
  - `type FieldClass string`, with consts `ClassName = "name"`,
    `ClassEmail = "email"`, `ClassPhone = "phone"`, `ClassOther = "other"`.
  - `func Classify(o metadata.Object, f metadata.Field) (FieldClass, bool)`.
    It returns false for unsearchable types. Searchable types are Name
    fields, Contact `FirstName`/`LastName` (as name), string, textarea
    (not long or rich), email, phone, url and picklist, adjusted by D42-03.
  - `func Document(class FieldClass, value string) string`. This is the
    text passed to `to_tsvector('simple', $n)`:
    - email adds the parts split at `@` and `.`;
    - phone adds the digits-only form.
  - `type DB interface { Exec(...); Query(...); QueryRow(...) }`, matching
    the pgx signatures `records.database` uses.
  - `func SyncRecord(ctx context.Context, db DB, tenant string, o metadata.Object, id string) error`
    - It reads the record's current searchable columns, including
      generated Name, from `o`'s table.
    - It replaces all of that record's `field_terms` rows.
    - It's a no-op when `!o.Searchable`.
  - `func Remove(ctx context.Context, db DB, tenant string, ids []string) error`
  - `func Descendants(ctx context.Context, db DB, tenant string, snap metadata.Snapshot, o metadata.Object, id string) ([]string, error)`
    returns the IDs reached through master-detail fields, recursively.
  - `func IndexField(ctx context.Context, db DB, tenant string, o metadata.Object, f metadata.Field) error`
    and `func DropField(ctx context.Context, db DB, tenant, objectID, fieldID string) error`.
  - `func Backfill(ctx context.Context, db DB, tenant string, snap metadata.Snapshot) error`
    indexes every searchable record in batches of 1,000, then writes
    `sc_search.backfill`.
- Produces `func (s *Store) BackfillSearch(ctx context.Context, log io.Writer) error`.
  It runs `search.Backfill` for each tenant with no `sc_search.backfill`
  row, each in its own tenant transaction, and logs progress per tenant.
  `serve` fails to start if it returns an error.

- [ ] **Step 1: Write the failing tests.**
  - **`TestDocument`.**
    - `Document(ClassEmail, "Jane.Roe@Acme.io")` contains
      `jane.roe@acme.io`, `jane`, `roe`, `acme` and `io`.
    - `Document(ClassPhone, "(555) 123-4567")` contains `5551234567`.
  - **`TestClassify`.**
    - Contact `Name`, `FirstName` and `LastName` give `ClassName`.
    - Currency, date, formula and long text areas are false.
  - **`TestSearchIndexFollowsTransactions`.** Covers Review Focus 4:
    - A create is visible in `field_terms` inside the transaction.
    - A rolled-back create leaves no rows.
    - A Composite `allOrNone:false` failed subrequest leaves no rows.
    - An update that changes Name replaces the old lexeme.
    - Changing Contact `LastName` updates the generated Name row.
  - **`TestSearchIndexDelete`.**
    - Deleting an Account removes its rows.
    - Deleting a master record removes its master-detail child's rows.
      Use a custom object with a master-detail field to Account, as in
      `internal/platform/dynamic_test.go`.
  - **`TestSearchIndexCatalogChanges`.**
    - Adding a text field to a custom object with existing values indexes
      them.
    - Removing it deletes its rows.
  - **`TestSearchBackfill`.**
    - Insert rows directly with no index, then run `BackfillSearch`.
    - Rows exist and a `backfill` row is written.
    - A second run does nothing.
- [ ] **Step 2:** Run
  `go test ./internal/search/ ./internal/platform/ -run 'Document|Classify|SearchIndex|SearchBackfill'`.
  Expected: FAIL.
- [ ] **Step 3:** Implement. Index upkeep runs for every non-setup object
  write, because it lives in `insertRecord`, `updateRecord` and
  `deleteRecord`, and the hooked paths reach these functions. Setup
  objects are never searchable.
- [ ] **Step 4:** Run the Step 2 tests plus `go test ./internal/...`.
  Expected: PASS.
- [ ] **Step 5:** Commit: `feat: maintain the search index in the record transaction`.

### Task 4: Search terms and execution

**Files:**
- Create:
  - `internal/search/terms.go` (term parser and tsquery builder);
  - `internal/search/execute.go`;
  - `internal/search/rank.go`.
- Modify:
  - `internal/soql/execute.go`, to add
    `RestrictIDs []string // nil means no restriction` to `Options`;
  - `internal/soql/compile.go`, to compile `RestrictIDs` as
    `<alias>.id = ANY($n)` on the top-level object only.
- Test:
  - `internal/search/terms_test.go`;
  - `internal/soql/compile_test.go`;
  - `internal/platform/search_execute_test.go`.

**Interfaces:**
- Consumes: Task 3's index, `soql.RunAST` and
  `policy.Permissions.FieldRead`.
- Produces:
  - `type Terms struct{ … }` and `func ParseTerms(text string) (Terms, error)`.
    - The syntax supports words, trailing `*` prefixes, `"phrases"`,
      `AND`, `OR`, `AND NOT`, parentheses and implicit AND.
    - Errors use the D42-02 short-term and malformed codes.
  - `func (t Terms) TSQuery() string`. It returns a `to_tsquery('simple', $n)`
    argument in which every lexeme is quoted. User text never reaches the
    tsquery syntax unescaped.
  - `type ObjectSearch struct{ Query *soql.Query }`. The query carries
    `RETURNING` fields, `WHERE`, `ORDER BY`, `LIMIT` and `OFFSET`; its
    `Select` defaults to `Id`.
    Without `RETURNING`, results carry only `Id` and `attributes`.
  - `type Request struct{ Terms Terms; In FieldClass /* "" = all */; Objects []ObjectSearch /* empty = every searchable readable object */; Limit int }`.
  - `func Execute(ctx context.Context, tx pgx.Tx, exec policy.ExecutionContext, snap metadata.Snapshot, req Request) ([]map[string]any, error)`.
    It returns records in REST form with `attributes`, in rank order across
    objects, or in `ORDER BY` order within an object when one is given.
    Execution follows spec "Search execution" steps 1–5:
    - matches come only from readable field rows;
    - there's no candidate cap;
    - without `ORDER BY`, records load in rank order in batches of 500 via
      `RestrictIDs` until the limit and offset are met;
    - with `ORDER BY`, a single `RunAST` call uses `RestrictIDs` = every
      match.

- [ ] **Step 1: Write the failing tests.**
  - **`TestParseTerms`** (table-driven):
    - `acme` gives one word, and `ac*` gives a prefix.
    - `"acme corp"` gives a phrase.
    - `acme OR beta AND NOT gamma` follows operator precedence.
    - `a` and `*` give the short-term error.
    - `(acme` gives the malformed error.
  - **`TestTermsSpecialCharacters`** (Review Focus 5). For each of
    `O'Brien`, `{acme}`, `a&b`, `"half quote`, `***` and `x:y|z!`:
    - `ParseTerms` returns either a Terms whose `TSQuery()` Postgres
      accepts (verified in the platform test), or the D42-02 error;
    - it never panics.
  - **`TestCompileRestrictIDs`.** Compiling with `RestrictIDs` adds
    `id = ANY(` to the top-level WHERE only, never to subqueries.
  - **`TestSearchHiddenFieldNeverMatches`** (Review Focus 1). A Standard
    User without FieldRead on `Contact.Email` searches the email and gets
    no result; an admin gets the contact.
  - **`TestSearchLimitsCountVisibleOnly`** (Review Focus 2). Three matching
    accounts; the top-ranked one is private to another user. A `LIMIT 2`
    search returns two visible records.
  - **`TestSearchSharingAndTenants`.** Records hidden by sharing and other
    tenants' records never appear in any result.
  - **`TestSearchRankOrder`.**
    - A Name match outranks an equal non-Name match.
    - Ties order by LastModifiedDate DESC, then Id.
    - Order is stable across 5 runs.
  - **`TestSearchOrderByAndWhere`.** `RETURNING Account(Name WHERE
    Industry = 'Energy' ORDER BY Name DESC LIMIT 2 OFFSET 1)` returns the
    expected rows.
  - **`TestSearchInFieldClasses`.** `IN EMAIL FIELDS` doesn't match on
    Name; `IN PHONE FIELDS` matches digits-only.
- [ ] **Step 2:** Run
  `go test ./internal/search/ ./internal/soql/ ./internal/platform/ -run 'ParseTerms|TermsSpecial|RestrictIDs|Search(Hidden|Limits|Sharing|Rank|OrderBy|InField)'`.
  Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the Step 2 tests plus `go test ./internal/...`.
  Expected: PASS.
- [ ] **Step 5:** Commit: `feat: search term parsing and secure search execution`.

### Task 5: SOSL, search and parameterizedSearch resources

**Files:**
- Create:
  - `internal/soql/sosl.go` (parser; reuses the lexer and the WHERE and
    ORDER BY parsing);
  - `internal/platform/http_search.go`.
- Modify:
  - `internal/platform/http.go`, adding one dispatch line each for
    `search` and `parameterizedSearch` next to `query`, and adding
    `"search"` to the version root map;
  - `api/candidate-openapi.yaml`.
- Test:
  - `internal/soql/sosl_test.go`;
  - `internal/platform/http_search_test.go`.

**Interfaces:**
- Consumes: Task 4's `search.Execute`, `ParseTerms` and `Request`.
- Produces:
  - `type Search struct{ Terms string; In string; Returning []*Query; Limit *int }`
    and `func ParseSearch(text string) (*Search, error)`.
    - It accepts both `FIND {…}` and `FIND '…'`.
    - Unsupported clauses (spec list) return the D42-02 code with a
      message naming the clause.
  - `GET /services/data/v65.0/search?q=` returns
    `{"searchRecords":[…]}` (per D42-01).
  - `GET /services/data/v65.0/parameterizedSearch?q=&in=&sobject=…&<sobject>.fields=&<sobject>.limit=&overallLimit=&defaultLimit=`
    returns the D42-04 shape.
  - The POST form of parameterizedSearch returns 405 or the D42 code, as
    recorded (gap).

- [ ] **Step 1: Write the failing tests.**
  - **`TestParseSearch`.** Full subset round trips:
    - `FIND {acme*} IN NAME FIELDS RETURNING Account(Id, Name WHERE Industry = 'Energy' ORDER BY Name LIMIT 5), Contact LIMIT 20`.
    - `FIND 'acme'` works.
    - Each unsupported clause (`WITH SNIPPET`, `WITH HIGHLIGHT`,
      `WITH DIVISION`, `USING ListView`, `UPDATE TRACKING`, `toLabel(`)
      returns the code, and the message names the clause.
  - **`TestSearchREST`.**
    - Valid SOSL returns 200 with `searchRecords` and `attributes.type`
      and `url`.
    - Malformed SOSL, a short term, an unknown object and an unknown
      field each return the D42-02 status, code and message.
    - The message never contains the term.
  - **`TestParameterizedSearchREST`.**
    - Repeated `sobject` and `Account.fields=Id,Name` respect
      `Account.limit` and `overallLimit`.
    - The response shape matches D42-04.
  - **`TestSearchOpenAPI`.** The candidate traffic validation in
    `http_openapi_test.go` covers both paths.
- [ ] **Step 2:** Run
  `go test ./internal/soql/ ./internal/platform/ -run 'ParseSearch|SearchREST|ParameterizedSearch|SearchOpenAPI'`.
  Expected: FAIL.
- [ ] **Step 3:** Implement the parser, the handlers and the OpenAPI
  entries (`x-source` = the Salesforce SOSL and parameterizedSearch
  documentation URLs from Task 1).
- [ ] **Step 4:** Run the Step 2 tests,
  `go test ./api/ ./internal/...` and
  `npm --prefix compat/clients/node run validate`. Expected: PASS.
- [ ] **Step 5:** Commit: `feat: SOSL subset with search and parameterizedSearch`.

### Task 6: List views: filters, store, built-ins and REST

**Files:**
- Create:
  - `internal/listviews/filter.go` (filter model, validation, compile to
    SOQL);
  - `internal/listviews/store.go` (CRUD and permission rules);
  - `internal/listviews/builtin.go`;
  - `internal/platform/http_listviews.go`.
- Modify:
  - `internal/platform/http.go`: route `sobjects/{o}/listviews…` to
    `serveListViews` before the generic sobject routes, and
    `candidate/sobjects/{o}/listviews…` to the candidate handler;
  - `internal/metadata/admin.go`: object creation calls
    `listviews.EnsureBuiltins`;
  - the tenant seed path, so built-ins exist for every searchable object.
    Also add a backfill for existing tenants in `BackfillSearch`'s startup
    pass;
  - `api/candidate-openapi.yaml`.
- Test:
  - `internal/listviews/filter_test.go`;
  - `internal/platform/listviews_test.go`.

**Interfaces:**
- Consumes: Task 2's tables, `PermissionsManagePublicListViews`,
  `soql.RunAST` and the layout list columns (`internal/layout`, as
  `web/src/records/columns.ts` mirrors).
- Produces (package `listviews`):
  - `type Filter struct{ Field, Operation, Value string }`. Operations are
    `equals`, `notEqual`, `lessThan`, `greaterThan`, `lessOrEqual`,
    `greaterOrEqual`, `contains`, `notContain`, `startsWith`, `includes`
    and `excludes`.
  - `type View struct{ ID, Object, DeveloperName, Label, OwnerID, Visibility, Builtin, FilterScope string; Filters []Filter; Columns []string; SortField, SortDirection string }`.
  - `func Validate(o metadata.Object, v View) error`:
    - at most 10 filters and 1–15 columns;
    - each operation valid for the field type, per the spec;
    - picklist values comma-separated;
    - dates are ISO or Plan 29 date literals.
    - Errors are `FIELD_INTEGRITY_EXCEPTION`, naming the offending field
      or filter index, and never the value.
  - `func Compile(o metadata.Object, v View, user string, sortOverride *Sort) (string, error)`.
    - It returns SOQL text: `SELECT <columns>, Id FROM <o> WHERE <filters>
      [AND OwnerId = '<user>'] ORDER BY <sort> NULLS LAST, Id`.
    - Values are escaped through the SOQL literal rules.
    - For the `Recent` built-in, the WHERE is `Id IN` the user's recent IDs
      for that object, in recency order.
  - `type Sort struct{ Field, Direction string }`.
  - Store functions taking `(ctx, db, p records.Principal, …)`: `List`,
    `Get`, `Create`, `Update` and `Delete`, applying the spec "Who can do
    what" table. Their errors are `INSUFFICIENT_ACCESS_OR_READONLY` and
    `NOT_FOUND`; a private view of another user is NOT_FOUND.
  - `func EnsureBuiltins(ctx context.Context, db search.DB, tenant string, o metadata.Object) error`:
    - deterministic, valid 18-character `00B` IDs, derived from
      `(tenant, object, builtin)`;
    - developer names and labels per D42-05;
    - `Mine` only when the object has `OwnerId`;
    - columns from the layout's list columns.
- Produces REST:
  - `GET sobjects/{o}/listviews`, `GET sobjects/{o}/listviews/{id}`,
    `GET …/describe` and `GET …/results?limit&offset`, with the D42-05
    shapes. `describe.query` is the `Compile` output.
  - `GET candidate/sobjects/{o}/listviews/{id}/soql?sort=&direction=`
    returns `{"query": "…"}` for the web list page.
  - `POST candidate/sobjects/{o}/listviews` takes a View JSON without
    `ID`, `OwnerID` and `Builtin`, and returns 201 `{id}`.
  - `PATCH` and `DELETE candidate/sobjects/{o}/listviews/{id}`.

- [ ] **Step 1: Write the failing tests.**
  - **`TestFilterValidate`** (table): `includes` on a text field, 11
    filters, 16 columns, a bad date and `lessThan` on a textarea are each
    rejected. Valid combinations for every type are accepted.
  - **`TestFilterCompile`.**
    - `[{StageName notEqual "Closed Won,Closed Lost"}, {CloseDate equals THIS_QUARTER}]`
      with scope Mine compiles to
      `… WHERE StageName NOT IN ('Closed Won','Closed Lost') AND CloseDate = THIS_QUARTER AND OwnerId = '005…' ORDER BY …`.
    - An `O'Brien` value is escaped.
  - **`TestListViewPermissions`:**
    - another user's private view is NOT_FOUND;
    - an `Everyone` view without the permission can't be edited;
    - turning a view into `Everyone` needs the permission;
    - built-ins can't be deleted or renamed, even by an admin, but an
      admin can change their columns.
  - **`TestListViewUnreadableFilterField`** (Review Focus 3). A shared view
    on `Amount`, opened by a user without FieldRead, gets an error from
    both `results` and `soql`. It never returns unfiltered rows.
  - **`TestListViewResultsSecurity`.** Results equal what the compiled
    SOQL returns for that user. Unreadable columns are omitted, and
    sharing applies.
  - **`TestListViewREST`.**
    - Shapes match D42-05.
    - `results` limit and offset caps work.
    - A new custom object gets All and Mine built-ins.
    - A new user sees the built-ins.
  - **`TestListViewBuiltinsUpgrade`.** A tenant upgraded in Task 2's test
    gets built-ins on the first `BackfillSearch` pass.
- [ ] **Step 2:** Run
  `go test ./internal/listviews/ ./internal/platform/ -run 'Filter|ListView'`.
  Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the Step 2 tests,
  `go test ./api/ ./internal/...` and
  `npm --prefix compat/clients/node run validate`. Expected: PASS.
- [ ] **Step 5:** Commit: `feat: saved list views with built-ins and REST resources`.

### Task 7: FOR VIEW and recent records

**Files:**
- Create:
  - `internal/soql/for_view.go` (parse flag and validation);
  - `internal/platform/recent.go` (recording, pruning and the handler).
- Modify:
  - `internal/soql/ast.go` (`Query.ForView bool`);
  - `internal/soql/parser.go` (accepts a trailing `FOR VIEW`);
  - `internal/soql/execute.go`: `Result` gains
    `ViewedIDs []string \`json:"-"\``, set when `ForView` holds;
  - `internal/platform/query_handler.go` and the records query path, which
    record views from `ViewedIDs`;
  - `internal/platform/http.go` (route `recent`);
  - `api/candidate-openapi.yaml`.
- Test:
  - `internal/soql/parser_test.go`;
  - `internal/platform/recent_test.go`.

**Interfaces:**
- Produces:
  - `FOR VIEW` is valid only on a top-level, single-object query with no
    aggregates and no `GROUP BY`. Otherwise it's `MALFORMED_QUERY`, with
    the D42-06 message.
  - `func RecordViews(ctx context.Context, db search.DB, tenant, user string, objectID string, ids []string) error`
    upserts `viewed_at = now()` and prunes to 200 per user per object.
  - `GET /services/data/v65.0/recent?limit=n` returns a JSON array of
    `{attributes, Id, Name}`, newest first. It defaults to 200.
  - Access is rechecked through `RunAST` per object, with `RestrictIDs`.
    Records no longer visible are skipped.
  - `listviews.Compile` for `Recent` (Task 6) reads the same table.

- [ ] **Step 1: Write the failing tests.**
  - **`TestParseForView`.** `SELECT Id FROM Account WHERE Id = '001…' FOR VIEW`
    parses. With `COUNT()`, `GROUP BY` or a subquery `FOR VIEW`, it's
    `MALFORMED_QUERY`.
  - **`TestRecentViews`.**
    - After two `FOR VIEW` queries, `/recent` lists both, newest first.
    - Revoking sharing on one hides it.
    - 201 views of one object keep 200.
    - Other users and tenants never appear.
    - The `Recent` built-in list view returns the same records for that
      object.
  - **`TestRecentOpenAPI`.**
- [ ] **Step 2:** Run
  `go test ./internal/soql/ ./internal/platform/ -run 'ForView|Recent'`.
  Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run the Step 2 tests and `go test ./api/ ./internal/...`.
  Expected: PASS.
- [ ] **Step 5:** Commit: `feat: FOR VIEW and recent records`.

### Task 8: Web: list view picker and editor

**Files:**
- Create:
  - `web/src/records/list-views.ts` (API client and types mirroring Task
    6's View);
  - `web/src/records/list-view-state.ts`;
  - `web/src/records/ListViewPicker.vue`;
  - `web/src/records/ListViewEditor.vue`;
  - `web/src/records/FilterRow.vue`.
- Modify:
  - `web/src/records/list-state.ts`: open a view, take the query from
    `candidate/…/listviews/{id}/soql`, and keep paging, the version guard
    and temporary sort;
  - `web/src/records/ObjectListView.vue`;
  - `locales/messages/*.json`.
- Test:
  - `web/test/list-view-state.test.ts`;
  - `web/test/list-view-editor.test.ts`.

**Interfaces:**
- Consumes Task 6's REST, and Task 2's `PermissionsManagePublicListViews`
  through the current user's effective permissions. The editor shows the
  visibility toggle only when the user has it. The web reads it from the
  existing identity or permissions source used by Plan 36; if none
  exposes it, add the field to that source.
- The last-used view per object is stored with `writePreference`
  (`salescompel.listView.<object>`), as `web/src/stores/preferences.ts`
  does for theme.
- The picker groups views as built-ins, then *My views*, then *Shared
  views*.
- The editor reuses `FieldInput.vue` for type-aware values. Operators are
  limited by field type, mirroring `listviews.Validate`. Server errors map
  to localized messages next to the offending row.

- [ ] **Step 1: Write the failing tests.**
  - **`list-view-state.test.ts`:**
    - opening a view requests `soql`, then `query`;
    - a header sort re-requests `soql?sort=…&direction=DESC` without
      saving;
    - switching views mid-load discards the stale page (version guard);
    - the last-used view is restored from preferences.
  - **`list-view-editor.test.ts`:**
    - the operator list for a picklist includes `equals` and `notEqual`,
      not `lessThan`;
    - the visibility toggle is hidden without the permission;
    - Save sends the View JSON;
    - a `FIELD_INTEGRITY_EXCEPTION` naming filter 2 shows the localized
      message on row 2.
- [ ] **Step 2:** Run `npm --prefix web test -- list-view`. Expected: FAIL.
- [ ] **Step 3:** Implement, with keyboard access, RTL and the existing
  theme tokens.
- [ ] **Step 4:** Run
  `npm --prefix web test && npm --prefix web run typecheck && npm --prefix web run build`.
  Expected: PASS.
- [ ] **Step 5:** Commit: `feat(web): saved list view picker and editor`.

### Task 9: Web: header search, results page and recent items

**Files:**
- Create:
  - `web/src/search/search-state.ts`;
  - `web/src/search/GlobalSearch.vue`;
  - `web/src/search/SearchResults.vue`.
- Modify:
  - `web/src/app/AppFrame.vue` (search box in `p-header`);
  - `web/src/app/routes.ts` (`search` child route → `SearchResults`,
    query `q`);
  - `web/src/records/record-state.ts`: after loading, issue
    `SELECT Id FROM <object> WHERE Id = '<id>' FOR VIEW`, ignoring its
    failure;
  - `locales/messages/*.json`.
- Test:
  - `web/test/search-state.test.ts`;
  - `web/test/global-search.test.ts`.

**Interfaces:**
- Consumes Task 5's `parameterizedSearch`, Task 7's `recent`, and describe
  global `searchable`.
- **As you type.** The box sends `parameterizedSearch?q=<text>&sobject=<each searchable readable object>&<o>.fields=Id,Name,<secondary>&<o>.limit=5`
  - It starts after 2 non-`*` characters.
  - It's debounced by 250 ms.
  - Stale responses are ignored with a version counter.
  - The secondary field is the first readable list column after Name.
- **Empty box.** Focusing it loads `recent?limit=10`.
- **Results page.** `/search?q=` has one section per object, each with a
  "load more" that raises that object's limit by 25.
- **Accessibility.** Combobox ARIA, arrow, Enter and Escape keys, and RTL.

- [ ] **Step 1: Write the failing tests.**
  - **`search-state.test.ts`:**
    - one character sends nothing;
    - `acme` sends one request after 250 ms;
    - typing `ac` then `acme` quickly ignores the `ac` response;
    - invalid input (`***`, `{`) shows the localized invalid or too-short
      message with no request or no crash (Review Focus 5);
    - an empty focus loads recent items.
  - **`global-search.test.ts`:**
    - arrow keys move `aria-activedescendant`;
    - Enter on a result navigates to `/r/<object>/<id>`;
    - Enter on the input navigates to `/search?q=acme`;
    - Escape closes the box.
- [ ] **Step 2:** Run `npm --prefix web test -- search`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run
  `npm --prefix web test && npm --prefix web run typecheck && npm --prefix web run build`.
  Expected: PASS.
- [ ] **Step 5:** Commit: `feat(web): global search, results page and recent items`.

### Task 10: Black-box acceptance and performance check

**Files:**
- Create:
  - `compat/clients/node/src/candidate-search.ts` (`searchFlows`, the same
    shape as `opportunityFlows`);
  - `web/test/list-views.spec.ts`;
  - `web/test/search.spec.ts`;
  - `internal/platform/search_perf_test.go`.
- Modify:
  - `compat/clients/node/src/candidate-oauth-worker.ts` (run
    `searchFlows`);
  - `compat/clients/python/probe.py` (`search`, `quick_search` and
    `parameterized` commands);
  - `web/playwright.config.ts` (`testMatch` gets both specs);
  - the guard in `web/test/connected-browser-config.test.ts`;
  - `.github/workflows/platform.yml`: the database group job sets
    `SEARCH_PERF=1`;
  - fixture journal entries, as Plan 38's Task 6 did.
- Test: these files are the tests.

**Interfaces:**
- **`searchFlows` (CI only), as admin and as the restricted user.** These
  calls must succeed with real responses:
  - `sf data search --query "FIND {<unique>} RETURNING Account(Name WHERE …)"`
    (`--json`);
  - JSforce `conn.search(…)`;
  - JSforce `sobject('Account').listviews()`;
  - JSforce `listview(id).describe()` and `.results()`;
  - JSforce `conn.recent()` after a `FOR VIEW` query;
  - simple-salesforce `search()` and `quick_search()`;
  - `restful('parameterizedSearch', params=…)`.

  The restricted user must not get the hidden-FLS email match or the
  private-account match.
- **Fixture cleanup.** Every created record and list view is recorded in
  the fixture journal and removed.
- **Performance test.** `TestSearchPerformance` skips unless
  `SEARCH_PERF=1`.
  - It inserts 50,000 indexed records across Account, Contact and
    Opportunity, then runs a two-word prefix search 20 times, with and
    without `ORDER BY`.
  - It fails if p95 is ≥ 300 ms, and logs both p95 values.

- [ ] **Step 1:** Write `searchFlows`, the probe commands, the Playwright
  specs and the performance test.
  - **`list-views.spec.ts`:**
    - create a view filtered by Stage, sort and save;
    - as admin, set it to Everyone; as the restricted user, see it;
    - delete it.
  - **`search.spec.ts`:**
    - type a unique name and move through results with the keyboard;
    - open the results page;
    - open a record, then focus the empty box, and see it in recent items.
- [ ] **Step 2:** Run the local checks only:
  - `npm --prefix compat/clients/node run check`;
  - `npm --prefix web test` (the config guard);
  - `go test ./internal/platform/ -run SearchPerformance` (skips);
  - `SEARCH_PERF=1 go test ./internal/platform/ -run SearchPerformance -count=1`
    once against the local database. Record its p95 in the report.

  Expected: PASS. Acceptance and Playwright run in CI after the final
  review.
- [ ] **Step 3:** Commit: `test: search and list view acceptance, performance check`.

### Task 11: Documentation and coordination

**Files:**
- Modify:
  - `docs/compat/plan-42-list-views-search.md`: implemented behaviour
    table, final gaps, and the ranking statement "SalesCompel's own order,
    not Salesforce parity";
  - `docs/compat/plan-36-application-shell.md`: G36-10 resolved by Plan 42;
  - `docs/superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md`:
    the Plan 42 implementation record paragraph, like Plan 31's;
  - `docs/paths/README.md`: Plan 43 is unblocked once this merges;
  - `api/candidate-openapi.yaml` info description: search, list views and
    recent are added; the ranking note.

- [ ] **Step 1:** Write the docs. Every D42 value cites Task 1's status,
  and every gap has an ID and an owner plan.
- [ ] **Step 2:** Post a comment on issue #20 (Plan 30) naming
  `search.SyncRecord`, `search.Remove` and `search.Descendants`. Undelete
  must call `SyncRecord` for the restored record and its restored
  descendants.
- [ ] **Step 3:** Run `npm --prefix compat/clients/node run validate` and
  `sh scripts/check-file-size.sh`. Expected: PASS.
- [ ] **Step 4:** Commit: `docs: Plan 42 compatibility record and roadmap update`.
  The pull request or merge commit message carries `Closes #32`.
