# Plan 100 — UI API lists, related lists and lookups: implementation plan

> **For agentic workers:** implement task by task; steps use checkbox (`- [ ]`) syntax for tracking. Each task ends in one signed-off commit.

**Goal:** A client reads the records of a list view, its recently used list, the related lists of a record and lookup suggestions through `/services/data/v65.0/ui-api/`, under the same access rules as REST, SOQL and the app's own list views and related lists.

**Architecture:**
- **`internal/uiapi`** gets what needs no database: list parameters and paging, bare or object-prefixed names, the List Info, List Record Collection, Related List Info and Lookup shapes, the related-list and lookup query trees. It still imports no `platform`.
- **`internal/platform`** gets one small file per resource group (`http_uiapi_lists.go`, `http_uiapi_related.go`, `http_uiapi_lookups.go`), routed from `serveUIAPI`. List records reuse the REST list view path (`prepareListView`, the Recent paging) unchanged; every other read is a syntax tree run as the caller with `s.recordTx(p).QueryAST` inside `s.within`; lookups of type `Search` run through `search.Execute` as the caller.
- `internal/listviews` finds a view by API name; `internal/recentviews` lists a user's recent ids. Nothing new is stored: no migration, no web change, so no Playwright test.

**Tech Stack:** Go (`go.mod`), PostgreSQL 17, pgx v5, the Node acceptance client (JSforce). No new dependency.

