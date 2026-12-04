# Spec: search

## Purpose

Find readable CRM records through saved lists, SOSL, parameterized search and
recent navigation. The [D42/G42 record](../../../../../docs/compat/plan-42-list-views-search.md)
defines literal shapes, messages and evidence. Controller F1–F21 rulings
explicitly override conflicting approved design/plan details. Requirements
below describe the intended candidate; Task 1 does not implement runtime.

## ADDED Requirements

### Requirement: Searchable catalog and index upgrade
<!-- id: srch-01 -->
The catalog SHALL expose Searchable as describe.searchable. Account, Contact,
Opportunity, custom objects and later business objects SHALL be searchable;
setup/sharing/permission/role objects, OpportunityStage, OpportunityHistory
and OpportunityContactRole SHALL be excluded. A forward-only migration SHALL
create forced-tenant-RLS field_terms and backfill tracking storage. Startup
SHALL backfill all tenants before serving traffic, recording per-tenant
completion and progress. Existing records SHALL become searchable on upgrade.

#### Scenario: existing tenant upgrade

- **WHEN** a pre-plan database starts after migration
- **THEN** every tenant's existing searchable records are indexed before requests are accepted
- **AND** no partial-index state is served

### Requirement: Transactional index maintenance
<!-- id: srch-02 -->
Create/update/delete through generic record writes SHALL maintain changed
searchable fields atomically, including Composite and Collections. Deletion
SHALL remove index rows for master-detail descendants. Undelete integration
SHALL reindex restored records/descendants through Plan 30. Field creation,
removal and searchable-type changes SHALL refresh/remove indexed values.
FLS changes SHALL apply at query time without reindexing. No index state
SHALL survive a rolled-back record change.

#### Scenario: atomic rollback

- **WHEN** an atomic write changes indexed values and later fails
- **THEN** both saved data and index retain their pre-write state

### Requirement: Searchable field types and tokenization
<!-- id: srch-03 -->
Only Name, string, textarea excluding long/rich text, email, phone and url
SHALL be indexed. Picklist SHALL NOT be indexed (F7 override). Numbers,
dates, formulas, encrypted and stored-not-enforced fields SHALL be excluded.
Contact Name SHALL be recomputed and indexed whole plus readable name parts.
Phone SHALL include full digits, every original digit group and all trailing
group concatenations. Email SHALL include full address, local part, domain
and parts split at @ and dot. Parent lookup names SHALL NOT be indexed on
the child. Terms SHALL use simple configuration without stemming or accent
folding. Field classes SHALL distinguish name, email, phone and other.

#### Scenario: formatted phone

- **WHEN** a readable Phone contains `(415) 555-0199`
- **THEN** 4155550199, 5550199 and 0199 match it

#### Scenario: email parts

- **WHEN** a readable Email contains `zeph.probe@example.com`
- **THEN** the full address, zeph.probe and example.com match it

### Requirement: Shared term grammar
<!-- id: srch-04 -->
Search SHALL support whole words, trailing-* prefixes, ordered adjacent
quoted phrases, AND, OR, AND NOT, grouping parentheses and implicit AND.
Matching SHALL be case-insensitive. A leading-wildcard term SHALL return
HTTP 200 with no matches. Terms shorter than two characters ignoring * SHALL
use srch-07. Literal reserved characters SHALL be backslash-escaped in SOSL
except suffix *, phrase quotes and grouping parentheses in syntactic roles;
D42-02 defines the character set. An unescaped ? single-character wildcard
SHALL fail with 400 MALFORMED_SEARCH and message
`single-character wildcards are not supported`.

#### Scenario: leading wildcard

- **WHEN** SOSL searches for `*rine`
- **THEN** searchRecords is empty with HTTP 200

#### Scenario: phrase order

- **WHEN** the indexed text contains `Probe Co`
- **THEN** the phrase `"Probe Co"` matches and `"Co Probe"` does not

