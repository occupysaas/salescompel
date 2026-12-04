# Design: plan-42-list-views-search

The [approved design](../../../docs/superpowers/specs/2026-12-03-plan-42-list-views-search-design.md)
is refined by the [D42 decisions](../../../docs/compat/plan-42-list-views-search.md).
Controller F1–F21 rulings take precedence over conflicting spec/plan text;
this package formalizes those rulings, not an implementation completion claim.

## Search and security

Use sc_search.field_terms with one row per tenant/record/field, a GIN index
and simple text configuration. Name, string, textarea, email, phone and url
are searchable; picklist is excluded (F7). Phone indexing retains full
digits, original groups and trailing concatenations (F8); email retains
whole/local/domain/dot-separated parts (F9). Contact Name is recomputed and
indexed with its readable name parts. No stemming, accent extension or
parent lookup-name indexing is added.

All generic writes, Composite/Collections, deletes and master-detail cascades
maintain terms within the record transaction. Startup backfills every tenant
before accepting requests and records completion; metadata field changes
refresh/remove terms. Plan 30 undelete must invoke the same helper.

Filter unreadable fields before matching/ranking and load results through
Plan 29's engine as the requesting user. Sharing, object/field access and
tenant isolation apply before all limits; no arbitrary candidate cap.
Ranking is best readable-field ts_rank_cd plus Name boost, then modified
newest and Id. It is our ranking, not Salesforce ranking parity.

## Wire decisions overriding the earlier spec/plan

- F1: accept braces only; quoted FIND is MALFORMED_SEARCH.
- F2–4: preserve observed codes but use safe fixed messages, including
  INVALID_SEARCH for short terms and Plan 29 object/field messages.
- F5: explicit RETURNING groups in object declaration order; no RETURNING
  ranks across objects. Parameterized search retains cross-object rank.
- F6: accept/ignore WITH SNIPPET and WITH HIGHLIGHT; all other listed
  unsupported syntax is MALFORMED_SEARCH, including toLabel and tracking.
- F7–9: use the revised types and explicit phone/email tokens above.
- F10–12: leading wildcard means no matches; single-character wildcard is
  refused; accent folding and relationship-name indexing remain gaps.
- F15: automatically escape raw parameterized q; always return Id ahead
  of requested fields. The header uses this endpoint rather than SOSL.
- F16: built-in developer names use All/My/RecentlyViewed + PluralApi;
  labels include the plural; collection envelope includes sobjectType.
- F17: describe uses the full observed column/envelope shape and ASC
  NULLS FIRST with Id tiebreak. Mine uses WHERE OwnerId = '<UserId>',
  Recent uses Id IN (…) instead of unsupported USING SCOPE. Recent
  retains the design's newest-first order, differing from captured mru.
- F18: clamp result limit above 2,000; zero is valid and empty. Use observed
  offset errors and English UTC Java-style result datetime values.
- F21: accept FOR VIEW on any otherwise-valid top-level query, including
  aggregates and relationship projections. Record root identities only;
  COUNT() records none. Remove the old special MALFORMED_QUERY restrictions.

F13 retains strict FLS matching. F14/F20 limit search and recent to Searchable
objects, omitting setup matches and create-triggered recent recording. F19's
recently used list views endpoint remains absent. All divergences and
unsupported clauses have individually owned G42 entries.

## Saved list views and recent storage

Use tenant-RLS sc_ui.list_views with 00B IDs, Metadata ListView vocabulary,
Private/Everyone visibility, 1–15 columns, at most 10 ANDed typed filters and
one explicit sort key. Id is an implicit tiebreak. Shared edits require
PermissionsManagePublicListViews; private edits require ownership. Built-ins
cannot be deleted or renamed, but permitted users can edit their settings.

Store built-ins for every Searchable object; My requires OwnerId. Layouts
supply initial columns. Compile filters, scope and order into executable
SOQL and run through the engine. Unreadable filter fields fail; unreadable
columns are omitted. Expose Salesforce-shaped GETs and candidate-only
POST/PATCH/DELETE under candidate/sobjects/{o}/listviews[/{id}], with x-source
provenance. Plan 35 owns Metadata API mapping, not these REST write routes.

sc_ui.recent_views upserts tenant/user/record timestamps, keeps 200 per user
per object and rechecks visibility on reads. /recent defaults to 200 and
returns attributes/Id/Name newest first. LastViewedDate, RecentlyViewed,
FOR REFERENCE, create recording and setup-object recent items remain gaps.

## Validation and provenance

Task 1 checks documentation consistency, package digests, offline compat-lab
validation, file size and sign-off. Supplied captures establish reference
observations; assumptions and extrapolations are marked. Public Salesforce
URLs are recorded without fetching; release changes since 2026-12-02 require
maintainer review (G42-39).

Later tasks add focused index/rollback, security, SOSL, view, recent, UI and
upgrade tests. A 50,000-record three-object two-word/prefix benchmark must
measure p95 below 300 ms over 20 runs on CI; otherwise record results for a
maintainer backend decision. Full acceptance and Playwright run in CI only.
No source file may exceed 500 lines; migration numbers are assigned at merge.