**Spec:** none (Short plan; the decisions live in the record, Task 1) · **Record:** `docs/compat/plan-100-ui-api-lists.md` (Task 1) ·
**Brief:** [plan-100-ui-api-lists.md](../../paths/plan-100-ui-api-lists.md) · **Issue:** [#196](https://github.com/occupysaas/salescompel/issues/196) ·
**Builds on:** Plan 99 (UI API records, [record](../../compat/plan-99-ui-api-records.md)), Plan 42 (list views, search), Plan 58 (recently viewed), Plan 36 (layouts and related lists), Plan 33 and 34 (permissions and sharing).

## Sources (no authorized org)

Nothing here is `observed`. The pages were read on 2026-12-23 in a headless browser (Plan 99, Task 1); Task 1 reads them again and describes them in our own words in the record.

| Ref | Source | What it settles |
|---|---|---|
| REF | [User Interface API reference](https://developer.salesforce.com/docs/platform/user-interface/references/user-interface), v69.0 | Every resource, parameter and response key used here and the version each appeared in (table below). |
| ERR | [Status codes and error responses](https://developer.salesforce.com/docs/platform/user-interface/guide/ui-api-errors.html) | The error body, 400, 404. |
| INTRO | [Get started](https://developer.salesforce.com/docs/platform/user-interface/guide/ui-api-get-started-intro.html) | ETags; field-level security and sharing apply. |
| REL | [Release notes](https://developer.salesforce.com/docs/platform/user-interface/guide/ui-api-get-started-release-notes.html) | Changes after v65.0 to the served resources (Task 1, Step 2). |

Served resources (all `documented` in REF at or before v65.0; "dep." = REF marks it deprecated in favour of `list-info` and `list-records`, still served because the brief names it):

| Resource under `ui-api/` | Method | Since | Notes from REF |
|---|---|---|---|
| `list-records/{listViewId}`, `list-records/{objectApiName}/{listViewApiName}` | GET | v42.0 | `fields`, `optionalFields`, `pageSize` (1–2000, default 50), `pageToken` (offset ≤ 2000), `sortBy`; `searchTerm`, `where` v61.0 |
| `list-records/{objectApiName}/{listViewApiName}` | POST | v61.0 | the same as a JSON body |
| `list-ui/{listViewId}`, `list-ui/{objectApiName}/{listViewApiName}` | GET | v42.0 | dep.; `{eTag, info, records}`; `list-ui/{x}` is an id when `x` starts with `00B` and is a well-formed id, else an object name (D100) |
| `list-ui/{objectApiName}` | GET | v43.0 | dep.; list summaries, `pageSize` (1–2000, default 20), `pageToken`, `q`, `recentListsOnly` |
| `mru-list-info/{o}`, `mru-list-records/{o}`, `mru-list-ui/{o}` | GET | v43.0 | dep.; `__Recent` is also a `listViewApiName` |
| `list-info/{listViewId}`, `list-info/{objectApiName}/{listViewApiName}` | GET | v42.0 | List Info; added 2026-12-28 (Task 8a) |
| `list-info/{objectApiName}` | GET | v61.0 | List Info Summary Collection, entries with `url`; `pageSize`, `pageToken`, `q`, `recentListsOnly` (Task 8a) |
| `list-info/batch` | GET | v55.0 | `ids` or `names` (`Account.AllAccounts`), comma-separated; `{"results": …}` (Task 8a) |
| `related-list-info/{parentObjectApiName}` | GET | v50.0 | the related lists of the default layout; `recordTypeId` |
| `related-list-info/{parentObjectApiName}/{relatedListId}` | GET | v50.0 | `fields`, `optionalFields`, `restrictColumnsToLayout` v57.0 |
| `related-list-info/batch/{parentObjectApiName}/{relatedListNames}` | GET | v50.0 | `{"results": …}` |
| `related-list-records/{parentRecordId}/{relatedListId}` | GET, POST | v50.0, v55.0 | `pageSize` 1–1999 (default 50); a child relationship name accepted since v62.0; an invalid or inaccessible `sortBy` field makes the whole parameter ignored; `where` POST only; `includeColumnLabels` v65.0 |
| `related-list-records/batch/{parentRecordId}/{relatedListIds}`, `…/batch/{parentRecordId}` | GET, POST | v50.0, v55.0 | `{"results": …}`; GET `pageSize` (1–1999) counts the records of all lists together |
| `related-list-count/{parentRecordId}/{relatedListId}`, `related-list-count/batch/{parentRecordId}/{relatedListIds}` | GET | v50.0 | `maxCount` (default 20); `{count, eTag, hasMore, listReference}`; added 2026-12-28 (Task 10) |
| `lookups/{objectApiName}/{fieldApiName}` | POST | v60.0 | `searchType` `Recent` (default), `Search` (q ≥ 2, a trailing wildcard implied), `TypeAhead` (q ≥ 3); `page`, `pageSize` (default 25), `targetApiName`; body `sourceRecord` (required; its `fields` must hold `Id`, `null` or a record id), `orderBy` v63.0 |

## What the code has today

From reading the code on 2026-12-27 (`upstream/main` at `d9d1ffb3`):

- **Routing.** `http.go:281-284` sends every `ui-api` path to `serveUIAPI` (`http_uiapi.go:18`), whose `default` (`:68`) answers REST's 404 for an unserved path. `writeUITagged` (`:77`), `writeUIResults` (`:111`) and `uiErrorEntry` (`:134`) give ETags, 304 and batch entries. `http.go` has 403 lines and needs no change.
- **REST list views.** `serveListViews` (`http_listviews.go:18`) records the use of a view (`:97`, D58-06), builds the query with `prepareListView` (`:229`: refuses a filter on a field the caller can't read, masks columns, falls back to a readable sort through `listViewSortForCaller`, `http_listviews_candidate.go:137`), pages with `listViewBounds` (`:289`) and, for the Recent built-in, pages after security in recency order (`:146-171`). `runListViewQuery` (`:314`) maps every engine error to one fixed body. The query text comes from the stored definition (`listviews.Compile`, `filter.go:208`), never from the request.
- **List view store.** `listviews.Get` (`store.go:70`) finds a view by id among those the caller may see (`Everyone` or own), and answers a malformed id with the same 404 (`:75-77`), and loads the Recent ids (`:79-85`, 200 newest); `object` (`:25-34`) allows only searchable, readable objects; `missing` (`:21`) is REST's 404. `listviews` and `recentviews` have no database test harness (their tests are pure, e.g. `recent_use_test.go`); database tests of list views live in `internal/platform` on `newReadFixture`/`newWriteFixture` (`permissions_read_test.go:25`, `permissions_write_test.go:22`) with `lvCreate`/`lvRequest` (`listviews_test.go:11,27`; both take a `readFixture`, so with a `writeFixture` pass `f.readFixture`, `permissions_write_test.go:15-19`). There is no lookup by API name; developer names are unique per object (`0012_search_list_views.sql:43`). Built-ins are `All`, `Mine`, `Recent` with names like `RecentlyViewedAccounts` (`listviewseed/builtin.go:17-40`). `listviews.Recent` (`recent.go:40`) lists the views a user opened.
- **Recent records.** `sc_ui.recent_views` holds 200 ids per user and object (`recentviews/store.go:13-35`); there is no reader outside `listviews.Get`.
- **Related lists.** A layout body stores `Related []RelatedList{Relationship, Columns, Sort, SortDescending, Limit}` (`layout/body.go:8,27-34`). `layout.ForCaller` (`describe.go:80`) keeps a related list only where the child object, its reference field and at least one column are visible to the caller (`:91-121`; a column may be one parent hop, `relatedField`, `:129`). `metadata.Snapshot.ChildRelationships` (`model.go:277`) lists every child relationship. The app checks the parent record first and then reads the children with a SOQL query (`web/src/records/related-state.ts:28-58`).
- **Search.** `search.Execute` (`search/execute.go:29`) runs one SOQL tree per object as the caller; it has no offset, caps at 2,000 rows, refuses an object that isn't searchable (`:80-84`; setup objects aren't, G42-29) and returns `soql.Bind`'s error unmapped (`:97-99`). `search.ParseTerms(search.EscapeTerms(q))` is how `parameterizedSearch` reads a term (`http_search.go:98`); `EscapeTerms` escapes `*` (`terms.go:10,33`), and `ParseTerms` takes one trailing `*` as a prefix match (`terms.go:116-151`).
- **Plan 99.** `uiapi.CheckPaths` (`paths.go:37`) checks `Object.Field…` names hop by hop; `uiapi.NewRecordShape` and `RecordShape.Build` (`record.go:50,79`) shape Records; `uiapi.NotFound` (`params.go:48`) is the one 404 body; `uiDescriber`, `uiReadObject` and `uiQueryError` (`http_uiapi_records.go:284,202,242`) read records as the caller; `recordTypeOf` (`http_layouts.go:25`) checks a record type id. `filteredLookupInfo` is always `null` (`objectinfo.go:127`): SalesCompel has no lookup filters. `metadata.NameObject` (`name_object.go:10`) is the synthetic `Name` object of a name-traversable hop, not a lookup target. G99-07 left child records for this plan.
- **Filters.** Plan 101 turns GraphQL `where` input into SOQL (`graphql_inputs.go:13`, `graphql_query.go`, 487 lines); nothing here uses it (Decisions needed, 3).
- **OpenAPI registration.** Plan 99's operations are in `src/candidate-openapi-ui-api.ts` (one x-source, `uiApiSource`), checked in `candidate-openapi-shell.ts:199-200`, spread in `candidate-openapi-operations.ts:70`, listed in `test/candidate-openapi-inventory-plan99.ts` and gathered by `test/candidate-openapi-inventory-integration.ts` (15 lines), which the contract test reads (`:55-56,82,236`). Traffic: `src/candidate-ui-api-http.ts` (its `unseenUiApiOperations` covers only Plan 99's list); journey: `src/candidate-ui-api-steps.ts`, run from `candidate-oauth-later-flows.ts:36-37`, steps in `candidate-acceptance-oauth-steps.ts:47-48` and listed in `test/candidate-acceptance-contract.test.ts:424-426` (490 lines). Plan 99's database test files reached 412 (`http_uiapi_records_test.go`) and 485 lines (`http_uiapi_write_test.go`) for one task each.

## Global Constraints

- Clean room (`CLEAN_ROOM.md`): public documentation only, in our own words; no product prose, icons or styles; `themeInfo` is `null`. No claim is `observed`.
- **One access path.** List records run the REST list view path: `prepareListView`, `runListViewQuery`, the Recent paging after security; the UI API only appends checked select items and `LIMIT`/`OFFSET` to that tree. Every other record read runs as the caller through `s.recordTx(p).QueryAST` inside `s.within`, after `refuseRetrieve` on every object it reads (the parent, the child object, each lookup target); lookups of type `Search` through `search.Execute` with the caller's execution context, its errors mapped like the engine's. List Info is built only from the view `prepareListView` returned (masked columns, the fallback sort; a filter on a hidden field already refused), with labels from the caller's describe, never from the stored view. A query is a syntax tree built from names checked against the caller's describe; a value from the request (id, `q`) is only ever a literal; no caller text is joined into SOQL. Every engine error becomes a fixed body.
- **Hidden looks like missing.** A hidden object, list view (another user's private one), list view name, parent record, related list, child object, reference field, lookup field or lookup target gives the status and body an unknown one gives, also in batch entries. Bodies never echo a name or id, so tests compare them byte for byte.
- **Same rows as elsewhere.** `list-records` returns exactly the ids REST `listviews/{id}/results` returns for the caller; `related-list-records` exactly the ids of the app's SOQL related-list query; lookups only records the caller can read.
- **Side effects.** `list-records`, `list-ui`, `mru-list-records` and `mru-list-ui` record the use of the list view as REST `results` does (D58-06); `list-info` and `mru-list-info` record nothing; nothing records a record view (`ForView` false) and nothing else writes.
- **Fixed limits** (constants, checked before any query): `pageSize` 1–2000 on lists and list summaries, 1–1999 on related lists, 1–200 on lookups (`assumed`); offsets ≤ 2000 (SOQL's, `documented` for lists); `sortBy` ≤ 5 names (`documented` v63.0); 1,000 entries across `fields` and `optionalFields` (`uiapi.MaxFieldEntries`); 20 related lists or `list-info` entries per batch (`assumed`); `related-list-count`'s `maxCount` 1–2000 (`assumed`); in a related-list batch, `GET`'s `pageSize` is the total of rows across all its lists (`documented`: "from all lists"), split over the lists in request order (the split `assumed`), and the sum of the `POST` entries' `pageSize` ≤ 1,999 and the `fields`/`optionalFields` entries of all entries together ≤ 1,000 (`assumed`, after REF's total); lookup `q` ≤ 255 characters (`assumed`).
- No source file over 500 lines (`sh scripts/check-file-size.sh`). Sizes on 2026-12-27:
  - Must not grow: `candidate-acceptance-run.ts` (498), `test/candidate-openapi-inventory.ts` (498), `candidate-openapi-traffic.ts` (496), `test/candidate-openapi-contract.test.ts` (496), `test/candidate-openapi.test.ts` (554, allowlisted), `candidate-openapi-operations.ts` (484: Task 6 swaps one import and one spread, net zero), `internal/platform/graphql_query.go` (487, not touched). `test/candidate-acceptance-contract.test.ts` (490) may grow by the two new step names (Tasks 12, 13).
  - Grow: `internal/platform/http_uiapi.go` (140, routes), `http_listviews.go` (324, Task 2), `internal/listviews/store.go` (185), `internal/recentviews/store.go` (57), `candidate-openapi-shell.ts` (244), `test/candidate-openapi-inventory-integration.ts` (15), `candidate-oauth-later-flows.ts` (38), `candidate-acceptance-oauth-steps.ts` (56). Everything else is a new file. A task that would take a file past 480 lines starts with a move-only commit.
- No test compares elapsed time to a limit (`AGENTS.md`, "Timing in tests").
- Each task has its own `_test.go` files, named after the task's resources, so no test file nears 500 lines.
- A test name given for several tasks (`TestUIListHiddenLooksMissing`, `TestUIListInfoHiddenFilterAndSort`, `TestUIListTenantIsolation`, `TestUIListUse`, `TestUIListEngineErrorsMapped`, …) names one family: Go allows one function per name in a package, so a later task adds its own function with a suffix (`TestUIListTenantIsolationMRU` in Task 8; `…ListInfo` in Task 8a, `…Related`, `…Counts`, `…Lookups` later). Task 14's record lists the real names.
- Tests stay fast (`AGENTS.md`, brief): pure tests in `internal/uiapi` with `t.Parallel()`; database tests share one tenant per resource group, as subtests, with few records; paging is tested with `pageSize=2` and with a smaller `uiapi.Paging` passed to the handler's inner function (the seam), never with thousands of records. Plan 42's tests cover list view filters; here only the presentation and the equality with REST are tested.
- New endpoints go into `api/candidate-openapi.yaml` with `x-source: docs/compat/plan-100-ui-api-lists.md`, in the task that serves them, with entries in `test/candidate-openapi-inventory-plan100.ts` and `src/candidate-openapi-ui-api-lists.ts`.
- Database tests need `TEST_DATABASE_URL`, `TEST_RECORDS_URL` and `TEST_IDENTITY_URL` on a throwaway PostgreSQL 17. A test skipped for want of them did not pass.
- **Checks before every commit** ("the checks"): `gofmt -l .` prints nothing, `go vet ./...`, the task's tests with `-count=1`, `sh scripts/check-file-size.sh`; where the YAML changed, `go test -count=1 ./api` and `node --import tsx --test test/candidate-openapi*.test.ts` in `compat/clients/node`; where `compat/clients/node/` changed, `npm run typecheck`, `npm run format:check` and the task's tests. After each commit `scripts/check-dco.sh upstream/main HEAD`. Before the push `npm --prefix compat/clients/node run check`. Full acceptance and Playwright run in Actions only.
- "Run them" means `go test -p 2 -count=1 <the task's packages> -run '<the task's tests>'`, a database package with the three URLs set.
- Tasks 2, 3, 6 to 8, 8a and 9 to 11 touch HTTP files of `internal/platform` or access checks: each gets an independent review of its final diff before the commit.
- Every commit is made with `git commit -s`.

## Security analysis and Review Focus

A reviewer tries each attack and names the test that stops it.

1. **Another user's private list view.** Its id, its API name and an unknown one answer one identical 404, on `list-records`, `list-ui`, `list-info` and both forms, also as a `list-info` batch entry: `TestUIListHiddenLooksMissing` (Tasks 6, 7, 8a).
2. **List Info that leaks.** A public view filtered on a field the caller can't read answers REST's 400 on `list-ui`, `list-records`, `list-info` (each batch entry too) and `mru-list-*` alike, never a `filteredByInfo` naming it; a stored sort on a hidden field shows the fallback sort in `orderedByInfo`; a hidden column has no `displayColumns` entry: `TestUIListInfoHiddenFilterAndSort` (Tasks 7, 8a), `TestUIMRUHiddenColumnAndFilter` (Task 8).
3. **Rows REST would not show.** Sharing hides one record, a column is hidden, the view is `Mine`, a filter is on a field the caller can't read (REST's fixed 400): the UI API gives REST's id set and status: `TestUIListSameAsREST` (Task 6).
4. **Recent lists of others or of hidden records.** `mru-list-records` and `__Recent` show only the caller's own recent ids, never a record sharing now hides, and a hidden one takes no page slot: `TestUIMRUOwnAndVisible` (Task 8).
5. **Related records around the parent.** A hidden parent record, a hidden child object, a hidden reference field and an unknown `relatedListId` answer one identical 404; a child row sharing hides is absent; a hidden layout column is absent from info and records; the child object passes `refuseRetrieve`: `TestUIRelatedHiddenLooksMissing`, `TestUIRelatedSharing` (Tasks 9, 10).
6. **Lookups that reach too far.** A hidden object, a hidden or non-reference field and an unknown one answer alike; a hidden `targetApiName` answers as an unknown one; results hold only readable records (also one made recent before sharing hid it) and only the target's visible name field; a target whose name field is hidden answers an empty collection; a hidden or another tenant's `sourceRecord` id answers exactly as `null` does (no existence probe): `TestUILookupHiddenLooksMissing`, `TestUILookupSharing` (Task 11).
7. **Injecting SOQL or search syntax.** Names, `sortBy`, `pageToken`, `q` with quotes, `%`, `_`, `*`, `\` and keywords never reach query text; `q` is a `LIKE` literal with `%` and `_` escaped, or goes through `search.EscapeTerms`: `TestRelatedQueryTree`, `TestLookupQueryTree`, `FuzzParseListParams` (Tasks 4, 9, 11).
8. **Another tenant's ids.** A list view id, a parent record id and a recent id of another tenant answer 404 or are absent: `TestUIListTenantIsolation` (Tasks 6, 8, 8a, 10, 11).
9. **Paging tricks.** A negative, huge or malformed `pageSize`, `pageToken` or `page`, an offset past 2000 → 400 before any query; a page token never skips security: `TestParsePaging` (Task 4), the paging subtests of Tasks 6, 8, 10, 11.
10. **A false sense of safety.** `where`, `searchTerm`, more than one `sortBy` name on a list view, `sortBy` on `__Recent`, `restrictColumnsToLayout=false`, a lookup `orderBy`, `childRelationships`: 400, so a client never takes an unfiltered list for a filtered one: `TestUIListRefusedOptions` (Tasks 6, 9, 10, 11).
11. **Side effects.** List reads record the list view use and no record view; `list-info`, `mru-list-info`, related lists, counts and lookups record nothing: `TestUIListUse` (Tasks 6, 8, 8a, 10, 11).
12. **Engine text in an answer.** A tree the binder refuses answers the fixed body: `TestUIListEngineErrorsMapped` (Tasks 6, 10, 11 — the lookup case through `search.Execute` — with a seam that feeds a failing tree).
13. **Resource use.** Every limit above, before any query, also the batch row and field totals: `TestListLimits` (Task 4).

---

### Task 1: Record and OpenSpec change

**Files:**
- Create: `docs/compat/plan-100-ui-api-lists.md`, `openspec/changes/plan-100-ui-api-lists/{proposal.md,tasks.md,specs/ui-api/spec.md}`

- [ ] **Step 1:** Write the record in the shape of Plan 99's: sources (the table above, with read dates), what each served resource takes and returns, then D100-01… with marks (`documented` only for what REF itself says; the rest `assumed`) for: served at v65.0 only, with each resource's version; hidden looks like missing for every kind above; a list view by id or API name (`list-ui/{x}`: an id when `x` has the `00B` prefix and is well formed, else an object; a malformed id answers 400, checked before `listviews.Get`; exact case; `__Recent` names the Recent built-in, whose `listViewApiName` is answered as `__Recent`); the same rows as REST `results`, the use recorded (D58-06); names bare (relative to the list's object, as REF's related-list example shows) or starting with the object; the collection keys: List Record Collection `count, currentPageToken, currentPageUrl, fields, listInfoETag, listReference, nextPageToken, nextPageUrl, optionalFields, pageSize, previousPageToken, previousPageUrl, records, searchTerm` (`null`), `sortBy` (a string), `where` (`null`); the related-list one adds `columnLabels` and `listReference.{inContextOfRecordId, parentObjectApiName, recordTypeId, relatedListId}` and has `sortBy` as an array; paging (`pageToken` a decimal offset, `nextPageToken` only when another row exists, `previousPageToken` `null` on the first page, `count` the rows on this page, `currentPageUrl`/`nextPageUrl` relative paths); `sortBy` (lists: one name through the REST override, `-` for descending, refused on `__Recent`; related lists: up to five; one invalid or inaccessible name, also through a parent hop, drops the whole `sortBy` as REF says, the layout sort applying); List Info built from the prepared view only (Security 2); its values (`createable`, `cloneable`, `deletable`, `updateable`, `hasMassActions`, `visibilityEditable`, `searchable` false since no list write or search is served; `visibility` `Private` or `Public`; `filteredByInfo` operator names from the stored operations, only `Contains` being shown in REF; `filterLogicString` `null`; `scope`; `userPreferences` empty maps; `listShares` `[]`); summaries for `list-ui/{object}` (`q` a case-insensitive label match, `recentListsOnly` from `listviews.Recent`); related lists from the caller's layout, and any other child relationship the caller can see (v62.0) with the child's name field as its only column; the parent record checked first; batch entries `{statusCode, result}` in request order (D99-33), the related-list batch's `pageSize` bounded as a total (Global Constraints: rows and fields across the batch checked before any query); lookups (`Recent` = the caller's recent ids of the target, newest first; `q` ignored for `Recent` (`assumed`; REF is silent); `TypeAhead` = the target's first readable name field starts with `q`; `Search` = `search.Execute` with `*` put back on the last escaped term (the implied trailing wildcard, `documented`), or `TypeAhead`'s query for a target search doesn't index; targets = the field's real `ReferenceTo` objects the caller can see and retrieve, each queried as the caller; `sourceRecord.fields.Id` required (`null` or a well-formed id, never looked up) and the rest unused as no lookup filters exist; a target with no readable name field answers an empty collection; `lookupResults` keyed by target with a List Record Collection, its shape `assumed` since REF shows `{}`; `metadata` values); refused options; the limits; ETags (body hash; `listInfoETag` the info's `eTag`). Then G100-01… for each gap: `list-info` (all methods, Decisions needed 1), list and related-list preferences and their writes, `related-list-count` (Decisions needed 5), `where`, `searchTerm`, multi-field `sortBy` on lists, `restrictColumnsToLayout=false`, lookup `orderBy`, lookup filters, a `GET` lookups form (not in REF), favorites, `actions/*`, child relationships on records (G99-07 stays open), `displayValue` formatting (G99-08), `inlineEditAttributes`, `ui-api` in Composite (G99-14).
- [ ] **Step 2:** Check the release notes [REL] for changes after v65.0 to the served resources; note the result in the record.
- [ ] **Step 3:** The OpenSpec change: proposal (why, what changes, impact), requirements with scenarios per resource group and for "hidden looks like missing" and "same rows as REST", and `tasks.md` mirroring Tasks 2 to 14.
- [ ] **Step 4:** Check that every `D100-` and `G100-` number used in the plan, the change and the record exists in the record. Commit `docs(plan-100): record, decisions and OpenSpec change`.

### Task 2: Share the REST list view page

**Files:**
- Modify: `internal/platform/http_listviews.go`; Create: `internal/platform/listview_page.go`

**Interfaces — Produces:** `func listViewRows(ctx context.Context, s *Store, p Principal, v listviews.View, ast *soqleng.Query, limit, offset int, probe bool) ([]map[string]any, bool, error)`: the rows of one page (non-Recent: `LIMIT`/`OFFSET` on the tree; Recent: all visible rows in recency order, then the slice), and, with `probe`, whether another row exists.

- [ ] **Step 1: Failing test** `TestListViewRowsProbe` (`internal/platform/listview_page_test.go`, `newReadFixture`, five Accounts): non-Recent with `limit=2`: offsets 0 and 2 report more, offset 4 none, and `probe=false` returns the same rows as today; Recent with three viewed records, one hidden by sharing: the hidden one takes no slot and `more` is right at each offset.
- [ ] **Step 2:** Run it. Expected: FAIL, `listViewRows` missing. Run the REST list view tests (`-run 'ListView|Recent'`) and keep their results.
- [ ] **Step 3:** Move `serveListViews`' query-and-page block (`:146-171`) into `listViewRows(…, probe bool)`; with `probe` the tree asks for one row more (the Recent slice looks one row further) to tell whether another page exists. REST passes `false`, so its queries and answers don't change.
- [ ] **Step 4:** `TestListViewRowsProbe` passes; the REST list view tests give the same results as in Step 2. `git diff --color-moved=zebra`. The checks; review. Commit `platform: share the list view page between REST and the UI API`.

### Task 3: List views by name, recent ids

**Files:**
- Modify: `internal/listviews/store.go`, `internal/recentviews/store.go`; Create: `internal/platform/listview_byname_test.go` (neither package has a database harness, so the tests run in `platform` on `newWriteFixture`, views made with `lvCreate(t, f.readFixture, …)`, recent ids through `GET records/{id}?updateMru=true`)

**Interfaces — Produces:** `func GetByName(ctx, db, p records.Principal, object, name string) (View, error)` (`__Recent` → the Recent built-in; otherwise the exact developer name among the views the caller may see; the Recent ids loaded as `Get` does; not found → `missing()`); `func IDs(ctx, db, tenant, user, objectID string, limit int) ([]string, error)` (newest first).

- [ ] **Step 1: Failing tests** (one tenant): by name finds a public view and the caller's private one; another user's private one, a name in other case and an unknown name are `missing()`; `__Recent` returns the Recent built-in with the caller's ids; `IDs` gives only this user's ids of this object, newest first, at most `limit`, none of another tenant.
- [ ] **Step 2:** Run them. Expected: FAIL. **Step 3:** Implement with `Get`'s visibility clause. **Step 4:** Tests pass. The checks; review. Commit `listviews: find a list view by name; recentviews: list recent ids`.

### Task 4: Paging, names and list parameters

**Files:**
- Create: `internal/uiapi/{paging.go,listparams.go,collection.go}` and a `_test.go` beside each

**Interfaces — Produces:**

```go
type Paging struct{ Default, Max, MaxOffset int } // ListPaging {50,2000,2000}, SummaryPaging {20,2000,2000}, RelatedPaging {50,1999,2000}, LookupPaging {25,200,2000}
type Page struct{ Size, Offset int }
func ParsePage(size, token string, pg Paging) (Page, error)            // 400 ILLEGAL_QUERY_PARAMETER_VALUE, fixed message
func ParseLookupPage(page, size string, pg Paging) (Page, error)        // page is 1-based; (page-1)*size <= MaxOffset
type ListParams struct{ Fields, Optional []string; Page Page; SortBy []SortKey; ColumnLabels bool }
type SortKey struct{ Field string; Desc bool }
func ParseListParams(q url.Values, pg Paging, maxSort int) (ListParams, error) // refuses where, searchTerm, > maxSort names
func DecodeListBody(r io.Reader, pg Paging, maxSort int) (ListParams, error)   // the POST form; members matched exactly (D99-43)
func Qualify(object string, names []string) []string                     // bare → "Object.name"; one starting with the object kept
type ListRef struct{ ID, APIName, Object, Type string }                                   // listReference; Type "listView" or "mru"
type RelatedRef struct{ ParentRecordID, ParentObject, RecordTypeID, RelatedListID, Child string } // the related-list listReference
func ListCollection(ref ListRef, lp ListParams, p Page, recs []Record, more bool, infoETag string) map[string]any    // every List Record Collection key
func RelatedCollection(ref RelatedRef, lp ListParams, p Page, recs []Record, more bool, labels map[string]string) map[string]any // + columnLabels, related listReference
func CheckBatch(entries []ListParams, rows, fields int) error            // the batch totals, before any query
```

- [ ] **Step 1: Failing tests.** `TestParsePaging`: defaults, bounds, `0`, `-1`, `2001`, `abc`, `1e3`, a token past 2000, repeats (last counts, as D99-45). `TestParseListParams`: `fields` and `optionalFields` lists, `sortBy=-CreatedDate,Name`, six names refused, `where` and `searchTerm` refused, the body form with an unknown member refused. `TestQualify`: `Name` → `Contact.Name`; `Contact.Name` kept; `Account.Name` on Contact → `Contact.Account.Name`. `TestCollection`: every key of both collections (REF's samples), first, middle and last page, `nextPageToken` only with `more`. `TestListLimits`, also a `GET` batch of 20 lists with `pageSize=100` accepted with at most 100 rows in total, `POST` entries whose `pageSize` sum to 2,000 refused, and `POST` entries whose fields sum to 1,001 refused. `FuzzParseListParams`.
- [ ] **Step 2:** Run them. Expected: FAIL. **Step 3:** Implement. **Step 4:** `go test -race -count=1 ./internal/uiapi/...`. The checks; review. Commit `uiapi: paging and list parameters`.

### Task 5: List Info and list summaries

**Files:**
- Create: `internal/uiapi/listinfo.go`, `listinfo_test.go`

**Interfaces — Produces:** `func ListInfo(o records.Object, prepared listviews.View, d Describer) map[string]any` (`prepared` is what `prepareListView` returned; every label from `d`, the caller's describe; `displayColumns` only its columns; `filteredByInfo` from its filters, all on readable fields; `orderedByInfo` from its (fallback) sort; `eTag` a hash of the rest); `func ListSummaries(object string, views []listviews.View, p Page, q string, recentOnly bool) map[string]any` (`lists[]` `{apiName, id, label, listUiUrl}`).

- [ ] **Step 1: Failing tests:** every key of REF's List Info; a `Mine` view's `scope`; the Recent built-in's `listViewApiName` `__Recent`; each stored filter operation's operator name; a field missing from `d` never appears (defence in depth); `eTag` equal for equal input; summaries filtered by `q` and paged; `recentListsOnly` keeps the given order.
- [ ] **Step 2:** Run them. Expected: FAIL. **Step 3:** Implement. **Step 4:** Tests pass. The checks; review. Commit `uiapi: list info and list summaries`.

### Task 6: List records

**Files:**
- Create: `internal/platform/http_uiapi_lists.go`, `http_uiapi_listrecords_test.go`; `compat/clients/node/src/candidate-openapi-ui-api-lists.ts`, `test/candidate-openapi-inventory-plan100.ts`
- Modify: `internal/platform/http_uiapi.go`, `api/candidate-openapi.yaml`, `candidate-openapi-ui-api.ts` (exports `uiApiServedOperations`, Plan 99's and Plan 100's), `candidate-openapi-operations.ts` (spreads it in place of `uiApiOperations`, net zero lines), `candidate-openapi-shell.ts` (the plan-100 x-source branch), `test/candidate-openapi-inventory-integration.ts`

**Interfaces — Produces:** `func (s *Store) uiListTx(ctx, p, object, idOrName string, byName bool, lp uiapi.ListParams, pg uiapi.Paging) (info, records map[string]any, err error)` on the transaction-bound store (Tasks 7, 8).

- [ ] **Step 1: Failing tests** (one tenant, subtests): `GET list-records/{id}`, `GET list-records/{object}/{name}`, `POST` with a body; `fields`, `optionalFields` (a hidden one absent, a hidden one in `fields` → 400 equal to an unknown one), `sortBy=-Name`; paging with `pageSize=2` over five records, and through `uiListTx` with `Paging{2,3,4}` for the default and maxima; `listReference`, `listInfoETag`; ETag and 304. `TestUIListSameAsREST`. `TestUIListHiddenLooksMissing`: another user's private view by id and by name, an unknown id and name, a hidden and an unknown object; a malformed id → 400 (checked with `uiapi.ParseIDs` rules before `listviews.Get`, which would answer 404). `TestUIListRefusedOptions` (lists). `TestUIListUse`. `TestUIListTenantIsolation`. `TestUIListEngineErrorsMapped`.
- [ ] **Step 2:** Run them. Expected: FAIL, 404. **Step 3:** Implement: the id check, `listviews.Get` or `GetByName` (their `missing()` becomes `uiapi.NotFound()`), `listviews.RecordUse`, `prepareListView` with the `sortBy` override, `uiapi.CheckPaths` on the qualified names, the checked paths and Plan 99's stamp fields appended to the tree, `listViewRows`, `uiapi.NewRecordShape`/`Build`, `uiapi.ListInfo` on the prepared view, `uiapi.ListCollection`.
- [ ] **Step 4:** OpenAPI entries (List Record Collection, the error array) with `x-source`; inventory and operations. Tests pass, also `go test ./api` and the Node OpenAPI tests. The checks; review. Commit `platform: list view records through the UI API`.

### Task 7: list-ui

**Files:**
- Create: `internal/platform/http_uiapi_listui_test.go`
- Modify: `internal/platform/http_uiapi_lists.go`, `http_uiapi.go`, `api/candidate-openapi.yaml`, the plan-100 inventory and operations files

- [ ] **Step 1: Failing tests:** routing: `list-ui/{a well-formed 00B id}` is a view, `list-ui/Account` the summaries, `list-ui/00Bbad` (malformed) 400, `list-ui/{unknown object}` 404. `TestUIListInfoHiddenFilterAndSort` (Security 2). `GET list-ui/{id}` and `list-ui/{object}/{name}` equal `{eTag, info, records}` built from Task 6's two answers; `GET list-ui/{object}` lists the views the caller may see, `q`, `recentListsOnly=true` (after a `list-records` read), paging; a hidden object equals an unknown one; ETag and 304.
- [ ] **Step 2:** Run them. Expected: FAIL. **Step 3:** Implement on `uiListTx`, `listviews.List` and `listviews.Recent`. **Step 4:** OpenAPI entries. Tests pass. The checks; review. Commit `platform: list-ui through the UI API`.

### Task 8: Recently used lists

**Files:**
- Create: `internal/platform/http_uiapi_mru_test.go`
- Modify: `internal/platform/http_uiapi_lists.go`, `http_uiapi.go`, `api/candidate-openapi.yaml`, the plan-100 inventory and operations files

- [ ] **Step 1: Failing tests:** after reading three records with `updateMru=true`, `mru-list-records/{object}` and `list-records/{object}/__Recent` give them newest first; `mru-list-info` gives the info alone and records no use; `mru-list-ui` both. `TestUIMRUOwnAndVisible`: another user's recent records absent; a record then hidden by sharing absent and takes no slot (`pageSize=2`); `sortBy` → 400. `TestUIListTenantIsolation` (MRU). ETag and 304. Added while building (batch review): `TestUIMRUHiddenColumnAndFilter` (Security 2).
- [ ] **Step 2:** Run them. Expected: FAIL. **Step 3:** Implement on `uiListTx` with `GetByName(…, "__Recent")`. **Step 4:** OpenAPI entries. Tests pass. The checks; review. Commit `platform: recently used lists through the UI API`.

### Task 8a: List Info reads

Added 2026-12-28 (Decisions needed 1). Only the `GET` forms; the `list-info` writes stay a gap (G100-01).

**Files:**
- Create: `internal/platform/http_uiapi_listinfo.go`, `http_uiapi_listinfo_test.go`
- Modify: `internal/uiapi/listinfo.go` (`ListSummaries` takes its base path), `internal/uiapi/paging.go` (the `MaxBatchLists` comment: lists of either kind), `internal/platform/http_uiapi.go` (routes; the comment at `:93`, which names `list-info` before it is served), `api/candidate-openapi.yaml`, the plan-100 inventory and operations files, the record (below), `openspec/changes/plan-100-ui-api-lists/specs/ui-api/spec.md` and `proposal.md` (its out-of-scope list names `list-info`)
- Record: a D100 row per form; D100-10 (`list-info` records nothing), D100-36 (batches include `list-info/batch`), D100-47 (20 entries per `list-info` batch); G100-01 narrowed to the writes, which answer 405 (D100-48), not 404.

Served, at v65.0 only like the rest (REF: `list-info/{listViewId}` and `list-info/{objectApiName}/{listViewApiName}` v42.0, `list-info/batch` v55.0, `list-info/{objectApiName}` v61.0). Built on `uiListView` and `uiPrepareList`, as `serveUIMRUInfo` is (`http_uiapi_mru.go:40-44`), never on `uiListTx`, which records a use (D100-10):
- `GET list-info/batch?…` is routed before `list-info/{x}`, so `batch` is never taken for an object.
- `GET list-info/{x}`: a list view id when `x` has the `00B` prefix and is well formed, else an object, routed as `list-ui/{x}` is (a malformed id 400). A view answers the List Info that `list-ui` gives as `info`; an object answers the List Info Summary Collection of `list-ui/{object}` (`pageSize`, `pageToken`, `q`, `recentListsOnly`, the views the caller may see), with `ListSummaries` given the `list-info/` base so that `currentPageUrl`, `nextPageUrl` and `previousPageUrl` name `list-info/{object}`, and each entry with `url` (`/services/data/v65.0/ui-api/list-info/{id}`; REF shows the key, its value is `assumed`) in place of `listUiUrl`.
- `GET list-info/{object}/{name}`, `__Recent` included: the info of `list-ui/{object}/{name}`; for `__Recent` the same body as `mru-list-info/{object}`. `__SearchResult` and unknown names: the one 404 (D100-06).
- `GET list-info/batch?ids=…` or `?names=…`, comma-separated: `{results: [{statusCode, result}]}` in request order (D99-33), read in one `s.within` as Plan 99's `records/batch`. All `assumed`: exactly one of `ids` and `names` (REF: "either … is required"), else 400; 1–20 entries (`MaxBatchLists`), else 400 before any read; an empty entry 400 for the whole request; a repeated entry answered each time it is named. Each entry answers alone: a malformed id 400; a name is `Object.ListViewName` (REF's form), split at its first dot, a name without one 404, `Account.__Recent` the info of `mru-list-info/Account`; a hidden object, an unknown, private or other tenant's view the one 404 (D100-03); a filter on a hidden field REST's 400 body. An entry's refusal is a checked answer before any record query, never a failed statement, so it can't abort the transaction; an internal error (500) fails the whole request, as in Plan 99's `records/batch`.
- Each view form takes no parameter: names are ignored (D100-48), a query that does not parse is refused (D100-46), as `mru-list-info`. Nothing is recorded (D100-10). `POST list-info/{object}`, `PATCH` and `DELETE list-info/{object}/{name}` and every other method answer 405 and write nothing (D100-48). ETag and 304 (D100-45).

- [ ] **Step 1: Failing tests:** `TestUIListInfoReads`: by id and by name the body equals `list-ui`'s `info`; `__Recent` equals `mru-list-info`; the summaries equal `list-ui/{object}`'s apart from `url` for `listUiUrl`, the page URLs naming `list-info/{object}` and `eTag` (`q`, `recentListsOnly`, paging; another user's private view absent, also with `recentListsOnly=true`); parameters ignored, an unparsed query 400; routing (malformed id 400, unknown object 404, `list-info` alone 404, `list-info/batch` without parameters 400); batch by ids and by names in order, a failing entry before a good one, neither or both of `ids`/`names` 400, 21 entries 400, an empty entry 400, a repeat, `Account.__Recent`, `Account.__SearchResult` and a name without a dot 404, a malformed id 400 for that entry alone. `TestUIListHiddenLooksMissing` (list-info): a hidden object and another user's private view, by id, by name and as each batch entry, byte for byte as unknown ones. `TestUIListInfoHiddenFilterAndSort` (list-info): a filter on a hidden field REST's 400 by id, by name and as a batch entry; a hidden column absent and the fallback sort, also in a batch entry (Security 2). `TestUIListUse` (nothing recorded). The write methods 405 with nothing written. `TestUIListTenantIsolation` (another tenant's view id by id and in a batch, its view name in a batch: as unknown). ETag and 304.
- [ ] **Step 2:** Run them. Expected: FAIL. **Step 3:** Implement on `uiListView`, `uiPrepareList`, `listviews.List`, `listviews.Recent` and `uiapi.ListSummaries`. **Step 4:** OpenAPI entries. Tests pass. The checks; review. Commit `platform: list info reads through the UI API`.

### Task 9: Related list info

**Files:**
- Create: `internal/uiapi/related.go`, `related_test.go`; `internal/platform/http_uiapi_related.go`, `http_uiapi_relatedinfo_test.go`
- Modify: `internal/platform/http_uiapi.go`, `api/candidate-openapi.yaml`, the plan-100 inventory and operations files

**Interfaces — Produces:** `type RelatedList struct{ ID, Label, Child, Field string; Columns []string; Sort []SortKey; FromLayout bool }`; `func FindRelated(parent string, dl layout.DescribeLayout, rels []metadata.ChildRelationship, id string, d Describer) (RelatedList, bool)` (the layout's list, else a visible child relationship whose child object passes `refuseRetrieve`, else false); `func RelatedQuery(rl RelatedList, parentID string, paths []Path, sort []SortKey, p Page, d Describer) *soql.Query` (`WHERE <field> = literal`, the sort, then `Id`, `LIMIT size+1 OFFSET offset`); `RelatedListInfo`, `RelatedListSummaries`; `func (s *Store) relatedListTx(ctx, p, d, parent, recordTypeID, id string) (uiapi.RelatedList, error)`.

- [ ] **Step 1: Failing tests.** Pure: `TestRelatedQueryTree` (bound with `soql.Bind` against a test catalog; the id a literal; a `sortBy` with one hidden or unknown name, also a hidden field behind a parent hop (`Account.Owner.Email`), is dropped whole and the layout sort used; five keys at most); `FindRelated` with a layout list, a non-layout relationship, a hidden child, a hidden reference field, a list whose columns are all hidden (absent, as `ForCaller` does); the info keys of REF. Database: `GET related-list-info/{parent}` lists the layout's lists for the caller; `/{parent}/{id}` with `fields`, `optionalFields`, `restrictColumnsToLayout=true`; `recordTypeId` unknown → 404, malformed → 400; `batch/{parent}/{a,b}` in order, 21 names → 400. `TestUIRelatedHiddenLooksMissing` (info). `TestUIListRefusedOptions` (`restrictColumnsToLayout=false`). ETag and 304.
- [ ] **Step 2:** Run them. Expected: FAIL. **Step 3:** Implement on `layout.Resolve`, `layout.ForCaller`, `Snapshot.ChildRelationships`, `recordTypeOf`. **Step 4:** OpenAPI entries. Tests pass. The checks; review. Commit `platform: related list info through the UI API`.

### Task 10: Related list records

**Files:**
- Create: `internal/platform/http_uiapi_relatedrecords_test.go`
- Modify: `internal/platform/http_uiapi_related.go`, `http_uiapi.go`, `api/candidate-openapi.yaml`, the plan-100 inventory and operations files, the record (above), the OpenSpec spec and `proposal.md`

Added 2026-12-28 (Decisions needed 5): `GET related-list-count/{parentRecordId}/{relatedListId}` and `related-list-count/batch/{parentRecordId}/{relatedListIds}` (REF v50.0). The keys `{count, eTag, hasMore, listReference}` and `maxCount`'s default 20 are REF's; the rest is `assumed`: `maxCount` 1–2000 (D100-47), else 400; the list's tree on this task's path with `LIMIT maxCount+1`, run as the caller, so sharing applies as on the records; `count` the rows found up to `maxCount`, `hasMore` when another row exists; `listReference` the related-list form of the records (`RelatedRef`). The batch has up to `MaxBatchLists` ids, in request order, each entry alone; a hidden or unknown parent fails the whole request with the one 404 (D100-36). Nothing is recorded. Record: D100 rows for both forms, D100-47 (`maxCount`), G100-05 removed. The brief does not name it: the pull request text asks for the maintainer's agreement.

- [ ] **Step 1: Failing tests** (one tenant): `GET` and `POST related-list-records/{parent}/Contacts`: the layout's columns plus `fields`, bare names accepted; the layout sort, `sortBy`; paging with `pageSize=2` and through the inner function with a smaller `Paging`; `includeColumnLabels` (POST) adds `columnLabels`; a child relationship not on the layout (v62.0). Batch `GET` and `POST`: entries in order, one failing entry alone, 21 ids → 400, the row and field totals → 400 before any query. The full key set of the related-list collection. `TestUIRelatedSharing`: a Contact sharing hides is absent, the same ids as the app's SOQL query. `TestUIRelatedHiddenLooksMissing` (records, also per batch entry). `TestUIListRefusedOptions` (`where`). `TestUIListUse` (nothing recorded). `TestUIListTenantIsolation` (parent of another tenant). `TestUIListEngineErrorsMapped` (related). `related-list-count`: `count` and `hasMore` with `maxCount=2` on three Contacts, the full key set with `listReference`, a Contact sharing hides not counted, `maxCount` 0, 2001 and `abc` → 400, batch in order with one failing entry alone, 21 ids → 400; a hidden parent, a hidden child object and an unknown list as the one 404 (`TestUIRelatedHiddenLooksMissing`), `TestUIListTenantIsolation` and `TestUIListEngineErrorsMapped` (counts), `TestUIListUse` (nothing recorded), `POST` → 405. ETag and 304.
- [ ] **Step 2:** Run them. Expected: FAIL. **Step 3:** Implement: one `s.within`; `refuseRetrieve` on the parent and the child object, a parent read (`uiReadObject`, `Id` only, `forView` false; hidden → `uiapi.NotFound()`); `relatedListTx`; `uiapi.Qualify`, `CheckPaths`, `RelatedQuery`, `s.recordTx(p).QueryAST`, `NewRecordShape`, `RelatedCollection`. **Step 4:** OpenAPI entries. Tests pass. The checks; review. Commit `platform: related list records through the UI API`.

### Task 11: Lookups

**Files:**
- Create: `internal/uiapi/lookup.go`, `lookup_test.go`; `internal/platform/http_uiapi_lookups.go`, `http_uiapi_lookups_test.go`
- Modify: `internal/platform/http_uiapi.go`, `api/candidate-openapi.yaml`, the plan-100 inventory and operations files

**Interfaces — Produces:** `type LookupRequest struct{ Type, Q string; Targets []string; Page Page }`; `func ParseLookup(r *http.Request, pg Paging) (LookupRequest, error)` (`sourceRecord` an object whose `fields` object holds the key `Id`, `null` or a well-formed id, never looked up; `orderBy` non-empty refused; q lengths; unknown members refused); `func LookupTargets(src records.Object, field string, d Describer) (metadata.Field, []string, bool)` (the visible reference field and the real objects of its `ReferenceTo` that `d` describes, also for a name-traversable field such as `Task.WhoId`; never `metadata.NameObject`; `lookupResults` is keyed by these names; the platform drops a target `refuseRetrieve` refuses); `func TypeAheadQuery(target records.Object, q string, p Page) *soql.Query` (`LIKE` literal, `%` and `_` escaped); `func SearchTerms(q string) (search.Terms, error)` (`search.EscapeTerms`, then `*` appended to the last term); `func Lookup(results map[string]map[string]any, field string, targets []records.Object) map[string]any`.

- [ ] **Step 1: Failing tests.** Pure: `TestLookupQueryTree` (`q` with `%`, `_`, `'`, `\` appears only as the escaped literal); `ParseLookup` cases (`sourceRecord` without `fields.Id` → 400, a malformed `Id` → 400); `SearchTerms` (`Ac` → a prefix term; `*`, `?`, `AND` in `q` stay literal); `LookupTargets` for `Contact.AccountId`, `Task.WhoId` (targets `Contact` and `Lead`, not `Name`), a hidden target dropped. Database (one tenant): `Recent` after three record reads gives them newest first; `TypeAhead` `Acm` finds `Acme` and `Acme 2`, paging with `pageSize=1`; `Search` finds by a name word and `q=Ac` finds `Acme` (implied wildcard); `Recent` with `q` ignores it; `Search` on `OwnerId` (User, not indexed) uses the name-prefix query; `targetApiName`. `TestUILookupSharing`: an Account made recent, then hidden by sharing, never appears in any type; a target whose name field is hidden answers an empty collection; a `sourceRecord` `Id` of a hidden record and of another tenant's answer byte for byte as `null` does. `TestUILookupHiddenLooksMissing`. `TestUIListTenantIsolation` (lookups). `TestUIListUse` (nothing recorded). `TestUIListEngineErrorsMapped` (lookups: a failing tree through `search.Execute` answers the fixed body). `GET` → 405.
- [ ] **Step 2:** Run them. Expected: FAIL. **Step 3:** Implement in one `s.within`, after `refuseRetrieve` on each target: `Recent` on `recentviews.IDs` and an `Id IN` tree, ordered by recency after security; `TypeAhead` on `TypeAheadQuery`; `Search` on `search.Execute` with `SearchTerms` and `ObjectSearch{Query: tree}`, `page×pageSize+1` rows and the earlier pages dropped (it has no offset), its errors mapped to the fixed body. **Step 4:** OpenAPI entry. Tests pass. The checks; review. Commit `platform: lookup suggestions through the UI API`.

### Task 12: Traffic validation

**Files:**
- Create: `compat/clients/node/src/candidate-ui-api-lists-http.ts` and its test
- Modify: `candidate-oauth-later-flows.ts`, `candidate-acceptance-oauth-steps.ts` (one step `ui-api/lists-traffic`), `test/candidate-acceptance-contract.test.ts` (the step name after `ui-api/traffic`, `:426`), the plan-100 operations file

- [ ] **Step 1:** Each served operation has a traffic case that validates a real answer against its schema, as Plan 99's do; 304 and the error answers are declared; an `unseen` check covers `uiApiListOperations`. A failure note holds the check, never a name or id.
- [ ] **Step 2:** `npm run typecheck`, `npm run format:check`, `node --import tsx --test test/candidate-openapi*.test.ts` and the new test. Commit `compat: UI API list traffic checks`.

### Task 13: Client coverage

**Files:**
- Create: `compat/clients/node/src/candidate-ui-api-list-steps.ts`, `test/candidate-ui-api-list-steps.test.ts`
- Modify: `candidate-oauth-later-flows.ts`, `candidate-acceptance-oauth-steps.ts`, `test/candidate-acceptance-contract.test.ts` (the step `ui-api/lists` beside `ui-api/write`, `:425`; `src/candidate-acceptance-contract.ts` names no UI API step and stays unchanged)

- [ ] **Step 1:** Steps with an unmodified JSforce connection (`conn.request`), names unique to the run: `ui-api/lists` (an Account and two Contacts created; `list-records/Account/__Recent` after a record read; `list-ui/Account`; `related-list-info/Account`; `related-list-records/{account}/Contacts` with `pageSize=1` and its next page; `lookups/Contact/AccountId` `TypeAhead` finds the account). Each step checks only what REF shows. Cleanup deletes what a failed step left.
- [ ] **Step 2:** `npm run typecheck`, `npm run format:check`, the new test with the contract test. Commit `compat: UI API list journey with JSforce`.

### Task 14: Documentation and final review

**Files:**
- `docs/compat/plan-100-ui-api-lists.md` (final decisions, changes while building, the test list), `docs/compat/plan-99-ui-api-records.md` (G99-07: where Plan 100 left it), `docs/compatibility.md`, `docs/compat/README.md`, `docs/packages.md`, `docs/paths/README.md`, `openspec/changes/plan-100-ui-api-lists/tasks.md`, `CHANGELOG.md`

- [ ] **Step 1:** Update the docs.
- [ ] **Step 2:** Whole-branch review by area (`internal/uiapi`; platform lists, related lists and lookups with `listviews`/`recentviews`; clients and docs), each reviewer with "Security analysis and Review Focus". Fix what must be fixed.
- [ ] **Step 3:** All checks, then `npm --prefix compat/clients/node run check`. Commit `docs(plan-100): record and compatibility pages`. The pull request says `Closes #196`; Actions runs the acceptance.

## Decisions needed

Decided 2026-12-28: 1 is built by Task 8a (reads only) and 5 by Task 10 (named for the maintainer in the pull request); 2–4 are follow-ups and 6–7 gaps, as recommended. Each that is not built stays a gap (404 or 400).

1. **`list-info` reads** (`GET list-info/{id}`, `/{object}/{name}`, `/{object}`, `/batch`; v42.0–v61.0). REF names them as the replacement of the deprecated `list-ui` and `mru-list-info`, and Task 5 builds their body anyway. *Recommendation:* add one task after Task 8 (routing, OpenAPI, tests; no new access path). The `list-info` writes need list view writes through the UI API: leave them out.
2. **Child relationships on records** (G99-07: `childRelationships` on record reads and `records/{id}/child-relationships/{name}`). They nest a paged list in every Record and need their own limits. *Recommendation:* a follow-up item on Task 10's query; until then they keep answering 400 and 404.
3. **`where` on list and related-list records** (GraphQL filter syntax). Plan 101's filter input could be reused, but `graphql_query.go` is at 487 lines and the filter code lives in `platform`. *Recommendation:* a follow-up that moves the filter translation into its own package first; 400 here.
4. **`searchTerm` on list records.** `search.Execute` could take the list view tree as its object query. *Recommendation:* a follow-up; 400 here.
5. **`related-list-count`** (v50.0). Small (one tree per list on Task 10's path, `LIMIT maxCount+1`) but not in the brief. *Recommendation:* add it to Task 10 if the maintainer agrees; else a gap.
6. **Favorites and actions** ("unless small"). Favorites need a table (a migration with row-level security, a tenant-isolation and an upgrade test); `actions/*` would answer empty lists, since SalesCompel stores no quick actions, which a client takes for "none". Neither is small. *Recommendation:* gaps, 404.
7. **List and related-list preferences** (`list-preferences`, `related-list-preferences`, `PATCH related-list-info`): they need storage per user. *Recommendation:* gaps, 404.