### Requirement: SOSL subset and response ordering
<!-- id: srch-05 -->
GET /search?q SHALL accept only FIND {terms}, optional IN ALL/NAME/EMAIL/PHONE
FIELDS, RETURNING object clauses with fields, Plan 29 WHERE/ORDER BY,
per-object LIMIT/OFFSET and overall LIMIT. Quoted FIND SHALL be rejected,
overriding the earlier accept-both design. Without RETURNING, readable
Searchable objects SHALL be searched and records SHALL contain attributes
and Id only, in cross-object rank order. With RETURNING, the flat
searchRecords array SHALL group in declaration order, with rank or explicit
ORDER BY inside each group; requested fields SHALL be returned without
implicitly inserting Id. attributes SHALL include type and record URL.

#### Scenario: explicit object order

- **WHEN** RETURNING declares Account(Name), Contact(Name,Email)
- **THEN** matching Accounts precede Contacts in the flat searchRecords array
- **AND** Id is included only if explicitly requested

### Requirement: Unsupported SOSL clauses
<!-- id: srch-06 -->
WITH SNIPPET and WITH HIGHLIGHT SHALL be accepted and ignored, overriding
the earlier unsupported classification. WITH DIVISION, WITH DATA CATEGORY,
WITH NETWORK, WITH PricebookId, WITH METADATA, WITH SPELL_CORRECTION,
USING ListView, toLabel(), convertCurrency(), FORMAT(), UPDATE TRACKING,
UPDATE VIEWSTAT and IN SIDEBAR FIELDS SHALL fail with 400 MALFORMED_SEARCH,
`Unsupported search clause: <clause>`, inserting only the recognized static
clause name. SOSL inside Apex SHALL remain unsupported. G42-01–17 SHALL
retain individual unsupported/enrichment gaps; accepted syntax SHALL NOT
be represented as implemented snippet/highlight enrichment.

#### Scenario: snippet no-op

- **WHEN** a supported query adds WITH SNIPPET or WITH HIGHLIGHT
- **THEN** it succeeds with the normal searchRecords shape

#### Scenario: tracking divergence

- **WHEN** an Account search adds UPDATE TRACKING
- **THEN** it fails MALFORMED_SEARCH naming UPDATE TRACKING, as the recorded candidate divergence

### Requirement: Safe search errors
<!-- id: srch-07 -->
Errors SHALL use the REST array envelope with message and errorCode.
Malformed syntax, unescaped reserved literals and quoted FIND SHALL return
400 MALFORMED_SEARCH, `Malformed search`. Short terms SHALL return
400 INVALID_SEARCH, `search term must be longer than one character`.
Unknown objects SHALL return 400 INVALID_TYPE, `Unsupported object`;
unknown/unreadable projected fields SHALL return 400 INVALID_FIELD,
`Field is unavailable`, reusing Plan 29. No message SHALL echo search terms,
filter values or excerpts. Unsupported clauses and ? use srch-06/04.

#### Scenario: hidden projection

- **WHEN** a caller projects unreadable Contact.Title in RETURNING
- **THEN** INVALID_FIELD uses the safe shared message with no query excerpt

### Requirement: Security before matching, ranking and limits
<!-- id: srch-08 -->
Search SHALL exclude unreadable fields before matching and ranking. All
returned records SHALL pass through Plan 29's SOQL engine as the caller.
Object access, FLS, sharing and tenant RLS SHALL apply to SOSL,
parameterizedSearch and header searches. Hidden fields/records/tenants
SHALL NOT change visible matches, ranking, counts or consumed limits.
Every visible match SHALL be considered without an arbitrary candidate cap.

#### Scenario: match exists only in hidden field

- **WHEN** Buyer occurs only in unreadable Contact.Title
- **THEN** that Contact does not match, while an authorized admin can find it

### Requirement: Candidate ranking and search limits
<!-- id: srch-09 -->
Candidate relevance SHALL use best matching readable-field ts_rank_cd plus
Name boost, then LastModifiedDate DESC and Id. It SHALL be stable and SHALL
NOT be claimed as Salesforce relevance parity. API defaults SHALL be 2,000
overall and 200 per object, applied after access checks. Explicit ORDER BY
SHALL sort the whole authorized match set before offset/limit. Without
ORDER BY the engine SHALL load in rank order until visible limits are met.

