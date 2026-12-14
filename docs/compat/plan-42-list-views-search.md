# Plan 42 — List views and search: observations and decisions

Status: implementation record, 2026-12-03; Tasks 2–10 implemented on the
Plan 42 branch, with Task 11 documenting the result. Full candidate acceptance
and Playwright verification remain CI-only and pending. This record does not
claim Salesforce parity certification or a completed CI run.

Design: [approved Plan 42 spec](../superpowers/specs/2026-12-03-plan-42-list-views-search-design.md).
Plan: [implementation plan](../superpowers/plans/2026-12-03-plan-42-list-views-search.md).
Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md).

## Reference review (2026-12-03)

The controller supplied public API captures from an authorized Base Edition
trial, REST API v65.0, using an admin and a restricted Standard User. Probes
used unmodified Salesforce CLI REST/search commands. The exact CLI version
and admin profile name were not recorded. No live requests or web browsing
were performed for this documentation task. Raw captures and the F1–F21
controller findings remain private in the task workspace. Published examples
replace every record, list-view, user and org identifier with a placeholder.
The captures report fixture deletion and restoration of Contact.Title FLS.

- `observed`: established by the supplied public API captures; ordering and
  field-type conclusions use the later “after indexing” probes, not the
  earlier empty results.
- `documented`: a supplied documentation-backed ruling; no source was
  fetched independently in this task.
- `assumed`: candidate policy, an extrapolation, or an unverified detail.

Evidence status applies to the reference fact in each row. Candidate choices
are explicitly identified, even when a row contains an observed fact.

## Decisions

The controller's 2026-12-03 rulings override the approved spec and plan
where they differ. The following table carries every F1–F21 ruling;
explicit overrides must be consumed by later tasks instead of the older text.

| Finding | Binding candidate decision and override | Status |
| --- | --- | --- |
| F1 | Braces only. Quoted `FIND 'terms'` is `MALFORMED_SEARCH`; overrides the spec/plan instruction to accept both forms. | observed |
| F2 | HTTP 400 `INVALID_SEARCH`, message `search term must be longer than one character`, without a suffix or term. Deliberately diverges from Salesforce's echoed/empty suffix under the no-echo rule. | observed |
| F3 | HTTP 400 `MALFORMED_SEARCH` with a fixed message, no excerpt or term. Reserved characters require escaping except in their syntactic role; see D42-02. The fixed wording is candidate policy. | observed |
| F4 | Preserve `INVALID_TYPE` / `INVALID_FIELD`, including unreadable RETURNING fields; reuse Plan 29's safe messages, not Salesforce's query excerpts. | observed |
| F5 | No RETURNING: rank across objects. With RETURNING: groups in RETURNING order, rank or explicit ORDER BY inside each group. Overrides the spec's unconditional cross-object rank response. | observed |
| F6 | Accept and ignore `WITH SNIPPET` / `WITH HIGHLIGHT`; overrides their unsupported-clause classification in spec/plan. Other unsupported clauses return `MALFORMED_SEARCH` naming the clause. Salesforce accepts toLabel and uses MALFORMED_QUERY for UPDATE TRACKING; these remain intentional divergences. | observed |
| F7 | Search Name, string, textarea, email, phone and url; exclude picklist. Overrides the spec/plan's picklist indexing. | observed |
| F8 | Index full phone digits, each original digit group and every trailing-group concatenation. Overrides/extends full-digits-only indexing in spec/plan. | observed |
| F9 | Index full email, local part, domain and parts split at `@` and `.`. Extends the spec/plan's whole-and-split tokenization with explicit local/domain tokens. | observed |
| F10 | Keep implicit AND, phrases, AND/OR/AND NOT, parentheses and suffix `*`, with no stemming. A leading-wildcard term yields HTTP 200 with no matches, not INVALID_SEARCH; this settles the plan's term validation. | observed |
| F11 | Keep no accent folding (gap). Reject a single-character wildcard with `MALFORMED_SEARCH`, `single-character wildcards are not supported`; Salesforce supports it. | observed |
| F12 | Do not index parent lookup names on the child; observed Salesforce behavior remains a gap. | observed |
| F13 | Unreadable fields never contribute matches or rank; explicit projection of such fields fails INVALID_FIELD. Retains the strict spec policy. | observed |
| F14 | Search only catalog Searchable objects; ListView and PermissionSetLicense matches observed in Salesforce are outside scope. | observed |
| F15 | GET parameterizedSearch accepts raw q and escapes reserved characters automatically; Id is always first among returned fields. Overrides the spec's statement that the header uses the SOSL path directly: header input uses parameterizedSearch. | observed |
| F16 | Built-in names are All/My/RecentlyViewed plus PluralApi (plural label with spaces removed), labels include the plural. Include sobjectType in the list envelope. Other Salesforce defaults are not seeded. This fixes the spec's abbreviated Recently Viewed label and incomplete list envelope. | observed |
| F17 | Use the observed describe shape, hidden system columns and Id tiebreak. ASC uses NULLS FIRST, overriding spec/plan NULLS LAST. Mine query uses `WHERE OwnerId = '<UserId>'`, Recent uses `Id IN (…)` rather than unsupported USING SCOPE; intentional divergence. | observed |
| F18 | limit=0 returns no rows; limit above 2,000 clamps to 2,000. Offset errors and UTC Java-style datetime strings follow D42-05. This replaces any planned rejection of limit=0 or limit=2001; clamping itself is candidate policy, not proven by a small trial fixture. | observed |
| F19 | Recently used list views resource exists in Salesforce; leave it a gap. It is different from recently viewed records. | observed |
| F20 | /recent covers Searchable objects only; only FOR VIEW records views. Salesforce includes User and records created without FOR VIEW; both divergences are gaps. | observed |
| F21 | Accept FOR VIEW on any otherwise-valid top-level query, including aggregates, child subqueries and parent fields. Overrides spec/Task 7's single-object/no-aggregate restriction and its planned MALFORMED_QUERY tests. Record only top-level records, none for COUNT(); LastViewedDate remains a gap. | observed |

