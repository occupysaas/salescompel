# Plan 100 — UI API lists, related lists and lookups: sources and decisions

Status: 2026-12-29, built and merged
([#269](https://github.com/occupysaas/salescompel/pull/269),
[plan](../superpowers/plans/2026-12-27-plan-100-ui-api-lists.md)). This
record holds the sources, the decisions D100-01 to D100-50, the gaps
G100-01 to G100-23, what changed while building and the tests.

Brief: [plan-100](../paths/plan-100-ui-api-lists.md), issue
[#196](https://github.com/occupysaas/salescompel/issues/196). Builds on
Plan 99 (UI API records, [record](plan-99-ui-api-records.md)), Plan 42
(list views and search, [record](plan-42-list-views-search.md)), Plan 58
(recently viewed, [record](plan-58-recently-viewed.md)), Plan 36 (layouts
and related lists, [record](plan-36-application-shell.md)) and Plans 33
and 34 (permissions and sharing,
[33](plan-33-users-profiles-permissions.md), [34](plan-34-sharing.md)).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). The maintainer has authorized
no Salesforce org for this plan, so nothing here is `observed`. No Salesforce
implementation, CLI, plugin or library source was read. Everything below is
written in our own words; no text, sample, icon or style of the reference
product is copied.

- `documented`: the page named states it.
- `assumed`: a SalesCompel choice, or our own reading of a page that is
  silent or unclear. The reason is given.

## How the sources were read

All on 2026-12-28. `developer.salesforce.com` refuses automated reads (HTTP
403), so each page below was opened in headless Chrome and read there as
plain text. The reference is published for v69.0; the server serves v65.0
only, so the version in which each resource and parameter first appeared
was taken from the reference as well.

As in Plan 99, the reference's response samples are skeletons with
placeholder values: they give key names and JSON types, not real values,
nullability or when a key is present. Batch results and lookup results are
shown only as `{}`. Where a page says nothing on a point, the decision below
is `assumed`.

## Sources

| Ref | Source | What it settles, in our words | Read |
|---|---|---|---|
| REF | [User Interface API reference](https://developer.salesforce.com/docs/platform/user-interface/references/user-interface), v69.0 | Resources, parameters, response keys and the version of each. All served here appeared by v60.0; the newest parameters used are five related-list `sortBy` names (v63.0) and `includeColumnLabels` (v65.0). | 2026-12-28, headless browser |
| ERR | [Status codes and error responses](https://developer.salesforce.com/docs/platform/user-interface/guide/ui-api-errors.html) | The error body is a JSON array of `errorCode` and `message` pairs. 400 for a request that can't be understood, mostly an id that doesn't fit the resource; 403 for a refusal by permission; 404 for a missing or deleted resource. | 2026-12-28, headless browser |
| INTRO | [Get started](https://developer.salesforce.com/docs/platform/user-interface/guide/ui-api-get-started-intro.html) | The version is in every path. Responses carry an `ETag` header, a hash naming the representation; a matching `If-None-Match` answers 304. Clients should assume names are case-sensitive. Silent on field-level security and sharing. | 2026-12-28, headless browser |
| REL | [Release notes](https://developer.salesforce.com/docs/platform/user-interface/guide/ui-api-get-started-release-notes.html) | See "Release notes" below. | 2026-12-28, headless browser |

No third-party page is the basis of a decision.

## Resources

All under `/services/data/v65.0/ui-api/`. "Since" is the version REF gives.
"dep." marks a resource REF lists as deprecated in favour of `list-info`
and `list-records`; it is served because the brief names it. The keys of
each body are under "Shapes". One row is ours: REF, as read, names the
`POST` by name only, so the `POST` by id is `assumed` (Changed while
building).

| Method and path | Since | Takes | Returns |
|---|---|---|---|
| `GET list-records/{listViewId}`, `GET list-records/{object}/{listViewApiName}` | v42.0 | `fields`, `optionalFields`, `pageSize`, `pageToken`, `sortBy` | List Record Collection |
| `POST list-records/{object}/{listViewApiName}` | v61.0 | the same as a JSON body | List Record Collection |
| `POST list-records/{listViewId}` | not in REF as read (`assumed`) | the same body as the `POST` by name | List Record Collection |
| `GET list-ui/{listViewId}`, `GET list-ui/{object}/{listViewApiName}` (dep.) | v42.0 | as `GET list-records` | `{eTag, info, records}`: List Info and List Record Collection |
| `GET list-ui/{object}` (dep.) | v43.0 | `pageSize`, `pageToken`, `q`, `recentListsOnly` | List View Summary Collection |
| `GET mru-list-info/{object}` (dep.) | v43.0 | nothing | List Info of the Recent list |
| `GET mru-list-records/{object}` (dep.) | v43.0 | `fields`, `optionalFields`, `pageSize`, `pageToken` | List Record Collection |
| `GET mru-list-ui/{object}` (dep.) | v43.0 | as `mru-list-records` | `{eTag, info, records}` |
| `GET related-list-info/{parentObject}` | v50.0 | `recordTypeId` (`restrictColumnsToLayout` is ignored, D100-30) | Related List Info Summary Collection |
| `GET related-list-info/{parentObject}/{relatedListId}` | v50.0; `fields`, `optionalFields`, `restrictColumnsToLayout` v57.0 | `recordTypeId`, `fields`, `optionalFields`, `restrictColumnsToLayout` | Related List Info |
| `GET related-list-info/batch/{parentObject}/{relatedListNames}` | v50.0 | up to 20 names, comma-separated; `recordTypeId`; `restrictColumnsToLayout` (not in REF for the batch; `false` answers 400, D100-30) | `{results: [{statusCode, result}]}` |
| `GET related-list-records/{parentRecordId}/{relatedListId}` | v50.0 | `fields`, `optionalFields`, `pageSize`, `pageToken`, `sortBy` | Related List Record Collection |
| `POST related-list-records/{parentRecordId}/{relatedListId}` | v55.0; `includeColumnLabels` v65.0 | the same as a JSON body, and `includeColumnLabels` | Related List Record Collection |
| `GET related-list-records/batch/{parentRecordId}/{relatedListIds}` | v50.0 | up to 20 ids; `fields`, `optionalFields`, `pageSize` (a total), `pageToken` (checked, not used, D100-37), `sortBy` | `{results: [{statusCode, result}]}` |
| `POST related-list-records/batch/{parentRecordId}` | v55.0 | `{relatedListParameters: [...]}`, up to 20 entries | `{results: [{statusCode, result}]}` |
| `POST lookups/{object}/{field}` | v60.0 | `searchType`, `q`, `page`, `pageSize`, `targetApiName`; body `{sourceRecord}` | `{lookupResults, metadata}` |

Every other path under `ui-api/` answers as before this plan: Plan 99's
resources unchanged, the rest REST's 404.

## Shapes

The key names below are `documented`: they are the keys of REF's samples.
Their values are `assumed` unless a line says otherwise; D100-14 to D100-31
and D100-43 decide them.

### List Record Collection

Keys: `count`, `currentPageToken`, `currentPageUrl`, `fields`,
`listInfoETag`, `listReference`, `nextPageToken`, `nextPageUrl`,
`optionalFields`, `pageSize`, `previousPageToken`, `previousPageUrl`,
`records`, `searchTerm`, `sortBy`, `where`.

- `count`: the number of records on this page.
- The three tokens and the three URLs: D100-16.
- `fields`, `optionalFields`: the names of the request after D100-11, in
  request order.
- `listInfoETag`: the `eTag` of the list's List Info.
- `listReference`: `{id, listViewApiName, objectApiName, type}`; `id` the
  list view id, `type` `mru` for the Recent list and `listView` otherwise.
- `pageSize`: the page size used.
- `records`: Records (D100-13).
- `searchTerm`, `where`: always `null` (G100-07, G100-08).
- `sortBy`: one string, the sort that applied, with `-` in front when it
  is descending; `null` for the Recent list (D100-19).

### Related List Record Collection

Keys: `columnLabels`, `count`, `currentPageToken`, `currentPageUrl`,
`fields`, `listInfoETag`, `listReference`, `nextPageToken`, `nextPageUrl`,
`optionalFields`, `pageSize`, `previousPageToken`, `previousPageUrl`,
`records`, `sortBy`, `where`. Unlike the list collection it has
`columnLabels` and no `searchTerm`, and its `sortBy` is an array.

- `columnLabels`: only with `includeColumnLabels=true` (D100-35): each
  column's name mapped to its label from the caller's describe.
- `listReference`: `{id, inContextOfRecordId, listViewApiName,
  objectApiName, parentObjectApiName, recordTypeId, relatedListId, type}`:
  `inContextOfRecordId` the parent record's id, `objectApiName` the child
  object, `parentObjectApiName` the parent's object, `recordTypeId` the
  parent record's record type or `null`, `relatedListId` as asked, `type`
  `relatedList`; `id` and `listViewApiName` are `null`.
- `listInfoETag`: the `eTag` of the related list's Related List Info.
- `sortBy`: the keys that applied, each a name with `-` in front when it is
  descending.
- `where`: always `null` (G100-07).
- The other keys as in the List Record Collection.

### List Info

Keys: `cloneable`, `createable`, `deletable`, `displayColumns`, `eTag`,
`filterLogicString`, `filteredByInfo`, `hasMassActions`, `id`,
`inlineEditDetails`, `label`, `listReference`, `listShares`,
`listViewApiName`, `objectApiNames`, `orderedByInfo`, `scope`, `searchable`,
`updateable`, `userPreferences`, `visibility`, `visibilityEditable`.

- `cloneable`, `createable`, `deletable`, `hasMassActions`, `searchable`,
  `updateable`, `visibilityEditable`: `false`, since no list view write and
  no list search is served (G100-01, G100-08).
- `displayColumns`: one entry per column of the prepared view (D100-20):
  `{fieldApiName, inlineEditAttributes, label, lookupId, searchable,
  sortable}`; `inlineEditAttributes` `{}` (G100-19), `lookupId` `null`,
  `searchable` `false`, `sortable` from the caller's describe.
- `eTag`: a hash of the other keys.
- `filteredByInfo`: one entry per stored filter, `{fieldApiName, label,
  operandLabels, operator}`; `operandLabels` for a picklist or multi-select
  picklist field the stored value split at commas, each value trimmed, as
  the filter is run; for any other field the stored value as one operand,
  also when empty; `operator` from the table below.
- `filterLogicString`: `null`; stored filters are always joined with AND.
- `id`, `listReference`: the same object as the collection's
  `listReference`.
- `inlineEditDetails`: `{message: null, state: "Disabled"}` (G100-19).
- `label`: the view's label; `listViewApiName`: its developer name, or
  `__Recent` (D100-06).
- `listShares`: `[]` (G100-22).
- `objectApiNames`: the list's object, alone.
- `orderedByInfo`: one entry, `{fieldApiName, isAscending, label}`, for the
  sort that applies to the caller (D100-20); `[]` for the Recent list,
  whose rows are always in recency order (D100-19).
- `scope`: `null` for a view of every record; for a view of the caller's
  own records `{apiName: "mine", entity: null, label: null,
  relatedEntity: null}`.
- `userPreferences`: `{columnWidths: {}, columnWrap: {}}` (G100-03).
- `visibility`: `Private` for a private view, `Public` for a view shared
  with everyone. That `Private`, `Public` and `Shared` are its values is
  documented.

Operators of `filteredByInfo`. REF shows only `Contains`; the other names
are `assumed`, taken from the stored operation with its first letter in
upper case.

| Stored operation | `operator` |
|---|---|
| `equals` | `Equals` |
| `notEqual` | `NotEqual` |
| `lessThan` | `LessThan` |
| `greaterThan` | `GreaterThan` |
| `lessOrEqual` | `LessOrEqual` |
| `greaterOrEqual` | `GreaterOrEqual` |
| `contains` | `Contains` |
| `notContain` | `NotContain` |
| `startsWith` | `StartsWith` |
| `includes` | `Includes` |
| `excludes` | `Excludes` |

### List View Summary Collection (`list-ui/{object}`)

Keys: `count`, `currentPageToken`, `currentPageUrl`, `eTag`, `lists`,
`nextPageToken`, `nextPageUrl`, `objectApiName`, `pageSize`,
`previousPageToken`, `previousPageUrl`, `queryString`, `recentListsOnly`;
each entry of `lists` is `{apiName, id, label, listUiUrl}`.

- `lists`: D100-23. `listUiUrl` is
  `/services/data/v65.0/ui-api/list-ui/{id}`.
- `queryString`: `q` as given, or `null`; `recentListsOnly` as asked.
- `eTag`: a hash of the other keys.

### Related List Info Summary Collection (`related-list-info/{parentObject}`)

Keys: `eTag`, `parentObjectApiName`, `parentRecordTypeId`, `relatedLists`;
each entry of `relatedLists` is `{entityLabel, entityLabelPlural,
fieldApiName, keyPrefix, label, objectApiName, parentFieldApiName,
relatedListId, relatedListInfoUrl, themeInfo}`.

- `relatedLists`: the layout's related lists the caller can see, in layout
  order (D100-26, D100-27).
- `relatedListId`: the child relationship name; `objectApiName`: the child
  object; `fieldApiName`: the child's reference field; `parentFieldApiName`:
  `Id`.
- `entityLabel`, `entityLabelPlural`, `keyPrefix`: from the caller's
  describe of the child object; `label`: the label the layout stores for
  the list where it has one (the seeded Account layout's `Child Accounts`),
  else the child's plural label.
- `relatedListInfoUrl`:
  `/services/data/v65.0/ui-api/related-list-info/{parentObject}/{relatedListId}`.
- `themeInfo`: `null`, as in Plan 99 (D99-31): no icons.
- `parentRecordTypeId`: the record type used (D100-29).
- `eTag`: a hash of the other keys.

### Related List Info

Keys: `cloneable`, `createable`, `deletable`, `displayColumns`, `eTag`,
`fieldApiName`, `fields`, `filterLogicString`, `filterable`,
`filteredByInfo`, `label`, `listReference`, `objectApiNames`,
`optionalFields`, `orderedByInfo`, `restrictColumnsToLayout`, `updateable`,
`userPreferences`, `visibility`, `visibilityEditable`; each column is
`{dataType, fieldApiName, filterable, label, lookupId, picklistValues,
quickFilterOperator, sortable}`.

- `cloneable`, `createable`, `deletable`, `filterable`, `updateable`,
  `visibilityEditable`: `false`.
- `displayColumns`: the related list's columns the caller can read;
  `dataType` by Plan 99's table (D99-34), `filterable` `false`, `lookupId`
  `null`, `picklistValues` `[]`, `quickFilterOperator` `null`, `sortable`
  from the caller's describe.
- `fieldApiName`: the child's reference field; `objectApiNames`: the child
  object, alone; `label`: as in the summary.
- `fields`, `optionalFields`: the names of the request after D100-30.
- `filteredByInfo` `[]`, `filterLogicString` `null`, `visibility` `null`,
  `userPreferences` `{columnWidths: {}, columnWrap: {}}`.
- `listReference`: as in the Related List Record Collection, with
  `inContextOfRecordId` `null`.
- `orderedByInfo`: the layout's sort, `Id` ascending when it has none.
- `restrictColumnsToLayout`: `true` (D100-30).
- `eTag`: a hash of the other keys.

### Lookup results

Keys: `lookupResults`, `metadata`. REF shows each `lookupResults` value as
`{}` and `metadata` with placeholder names only, so both shapes are
`assumed`:

- `lookupResults`: keyed by each target object queried (D100-38); each
  value has the keys of a List Record Collection. `records` hold `Id` and
  the target's name field (D100-43); `count` the records on the page;
  `currentPageToken` the page number as a string, `nextPageToken` the next
  page's number when another record exists, `previousPageToken` the
  previous one or `null` on page 1; `pageSize` as used; `searchTerm` `q`,
  or `null` for `Recent`; `fields` and `optionalFields` `[]`; the URLs,
  `listInfoETag`, `listReference`, `sortBy` and `where` `null`.
- `metadata`: keyed by the lookup field's name: `{fieldApiName,
  objectApiName, secondaryField, targetInfo}`; `objectApiName` the source
  object, `secondaryField` `null`; `targetInfo` keyed by target:
  `{advancedLookupInfo, errorMessages, fullSearchInfo, objectApiName,
  suggestionsInfo}` with `errorMessages` `[]` and the three `Info` keys
  `null` (G100-21).

## Release notes

Read 2026-12-28 (REL). The page shows only Spring '27 (v69.0). That release
adds one property to the Platform Action response and one to the App
response, and makes four more standard objects available to the UI API.
None of this touches a resource served here, and nothing on the page
changes the shapes or rules recorded below. Releases between v65.0 and
v68.0 aren't listed on the page any more, so a change in them that REF
doesn't show would be missed (`assumed`: none).

## Decisions

| ID | Decision | Mark | Source or reason |
|---|---|---|---|
| D100-01 | Served only under `/services/data/v65.0/ui-api/`. Every resource and parameter served appeared at v65.0 or earlier (Resources table), except `POST list-records/{listViewId}`, which REF as read doesn't name. | the versions documented; one version and the `POST` by id assumed | REF; the server serves only v65.0 (D99-01) |
| D100-02 | Error bodies are Plan 99's array of `{errorCode, message}`, with fixed messages that repeat no name or id from the request (D99-02, D99-04). A bad query parameter answers 400 `ILLEGAL_QUERY_PARAMETER_VALUE`, a bad body member 400 `INVALID_INPUT`, malformed JSON 400 `JSON_PARSER_ERROR` (D99-43). | the array, 400 and 404 documented; the codes assumed | ERR; as Plan 99 |
| D100-03 | Hidden looks like missing: a hidden object, list view (another user's private one), list view name, parent record, related list, child object, reference field, lookup field or lookup target answers as an unknown one, on every resource and in every batch entry. | assumed | Pages silent; D99-05. **Differs from ERR**, which names 403 for a refusal by permission |
| D100-04 | An unknown or hidden object in the path, list view, parent record, related list or lookup field answers 404 `NOT_FOUND` with Plan 99's one fixed body. A malformed list view or parent record id answers 400 `ILLEGAL_QUERY_PARAMETER_VALUE` before any lookup (D99-07); a malformed record type id answers it once the object in the path is found, so that a hidden object answers 404 whatever the id is (D99-05). | 404 for not found and 400 for a bad id documented; the rest assumed | ERR; D99-06, D99-07 |
| D100-05 | A list view id carries the `00B` prefix. A malformed one answers 400, checked before the list view store is asked, which would answer 404. A well-formed id of another tenant, of another user's private view or of nothing answers the one 404. | the prefix documented; the rest assumed | REF's path pattern; D99-06 |
| D100-06 | `listViewApiName` is a view's developer name, matched exactly, case included, among the views the caller may see. `__Recent` names the Recent built-in, answered with `listViewApiName` `__Recent`. `__SearchResult` and names that match nothing answer the one 404. | the two special names documented; the rest assumed | REF names both; INTRO: assume case sensitivity; G100-23 |
| D100-07 | `list-ui/{x}`: when `x` starts with `00B` it is a list view id (D100-05), so `00B` with a malformed rest answers 400; otherwise `x` is an object name and the answer is its list view summaries (D100-23). | assumed | REF serves both forms under one path; an object name never starts with a digit |
| D100-08 | List records run REST's list view path: the stored definition gives the query; the caller's column masks, sort fallback and the Recent list's paging after security apply as on REST `results`. The UI API only appends checked paths and `LIMIT`/`OFFSET` to that tree; no request text reaches query text. | assumed | one access path (our invariant); pages silent on sharing |
| D100-09 | Same rows as REST: `list-records` returns exactly the ids that REST `listviews/{id}/results` returns to the caller for the same view and sort. A view filtered on a field the caller can't read answers REST's fixed 400 on every list resource. | assumed | One access path; a list must not show what REST hides |
| D100-10 | Side effects: `list-records`, `list-ui` (both view forms), `mru-list-records` and `mru-list-ui` record the use of the list view as REST `results` does (D58-06). `mru-list-info`, the summaries, related lists and lookups record nothing. No resource here records a record view, and nothing else writes. | assumed | D58-06 counts a read of the list's rows as a use |
| D100-11 | A name in `fields`, `optionalFields` or `sortBy` may be bare (`Name`: relative to the list's object, for a related list the child) or start with that object (`Contact.Name`). A bare name gets the object in front: `Account.Name` on Contact becomes `Contact.Account.Name`. | bare names in REF's related-list samples documented; the rule assumed | REF's request samples |
| D100-12 | A `fields` entry that is unknown or hidden at any hop answers 400 `INVALID_FIELD`, with one message for both; an `optionalFields` entry that fails is left out. Neither adds a column. Paths are checked hop by hop, at most 5 hops (D99-08, D99-10 to D99-12). | the error and the silent drop documented; the rest assumed | REF; as Plan 99 |
| D100-13 | Each record is Plan 99's Record (D99-17): the list's visible columns, `fields`, `optionalFields` and the stamp fields. `childRelationships` is `{}` (G100-17); `displayValue` follows D99-18 (G100-18). | the Record keys documented; the rest assumed | REF; Plan 99 |
| D100-14 | A list answers a List Record Collection as under "Shapes"; `searchTerm` and `where` are `null`, `sortBy` is one string, `null` for the Recent list. | keys documented; values assumed | REF's samples |
| D100-15 | A related list answers a Related List Record Collection as under "Shapes": `columnLabels` only on request, no `searchTerm`, `sortBy` an array. | keys documented; values assumed | REF's samples |
| D100-16 | `pageToken` is a decimal offset, `0` by default. `nextPageToken` is set only when another row exists; `previousPageToken` is `null` on page one. `count` is the rows on this page. Page URLs are paths without host, starting `/services/data/v65.0/ui-api/`, `null` where their token is. | offset token and default documented for lists; the rest assumed | REF |
| D100-17 | `pageSize`: lists 1–2,000, default 50; summaries 1–2,000, default 20; related lists 1–1,999, default 50; lookups 1–200, default 25. Offsets up to 2,000. Outside a range or not a plain decimal: 400 before any query (D100-47). | documented, except the lookup maximum, the related-list offset and the parsing (assumed) | REF; SOQL's offset limit |
| D100-18 | `sortBy` on a list takes one field of the list's own object, `-` in front for descending, through REST's sort override. A hidden or unknown field answers REST's 400 `INVALID_FIELD`, a readable field that cannot be sorted REST's 400 `FIELD_INTEGRITY_EXCEPTION`. Two or more names answer 400 (G100-09). | `-` documented; one name and the codes assumed | REF; up to five names are documented from v63.0 |
| D100-19 | `sortBy` on the Recent list (`__Recent`, `mru-list-records`, `mru-list-ui`) answers 400: that list is always in recency order (G100-10). | assumed | **Differs from REF,** which lists `sortBy` on the MRU resources; ignoring it would show a client an order it didn't ask for |
| D100-20 | List Info is built only from the view as REST prepares it for the caller: hidden columns are absent, a hidden stored sort shows the fallback sort, and a filter on a hidden field has already been refused (D100-09). Labels come from the caller's describe, never from the stored view. | assumed | One access path; the info must not name a field the caller can't read |
| D100-21 | List Info carries REF's keys with the values under "Shapes"; every flag that would offer a list write or a list search is `false`. | keys documented; values assumed | REF's samples; G100-01 |
| D100-22 | `list-ui/{listViewId}` and `list-ui/{object}/{listViewApiName}` answer `{eTag, info, records}`: the List Info and the List Record Collection the two resources give alone, and `eTag` a hash of both. | the keys documented; the rest assumed | REF |
| D100-23 | `list-ui/{object}` lists the views the caller may see, built-ins first and then by API name, as REST's list view collection. `q` keeps the views whose label contains it, case ignored, `*` taken literally. `recentListsOnly=true` gives the views the caller opened, newest first (D58-06). Only `pageSize`, `pageToken`, `q` and `recentListsOnly` are read; `where` and `searchTerm` are ignored there, as every other name (D100-48), since this answer lists views, not records. | the parameters documented; their reading assumed | REF: `q` matches key words |
| D100-24 | `mru-list-info`, `mru-list-records` and `mru-list-ui` answer as `list-info`, `list-records` and `list-ui` would for `__Recent` of the object, their page URLs included, which name `list-records/{object}/__Recent`. `mru-list-info` takes no parameter: every name is ignored (D100-48), and a query that does not parse answers 400 (D100-46). | assumed | REF names the MRU list a list view and `__Recent` one of its names |
| D100-25 | The Recent list holds only the caller's own recent ids of the object, the 200 newest, read as the caller: a record sharing now hides is absent and takes no slot on a page. | the 200 assumed | Plan 58 keeps 200 per user and object |
| D100-26 | Related lists come from the caller's layout, picked by profile as in Plan 99 (D99-15); `related-list-info/{parentObject}` lists only those. | the layout's lists documented; by profile assumed | REF names the object's default layout; SalesCompel assigns layouts by profile |
| D100-27 | A related list is visible only where its child object, its reference field and at least one of its columns are visible to the caller, and the child object passes REST's retrieve check; otherwise it answers as an unknown one. | assumed | Plan 36's layout rule for the caller |
| D100-28 | A `relatedListId` may also name any child relationship of the parent that the caller's resolved layout (assigned, default or generated) does not place and that the caller can see (a placed list the caller's layout leaves out answers as an unknown one, D100-27); its only column is the child's name field, and it is absent when that field is hidden. It isn't listed in the summary collection. | the child relationship name documented from v62.0; the column assumed | REF |
| D100-29 | `recordTypeId` is accepted on related-list info: an unknown one answers 404, a malformed one 400. Without it the caller's default record type is used, else the master `012000000000000AAA`. The layout is still picked by profile. | the parameter and the default documented; the rest assumed | REF; D99-07, D99-35 |
| D100-30 | Related-list info checks `fields` and `optionalFields` as D100-12 and echoes them; `displayColumns` stay the layout's visible columns. `restrictColumnsToLayout` is `true` by default; `false`, or a value that is not a flag, answers 400 (G100-11), also on the batch (D100-36). The summary `related-list-info/{parentObject}` lists no columns and ignores it, as every name but `recordTypeId` (D100-48). | the default documented for one related list; the reading assumed; on the batch assumed, our exception to D100-48 | REF says the two lists narrow the columns further without saying how; REF lists `restrictColumnsToLayout` for one related list only |
| D100-31 | Related List Info and its summary collection carry REF's keys with the values under "Shapes"; `themeInfo` is `null`. | keys documented; values assumed | REF's samples; D99-31 |
| D100-32 | `related-list-records` reads the parent record first, as the caller, `Id` only, recording no view; a hidden or unknown parent answers the one 404. The rows are the ids the app's own related-list query returns for the caller. A child relationship the layout doesn't place (D100-28) has no app related-list query to compare with, since the app answers not found there; its rows come in `Id` ascending order. Without a usable `sortBy` a placed list's rows come in the app's order and so page by page (the same sequence of rows; the app pages by locator, not by offset), except under a layout sort on `Id` descending, which the app leaves out: the ids are the same, but they come in descending order, so a page can hold other rows than the app's page. A usable `sortBy` (D100-34) orders the same ids by the client's keys, which the app's query does not take, so its pages need not be the app's (Changed while building). | assumed | One access path; the app checks the parent first too |
| D100-33 | A related list's records hold the layout's visible columns, then `fields` and `optionalFields` (D100-11, D100-12). | the two lists documented; the columns assumed | REF |
| D100-34 | `sortBy` on a related list takes up to five names, `-` for descending. If any name is unknown, hidden or not sortable, also behind a parent hop, the whole `sortBy` is dropped without an error and the layout's sort applies. More than five answer 400. Rows are then ordered by `Id`. | five names and the silent drop documented; the rest assumed | REF |
| D100-35 | `includeColumnLabels` is read on `POST` only and adds `columnLabels` from the caller's describe. | the parameter documented; reading it on `POST` only and the labels' source assumed | REF lists it only for the request body, from v65.0; it doesn't say where the labels come from |
| D100-36 | Batches answer 200 with one `{statusCode, result}` per name or id, in request order (D99-33); a failed entry holds the error and fails alone, except a related-list-records name one hop too many, which fails the whole request at the first found list it is too many for (Changed while building). More than 20 names or ids answer 400. A hidden or unknown parent record fails the whole request with the one 404. The related-list info batch reads `restrictColumnsToLayout` (D100-30) and `recordTypeId` only; its parent object, record type and layout fail the whole request (one layout serves every entry). | `results` documented; the rest assumed | REF shows entries as `{}`; one parent serves all entries |
| D100-37 | A `POST` batch entry takes `relatedListId` and the single `POST` body's members; others answer 400 `INVALID_INPUT` (D99-43). In a `GET` batch, `pageSize` is the total of rows across all lists, shared out in request order; `pageToken` is checked as on one list but not used (our exception to D100-48, which would ignore it). | the entry's members as REF's sample shows; the total documented; the split assumed | REF; the split is fixed in Task 10 |
| D100-38 | A lookup field is a reference field of the path's object visible to the caller. Its targets are the real objects of its `ReferenceTo` the caller can describe and retrieve, each queried as the caller, never a synthetic `Name` object. `targetApiName` narrows them; a name that isn't a visible target answers 400. | `targetApiName` documented; the rest assumed | REF |
| D100-39 | `searchType=Recent`, the default, gives the caller's recent ids of each target, newest first, read as the caller. `q` is checked as for every type (D100-44), then unused. | the default documented; the use of `q` assumed | REF is silent on `q` for `Recent` |
| D100-40 | `searchType=TypeAhead` needs `q` of at least 3 characters and gives the records whose first readable name field starts with `q`. `q` is a `LIKE` literal with `%` and `_` escaped; a `?` is taken literally. | the length and the implied trailing wildcard documented; the rest assumed | REF says a client can't use `?` |
| D100-41 | `searchType=Search` needs `q` of at least 2 characters and runs REST's search as the caller, with a wildcard put back on the last escaped term. A word of `q` with fewer than 2 characters besides `*`, which the search parser refuses, is dropped ("Acme C" searches as "Acme"); a `q` without a longer word finds no record in a searched target. A target search doesn't index is queried as `TypeAhead` is, with `q` as given. Every search error answers a fixed body. | the length and the implied trailing wildcard documented; dropping short words and the rest assumed | REF; Plan 42's search |
| D100-42 | The body is one JSON object whose only member is `sourceRecord`. Absent or `null`, there is no source record (`{}`). Given, it is an object whose `fields` must hold `Id`: `null` or a well-formed id, never looked up, so a hidden or another tenant's id answers byte for byte as `null`. Other fields are unused (no lookup filters). `apiName` and `allowSaveOnDuplicate` are ignored; other members, and a member given twice, answer 400 `INVALID_INPUT`. | `Id`, `null` and the two unused members documented; the rest assumed | REF. **Differs from the plan's reading of REF,** which takes `sourceRecord` as required: absent or `null` it asks for no source record, as a `null` member counts as absent elsewhere here (Changed while building) |
| D100-43 | Lookup results hold only records the caller can read, with `Id` and the target's first readable name field. A target whose name field is hidden answers an empty collection. Both bodies are shaped as under "Shapes". | assumed | REF shows the results as `{}` |
| D100-44 | `page` is 1-based, default 1; `(page-1) × pageSize` is at most 2,000. `q` is at most 255 characters, valid UTF-8 and without a NUL, for every search type; otherwise 400 `ILLEGAL_QUERY_PARAMETER_VALUE`. | the default documented; the rest assumed | REF |
| D100-45 | Every `GET` sends an `ETag` header, a hash of the body, and answers 304 to a matching `If-None-Match` (D99-22). `listInfoETag` is the info's `eTag`. `POST` answers send no `ETag`. | `ETag` and 304 documented; the rest assumed | INTRO |
| D100-46 | Refused options answer 400, so a client never takes an unfiltered or differently sorted list for the one it asked for: `where`, `searchTerm`, D100-18 and D100-19, `restrictColumnsToLayout=false`, a non-empty lookup `orderBy` and `childRelationships` (D99-16). | assumed | G100-07 to G100-12 |
| D100-47 | Fixed limits, constants checked before any query: page sizes and offsets of D100-17; 5 related-list `sortBy` names; 1,000 entries across `fields` and `optionalFields`, summed over a batch; 20 lists per batch; a `POST` batch's `pageSize` values summing to at most 1,999; lookup `q` up to 255 characters. | the offset and 1,999 documented; the rest assumed | REF; D99-08 |
| D100-48 | A served path answers 405 `METHOD_NOT_ALLOWED` to another method and writes nothing. A query parameter of another name is ignored (D99-42). | assumed | As Plan 99's router |
| D100-49 | A Composite subrequest to a `ui-api` path keeps answering 404 (D99-41). | assumed | G100-20 |
| D100-50 | A Recent list's ids go into the parsed query's `Id IN` list (`listviews.ExpandRecent`), not into its text, so all 200 (D100-25) pass on REST `results` and the UI API; the binder still checks each id and the 1,000 values. REST describe and the candidate's `/soql` of a list view answer, but the `query` text they return keeps every id: run through `query?q=`, it answers 400 `QUERY_TOO_COMPLICATED` from about 191. The app's Recent list runs the `/soql` text in parts of at most 100 ids and joins their rows in the list's order. The text itself is not changed. | a 4,000-character limit on strings in a WHERE clause documented; that it means the whole clause, as the candidate applies it, and a Recent list of 200 that answers assumed | Plan 29 (WHERE strings; "Errors and limits"); D100-25 |

## Gaps

What a client sees for each part of these resources that this plan doesn't
serve. Where the plan names an open decision, its number in "Decisions
needed" of the plan is given.

| ID | Gap |
|---|---|
| G100-01 | No `list-info`: every method of `list-info/{listViewId}`, `list-info/{object}`, `list-info/{object}/{listViewApiName}` and `list-info/batch` answers 404, so list view writes through the UI API don't exist either (Decisions needed 1). |
| G100-02 | No `list-object-info/{object}`: 404. |
| G100-03 | No list or related-list preferences: `list-preferences/...` and `related-list-preferences/...` answer 404; `userPreferences` is always empty maps (Decisions needed 7). |
| G100-04 | No related-list info writes: `PATCH related-list-info/{parentObject}/{relatedListId}` answers 405 and writes nothing (D100-48, Decisions needed 7). |
| G100-05 | No `related-list-count`: both forms answer 404 (Decisions needed 5). |
| G100-06 | No lookups by `GET`: 405 (D100-48). REF names such a form in passing but documents only the `POST`. |
| G100-07 | No `where` on list or related-list records: 400; `where` in a body answers 400 `INVALID_INPUT` (D100-46, Decisions needed 3). |
| G100-08 | No `searchTerm` on list records: 400 (D100-46, Decisions needed 4). |
| G100-09 | No sort by more than one field on a list: 400 (D100-18). |
| G100-10 | No `sortBy` on the Recent list: 400 (D100-19). |
| G100-11 | No `restrictColumnsToLayout=false`: 400 (D100-30). |
| G100-12 | No lookup `orderBy`: a non-empty one answers 400 (D100-46). |
| G100-13 | No lookup filters: `filteredLookupInfo` stays `null` (Plan 99) and controlling fields in `sourceRecord` are unused (D100-42). |
| G100-14 | No favorites: `favorites/...` answers 404 (Decisions needed 6). |
| G100-15 | No actions: `actions/list-view/...`, `actions/mru-list/...`, `actions/related-list/...`, `actions/lookup/...` and the other `actions/*` paths answer 404 (Decisions needed 6). |
| G100-16 | No list view charts: `actions/list-view-chart/...` answers 404 with the other actions. |
| G100-17 | No child records on records: G99-07 stays open. Each Record's `childRelationships` is `{}`, the parameter answers 400 and the child-relationship resource 404 (Decisions needed 2). |
| G100-18 | No formatted `displayValue`, as G99-08: only picklists carry labels. |
| G100-19 | No inline editing: every `inlineEditAttributes` is `{}` and `inlineEditDetails.state` is `Disabled`. |
| G100-20 | No `ui-api` in Composite, as G99-14: 404 (D100-49). |
| G100-21 | No lookup layouts: `advancedLookupInfo`, `fullSearchInfo` and `suggestionsInfo` are `null` and `secondaryField` is `null` (D100-43). |
| G100-22 | No list views shared with groups or roles: `visibility` is never `Shared` and `listShares` is `[]`. |
| G100-23 | No `__SearchResult` list: 404 as an unknown name (D100-06). |

## Not checked

- Nothing was compared with a Salesforce org: none is authorized.
- Every point the pages are silent on is `assumed` above; that a page is
  silent means only that the reading found nothing.
- The members of a `POST` related-list batch entry are taken from REF's
  request sample; the entry's schema itself wasn't shown expanded.
- REF describes the related-list `pageToken` only as the value of the
  previous page's `nextPageToken`; that it is an offset here is our choice
  (D100-16).
- A `Recent` lookup reads the caller's recent ids, which a record read with
  `updateMru=true` or a write puts there (Plan 58). Whether a read of a User
  record ever puts one there wasn't checked; if none does, a `Recent` lookup
  on a User target (such as `Account.OwnerId`) always answers an empty
  collection.

## Changed while building

These were settled while building Tasks 4 to 13 (all `assumed`). The design is
not rewritten; a line that touches a decision names it.

- `POST list-records/{listViewId}` is served beside the `POST` by name, with
  the same body and rules (operation `uiApiListRecordsPost`). REF, as read,
  names the `POST` by name only (Resources, D100-01).

- A related-list `GET` batch whose `pageSize` is smaller than its number of
  lists answers 400: a list would get no row (D100-37).
- `nextPageToken` is `null` when the next page would start past an offset of
  2,000, also when more rows exist (D100-16, D100-17).
- The page URLs of a list's records are always
  `list-records/{object}/{listViewApiName}`, also when the request came
  through another path, the Recent list's included (`__Recent`).
- A body member over a limit of D100-47 answers 400 `INVALID_INPUT`, like any
  other bad member (D100-02).
- `pageSize` or `pageToken` given empty, in the query (the last of repeated
  values counts) or as `"pageToken": ""` in a body, is not a plain decimal
  and answers 400 (D100-17); only an absent one takes the default.
- A body member whose value is `null` counts as absent, `where` and
  `searchTerm` included: a `null` asks for nothing. Plan 99 refuses a `null`
  `allowSaveOnDuplicate` (D99-43); here a client that writes unset members as
  `null` still reads the list it asked for.
- A relative name of `fields`, `optionalFields` or `sortBy` is checked for
  the hop limit again once the object is in front (D100-11, D100-12): a
  relative name of seven segments is one hop too many.
- A `POST` list read refuses `where` and `searchTerm` in its query with 400
  `ILLEGAL_QUERY_PARAMETER_VALUE`, whatever its body (D100-46); every other
  query parameter of a `POST` is ignored (D100-48).
- A query that does not parse (a bad escape, a `;`) answers 400
  `ILLEGAL_QUERY_PARAMETER_VALUE`, for `GET` and `POST`: a dropped pair would
  let `where`, `searchTerm` or `sortBy` go unseen (D100-46).
- A body member given twice answers 400 `INVALID_INPUT`: with the last one
  counting, `{"where":"x","where":null}` would read as no `where` (D100-46).
  Plan 99's write bodies are unchanged.
- A relative name one hop too many once qualified answers the body's 400
  `INVALID_INPUT` when it came in a `POST` body (D100-02), and is refused
  before the use of the view is recorded.
- `sortBy` on a readable field that cannot be sorted answers REST's 400
  `FIELD_INTEGRITY_EXCEPTION` (D100-18).
- The collection's `sortBy` is the sort that applied, the stored one or its
  fallback when the request had none, with the object in front; `null` for
  the Recent list. Its page URLs carry it.
- Related-list info (Task 9): `relatedListId` is matched exactly, case
  included (as D100-06). A column's `fieldApiName` is the layout's path
  relative to the child object, in canonical case (`Title`,
  `Campaign.StartDate`). The summary's and the info's `label` is the label
  the layout stores for the list, else the child's plural label.
  `recordTypeId=` (given empty) answers 400 (D100-29). The info batch reads
  `restrictColumnsToLayout` and `recordTypeId` only: `false` answers 400 as
  on one list, so a client never takes the layout's columns for unrestricted
  ones; every other parameter is ignored (D100-48). REF lists the flag for
  one related list only, so its reading on the batch is assumed (D100-30).
  The parent object, the record type and the layout fail the whole batch
  (D100-36). The summary reads `recordTypeId` only: it ignores
  `restrictColumnsToLayout`, as it lists no columns (D100-48).
- List Info: `orderedByInfo` of the Recent list and `operandLabels` as under
  "Shapes"; for an object the caller's describe lacks there is no List Info
  (the caller answers the one 404 of D100-04).
- Related-list records (Task 10): a `GET` batch checks `pageToken` as one
  list does (a malformed one or one past 2,000 answers 400) but does not use
  it: every list starts at its first row, since one offset would not fit
  lists of different lengths (D100-37). Checked, not ignored: our exception
  to D100-48, so a client never takes a malformed token for a used one.
  Its `fields` and `optionalFields` apply to every list, so toward the
  batch total of 1,000 entries they count once per list (D100-47).
- A related list orders every sort key with nulls last, as the app's own
  related-list query does, so without a usable `sortBy` each page holds
  the app's rows (D100-32). A usable `sortBy` orders by the client's keys
  (D100-34), which the app's query does not take: the same ids, on
  pages that need not be the app's. A sort that names `Id` itself, from the
  layout or `sortBy`, is ordered by that key. The app leaves `Id` out of a
  layout sort and orders by `Id` ascending: on `Id` ascending the two
  agree; a layout sort on `Id` descending is served descending here, so its
  pages hold other rows than the app's: the one exception to D100-32's same
  rows without a usable `sortBy`.
- In a related-list batch a name is checked for the hop limit once each
  found list's child object is in front; a name that already starts with
  that object is taken as it is, so on a `GET` batch
  `Contacts,Opportunities?fields=Contact.A.B.C.D.E.F` passes for `Contacts`
  and is one hop too many for `Opportunities`. It is refused at the first
  found list it is too many for, after the parent record and the entries
  before it, and fails the whole request with its 400
  (`ILLEGAL_QUERY_PARAMETER_VALUE` on `GET`, `INVALID_INPUT` on `POST`): a
  refused request, our exception to D100-36's entry that fails alone. An
  entry whose list is unknown or hidden still answers its 404 (D100-03), so
  a batch whose lists are all unknown answers 200 with their 404 entries.
- A `POST` batch body has `relatedListParameters` as its only member, a
  non-empty array of objects; each entry needs `relatedListId`, a non-empty
  string (`null` is refused), and may hold only the members of a single
  `POST` body. Every refusal is the one `INVALID_INPUT` body; malformed JSON,
  or a body that is not an object, answers `JSON_PARSER_ERROR` as on a
  single `POST` (D100-02, D100-37).
- `listReference.recordTypeId` is the parent record's record type as
  `records/{id}` answers it: the master id for a record without one on an
  object with record types, `null` on an object without them (D100-15).
- `listInfoETag` is the `eTag` that `related-list-info/{parentObject}/{relatedListId}`
  answers without parameters, for the caller's default record type (D100-45).
- The `q` of `list-ui/{object}` has no length or UTF-8 bound (D100-23). It
  is matched in memory against the labels of the views the caller may see,
  and echoed in `queryString` and the page URLs; it never reaches query
  text.
- Lookups (Task 11): `searchType` is matched exactly, case included
  (`typeahead` answers 400); another value, or one given empty, answers 400.
  `targetApiName` takes one name, as REF documents one, matched without
  regard to case among the visible targets; given empty it answers 400. The
  lookup's object and field are matched without regard to case, as Plan 99's
  names are. An empty `orderBy` asks for no order; a non-empty one answers
  400 (G100-12).
- A visible lookup field whose targets are all hidden answers 200 with
  `lookupResults` `{}` and the field's `targetInfo` `{}` (D100-38).
- `TypeAhead` orders by the name field, then `Id`, so pages are stable, and
  reads one row more than the page to set `nextPageToken`. `Search` pages
  through its tree's `OFFSET` and a `LIMIT` of the page size plus one, which
  search counts in rows the caller can see. `Recent` reads all of the
  caller's recent ids of the target (at most 200), keeps those the caller can
  read, and cuts the page from them (D100-39 to D100-41).
- A `Search` drops each word of `q` with fewer than 2 characters besides `*`,
  instead of answering 400: a `q` with no longer word finds no record in a
  searched target (D100-41). This replaced an earlier 400. The change only
  takes terms away, and the search still runs as the caller, so only rows the
  caller can read can appear. A target search doesn't index (User) takes `q`
  as given, as a name prefix, short words included.
- The lookup body (D100-42): an absent or empty body is not a JSON object
  and answers 400 `JSON_PARSER_ERROR`. `{}` and `{"sourceRecord":null}` have
  no source record, as a `null` member counts as absent elsewhere in this
  plan. A given `sourceRecord` needs `fields`, an object with the key `Id`
  (matched exactly); `{"sourceRecord":{}}` answers 400 `INVALID_INPUT`. A
  member given twice, in the body, in `sourceRecord` or in its `fields`,
  answers 400 `INVALID_INPUT`.
- `q` (D100-44): over 255 characters (counted as characters, not bytes) it
  answers 400 `ILLEGAL_QUERY_PARAMETER_VALUE` with Plan 99's limit message,
  "Too many values in a query parameter". Invalid UTF-8 or a NUL answers 400
  `ILLEGAL_QUERY_PARAMETER_VALUE` too. Both hold for every search type,
  `Recent` included, which then leaves `q` unused (D100-39). The query is
  built as a tree, so the SOQL lexer's own refusal of such text never runs;
  without this check it would reach the database.
- An engine or search refusal on one target fails the whole lookup with its
  fixed body; the request never answers the other targets alone.
- The OpenAPI schema `UiApiLookupInput` lets `sourceRecord.fields.Id` have
  15 to 18 characters, while the server takes only 15 or 18
  (`uiapi.ParseIDs`): the document is looser than the server, and an id of
  16 or 17 characters answers 400 `INVALID_INPUT`.
- Interfaces that differ from the plan's "Interfaces — Produces" lines:
  - Task 4: `ListCollection` and `RelatedCollection` also take the `Paging`,
    whose `MaxOffset` decides `nextPageToken` (the seam);
    `RelatedCollection` also takes the info's eTag. `Qualify` returns an
    error (the hop limit once qualified). `ListParams` has a `Body` flag.
    Added: `QualifyList`, `QualifySort`, `ListQuery`, `PageValue`,
    `SplitRows`, `CheckLookupQuery`.
  - Task 5: `ListSummaries` also takes the `Paging`. Added: `ListUI`,
    `ParseSummaryParams`, `ListReference`.
  - Task 9: `FindRelated` also takes the related lists the resolved layout
    places (`placed`), so a placed list the caller's layout leaves out
    answers as unknown. The plan's `relatedListTx` became
    `relatedLayoutTx` (object, record type, layout and placed lists) and
    `uiRelatedInfo`. Added: `RelatedSort`, `ParseRelatedRecordType`,
    `ParseRelatedInfoParams`, `ParseRelatedBatchParams`,
    `ParseRelatedListNames`.
  - Task 10: added `DecodeRelatedBatchBody` and `RelatedRecordPaths`; the
    platform reads through `uiRelatedParentTx` and `uiRelatedPage`.
  - Task 11: `ParseLookup(q url.Values, body io.Reader, pg Paging)` in
    place of `(r *http.Request, pg Paging)`. `LookupRequest` holds one
    `Target` in place of `Targets []string`, and the parsed `Terms`.
    The plan's `LookupTargets` is named `FieldTargets` (target names from
    the caller's describe), as Plan 99 holds `LookupTargets`, beside
    `NarrowTargets`. `TypeAheadQuery(object, name, q, p,
    paths, d)` in place of `(target records.Object, q, p)`.
    `Lookup(results, objectName, f metadata.Field, targets []string)` in
    place of `(results, field string, targets []records.Object)`. Added:
    `SearchQuery`, `LookupCollection`, `LookupNameField`, `LookupPaths`.
- Traffic (Task 12): the step `ui-api/lists-traffic` reads the Recent list
  (`__Recent`) for `list-records` and `list-ui`, because only this admin's
  own reads change it: it holds the step's Account, and its ETag holds
  between the 200 and the 304. The step runs right after `ui-api/traffic`,
  last in the data gate. Each record it makes has its own fixture operation
  id (`p100-traffic`, `p100-traffic-contact-1`, `p100-traffic-contact-2`),
  since the fixture journal refuses a second intent under one id. The plan
  named the plan-100 operations file
  (`compat/clients/node/src/candidate-openapi-ui-api-lists.ts`) for Task 12,
  but it was left unchanged: the error and 304 statuses are declared in the
  YAML.
- JSforce (Task 13): the step `ui-api/lists` checks one key per resource.
  Most are documented in REF; the `lookupResults` shape (D100-43) and the
  `__Recent` entry among the list view summaries (D100-23) are assumed. Both
  steps send the lookup body `{"sourceRecord":{"fields":{"Id":null}}}`
  (D100-42), and both ask a `TypeAhead` whose prefix matches nothing, which
  answers an empty Account collection.
- A Recent list of about 191 ids or more (its cap is 200) failed on REST
  `results` and on the UI API alike (found by the first CI run of
  `ui-api/lists`, after the bulk steps filled the admin's Account Recent
  list): its ids as `Id IN (...)` text make a WHERE clause of over 4,000
  characters. Plan 29 records the documented 4,000-character limit on strings
  in a WHERE clause, and the candidate applies it to the whole clause text
  (Plan 29, "Errors and limits"; that the documented limit means this is
  assumed). The binder's refusal answered 400 `FIELD_INTEGRITY_EXCEPTION`.
  Older than this plan; fixed here (D100-50) because D100-25 holds the 200.
  The query text is parsed with the newest id alone, and
  `listviews.ExpandRecent` then puts all of them into its `Id IN` list before
  binding, so the binder still checks each id and SOQL's 1,000 values. They
  are the store's own ids, never request text. REST describe and the
  candidate's list view `/soql` answer, but the `query` text they return is
  unchanged and keeps every id: run through `query?q=`, it answers 400
  `QUERY_TOO_COMPLICATED` from about 191 ids. The app's Recent list ran the
  `/soql` text that way and failed too; since 2026-12-30 it runs the text in
  parts of at most 100 ids (`recentQueries` in
  `web/src/records/list-view-state.ts`).

## Tests

These tests use synthetic records and users. Nothing here was observed on an
org.

The plan's "Security analysis and Review Focus", item by item. Where the plan
named a test that is called otherwise in the code, the row gives the name in
the code. `A/b` is subtest `b` of test `A`. All are in `internal/platform`
unless a package is named.

| Item | Attack | Tests |
| --- | --- | --- |
| 1 | Another user's private list view | `TestUIListHiddenLooksMissing` (subtests `views`, `malformed_id`, `fields`, `hidden_object`), `TestListViewByName/missing`, `TestUIListUI/routes`, `TestUIListUI/hidden_object`, `TestUIMRULists/hidden_object` |
| 2 | List Info that leaks | `TestUIListInfoHiddenFilterAndSort`, `TestUIMRUHiddenColumnAndFilter`; `TestListInfo` (`internal/uiapi`: a field missing from the describe never appears) |
| 3 | Rows REST would not show | `TestUIListSameAsREST` (subtests `rows`, `hidden_column`, `recent`, `filter_on_a_hidden_field`) |
| 4 | Recent lists of others or of hidden records | `TestUIMRUOwnAndVisible`, `TestListViewRowsProbe/recent_skips_hidden_records`, `TestListViewByName/recent`, `TestListViewByName/ids` |
| 5 | Related records around the parent | `TestUIRelatedHiddenLooksMissing` (info), `TestUIRelatedRecordsHiddenLooksMissing` (records and batch entries), `TestUIRelatedSharing`, `TestUIRelatedRecords/hidden_column`, `TestUIRelatedNotRetrievable`, `TestUIRetrievableDescriber`, `TestUIRelatedDescriber/retrieve_check`; `TestFindRelated` (`internal/uiapi`) |
| 6 | Lookups that reach too far | `TestUILookupHiddenLooksMissing`, `TestUILookupSharing` (subtests `hidden_by_sharing`, `source_record`, `hidden_name_field`, `retrieve_check`); `TestFieldTargets` (`internal/uiapi`) |
| 7 | Injecting SOQL or search syntax | `TestRelatedQueryTree`, `TestLookupQueryTree`, `TestSearchTerms`, `TestListQuery`, `FuzzParseListParams` (`internal/uiapi`); `TestUILookup/type_ahead` (`%` and `_` match literally) |
| 8 | Another tenant's ids | `TestUIListTenantIsolation`, `TestUIListTenantIsolationMRU`, `TestUIListTenantIsolationRelated`, `TestUIListTenantIsolationLookups`, `TestUIRelatedTenantIsolation`, `TestListViewByName/tenant_isolation` |
| 9 | Paging tricks | `TestParsePaging`, `TestPageValue`, `TestCollectionPagingMaxOffset`, `TestLookupCollection` (`internal/uiapi`); `TestUIListRecords/paging`, `TestUIListRecords/seam`, `TestUIRelatedRecords/paging`, `TestUIRelatedRecords/seam`, `TestUILookup/recent`, `TestUILookup/type_ahead`, `TestUILookup/search`, `TestUIMRUOwnAndVisible`, `TestListViewRowsBounds` |
| 10 | A false sense of safety | Lists: `TestUIListRefusedOptions`, `TestUIMRULists/refused`; `TestParseListParams` (`internal/uiapi`). Related-list info: `TestUIRelatedListInfo/one`, `TestUIRelatedListInfo/batch`; `TestParseRelatedInfoParams`, `TestParseRelatedBatchParams` (`internal/uiapi`). Related-list records: `TestUIListRefusedOptionsRelated`. Lookups: `TestUILookup/refused`; `TestParseLookup` (`internal/uiapi`). `childRelationships`: Plan 99's `TestUIRefusedOptions` |
| 11 | Side effects | `TestUIListUse`, `TestUIMRULists/use`, `TestUIListUseRelated`, `TestUIListUseLookups` |
| 12 | Engine text in an answer | `TestUIListEngineErrorsMapped`, `TestUIRelatedDescriber/engine_errors_mapped`, `TestUIListEngineErrorsMappedLookups` (a TypeAhead tree, and a search through `search.Execute`) |
| 13 | Resource use | `TestListLimits`, `TestParsePaging`, `TestDecodeRelatedBatchBody`, `TestParseRelatedListNames` (`internal/uiapi`); `TestUIRelatedRecordsBatch/GET`, `TestUIRelatedRecordsBatch/POST` |

The plan's family names carry a suffix in the code: `TestUIListTenantIsolation`
with `MRU`, `Related` and `Lookups`; `TestUIListUse` with `Related` and
`Lookups`; `TestUIListRefusedOptionsRelated`;
`TestUIListEngineErrorsMappedLookups`. The related records'
hidden-looks-missing test is `TestUIRelatedRecordsHiddenLooksMissing`, and the
related engine-errors case is `TestUIRelatedDescriber/engine_errors_mapped`.

Other coverage:

| Area | Tests |
| --- | --- |
| Paging and parameters (`internal/uiapi`) | `TestParsePaging`, `TestPageValue`, `TestListLimits`, `TestParseListParams`, `TestQualify`, `TestListQuery`, `FuzzParseListParams` |
| Collections, List Info and list-ui (`internal/uiapi`) | `TestCollection`, `TestCollectionPagingMaxOffset`, `TestListInfo`, `TestListSummaries`, `TestListUI`, `TestParseSummaryParams` |
| Related lists (`internal/uiapi`) | `TestFindRelated`, `TestRelatedListInfo`, `TestRelatedListSummaries`, `TestParseRelatedInfoParams`, `TestParseRelatedBatchParams`, `TestParseRelatedListNames`, `TestRelatedQueryTree`, `TestDecodeRelatedBatchBody`, `TestRelatedRecordPaths`, `TestRelatedQueryNullsLast` |
| Lookups (`internal/uiapi`) | `TestLookupQueryTree`, `TestParseLookup`, `TestSearchTerms`, `TestFieldTargets`, `TestLookupCollection` |
| The shared list view page and the stores | `TestListViewRowsProbe`, `TestPageHasMore`, `TestListViewRowsBounds`, `TestListViewByName` |
| List records and list-ui | `TestUIListRecords`, `TestUIListRefusedOptions`, `TestUIListUse`, `TestUIListSameAsREST`, `TestUIListHiddenLooksMissing`, `TestUIListTenantIsolation`, `TestUIListEngineErrorsMapped`, `TestUIListUI`, `TestUIListInfoHiddenFilterAndSort` |
| Recent lists | `TestUIMRULists`, `TestUIMRUOwnAndVisible`, `TestUIListTenantIsolationMRU`, `TestUIMRUHiddenColumnAndFilter`; at the cap of 200 ids: `TestListViewRecentAtItsCap`, `TestListViewRecentIDsStillBound`; `TestRecentTemplateKeepsTheNewestID`, `TestExpandRecentPutsEveryIDInTheTree`, `TestExpandRecentBesideOtherConditions`, `TestExpandRecentFailsClosed` (`internal/listviews`) |
| Related-list info | `TestUIRelatedListInfo`, `TestUIRelatedHiddenLooksMissing`, `TestUIRelatedNotRetrievable`, `TestUIRelatedTenantIsolation`, `TestUIRetrievableDescriber` |
| Related-list records | `TestUIRelatedRecords`, `TestUIRelatedRecordsBatch`, `TestUIListRefusedOptionsRelated`, `TestUIRelatedSharing`, `TestUIRelatedRecordsHiddenLooksMissing`, `TestUIRelatedDescriber`, `TestUIListUseRelated`, `TestUIListTenantIsolationRelated` |
| Lookups | `TestUILookup`, `TestUILookupHiddenLooksMissing`, `TestUILookupSharing`, `TestUIListTenantIsolationLookups`, `TestUIListUseLookups`, `TestUIListEngineErrorsMappedLookups` |
| OpenAPI | the 17 operations of `compat/clients/node/src/candidate-openapi-ui-api-lists.ts`, listed in `compat/clients/node/test/candidate-openapi-inventory-plan100.ts` for the contract test |

The database tests need a throwaway PostgreSQL 17. A test skipped for want of
one did not pass.

Clients (`compat/clients/node`):

- `ui-api/lists` (`src/candidate-ui-api-list-steps.ts`) drives the resources
  with an unmodified JSforce connection. It makes an Account and two
  Contacts, reads the Recent list, the list view summaries, the related lists
  and the Contacts page by page, and runs a `TypeAhead` lookup that finds the
  Account. Unit tests: `test/candidate-ui-api-list-steps.test.ts`.
- `ui-api/lists-traffic` (`src/candidate-ui-api-lists-http.ts`) sends raw
  HTTP through the OpenAPI traffic validator and covers all 17 operations,
  with their 304 and error answers. Its last check fails if an operation went
  unseen. Unit tests: `test/candidate-ui-api-lists-http.test.ts`.
- `test/candidate-acceptance-contract.test.ts` lists both steps.

Both steps run in the candidate acceptance in CI (GitHub Actions) only. Both
passed on 2026-12-29 on the merged head `63e24b9b`
([run](https://github.com/occupysaas/salescompel/actions/runs/52555777786)).
Their unit tests run offline.