#### Scenario: hidden high rank

- **WHEN** a hidden record ranks above a visible match
- **THEN** the visible match can still fill the requested limit

### Requirement: GET parameterizedSearch
<!-- id: srch-10 -->
GET /parameterizedSearch SHALL accept q, in, repeated sobject,
`<sobject>.fields`, `<sobject>.limit`, overallLimit and defaultLimit, mapping to
the common search structure and field scopes. q SHALL accept raw text and
automatically escape reserved characters. The response SHALL use
searchRecords in cross-object rank order, always including Id before
requested fields even when absent from .fields. Without fields it SHALL
contain only attributes and Id. Short/invalid terms SHALL use srch-07;
POST SHALL remain a gap.

#### Scenario: raw formatted phone

- **WHEN** q is `(415) 555-0199`
- **THEN** it can match the phone without caller-provided SOSL escaping

### Requirement: Header and results UI
<!-- id: srch-11 -->
The header SHALL send raw text through parameterizedSearch after two
characters and a 250 ms debounce, ignore stale responses with a version
guard and show up to five matches per object. Each match SHALL use Name
and the first readable list column after Name as secondary text. Empty
focus SHALL show up to ten recent records. Enter/Show all SHALL open
/search?q with object sections and per-object load more raising limits.
Arrow keys/Enter SHALL navigate/open, Escape SHALL close, and the box SHALL
expose an accessible combobox. Text SHALL use every locale catalog and
support RTL and light/dark themes.

#### Scenario: out-of-order responses

- **WHEN** an older search resolves after the latest request
- **THEN** it does not replace the latest displayed results

### Requirement: Performance evidence and client acceptance
<!-- id: srch-12 -->
CI SHALL measure a two-word prefix search over 50,000 records across three
objects, p95 over 20 runs, against a 300 ms threshold. A failed threshold
SHALL be reported for a maintainer backend decision before merge. CI-only
acceptance SHALL exercise unmodified sf data search, JSforce search,
simple-salesforce search/quick_search/parameterizedSearch and restricted
users. Full candidate acceptance and Playwright SHALL NOT run locally.

#### Scenario: benchmark misses threshold

- **WHEN** measured p95 is not below 300 ms
- **THEN** the measurement is recorded and the backend decision goes to the maintainer

### Requirement: List-view storage and built-ins
<!-- id: lv-01 -->
Tenant-RLS list_views SHALL store 18-character 00B IDs, developer_name,
label, owner, visibility, builtin, Metadata-compatible filter_scope/filters,
columns, sort and audit data. Every Searchable object SHALL get stored
built-ins with deterministic IDs: `All<PluralApi>`, `My<PluralApi>` and
`RecentlyViewed<PluralApi>`, with D42-05's plural labels. PluralApi SHALL be
the plural label without spaces; My SHALL exist only with OwnerId. Layout
list columns SHALL supply defaults. Other Salesforce defaults SHALL NOT
be seeded. New custom objects SHALL receive the same built-ins.

#### Scenario: Account built-ins

- **WHEN** Account list views are seeded
- **THEN** AllAccounts, MyAccounts and RecentlyViewedAccounts have the exact D42-05 labels

### Requirement: Typed filters and executable SOQL
<!-- id: lv-02 -->
Views SHALL allow at most 10 ANDed filters, 1–15 columns and one explicit
sort key. Operators SHALL be equals, notEqual, lessThan, greaterThan,
lessOrEqual, greaterOrEqual, contains, notContain, startsWith, includes,
excludes; includes/excludes SHALL be multi-select-picklist-only, and text
areas SHALL reject comparisons. Text, comma-separated picklist alternatives,
ISO/date literals, booleans and lookup IDs SHALL be typed as designed.
Filters/scope/order SHALL compile to SOQL through the caller's engine.
Unreadable filter fields SHALL fail; unreadable columns SHALL be omitted.
ASC SHALL use NULLS FIRST with an Id tiebreak, overriding NULLS LAST.
Mine SHALL compile OwnerId filtering and Recent SHALL compile Id IN (…) in
place of USING SCOPE. Recent SHALL show newest views first.