### D42-01 SOSL response.

| Case | Shape / ordering | Status | Evidence / candidate choice |
| --- | --- | --- | --- |
| Envelope | `{"searchRecords":[{"attributes":{"type":"Account","url":"/services/data/v65.0/sobjects/Account/<AccountId>"},"Name":"Zephyrine Probe Co"}]}` | observed | F5; FIND with RETURNING Account(Name) does not implicitly add Id. |
| Without RETURNING | Each record has only attributes and Id; flat array, cross-object relevance order (Contact before Account in capture). | observed | F5; object scope differs per F14. |
| With RETURNING | Flat array grouped in RETURNING object order (Account then Contact in capture). Rank within each object unless its ORDER BY is supplied. | observed | F5; rank-within-group is the controller's candidate ruling. |
| Candidate relevance | Best readable-field ts_rank_cd plus Name boost, then LastModifiedDate DESC only if that field exists in the object's catalog, then Id ASC. No object has LastModifiedDate today. | assumed | SalesCompel's own order, not Salesforce parity; Plan 30 adds audit fields (G42-43). Explicit ORDER BY skips ranking (G42-45). |
| Defaults | Overall 2,000; per object 200. Limits and offset apply after permissions, never consume slots for hidden rows. | assumed | Approved design defaults, not established by the small fixture. |

Redacted capture excerpt (HTTP 200, no RETURNING):

```json
{"searchRecords":[{"attributes":{"type":"Contact","url":"/services/data/v65.0/sobjects/Contact/<ContactId>"},"Id":"<ContactId>"},{"attributes":{"type":"Account","url":"/services/data/v65.0/sobjects/Account/<AccountId>"},"Id":"<AccountId>"}]}
```

### D42-02 SOSL errors.

REST errors use an array of `{message, errorCode}` entries. Reference messages
below quote capture suffixes where noted; candidate messages never echo terms,
query excerpts or filter values.

| Input / case | HTTP | Code | Observed message / result | Candidate message / rule | Status |
| --- | --- | --- | --- | --- | --- |
| `FIND 'Zephyrine'` or missing closing brace | 400 | MALFORMED_SEARCH | Excerpt/caret then `No search term found. The search term must be enclosed in braces.` | Fixed `Malformed search` (assumed wording); braces only. | observed |
| `FIND {Z}` | 400 | INVALID_SEARCH | `search term must be longer than one character: Z` | `search term must be longer than one character` | observed |
| `FIND {Z*}` | 400 | INVALID_SEARCH | `search term must be longer than one character: Z*` | Same no-echo short-term message. | observed |
| parameterizedSearch q=Z or *** | 400 | INVALID_SEARCH | `search term must be longer than one character: ` | Same no-echo short-term message, no colon. | observed |
| Unknown RETURNING object | 400 | INVALID_TYPE | `sObject type 'nope__c' is not supported.` followed by custom-object guidance. | Plan 29: `Unsupported object`. | observed |
| Unknown RETURNING field | 400 | INVALID_FIELD | Excerpt/caret then `No such column 'Nope' on entity 'Account'.` followed by custom-field guidance. | Plan 29: `Field is unavailable`. | observed |
| Unreadable Contact.Title projected | 400 | INVALID_FIELD | Excerpt/caret then `No such column 'Title' on entity 'Contact'.` and guidance. | Plan 29: `Field is unavailable`. | observed |
| `WITH SNIPPET` | 200 | — | Normal searchRecords, no extra output observed. | Accept and ignore; same for WITH HIGHLIGHT. | observed |
| `USING ListView = AllAccounts` | 400 | MALFORMED_SEARCH | Excerpt/caret then `Malformed search token: '='` | `Unsupported search clause: USING ListView` (assumed safe template). | observed |
| `UPDATE TRACKING` on Account | 400 | MALFORMED_QUERY | `Only KnowledgeArticle and KnowledgeArticleVersion support UPDATE TRACKING.` | 400 MALFORMED_SEARCH, `Unsupported search clause: UPDATE TRACKING`; divergence F6. | observed |
| Unescaped hyphen, apostrophe, ampersand | 400 | MALFORMED_SEARCH | Query excerpt/caret, then mismatched-character message. | Fixed `Malformed search`; no excerpt. | observed |
| Single-character wildcard | 200 reference; 400 candidate | MALFORMED_SEARCH (candidate) | `Zeph?rine` matched. | `single-character wildcards are not supported`; gap G42-21. | observed |

