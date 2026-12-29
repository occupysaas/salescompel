# Spec: ui-api

## ADDED Requirements

### Requirement: Serve list records

`GET` and `POST ui-api/list-records/{listViewId}`, and `GET` and `POST
list-records/{object}/{listViewApiName}`, SHALL answer a List Record
Collection for a list view the caller may see (D100-14). The `POST` by id is
ours: REF, as read, names the `POST` by name only (D100-01).

- **Finding the view.** A list view id SHALL carry the `00B` prefix; a
  malformed one SHALL answer 400 `ILLEGAL_QUERY_PARAMETER_VALUE` before the
  view is looked up. A `listViewApiName` SHALL match a developer name
  exactly, case included; `__Recent` SHALL name the Recent list (D100-05,
  D100-06).
- **Access path.** The rows SHALL come from REST's list view path for the
  caller; only checked field paths and `LIMIT`/`OFFSET` SHALL be added to
  its tree, and no request text SHALL reach query text (D100-08).
- **Fields.** Names MAY be bare or start with the list's object. A failing
  `fields` entry SHALL answer 400 `INVALID_FIELD`; a failing `optionalFields`
  entry SHALL be left out (D100-11, D100-12).
- **Paging.** `pageSize` SHALL be 1 to 2,000, default 50; `pageToken` SHALL
  be a decimal offset up to 2,000. `nextPageToken` SHALL be set only when
  another row exists (D100-16, D100-17).
- **Sort.** `sortBy` SHALL take one field of the list's object, `-` for
  descending; a hidden or unknown field SHALL answer 400 `INVALID_FIELD`,
  and a readable field that cannot be sorted 400
  `FIELD_INTEGRITY_EXCEPTION` (D100-18).
- **Body.** The `POST` form SHALL take the same members as a JSON body,
  matched exactly; another member SHALL answer 400 `INVALID_INPUT`.
- **Caching.** A `GET` SHALL carry an `ETag` header and SHALL be 304 for a
  matching `If-None-Match`; `listInfoETag` SHALL be the List Info's `eTag`
  (D100-45).

#### Scenario: by name and by id

- **WHEN** a client reads `list-records/Account/AllAccounts` and
  `list-records/{the same view's id}`
- **THEN** both answers hold the same records in the same order.

#### Scenario: next page

- **WHEN** a list of five readable records is read with `pageSize=2`
- **THEN** the first page has `count` 2, `previousPageToken` `null` and
  `nextPageToken` `2`, and the third page has no `nextPageToken`.

#### Scenario: malformed id

- **WHEN** a client reads `list-records/00Bbad`
- **THEN** the answer is 400 `ILLEGAL_QUERY_PARAMETER_VALUE`.

### Requirement: Serve list-ui and list view summaries

`GET list-ui/{listViewId}` and `list-ui/{object}/{listViewApiName}` SHALL
answer `{eTag, info, records}`; `GET list-ui/{object}` SHALL answer the
object's list view summaries (D100-07, D100-22, D100-23).

- **Routing.** `list-ui/{x}` SHALL be a list view id when `x` starts with
  `00B`, and an object name otherwise.
- **Info.** List Info SHALL be built only from the view as REST prepares it
  for the caller: no hidden column in `displayColumns`, the fallback sort in
  `orderedByInfo` when the stored sort is hidden, labels from the caller's
  describe. Every flag that would offer a list write or a list search SHALL
  be `false` (D100-20, D100-21).
- **Summaries.** The summaries SHALL list only the views the caller may
  see; `q` SHALL keep views whose label contains it, case ignored;
  `recentListsOnly=true` SHALL give the views the caller opened, newest
  first. `pageSize` SHALL be 1 to 2,000, default 20. Only `pageSize`,
  `pageToken`, `q` and `recentListsOnly` SHALL be read there: `where`,
  `searchTerm` and every other name SHALL be ignored, since the answer lists
  views, not records (D100-23).

#### Scenario: hidden sort field

- **WHEN** a public view is sorted on a field the caller can't read
- **THEN** `orderedByInfo` names the fallback sort and never that field.

#### Scenario: hidden filter field

- **WHEN** a public view is filtered on a field the caller can't read
- **THEN** `list-ui` answers REST's 400, as `list-records` does, and no
  `filteredByInfo` names the field.

#### Scenario: summaries

- **WHEN** a client reads `list-ui/Account` with `q=all`
- **THEN** `lists` holds the views the caller may see whose label contains
  "all" in any case, each with `listUiUrl`.

### Requirement: Serve recently used lists

`GET mru-list-info/{object}`, `mru-list-records/{object}` and
`mru-list-ui/{object}`, and `__Recent` as a `listViewApiName`, SHALL answer
the Recent list of the object (D100-24, D100-25).

- **Own and visible.** The Recent list SHALL hold only the caller's own
  recent records, newest first, read as the caller; a record that sharing
  hides SHALL be absent and SHALL take no place on a page.