#### Scenario: hidden filter field

- **WHEN** a saved view filters on a field the caller cannot read
- **THEN** it fails rather than dropping the filter and widening results

### Requirement: View permissions and candidate writes
<!-- id: lv-03 -->
Private views SHALL be visible/editable/deletable only by their owner;
Everyone views and built-ins SHALL be visible to object readers. Any
object reader SHALL be able to create a private view. Shared edits/deletes
and changing visibility SHALL require PermissionsManagePublicListViews,
granted only to seeded System Administrator. Built-ins SHALL NOT be renamed
or deleted; permission holders MAY change their columns/filters/sort.
Candidate-only POST/PATCH/DELETE candidate/sobjects/{o}/listviews[/{id}]
SHALL expose writes with OpenAPI x-source: candidate. Plan 35 SHALL own
Metadata ListView mapping to the same store.

#### Scenario: ordinary user shares view

- **WHEN** a user without Manage Public List Views requests Everyone visibility
- **THEN** the change is denied

### Requirement: List-view read resources
<!-- id: lv-04 -->
GET sobjects/{o}/listviews SHALL return done, listviews, nextRecordsUrl:null,
size and sobjectType. Entries SHALL contain describeUrl, developerName, id,
label, resultsUrl, soqlCompatible:true and url. GET listviews/{id} SHALL
return that entry. Collection/entry IDs SHALL be 18 characters; describe
and results body IDs SHALL be 15 characters, accepting shared 15/18 input.
Salesforce-shaped paths SHALL carry Salesforce documentation x-source.

#### Scenario: individual view

- **WHEN** a visible view is fetched by id
- **THEN** its body equals its list entry without a collection envelope

### Requirement: Describe shape
<!-- id: lv-05 -->
GET listviews/{id}/describe SHALL return D42-05's columns, id, orderBy,
query, relatedEntityId:null, scope, scopeEntityId:null, sobjectType and
whereCondition. Columns SHALL expose ascendingLabel, descendingLabel,
fieldNameOrPath, hidden, label, searchable, selectListItem, sortDirection,
sortIndex, sortable and type, including permitted hidden Id/CreatedDate/
LastModifiedDate/SystemModstamp. Unsorted direction/index SHALL be null;
Name's captured labels SHALL be Z-A/A-Z. scope SHALL be everything/mine/mru.
Empty/multiple whereCondition SHALL use conditions/conjunction:and;
a single filter SHALL use field/operator/values. orderBy SHALL include
nullsPosition:first for ASC and the Id tiebreak. query SHALL be executable
candidate SOQL, explicitly diverging from Salesforce USING SCOPE.

#### Scenario: no filters

- **WHEN** a view has no filter rows
- **THEN** whereCondition is {"conditions":[],"conjunction":"and"}

### Requirement: Results shape, pagination and formatting
<!-- id: lv-06 -->
GET listviews/{id}/results SHALL return columns, developerName, done, id,
label, records:[{columns:[{fieldNameOrPath,value}]}] and size. Defaults SHALL
be limit 25/offset 0; limit above 2,000 SHALL clamp to 2,000 and limit zero
SHALL return no rows. offset above 2,000 SHALL return HTTP 400
NUMBER_OUTSIDE_VALID_RANGE, `Maximum SOQL offset allowed for apiName <Object> is 2000`.
Negative offset SHALL use the same status/code and
`SOQL offset must be a non-negative value`. Datetime values SHALL use
English UTC Java-style strings such as `Thu Dec 03 08:00:16 GMT 2026`.
All results SHALL pass object/FLS/sharing/tenant checks through the engine.

#### Scenario: oversized offset