The rejected clauses in G42-01–13 and other unsupported syntax (G42-17) use HTTP 400
`MALFORMED_SEARCH`, `Unsupported search clause: <clause>`; only the static
recognized clause name is inserted. These fixed templates are `assumed`
candidate wording where the controller did not supply literal wording.

Inside braces, reserved characters are `? & | ! { } [ ] ( ) ^ ~ * : \ " ' + -`.
They must be backslash-escaped when literal, except suffix `*`, phrase quotes
and grouping parentheses in their syntactic roles. An unescaped `?` wildcard
uses the special refusal above. `FIND {zephyrine\-probe}` succeeds; the
unescaped hyphen fails. parameterizedSearch escapes raw input itself (F15).

### D42-03 Searchable field types.

| Type / behavior | Reference finding | Candidate contract | Status |
| --- | --- | --- | --- |
| Name | Quillfeather matches Contact Name. | Index Contact Name whole and by readable FirstName/LastName parts, name class. | observed |
| string | Buyer matches Contact.Title for admin. | Searchable. | observed |
| textarea | quarterly matches Account.Description. | Searchable; long/rich text excluded by design, unprobed. | observed |
| email | Full address, zeph.probe and example.com match. | Full address + local part + domain + parts split at @ and dot; email class. | observed |
| phone | 0199, 5550199 and 4155550199 match `(415) 555-0199`. | Full digits + each group + trailing concatenations: 415, 555, 0199, 5550199, 4155550199; phone class. | observed |
| url | Escaped zephyrine\-probe matches Website. | Searchable. | observed |
| picklist | Energy did not match Industry after indexing. | Not indexed. | observed |
| Hidden FLS | Hidden Title: Buyer does not match for restricted user, does for admin. | Exclude unreadable rows before matching/ranking. | observed |
| Scope | IN NAME/EMAIL/PHONE FIELDS restricts matches; IN ALL FIELDS default. | Filter field classes accordingly. | observed |
| Terms | Implicit AND, ordered adjacent phrases, AND NOT, OR, grouping, trailing prefix wildcard work; turbines does not stem to turbine. | Same; leading wildcard returns 200 empty. | observed |
| Accent / ? | Accent folding and single-character wildcard work in Salesforce. | Neither supported; G42-20/21. | observed |
| Lookup names | Contact matches its parent Account's name. | Not indexed on child; G42-22. | observed |
| Other types | Number/date, formulas, encrypted and stored-not-enforced definitions. | Not indexed; unprobed exclusions are candidate choices. | assumed |

### D42-04 parameterizedSearch.

| Case | Parameters / response | Status | Evidence / candidate choice |
| --- | --- | --- | --- |
| GET | `q`, `in`, repeated `sobject`, `<sobject>.fields`, `<sobject>.limit`, `overallLimit`, `defaultLimit` accepted. | observed | F15; in=NAME captured. EMAIL/PHONE/ALL map to the same field scopes by design (assumed). |
| Fields | Id always precedes requested fields, even Contact.fields=Name,Email. | observed | Explicit SOSL projection differs: it need not include Id. |
| Envelope | Same searchRecords envelope; without fields, attributes + Id. | observed | Capture below; Contact precedes Account despite Account being the first sobject parameter. Candidate keeps cross-object rank order. |
| Raw q | O'Brien, a&b, {acme}, unmatched quote and x:y&#124;z! accepted; formatted phone and hyphenated Website matched. | observed | Automatically escape raw q; header passes raw text here rather than constructing SOSL. |
| POST | Not implemented; candidate returns HTTP 405 `METHOD_NOT_ALLOWED`. | assumed | Approved GET-only scope, G42-18; Task 5 locks the candidate refusal with a REST test. |

Redacted projection excerpt from repeated-sobject capture (HTTP 200):