- **Sort.** `sortBy` on `mru-list-records`, `mru-list-ui` and `__Recent`
  SHALL answer 400 (D100-19); `mru-list-info` takes no parameter and
  ignores every name, and a query that does not parse SHALL answer 400
  (D100-24, D100-46).
- **Name.** The info SHALL give `listViewApiName` `__Recent`.

#### Scenario: newest first

- **WHEN** the caller reads three Accounts with `updateMru=true` and then
  `mru-list-records/Account`
- **THEN** the three Accounts come newest first.

#### Scenario: another user's recent records

- **WHEN** another user has read an Account the caller can also see
- **THEN** that Account is not in the caller's Recent list unless the
  caller read it too.

### Requirement: Serve related list info

`GET related-list-info/{parentObject}`,
`related-list-info/{parentObject}/{relatedListId}` and
`related-list-info/batch/{parentObject}/{relatedListNames}` SHALL answer
from the caller's layout (D100-26 to D100-31).

- **Lists.** The summary collection SHALL hold the layout's related lists
  whose child object, reference field and at least one column the caller
  can see, and whose child object passes REST's retrieve check.
- **Child relationships.** A `relatedListId` MAY name any other child
  relationship the caller can see, with the child's name field as its only
  column (D100-28).
- **Record types.** An unknown `recordTypeId` SHALL answer 404 and a
  malformed one 400 (D100-29).
- **Columns.** `restrictColumnsToLayout=false` SHALL answer 400 on one
  related list and on the batch (D100-30). The summary collection lists no
  columns and SHALL ignore it (D100-48).
- **Batch.** A batch SHALL answer one `{statusCode, result}` per name in
  request order, and SHALL refuse more than 20 names with 400 (D100-36).

#### Scenario: all columns hidden

- **WHEN** every column of a layout's related list is hidden from the
  caller
- **THEN** the list is absent from the summary collection, and its info
  answers as an unknown related list.

### Requirement: Serve related list records

`GET` and `POST related-list-records/{parentRecordId}/{relatedListId}` and
their batch forms SHALL answer the child records of a parent record the
caller can read (D100-32 to D100-37).

- **Parent first.** The parent record SHALL be read first, as the caller,
  recording no view; a hidden or unknown parent SHALL answer the one 404.
- **Query.** The rows SHALL come from a syntax tree built only from checked
  names, run as the caller: the reference field equal to the parent id as a
  literal, the sort, then `Id`.
- **Columns.** Records SHALL hold the layout's visible columns, then
  `fields` and `optionalFields`.
- **Sort.** `sortBy` SHALL take up to five names; if any is unknown,
  hidden or not sortable, also behind a parent hop, the whole `sortBy` SHALL
  be dropped
  without an error and the layout's sort SHALL apply (D100-34).
- **Paging.** `pageSize` SHALL be 1 to 1,999, default 50. In a `GET` batch
  it SHALL be the total of rows across all lists (D100-37).
- **Labels.** `includeColumnLabels=true` on `POST` SHALL add `columnLabels`
  from the caller's describe (D100-35).

#### Scenario: hidden sort field

- **WHEN** a client asks for `sortBy=Name,Account.Owner.Email` and the
  caller can't read `Email` on User
- **THEN** the answer is 200 and the rows follow the layout's sort.

#### Scenario: one failing entry

- **WHEN** a batch names a visible related list and an unknown one
- **THEN** the first entry holds its records and the second the 404
  entry.

#### Scenario: one hop too many in a batch

- **WHEN** a related-list-records batch asks for a name that is one hop
  over the limit once a found list's child object is in front (a name
  that already starts with that object is taken as it is)
- **THEN** the whole request answers 400 at the first found list the name
  is too many for;
  a batch whose lists are all unknown or hidden answers 200 with their
  404 entries (D100-36).

### Requirement: Serve lookup suggestions

`POST lookups/{object}/{field}` SHALL answer suggestions for the targets of
a lookup field the caller can see (D100-38 to D100-44).

- **Targets.** The targets SHALL be the real objects the field references
  that the caller can describe and retrieve, each queried as the caller;
  `targetApiName` SHALL narrow them, and a name that isn't a visible target
  SHALL answer 400.
- **Query text.** For every search type, `q` SHALL be at most 255
  characters, valid UTF-8 and without a NUL; otherwise the answer SHALL be
  400 (D100-44).
- **Types.** `Recent` SHALL give the caller's recent records of a target,
  newest first; it SHALL check `q` as every type does and then leave it
  unused. `TypeAhead` SHALL need `q` of at least 3 characters and SHALL match
  the start of the first readable name field, with `q` only ever a literal.
  `Search` SHALL need `q` of at least 2 characters and SHALL run REST's
  search as the caller with an implied trailing wildcard. A word of `q` with
  fewer than 2 characters besides `*` SHALL be dropped, not refused; when no
  word is left, a searched target SHALL answer an empty collection
  (D100-39 to D100-41).