- **WHEN** Account results are requested with offset=2001
- **THEN** the exact D42-05 Account offset error is returned

### Requirement: List page and editor
<!-- id: lv-07 -->
The list page SHALL use describe plus SOQL paging, with built-ins first,
then My views and Shared views in the picker. Last selection SHALL be
remembered per object in Plan 36 preferences. The editor SHALL provide
name, All/Mine scope, typed filters, ordered columns, sort and authorized
visibility, plus Save/Save as/Cancel/Delete. Header sort SHALL be temporary
until saved. Server validation SHALL map to localized row errors. UI SHALL
support keyboard/screen readers, RTL and all catalogs. CI browser coverage
SHALL exercise creation, filtering, sorting, sharing and deletion.

#### Scenario: temporary sort

- **WHEN** a header is sorted without saving the view
- **THEN** the stored view sort is unchanged

### Requirement: List-view scope limits
<!-- id: lv-08 -->
Specific group/role sharing, custom Boolean filter logic, inline editing,
charts, Kanban, split view and recently used listviews/recent SHALL remain
explicit owned gaps. Candidate write routes SHALL NOT be described as
Salesforce REST ListView write parity.

#### Scenario: compatibility documentation

- **WHEN** the plan is documented for clients
- **THEN** supported read resources and candidate write provenance are explicit

### Requirement: Top-level FOR VIEW
<!-- id: rv-01 -->
SOQL SHALL accept FOR VIEW on any otherwise-valid top-level query,
including filtered queries, parent projections, child subqueries and
aggregates, overriding the earlier special MALFORMED_QUERY restrictions.
Only returned top-level record identities SHALL update recent state;
relationship rows SHALL NOT be recorded merely because projected.
COUNT() SHALL succeed and record none. The web record read SHALL use
FOR VIEW. Nested placement SHALL follow normal SOQL validity rules.

#### Scenario: child projection

- **WHEN** Account with a Contacts child subquery is queried FOR VIEW
- **THEN** only returned Accounts are recorded

#### Scenario: count query

- **WHEN** SELECT COUNT() FROM Contact FOR VIEW runs
- **THEN** it succeeds and adds no recent view rows

### Requirement: Recent storage and pruning
<!-- id: rv-02 -->
Forced-tenant-RLS recent_views SHALL upsert tenant/user/object/record/time
for viewed roots and prune to 200 rows per user per object. Newer views
SHALL replace timestamps and determine newest-first order. Recording SHALL
occur only through FOR VIEW, not creation. No user's recent state SHALL
be visible to another user or tenant.

#### Scenario: cap reached

- **WHEN** a user views a 201st distinct record of one object
- **THEN** that object's oldest view is pruned for that user only

### Requirement: Recent reads and revoked access
<!-- id: rv-03 -->
GET /recent?limit=n SHALL default to 200 and return a JSON array of
attributes/Id/Name newest first, restricted to Searchable objects.
Every read SHALL recheck object, field and sharing access through the engine
and omit records no longer readable. The Recent built-in SHALL use the
same per-object membership. JSforce recent/list-view describe/results and
restricted-user flows SHALL have CI-only unmodified-client acceptance.

#### Scenario: sharing revoked

- **WHEN** access to a previously viewed record is removed
- **THEN** /recent and its object's Recent view no longer expose it

### Requirement: Explicit recent and evidence gaps
<!-- id: rv-04 -->
LastViewedDate, RecentlyViewed, FOR REFERENCE, LastReferencedDate, setup
objects and create-triggered recent recording SHALL remain gaps with owner
plans in G42. All observed facts SHALL be separated from candidate
assumptions; no IDs or org identifiers SHALL be published. D42-07 SHALL
remain assumed and pending maintainer review for release notes since
2026-12-02 until actually reviewed; this task SHALL NOT claim no changes.

#### Scenario: unreviewed release notes

- **WHEN** no web access is available for the changelog review
- **THEN** G42-39 records maintainer follow-up without blocking Task 1