```json
{"searchRecords":[{"attributes":{"type":"Contact","url":"/services/data/v65.0/sobjects/Contact/<ContactId>"},"Id":"<ContactId>","Name":"Zephyrine Quillfeather","Email":"zeph.probe@example.com"},{"attributes":{"type":"Account","url":"/services/data/v65.0/sobjects/Account/<AccountId>"},"Id":"<AccountId>","Name":"Zephyrine Probe Co"}]}
```

### D42-05 List-view resources.

| Resource / case | Reference shape or value | Candidate contract / limit | Status |
| --- | --- | --- | --- |
| GET sobjects/{o}/listviews | `{done,listviews:[{describeUrl,developerName,id,label,resultsUrl,soqlCompatible,url}],nextRecordsUrl:null,size,sobjectType}` | Include sobjectType; URLs use the resource's object and view ID. | observed |
| GET listviews/{id} | Same entry as list collection. | No collection envelope. | observed |
| Collection IDs | 18-character id. | Stored deterministic 00B-prefixed 18-character IDs. | observed |
| Describe/results IDs | 15-character id in captured bodies. | Serve short IDs in these two bodies; accept shared 15/18-character input forms. | observed |
| GET …/describe | `{columns,id,orderBy,query,relatedEntityId:null,scope,scopeEntityId:null,sobjectType,whereCondition}` | Shapes below; compile query through Plan 29. | observed |
| Column | `{ascendingLabel,descendingLabel,fieldNameOrPath,hidden,label,searchable,selectListItem,sortDirection,sortIndex,sortable,type}` | Name example below; unsorted columns have null sortDirection/sortIndex. | observed |
| Hidden columns | Ends with hidden Id, CreatedDate, LastModifiedDate, SystemModstamp; relationship columns can also appear. | Include system columns subject to FLS; exact business columns come from candidate layout. | observed |
| Sort | ascending, nullsPosition first; Id ascending tiebreak. | ASC NULLS FIRST, replacing planned NULLS LAST; preserve explicit SOSL null ordering separately. | observed |
| scope | everything, mine, mru. | Mine uses `WHERE OwnerId = '<UserId>'`; Recent uses `Id IN (…)` in query; no USING SCOPE. MRU describe uses the captured Name ASC ordering independent of saved sort. Results are newest first per approved design; candidate soql also returns security-filtered `recentIds` newest first and the web must reorder query rows by that array. | observed |
| whereCondition | Empty: `{"conditions":[],"conjunction":"and"}`; one: `{"field":"CreatedDate","operator":"equals","values":["THIS_WEEK"]}`. | Multiple filters: conditions array with conjunction and (assumed extrapolation). | observed |
| GET …/results | `{columns,developerName,done,id,label,records:[{columns:[{fieldNameOrPath,value}]}],size}` | No sObject record envelope; size is returned record count. | observed |
| Datetime value | `Thu Dec 03 08:00:16 GMT 2026` | English Java-style UTC/GMT string, not ISO. | observed |
| Default results limit | Not measured independently. | 25, maximum 2,000; default offset 0. | assumed |
| limit=2001 / limit=0 | Both accepted HTTP 200. | Clamp >2,000 to 2,000; zero returns no rows. Large-fixture clamp unverified. | observed |
| offset=2001 | 400 NUMBER_OUTSIDE_VALID_RANGE, `Maximum SOQL offset allowed for apiName Account is 2000` | Same template with validated object API name. | observed |
| offset=-1 | 400 NUMBER_OUTSIDE_VALID_RANGE, `SOQL offset must be a non-negative value` | Same message. | observed |
| GET listviews/recent | Exists, returns recently used list views. | Not implemented; G42-24. | observed |

Redacted collection entry, HTTP 200 (also the individual resource body):

```json
{"describeUrl":"/services/data/v65.0/sobjects/Account/listviews/<ListViewId>/describe","developerName":"MyAccounts","id":"<ListViewId>","label":"My Accounts","resultsUrl":"/services/data/v65.0/sobjects/Account/listviews/<ListViewId>/results","soqlCompatible":true,"url":"/services/data/v65.0/sobjects/Account/listviews/<ListViewId>"}
```

Observed Name column (including the counterintuitive label direction):

```json
{"ascendingLabel":"Z-A","descendingLabel":"A-Z","fieldNameOrPath":"Name","hidden":false,"label":"Account Name","searchable":true,"selectListItem":"Name","sortDirection":"ascending","sortIndex":0,"sortable":true,"type":"string"}
```

