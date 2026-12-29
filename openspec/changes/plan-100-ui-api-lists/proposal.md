# Change: plan-100-ui-api-lists

## Why

Plan 99 serves single records through the User Interface API, but tools that
show lists still find nothing: list views, the recently used list, the
related lists under a record and the suggestions of a lookup field all
answer 404. Such a client can open a record but can't show what surrounds
it.

## What Changes

- **List records.** Serve the records of a list view by id or by object and
  API name, by `GET` and by `POST`, through REST's own list view path: the
  same rows REST `listviews/{id}/results` returns to the caller, with the
  extra field paths a client asks for and offset paging.
- **list-ui.** Serve a list view's info and records in one answer, and the
  list view summaries of an object, both resources the reference marks
  deprecated but the brief names. The info is built only from the view as REST prepares it
  for the caller.
- **Recently used lists.** Serve `mru-list-info`, `mru-list-records` and
  `mru-list-ui`, and `__Recent` as a list view name: the caller's own recent
  records, newest first, read as the caller.
- **Related list info.** Serve the related lists of the caller's layout,
  one related list's info and a batch, and any other child relationship the
  caller can see.
- **Related list records.** Serve the child records of one related list
  and of a batch, by `GET` and by `POST`, after reading the parent record
  as the caller, from a syntax tree built only from checked names.
- **Lookups.** Serve lookup suggestions of type `Recent`, `TypeAhead` and
  `Search` for the visible targets of a lookup field, with only records the
  caller can read.
- **Hidden looks like missing.** A hidden object, list view, parent record,
  related list, child object, reference field, lookup field or lookup target
  answers exactly as an unknown one, also in batch entries.
- **Refused options.** `where`, `searchTerm`, multi-field and Recent-list
  `sortBy`, `restrictColumnsToLayout=false` and a lookup `orderBy` answer
  400, so a client never takes an unfiltered list for a filtered one.

The [compatibility record](../../../docs/compat/plan-100-ui-api-lists.md)
holds the sources, decisions D100-01…49 and gaps G100-01…23, and says which
are documented and which assumed; nothing is observed, since no org is
authorized. The
[implementation plan](../../../docs/superpowers/plans/2026-12-27-plan-100-ui-api-lists.md)
holds the tasks and the open decisions; this is a Short plan, without a
separate design.

## Capabilities

### Modified Capabilities

- `ui-api` also serves list records, list views and their summaries, the
  recently used list, related list info and records, and lookup
  suggestions under `/services/data/v65.0/ui-api/`, under the same access
  rules as REST, SOQL and the app.

## Impact

- **Code:** in `internal/uiapi`, list parameters and paging, the list and
  related-list collections, List Info, related lists and lookups, tested
  without a database; in `internal/platform`, one small file per resource
  group, routed from the UI API router, and the REST list view page shared
  with it; `internal/listviews` finds a view by API name and
  `internal/recentviews` lists a user's recent ids.
- **Records:** no change to `internal/records`; reads use its query path as
  the caller.
- **REST:** unchanged; its list view results keep their queries and
  answers.
- **Storage:** none; no migration.
- **API:** the new operations in `api/candidate-openapi.yaml` with
  `x-source` pointing at the record.
- **Also:** OpenAPI traffic checks, a JSforce journey, the compatibility and
  package pages. The web app is unchanged.

Out of scope:
- `list-object-info`, the `list-info` writes and other list view writes,
  list and related-list preferences (open decisions of the plan). The
  `list-info` reads and `related-list-count` were added on 2026-12-28.
- `where` and `searchTerm` filters, sorting a list by more than one field,
  lookup filters and lookup `orderBy`.
- Child records on records (G99-07), favorites and actions.
- `ui-api` subrequests in Composite.
