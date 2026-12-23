# Plan 99 — UI API object info and records: design

Status: reviewed with a strong model (Claude Opus 5.5) and revised,
2026-12-23; not yet approved by the maintainer.

Brief: [plan-99](../../paths/plan-99-ui-api-records.md),
issue [#195](https://github.com/occupysaas/salescompel/issues/195). Roadmap §5
item 9.

## Why

Lightning components, mobile apps and newer tools read and write records
through the User Interface API. One call returns the record with its layout,
picklists and the caller's permissions applied. Today such a client gets 404
for every `ui-api` path.

## Goals

- A client that reads a record, its object info and its layout through the UI
  API gets the same data, under the same access rules, as through REST.
- Create, update and delete through the UI API go through the same write path
  as REST, with the same permissions, hooks, history and sharing.
- Every shape follows the public reference; what the reference leaves open is
  decided here and marked `assumed`.

## Not in this plan

- Lists, related lists, list views and lookups (Plan 100).
- Lightning Data Service in the browser (roadmap item 11).
- Compact layouts (no compact layout exists in SalesCompel), `Mdp`,
  `Path_Assistant`, `Search` and `Service_Document` layout types, the `Clone`
  mode, and form factors other than `Large`.
- Batch writes (`POST /ui-api/records/batch`), idempotent writes
  (`Idempotency-Key`), record defaults (`/ui-api/record-defaults/...`), the
  child-relationship resource, actions, apps, favorites, file uploads.
- Child records in a Record (`childRelationships`, `pageSize`): they are
  related-list data, Plan 100's area, and their page links point at the
  child-relationship resource left out above.
- `ui-api` subrequests in Composite (they keep answering 404).

The brief leaves the first cut's layout modes open. Chosen for this plan
(2026-12-23), for the maintainer to confirm: `Full` in `View`, `Edit` and
`Create`; also the read batches and the layout resource, because they reuse
the same code. The rest above is logged as gaps in the record.

## Sources

Task 1 had no authorized org, so every shape comes from the public reference
(v69.0) and the developer guide, read 2026-12-23: the reference
(`developer.salesforce.com/docs/platform/user-interface/references/user-interface`)
and the guide pages on status codes and errors, authentication, versioning and
ETags, dependent picklists, supported objects, idempotent writes and the
release notes. The release notes list no change to the resources below that
the server's version would see. The record cites each source per decision.

## Resources

All under `/services/data/v65.0/ui-api/`, the only version the server serves
(each resource below is available at v65.0 or earlier).

| Method and path | Returns |
| --- | --- |
| `GET object-info` | `{objects: {name: …}}`, the objects the caller can see: `apiName, keyPrefix, label, labelPlural, nameFields, objectInfoUrl` |
| `GET object-info/{object}` | ObjectInfo |
| `GET object-info/batch/{objects}` | `{results: [{statusCode, result}]}`, one per name, in order |
| `GET object-info/{object}/picklist-values/{recordTypeId}` | `{eTag, picklistFieldValues: {field: PicklistValues}}` |
| `GET object-info/{object}/picklist-values/{recordTypeId}/{field}` | PicklistValues |
| `GET layout/{object}` | RecordLayout (`layoutType`, `mode`, `recordTypeId`) |
| `GET records/{id}` | Record |
| `GET records/batch/{ids}` | `{hasErrors, results: [{statusCode, result}]}` |
| `POST records` | Record, 201 |
| `PATCH records/{id}` | Record, 200 |
| `DELETE records/{id}` | 204 |
| `GET record-ui/{ids}` | RecordUi: `{eTag, layouts, layoutUserStates, objectInfos, records}` |

Status codes and the error body follow the guide's status page: a JSON array
of `{errorCode, message}`, the writer REST already uses. The guide and the
reference disagree on create (201 or 200) and delete (204 or 200); the server
sends 201 and 204, as the status page says (`assumed` which one a real org
sends). Batch reads answer 200 with a status per entry; the entry for a
hidden object or record is identical to the one for an unknown one. Object
info takes up to 2,000 names (`documented`); a record batch takes up to 200
ids (`assumed`; the reference states 200 only for batch writes). More answers
400 `ILLEGAL_QUERY_PARAMETER_VALUE` (`assumed`).

A malformed id (wrong length or characters) answers 400
`ILLEGAL_QUERY_PARAMETER_VALUE` on every resource (`documented` for
record-ui, `assumed` for the rest; REST answers 404 there). A well-formed id
that matches nothing the caller can see answers 404.

Every `GET` sends an `ETag` header, a hash of the body, and answers 304 to a
matching `If-None-Match` (`documented`), through the helpers REST describe
uses (`http_conditional.go`). `If-Modified-Since` is not honoured on reads,
as on REST describe (G30-14).

## Access

The same rules hold as on REST (`.userrules` 4):

- **Records.** Reads run through the SOQL engine as the caller, so sharing,
  field-level security and relationship paths behave as in a REST query.
  The object is first checked with `refuseRetrieve`, as REST does. Each
  requested path (`Name`, `Owner.Name`) is checked on its own against the
  caller's describe, hop by hop; the query is then built as a syntax tree
  from the paths that passed (`RunAST`), never by joining names into query
  text. A record the caller can't see answers 404 `NOT_FOUND`, like an
  unknown id (`assumed`; the guide is silent; REST does the same, so the two
  APIs can't be told apart).
- **Fields.** A path in `fields` that is unknown, or hidden from the caller at
  any hop, answers 400 `INVALID_FIELD`, with the same message for both, so
  the error doesn't tell a hidden field from a missing one (`documented` that
  it is an error; the code is `assumed`, as in SOQL). A path in
  `optionalFields` that fails the same check is left out without an error
  (`documented` for hidden; `assumed` for unknown). In a record batch, an
  `Obj.Field` entry applies only to records of `Obj` (`assumed`); `fields`
  entries are checked against every object they name.
- **Object info.** Built from the caller's describe (`records.Describe`), so
  hidden objects answer 404 and hidden fields are left out, also from
  `nameFields` and `referenceToInfos[].nameFields` (checked against the
  target object's describe). `createable` and `updateable` on the object and on each field
  are masked by the caller's effective permissions, as `layout.ForCaller`
  already requires (`assumed`; the reference doesn't say whether hidden
  fields are left out or flagged).
- **Layouts.** The object is checked with `records.Readable` first and a
  hidden one answers 404, as `describe/layouts` does. The layout comes from
  `layout.Resolve` and `layout.ForCaller`, so it holds only fields the caller
  can read.
- **Writes.** `POST`, `PATCH` and `DELETE` call the same store functions as
  REST (`records` create, update and deleteRecord), in one transaction.
  Read-only fields in a body are refused as REST refuses them. The record in
  the answer is read afterwards, in a new transaction, as the caller (see
  `handleOwnerChange` below).

## Records

A Record is `{apiName, childRelationships, eTag, fields, id, lastModifiedById,
lastModifiedDate, recordTypeId, recordTypeInfo, systemModstamp, weakEtag}`.

- `fields` maps each field name to `{displayValue, value}`. `value` is the
  JSON value REST returns for the field. A relationship path (`Owner.Name`)
  adds the relationship name (`Owner`) whose `value` is a nested Record
  (`assumed`; the reference's samples show only flat strings).
- `displayValue` is the picklist label for picklist and multi-select picklist
  fields (labels joined with `;`) and `null` for every other type (`assumed`;
  locale formatting of numbers and dates is a gap).
- `recordTypeId` and `recordTypeInfo` come from the record's record type; for
  an object without record types they are `null` (`assumed`).
- `childRelationships` is always `{}`, and a `childRelationships` or
  `pageSize` parameter answers 400 `ILLEGAL_QUERY_PARAMETER_VALUE`
  (`assumed`), so a client never takes a missing list for an empty one
  (gap, for Plan 100).
- `eTag` is a hash of the representation; `weakEtag` is the record's
  `SystemModstamp` in milliseconds (`assumed`: the guide only says it orders
  versions of a record).
- Field selection, from the reference: at least one of `fields`,
  `optionalFields` and `layoutTypes`, else 400 `INVALID_INPUT` (`assumed`
  code). `layoutTypes=Full` adds the fields of the caller's layout for the
  object in each requested mode. `layout.Resolve` picks a layout by profile,
  not by record type, so every record type gets the profile's layout.
  `layoutTypes=Compact` answers 400 `ILLEGAL_QUERY_PARAMETER_VALUE`
  (`assumed` code). `modes` without `layoutTypes` is ignored (`documented`).
- `updateMru=true` records the view as REST's `recent` does.

## Writes

- `POST records` takes `{apiName, fields}`; `PATCH records/{id}` takes
  `{fields}`. Values use the reference's encodings, which are REST's.
- The answer is the saved record with the fields of the caller's `Full`
  layout in `View` mode, plus every field of the body when
  `includeFieldsInBody=true` (`assumed`; the reference implies the layout
  fields).
- `handleOwnerChange`: when the caller can no longer read the record after the
  write, `true` answers 204 and `false` answers 404; the write is kept either
  way (`documented`). That is why the write commits before the read-back: a
  404 from inside the write's transaction would roll it back.
- `allowSaveOnDuplicate` and `useDefaultRule` do what REST's
  `Sforce-Duplicate-Rule-Header` (`allowSave`) and `Sforce-Auto-Assign` do.
  `triggerUserEmail` and `triggerOtherEmail` are accepted and ignored (gap).
- A write with `If-Modified-Since`, `If-Unmodified-Since` or `If-Match`
  answers 400 `BAD_HEADER` (`assumed`; gap). The guide names
  `If-Modified-Since` on `PATCH` but not what it compares or what a failure
  returns. Ignoring it would let a client believe its write was guarded.
- A request with an `Idempotency-Key` header answers 400 (the guide's answer
  where idempotency isn't supported; `errorCode` `assumed`), so a client never
  believes a retry is safe when it isn't.

## Object info and picklists

- ObjectInfo carries the keys of the reference: `apiName, childRelationships,
  createable, custom, defaultRecordTypeId, deletable, dependentFields, eTag,
  feedEnabled, fields, keyPrefix, label, labelPlural, layoutable, mruEnabled,
  nameFields, queryable, recordTypeInfos, searchable, themeInfo, updateable`,
  and the rest of the reference's keys with `false`, `null` or empty values.
  `themeInfo` is `null` (no icons; `CLEAN_ROOM.md`).
- Each field carries the reference's Field keys. `dataType` maps the
  describe type to the reference's names (`string` → `String`, `reference` →
  `Reference`, `double` → `Double`, `int` → `Int`, and so on); the builder
  lists the full table in the record, and a type with no name in the reference
  is marked `assumed` there.
- `recordTypeInfos` is keyed by record type id, with the master record type
  `012000000000000AAA`.
- Picklist values by record type: SalesCompel stores no per-record-type subset
  of picklist values, so every record type gets the field's active values
  (gap). The master id and any existing record type of the object answer
  200, also one the caller isn't assigned (a record may carry it), as REST's
  `describe/layouts/{recordTypeId}` does; an unknown id answers 404. A
  picklist field hidden from the caller is left out of the map; the
  single-field resource answers 404 for it, with the same body as for an
  unknown field.
- Dependent picklists: the catalog stores no controlling field
  (`metadata.Field` has only `DependentPicklist`, and REST describe sends no
  `controllerName`), so every field is answered as independent:
  `controllerValues` `{}`, each value's `validFor` `[]`, and the object's
  `dependentFields` `{}` (gap; revised 2026-12-23 after the plan review, since
  storing a controller is new storage this plan doesn't add).

## Layouts and record-ui

- RecordLayout: `{eTag, id, layoutType, mode, objectApiName, recordTypeId,
  saveOptions, sections}`; a section is `{collapsible, columns, heading, id,
  layoutRows, rows, tabOrder, useHeading}`; a layout item is
  `{editableForNew, editableForUpdate, label, layoutComponents,
  lookupIdApiName, required, sortable, uiBehavior}`; `layoutComponents` is a
  list of `{apiName, componentType: "Field", label}` (`assumed`: the reference
  renders a single object). `View` uses the layout's detail sections, `Edit`
  and `Create` its edit sections. `Edit` keeps read-only items with
  `editableForUpdate: false`; `Create` leaves out only the items that can't be
  created, such as formula fields (`documented` for formula fields, the rest
  `assumed`). `saveOptions` is `[]`.
- `GET layout/{object}` takes `layoutType` (`Full`), `mode` and `recordTypeId`
  (default: the caller's default record type), and `formFactor` (`Large`).
- `GET record-ui/{ids}` returns, for each record, the record (with the layout
  fields and `optionalFields`), the object info of its object and of the
  objects its lookups point to (only where both the lookup field and the
  target object are visible to the caller, each built from the caller's
  describe), and `layouts[object][recordTypeId][layoutType][mode]`
  (`assumed` nesting). `layoutUserStates` is `{}` (SalesCompel stores no
  collapsed sections). One id the caller can't see fails the whole request
  with 404 (`assumed`).

## Code

- A new package `internal/uiapi` holds the shapes, field selection and
  mapping, tested without a database. `internal/platform` gets only the HTTP
  side: a router file and one small file per resource group, which open the
  transaction and call `internal/uiapi` (revised 2026-12-23: the handlers
  need `s.within` and the store, which `internal/uiapi` can't import).
- Supported objects: object info serves every object REST describe serves
  to the caller; the record resources serve every object REST retrieve
  serves (`refuseRetrieve`), so a flow view has object info but its records
  answer 404 (`assumed`; the supported-objects page lists Salesforce's own
  objects, not a rule SalesCompel's objects can follow).
- No migration: nothing new is stored.
- `api/candidate-openapi.yaml` gets each resource with `x-source` pointing at
  the reference.
- The record `docs/compat/plan-99-ui-api-records.md` holds the observation,
  the decisions and the gaps, each marked with its source;
  `docs/compatibility.md` gets the UI API; the change goes in
  `openspec/changes/plan-99-ui-api-records/`.
- The web app is unchanged: it keeps its own API.

## Tests

- Go, no database: shapes against the reference's key lists, field selection
  rules, `dataType` mapping, layout-mode filtering, batch limits.
- Go, one tenant shared by subtests: each resource's success shape; per
  resource one hidden field and one hidden record (REST already proves the
  rest of field-level security and sharing); writes through the store
  (history row written, sharing applied, read-only field refused);
  tenant isolation (another tenant's id answers 404).
- Go, the cases this design adds: a lookup target hidden from the caller is
  absent from record-ui's `objectInfos`; a dependent picklist answers as
  independent; a hidden picklist field is absent and its single-field
  resource answers like an unknown one; an `optionalFields` path through a
  hidden hop is left out and the same path in `fields` answers 400; the
  record still exists after a `handleOwnerChange` 404; batch entries for a
  hidden and an unknown id or object are identical; `Idempotency-Key`,
  conditional write headers, `childRelationships` and `Compact` answer 400;
  a malformed id answers 400 and a well-formed unknown one 404.
- Acceptance: one journey with an unmodified client (`jsforce`'s
  `conn.request`): object info, create, read with `layoutTypes=Full`, update,
  record-ui, delete.

## Risks

- The shapes are large and partly guessed. Each guess is marked `assumed` in
  the record, and a real exchange can replace it later.
- `layoutComponents` and the `layouts` nesting differ from what Lightning
  expects if our guesses are wrong; the acceptance journey checks only what
  the reference shows.

## Left to the builder

The full `dataType` table, the order of keys, and the messages of new errors.