| Object | Seeded developer names | Seeded labels | Status |
| --- | --- | --- | --- |
| Account | AllAccounts; MyAccounts; RecentlyViewedAccounts | All Accounts; My Accounts; Recently Viewed Accounts | observed |
| Contact | AllContacts; MyContacts; RecentlyViewedContacts | All Contacts; My Contacts; Recently Viewed Contacts | observed |
| Opportunity | AllOpportunities; MyOpportunities; RecentlyViewedOpportunities | All Opportunities; My Opportunities; Recently Viewed Opportunities | observed |
| Other Searchable objects | `All<PluralApi>`; `My<PluralApi>`; `RecentlyViewed<PluralApi>` | All {plural}; My {plural}; Recently Viewed {plural} | assumed |

PluralApi is the plural label with spaces removed. My exists only where
OwnerId exists. Other observed defaults are not seeded: NewThisWeek / New
This Week (all three), BirthdaysThisMonth / Birthdays This Month (Contact),
ClosingThisMonth / Closing This Month, ClosingNextMonth / Closing Next Month,
Won / Won and Default_Opportunity_Pipeline / Opportunity Pipeline
(Opportunity). These remain G42-23.

### D42-06 Recent.

| Case | Reference finding / shape | Candidate contract | Status |
| --- | --- | --- | --- |
| GET /recent?limit=n | JSON array, newest first, each `{attributes,Id,Name}`; User also appears. | Searchable objects only; recheck current object/FLS/sharing through Plan 29. | observed |
| Recording | Own newly created records appear without FOR VIEW. | Only FOR VIEW writes recent state, not create; G42-25. | observed |
| Filtered FOR VIEW | HTTP 200. | Accept on otherwise-valid top-level query. | observed |
| Child subquery / parent field | Both return HTTP 200 with FOR VIEW. | Accept; record only root records, not related projections/child rows. | observed |
| SELECT COUNT() FROM Contact FOR VIEW | 200, `{"totalSize":1,"done":true,"records":[]}` in capture. | Accept, record no views. No extra FOR VIEW MALFORMED_QUERY restriction. | observed |
| Other aggregate / grouped top-level query | Not separately probed. | Any otherwise-valid top-level query is accepted; only actual top-level record identities are recorded. | assumed |
| LastViewedDate | Set after FOR VIEW in trial. | Not served, nor RecentlyViewed object; G42-26/27. | observed |
| Storage / limits | Not measured in reference. | Upsert per tenant/user/record; 200 per user per object, prune oldest. /recent defaults 200. | assumed |

Redacted /recent excerpt (HTTP 200):

```json
[{"attributes":{"type":"Contact","url":"/services/data/v65.0/sobjects/Contact/<ContactId>"},"Id":"<ContactId>","Name":"Zephyrine Quillfeather"},{"attributes":{"type":"Account","url":"/services/data/v65.0/sobjects/Account/<AccountId>"},"Id":"<AccountId>","Name":"Zephyrine Probe Co"}]
```

### D42-07 Changelog.

| Review window / area | Finding and impact | Status | Source / limit |
| --- | --- | --- | --- |
| Since 2026-12-02 through 2026-12-03: search, list views, recent items | Pending maintainer review; no conclusion about changes or absence of changes. | assumed | No web access permitted for this task. G42-39, analogous to Plan 38 G38-04; review [release changes][changes] and [API changes][api-changes]. |

## Implemented behavior (2026-12-03)

The D42-01–07 tables retain Task 1's `observed`, `documented` and `assumed`
statuses. Implementation and local tests do not upgrade reference evidence.
The following describes candidate behavior built in Tasks 2–10, not new
Salesforce observations.