- **Source record.** The body SHALL be one JSON object whose only member is
  `sourceRecord`; absent or `null`, there is no source record. A given
  `sourceRecord` SHALL hold `fields` with `Id`, `null` or a well-formed id,
  which SHALL never be looked up; `apiName` and `allowSaveOnDuplicate` SHALL
  be ignored. Any other member, and a member given twice, SHALL answer 400
  `INVALID_INPUT` (D100-42).
- **Results.** Results SHALL hold only readable records, with `Id` and the
  target's first readable name field; a target whose name field is hidden
  SHALL answer an empty collection (D100-43).
- **Paging.** `page` SHALL be 1-based, `pageSize` 1 to 200, default 25
  (D100-44).

#### Scenario: type-ahead

- **WHEN** a client asks `lookups/Contact/AccountId` with
  `searchType=TypeAhead&q=Acm`
- **THEN** `lookupResults.Account` holds the readable Accounts whose name
  starts with "Acm".

#### Scenario: source record id

- **WHEN** `sourceRecord.fields.Id` names a record the caller can't see, or
  another tenant's record
- **THEN** the answer is byte for byte the answer for `Id: null`.

#### Scenario: polymorphic field

- **WHEN** a client asks for suggestions on `Task.WhoId`
- **THEN** the targets are Contact and Lead, never a synthetic `Name`
  object.

### Requirement: Hidden looks like missing

A hidden object, list view (another user's private one), list view name,
parent record, related list, child object, reference field, lookup field or
lookup target SHALL give the status and body an unknown one gives, on every
resource and in every batch entry. No error body SHALL repeat a name or an
id from the request (D100-02 to D100-04).

#### Scenario: private list view

- **WHEN** the caller asks for another user's private list view by id and
  by name, and for an unknown id and an unknown name
- **THEN** all four answers are 404 with byte-equal bodies.

#### Scenario: hidden parent

- **WHEN** the caller asks for the related records of a parent record that
  sharing hides, and of an id that matches nothing
- **THEN** both answers are 404 with byte-equal bodies.

#### Scenario: hidden lookup field

- **WHEN** the caller asks for suggestions on a hidden reference field and
  on an unknown field
- **THEN** both answers are equal.

### Requirement: Same rows as REST

The UI API SHALL show no row that REST or the app would not show the
caller (D100-09, D100-32).

- `list-records` SHALL return exactly the ids REST
  `listviews/{id}/results` returns to the caller for the same view and sort.
- `related-list-records` SHALL return the ids of the app's own
  related-list query for the caller. Without a usable `sortBy` they SHALL
  come in its order and so page by page, except under a layout sort on
  `Id` descending, which the app leaves out: the same ids then come in
  descending order, so a page can hold other rows than the app's page. A
  usable `sortBy` orders the same ids by the client's keys (D100-32,
  D100-34).
- A view filtered on a field the caller can't read SHALL answer REST's
  400 on every list resource.

#### Scenario: sharing hides a record

- **WHEN** sharing hides one Account of a list view from the caller
- **THEN** `list-records` and REST `results` both leave it out.

### Requirement: Side effects

`list-records`, `list-ui` (both view forms), `mru-list-records` and
`mru-list-ui` SHALL record the use of the list view as REST `results` does.
`mru-list-info`, the list view summaries, related lists and lookups SHALL
record nothing. No resource of this change SHALL record a record view or
write anything else (D100-10).

#### Scenario: recently opened list views

- **WHEN** the caller reads `list-records` of a view
- **THEN** that view comes first in REST's recent list views and in
  `list-ui/{object}?recentListsOnly=true`.

### Requirement: Fixed limits

Every limit SHALL be a constant checked before any query, and more SHALL
answer 400 (D100-17, D100-47): the page sizes and offsets per resource; 5
`sortBy` names on a related list; 1,000 entries across `fields` and
`optionalFields`, also summed over a batch; 20 lists per batch; a `POST`
batch's `pageSize` values summing to at most 1,999; lookup `q` up to 255
characters.

#### Scenario: batch rows

- **WHEN** a `POST` related-list batch has entries whose `pageSize` values
  sum to 2,000
- **THEN** the answer is 400 and no query runs.

### Requirement: Refused options

`where`, `searchTerm`, more than one `sortBy` name on a list, `sortBy` on
the Recent list, `restrictColumnsToLayout=false`, a non-empty lookup
`orderBy` and `childRelationships` SHALL answer 400 on every resource that
takes them (the list view summaries and `mru-list-info` take none of them
and ignore them, D100-23, D100-24), so a client never takes an unfiltered
or differently sorted list for the one it asked for (D100-46).

#### Scenario: where

- **WHEN** a client posts `list-records/Account/AllAccounts` with a `where`
  member
- **THEN** the answer is 400 and holds no records.