| Area | Implemented candidate behavior | Contract / evidence status |
| --- | --- | --- |
| Object scope | Describe exposes `searchable`. Account, Contact, Opportunity and custom objects are searchable and receive built-in views. Setup/sharing objects and OpportunityStage, OpportunityHistory and OpportunityContactRole are excluded. Plan 39 adds Product2 and Pricebook2 ([D39-12](plan-39-products-price-books.md#search-and-list-views)). | D42-03/06 observed reference scope; catalog policy assumed, G42-29. |
| Index | `sc_search.field_terms` stores a `simple` tsvector per tenant/record/field, field class and object ID, keyed by tenant/record/field with a GIN terms index and forced tenant RLS. Name/string/textarea/email/phone/url follow F7–F9; picklists are excluded. | D42-03 observed field findings; storage assumed candidate design. |
| Maintenance | Generic create/update synchronizes in the record transaction, including Composite and Collections. Delete collects master-detail descendants and removes index rows in that transaction. Searchable field addition indexes existing values; field deletion removes terms. FLS changes need no reindex. | Assumed candidate design; Plan 30 must retain these hooks for lifecycle changes. |
| Startup | `BackfillSearch` completes missing tenant backfills before serving requests; completion is stored in `sc_search.backfill`. App-only, unprovisioned tenants stay unmarked. Migration 0013 grants the records role only `SELECT(id)` on `public.tenants` for enumeration; catalog/record/index reads stay in tenant transactions under forced RLS. Production statistics rely on autovacuum/autoanalyze; the records role cannot ANALYZE. | Assumed operational policy, G42-48/49. Migration numbers are finalized at merge under CONTRIBUTING.md. |
| Search API | GET `search` implements the SOSL subset; GET `parameterizedSearch` escapes raw input. Readable fields alone contribute matches/rank; records load through Plan 29 sharing/FLS before limits and offsets count. Explicit unreadable objects/fields fail safely. | D42-01–04 retain their individual Task 1 statuses; no-echo wording remains candidate policy. |
| Terms and order | Case-insensitive words, adjacent phrases, AND/OR/AND NOT, grouping and suffix prefixes; AND must match within one field. Without explicit ORDER BY, use the best readable-field rank plus Name boost, conditional LastModifiedDate DESC, then Id ASC. With ORDER BY, match membership only and let SOQL apply the requested order. | Term syntax observed in D42-03; ranking and per-field AND are assumed candidate choices, G42-43–45. |
| Saved view storage | `sc_ui.list_views` uses tenant RLS, deterministic 00B built-in IDs, unique developer names per object, owner, Private/Everyone visibility, scope, typed filter JSON, columns, one sort and audit data. Up to 10 ANDed filters and 15 columns; compile through Plan 29. | D42-05 observed wire shapes; storage/limits assumed, G42-31–33. |
| View permissions | Private views belong to their owner; Everyone views and built-ins are visible to object readers. Manage Public List Views governs public changes and built-in customization; built-ins cannot be renamed/deleted. Unreadable filter fields fail INVALID_FIELD; unreadable columns are omitted. | Assumed candidate security policy; D42-05 observed shapes do not establish write parity. |
| View APIs | Salesforce-shaped collection/individual/describe/results reads; candidate POST/PATCH/DELETE definitions, GET `candidate/sobjects/{o}/listviews[/{id}]`, and GET `candidate/sobjects/{o}/listviews/{id}/soql`. Definition GET refuses unreadable filter fields, omits unreadable columns and other users' owner IDs; PATCH preserves hidden stored columns. Deleting a custom field strips it from every view's columns/filters/sort in the same transaction. | D42-05 observed read shapes; candidate definition/FLS and deletion policies assumed, G42-46/47. |
| Recent storage and reads | `sc_ui.recent_views` has tenant RLS and tenant/user/record primary key, object ID and viewed_at. FOR VIEW records root record identities only, prunes to 200 per user/object and records none for COUNT(). GET /recent defaults to 200, rechecks sharing/FLS and returns newest first. Create does not record views. | D42-06 keeps observed FOR VIEW/response findings and assumed retention/aggregate details; G42-25–28. |
| Recently Viewed view | Describe reports Name ascending per D42-05, independent of saved sort. Results are newest first; candidate soql returns security-filtered `recentIds` newest first, which the web uses to reorder query rows after collecting pages. | Observed describe ordering; candidate recency/query behavior assumed, G42-38. |
| Web | Saved-view picker/editor and columns, filters, visibility and sort; record pages issue FOR VIEW. Global search uses parameterizedSearch, per-object results and load more, recent items for empty input, keyboard/IME handling and live announcements, with en/de/es/fr/pt_BR strings. | Candidate implementation; D42-04 observed raw-input contract and D42-06 observed recent shape. Browser acceptance remains pending CI. |

Ranking is **SalesCompel's own order, not Salesforce parity**. No hidden field
contributes a match or boost; sharing removes hidden records before visible
limits are counted. Multi-term AND operates within a field's tsvector rather
than combining terms from different fields of a record (G42-44).

Task 10 local performance evidence: p95 at 50,000 indexed records, all
matching, LIMIT 25 per object across Account/Contact/Opportunity (75 results),
20 searches per path: **257 ms unordered, 209 ms ordered**. Both were below
the unchanged 300 ms threshold. These are local measurements, not CI results.
The final dedicated non-race rerun measured 255/213 ms. Fixture setup explicitly
ANALYZEs as the test operator before timing; runtime still relies on
autovacuum/autoanalyze. The performance tests are opt-in (`TIMING_TESTS=1`)
and are not part of CI: GitHub Actions runners vary in size, so a time limit
there is noise, not evidence (maintainer, 2026-12-07). Performance is measured
by hand on a dedicated machine.

## Gaps

Owner plan means follow-up responsibility, not an expansion of that plan's
current approved scope. Unsupported clauses each have their own gap. Snippet
and highlight syntax are accepted; their unimplemented enrichment is separate.

| ID | Gap / candidate limit | Status | Owner plan / follow-up |
| --- | --- | --- | --- |
| G42-01 | WITH DIVISION rejected | assumed | Plan 42 follow-up: search scope extensions. |
| G42-02 | WITH DATA CATEGORY rejected | assumed | Plan 42 follow-up. |
| G42-03 | WITH NETWORK rejected | assumed | Plan 42 follow-up. |
| G42-04 | WITH PricebookId rejected | assumed | Plan 42 follow-up. |
| G42-05 | WITH METADATA rejected | assumed | Plan 42 follow-up. |
| G42-06 | WITH SPELL_CORRECTION rejected | assumed | Plan 42 follow-up. |
| G42-07 | USING ListView rejected | observed | Plan 42 follow-up; reference error differs. |
| G42-08 | toLabel() rejected in SOSL | observed | Plan 42 follow-up; Salesforce accepted it. |
| G42-09 | convertCurrency() rejected in SOSL | assumed | Plan 42 follow-up. |
| G42-10 | FORMAT() rejected in SOSL | assumed | Plan 42 follow-up. |
| G42-11 | UPDATE TRACKING rejected with MALFORMED_SEARCH | observed | Plan 42 follow-up; reference Account refusal was MALFORMED_QUERY. |
| G42-12 | UPDATE VIEWSTAT rejected | assumed | Plan 42 follow-up. |
| G42-13 | IN SIDEBAR FIELDS rejected | assumed | Plan 42 follow-up. |
| G42-14 | SOSL inside Apex absent | assumed | Plan 42 follow-up, coordinate future Apex execution scope. |
| G42-15 | WITH SNIPPET enrichment absent; syntax accepted/ignored | observed | Plan 42 follow-up; no extra reference output observed. |
| G42-16 | WITH HIGHLIGHT enrichment absent; syntax accepted/ignored | observed | Plan 42 follow-up; no extra reference output observed. |
| G42-17 | Other SOSL syntax outside supported subset rejected | assumed | Plan 42 follow-up; fixed safe MALFORMED_SEARCH, static clause name when recognized. |
| G42-18 | parameterizedSearch POST absent | assumed | Plan 42 follow-up. |
| G42-19 | Search suggestions, scopeOrder and search layouts absent | assumed | Plan 42 follow-up; secondary header field uses first readable list column after Name. |
| G42-20 | Accent folding absent | observed | Plan 42 follow-up; no PostgreSQL extensions in current scope. |
| G42-21 | Single-character ? wildcard rejected | observed | Plan 42 follow-up; exact candidate error in D42-02. |
| G42-22 | Parent lookup names not indexed on child | observed | Plan 42 follow-up. |
| G42-23 | Extra Salesforce default list views not seeded | observed | Plan 42 follow-up; D42-05 enumerates them. |
| G42-24 | Closed by Plan 58: `GET listviews/recent` is served ([record](plan-58-recently-viewed.md)) | — | — |
| G42-25 | Closed by Plan 58: creating or updating a record records a view ([record](plan-58-recently-viewed.md)) | — | — |
| G42-26 | Closed by Plan 58: `LastViewedDate` and `LastReferencedDate` are served ([record](plan-58-recently-viewed.md)) | — | — |
| G42-27 | Closed by Plan 58: `RecentlyViewed` is served through SOQL ([record](plan-58-recently-viewed.md)) | — | — |
| G42-28 | FOR REFERENCE and LastReferencedDate absent | assumed | Plan 30 lifecycle/audit follow-up. |
| G42-29 | Setup objects excluded from search and /recent | observed | Plan 42 follow-up; Searchable flag deliberately limits scope. |
| G42-30 | Numbers/dates, formulas, encrypted, long/rich text not indexed | assumed | Plan 42 follow-up; unsupported field types. |
| G42-31 | View sharing only Private/Everyone; no groups/roles | assumed | Plan 42 follow-up. |
| G42-32 | Custom filter logic absent: max 10 ANDed filters | assumed | Plan 42 follow-up; reusable typed filters also consumed by Plan 43. |
| G42-33 | Max 15 columns and one sort key | assumed | Plan 42 follow-up; Id remains an implicit tiebreak. |
| G42-34 | ListView metadata deploy/retrieve outside this change | assumed | Plan 35 owns mapping to this store. |
| G42-35 | Inline list editing, charts, Kanban, split view absent | assumed | Plan 42 follow-up. |
| G42-36 | Ranking is candidate relevance, not Salesforce parity | assumed | Plan 42 owns stable ordering documentation and performance evidence. |
| G42-37 | Error wording omits Salesforce excerpts/terms | observed | Plan 42 owns no-echo divergence; reuse Plan 29 object/field messages. |
| G42-38 | describe.query uses WHERE/Id IN instead of USING SCOPE; Recent describe reports Name ASC while results are newest first and candidate soql returns recentIds for web ordering | observed | Plan 42 owns executable candidate SOQL and explicit ordering divergence. |
| G42-39 | Changelog review incomplete since 2026-12-02 | assumed | Plan 42 maintainer review pending, like G38-04; no claim of no changes. |
| G42-40 | Exact CLI version, admin profile name and large-fixture limit clamp unverified | assumed | Plan 42 owns evidence follow-up; no certification inferred from small probes. |
| G42-41 | Picklist values not searched | observed | Plan 42 owns exclusion under F7; one trial picklist is not universal Salesforce coverage. |
| G42-42 | Numeric/temporal list-column ascending/descending labels are assumed candidate values (High to Low/Low to High; Newest to Oldest/Oldest to Newest); only string Z-A/A-Z was observed | assumed | Plan 42 reference-label follow-up. |
| G42-43 | Ranking uses LastModifiedDate DESC only when the catalog has that field; none today, so ties fall through to Id ASC | assumed | Plan 30 adds system/audit fields. |
| G42-44 | Multi-term AND must match within one field, not across fields of a record | assumed | unassigned. |
| G42-45 | Explicit ORDER BY skips relevance ranking; matches establish membership and SOQL supplies the requested order | assumed | unassigned; intentional candidate execution policy. |
| G42-46 | Custom-field deletion strips that field from every list view's columns/filters/sort; dropping a filter widens the view, while sharing/FLS still apply | assumed | unassigned; candidate metadata-deletion policy. |
| G42-47 | Candidate definition GET refuses unreadable filter fields (INVALID_FIELD), omits unreadable columns; PATCH preserves hidden stored columns | assumed | unassigned; candidate editor security contract. |
| G42-48 | Migration 0013 exposes tenant IDs to the records role via SELECT(id) on public.tenants for startup search backfill only | assumed | unassigned; least-privilege operational tradeoff, migration number finalized at merge. |
| G42-49 | Search backfill blocks startup and scales with tenant data; production relies on autovacuum/autoanalyze because the records role cannot ANALYZE | assumed | unassigned; upgrade/startup and statistics operations. |
| G42-50 | Local 50,000-record p95 evidence is not CI verification; performance is not a CI gate (TIMING_TESTS=1 runs it on a dedicated machine) | assumed | Performance testing on dedicated servers. |

## Sources

Primary evidence: controller F1–F21 and raw public API captures, 2026-12-03,
REST v65.0. Raw captures are private, not linked or copied wholesale. No
proprietary implementation, client source, UI assets or credentials were used.
The documentation URLs below are provenance/review targets, not pages fetched
or independently verified in this offline task. Snippet/highlight no-op support
also carries the controller's documentation-backed ruling (`documented`).

- [REST Search][search] and [SOSL reference][sosl]: syntax, field scopes, terms.
- [Parameterized Search][parameterized]: raw q and object/field/limit parameters.
- [sObject List Views][listviews], [List View][listview],
  [Describe][describe], [Results][results]: read resource shapes.
- [Recently Viewed Items][recent] and [FOR VIEW][for-view]: recent APIs.
- [Metadata ListView][metadata]: storage/filter vocabulary (Plan 35 mapping).
- [Release Note Changes][changes] and [API release notes][api-changes]: D42-07 review pending.

[search]: https://developer.salesforce.com/docs/atlas.en-us.api_rest.meta/api_rest/resources_search.htm
[sosl]: https://developer.salesforce.com/docs/atlas.en-us.soql_sosl.meta/soql_sosl/sforce_api_calls_sosl.htm
[parameterized]: https://developer.salesforce.com/docs/atlas.en-us.api_rest.meta/api_rest/resources_search_parameterized.htm
[listviews]: https://developer.salesforce.com/docs/atlas.en-us.api_rest.meta/api_rest/resources_listviews.htm
[listview]: https://developer.salesforce.com/docs/atlas.en-us.api_rest.meta/api_rest/resources_listview.htm
[describe]: https://developer.salesforce.com/docs/atlas.en-us.api_rest.meta/api_rest/resources_listviewdescribe.htm
[results]: https://developer.salesforce.com/docs/atlas.en-us.api_rest.meta/api_rest/resources_listviewresults.htm
[recent]: https://developer.salesforce.com/docs/atlas.en-us.api_rest.meta/api_rest/resources_recent_items.htm
[for-view]: https://developer.salesforce.com/docs/atlas.en-us.soql_sosl.meta/soql_sosl/sforce_api_calls_soql_select_for_view.htm
[metadata]: https://developer.salesforce.com/docs/atlas.en-us.api_meta.meta/api_meta/meta_listview.htm
[changes]: https://help.salesforce.com/s/articleView?id=release-notes.rn_change_log.htm&language=en_US&type=5
[api-changes]: https://help.salesforce.com/s/articleView?id=release-notes.rn_api.htm&language=en_US&type=5
