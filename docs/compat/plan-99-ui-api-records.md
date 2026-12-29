# Plan 99 — UI API object info and records: sources and decisions

Status: 2026-12-23, built on branch `plan-99-ui-api-records`
([plan](../superpowers/plans/2026-12-23-plan-99-ui-api-records.md),
[design](../superpowers/specs/2026-12-23-plan-99-ui-api-records-design.md)).
This record holds the sources, the decisions D99-01 to D99-48, the gaps
G99-01 to G99-15, what changed while building and the tests.

Brief: [plan-99](../paths/plan-99-ui-api-records.md), issue
[#195](https://github.com/occupysaas/salescompel/issues/195). Builds on
Plan 29 (SOQL engine), Plan 30 (ETags), Plans 33 and 34 (permissions and
sharing), Plans 36 and 42 (layouts, recent views), Plan 76 (assignment rules)
and Plan 77 (duplicate rules).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). The maintainer has authorized
no Salesforce org for this plan, so nothing here is `observed`. No Salesforce
implementation, CLI, plugin or library source was read. Everything below is
written in our own words; no text, sample, icon or style of the reference
product is copied.

- `documented`: the page named states it.
- `assumed`: a SalesCompel choice, or our own reading of a page that is
  silent or unclear. The reason is given.

## How the sources were read

All on 2026-12-23. `developer.salesforce.com` refuses automated reads (HTTP
403), so each page below was opened in a headless browser and read there. The
reference is published for v69.0; the server serves v65.0 only, so the
version in which a resource or parameter first appeared was noted from the
reference as well.

The reference's response samples are skeletons with placeholder values: they
give key names and JSON types, not real values, nullability or when a key is
present. Where a page says nothing on a point, the decision below is
`assumed`.

## Sources

| Ref | Source | What it settles, in our words | Read |
|---|---|---|---|
| REF | [User Interface API reference](https://developer.salesforce.com/docs/platform/user-interface/references/user-interface), v69.0 | The resources, their path and query parameters, the request and response keys, and the version each resource and parameter appeared in. All resources served here appeared at v49.0 or earlier; the newest parameter used here, `handleOwnerChange`, at v60.0. | 2026-12-23, headless browser |
| ERR | [Status codes and error responses](https://developer.salesforce.com/docs/platform/user-interface/guide/ui-api-errors.html) | The error body is a JSON array of `errorCode` and `message` pairs. 201 for a create, 204 for a delete, 400 for a request that can't be understood (its example: a short id on `record-ui` gives `ILLEGAL_QUERY_PARAMETER_VALUE`), 403 for a refusal by permission, 404 for missing or deleted. | 2026-12-23, headless browser |
| INTRO | [Get started](https://developer.salesforce.com/docs/platform/user-interface/guide/ui-api-get-started-intro.html) | The version is part of every path. Reads send an `ETag` header and answer 304 to a matching `If-None-Match`. A record's `eTag` is a hash of its representation; `weakEtag` lets a client order versions of one record. `PATCH` takes `If-Modified-Since`. | 2026-12-23, headless browser |
| IDEM | [Idempotent record writes](https://developer.salesforce.com/docs/platform/user-interface/guide/ui-api-features-records-idempotent.html) | The `Idempotency-Key` header, and 400 where idempotency isn't supported. | 2026-12-23, headless browser |
| REL | [Release notes](https://developer.salesforce.com/docs/platform/user-interface/guide/ui-api-get-started-release-notes.html) | See "Release notes" below. | 2026-12-23, headless browser |
| OBJ | [Supported objects](https://developer.salesforce.com/docs/atlas.en-us.uiapi.meta/uiapi/ui_api_get_started_supported_objects.htm) | Salesforce's own list of objects; custom objects are supported; the object directory holds only what the user can access. SalesCompel's rule is D99-09. | 2026-12-23, headless browser |
| DEP | [Dependent picklists](https://developer.salesforce.com/docs/atlas.en-us.uiapi.meta/uiapi/ui_api_features_records_dependent_picklist.htm) | The shape of `controllerValues`, `validFor`, `controllingFields` and `dependentFields`, and what an independent field carries: empty map, empty list. The master record type's id. | 2026-12-23, headless browser |

No third-party page is the basis of a decision.

## Resources

All under `/services/data/v65.0/ui-api/`. "Returns" names the top-level keys;
the full key lists are in REF and in D99-17, D99-31 and D99-39.

| Method and path | Takes | Returns |
|---|---|---|
| `GET object-info` | nothing | `{objects}`, keyed by object name: `apiName, keyPrefix, label, labelPlural, nameFields, objectInfoUrl` |
| `GET object-info/{object}` | nothing | ObjectInfo (D99-31) |
| `GET object-info/batch/{objects}` | up to 2,000 names, comma-separated | `{results: [{statusCode, result}]}`, one entry per name, in order |
| `GET object-info/{object}/picklist-values/{recordTypeId}` | a record type id | `{eTag, picklistFieldValues}`, keyed by field name |
| `GET object-info/{object}/picklist-values/{recordTypeId}/{field}` | a record type id and a picklist field | one PicklistValues: `controllerValues, defaultValue, eTag, url, values` |
| `GET layout/{object}` | `layoutType`, `mode`, `recordTypeId`, `formFactor` | RecordLayout (D99-38) |
| `GET records/{id}` | `fields`, `optionalFields`, `layoutTypes`, `modes`, `updateMru` | Record (D99-17) |
| `GET records/batch/{ids}` | up to 200 ids and the same parameters | `{hasErrors, results: [{statusCode, result}]}` |
| `POST records` | `{apiName, fields}`; `allowSaveOnDuplicate`, `useDefaultRule`, `handleOwnerChange`, `includeFieldsInBody`, `triggerUserEmail`, `triggerOtherEmail` | Record, 201 |
| `PATCH records/{id}` | `{fields}`; the same query parameters | Record, 200 |
| `DELETE records/{id}` | nothing | 204, no body |
| `GET record-ui/{ids}` | up to 200 ids; `layoutTypes`, `modes`, `formFactor`, `optionalFields`, `updateMru` | `{eTag, layouts, layoutUserStates, objectInfos, records}` |

Every other path under `ui-api/` answers REST's 404, as before this plan.

## `dataType`

The reference doesn't list every value of a Field's `dataType`. The names
below are the ones that appear in REF; that a name appears is `documented`,
which describe type it pairs with is `assumed`. Task 4 checks the table
against every describe type the server sends, adds the ones missing here (at
least `id` and `combobox`, each `assumed`) and keeps this table equal to the
code's.

| Describe type | `dataType` |
|---|---|
| `address` | `Address` |
| `base64` | `Base64` |
| `boolean` | `Boolean` |
| `combobox` | `ComboBox` |
| `currency` | `Currency` |
| `date` | `Date` |
| `datetime` | `DateTime` |
| `double` | `Double` |
| `email` | `Email` |
| `encryptedstring` | `EncryptedString` |
| `id` | `Id` |
| `int` | `Int` |
| `location` | `Location` |
| `multipicklist` | `MultiPicklist` |
| `percent` | `Percent` |
| `phone` | `Phone` |
| `picklist` | `Picklist` |
| `reference` | `Reference` |
| `string` | `String` |
| `textarea` | `TextArea` |
| `time` | `Time` |
| `url` | `Url` |

Added in Task 4, `assumed`: `id`, `combobox`, `base64`. REF, as read on 2026-12-23, names neither `ComboBox` nor `Base64`.

## Release notes

Read 2026-12-23 (REL). The page shows only Spring '27 (v69.0). That release
adds one property to the Platform Action response and one to the App
response, and makes four more standard objects available to the UI API
(none of them exists in SalesCompel). None of this touches a resource served
here, and nothing on the page changes the shapes or rules recorded below.
Releases between v65.0 and v68.0 aren't listed on the page any more, so a
change in them that REF doesn't show would be missed (`assumed`: none).

## Decisions

| ID | Decision | Mark | Source or reason |
|---|---|---|---|
| D99-01 | Served only as `/services/data/v65.0/ui-api/`, the one version the server serves. Each resource and parameter used here appeared at v65.0 or earlier. | the versions documented; one version only assumed | REF; the server serves only v65.0 elsewhere too |
| D99-02 | Every error body is a JSON array of `{errorCode, message}`, written by the writer REST uses. | documented | ERR |
| D99-03 | Create answers 201, update 200, delete 204. | documented on ERR; which a real org sends assumed | ERR. **Conflict:** REF lists 200 for create and for delete. We follow ERR |
| D99-04 | No error body of a UI API read, of an id check or of the object or record lookup of a write repeats a name or an id from the request; each such refusal has a fixed message. A refusal by the write path itself (D99-24) keeps REST's status and body (required fields, validation rules, flow faults and duplicate rules included), other than a 404, which answers the fixed body (D99-47); for a field named in the caller's own body, a hidden and an unknown field get REST's one message, which names the field (D33-04). | assumed | So that a hidden and an unknown object, record, field or record type give byte-equal bodies (D99-05) without a second set of write-path messages |
| D99-05 | Hidden looks like missing: a hidden object, record, field, picklist field or record type gives the status and body an unknown one gives, on every resource and in every batch entry. A refusal of the write path itself, other than a 404 (D99-47), keeps REST's body instead (D99-04), which is also the same for a hidden and an unknown field (D33-04). | assumed | The pages are silent on hidden against missing. **Differs from ERR,** which names 403 for a refusal by permission: a 403 would tell a hidden object from a missing one |
| D99-06 | A well-formed id that matches nothing the caller can see, also another tenant's, answers 404 `NOT_FOUND`. | 404 for not found documented; for a hidden record assumed | ERR; REST answers the same, so the two APIs can't be told apart |
| D99-07 | A malformed id (wrong length or characters) answers 400 `ILLEGAL_QUERY_PARAMETER_VALUE` on every resource that takes one, record type ids included; so does a comma list on a resource of one record. REST keeps its own answer (404 on `describe/layouts`). | documented for `record-ui`; the rest assumed | ERR's example |
| D99-08 | Fixed limits, checked before any query, as constants: 200 record ids per `records/batch` and `record-ui`; 2,000 object names per `object-info/batch`; 5 relationship hops per path; 1,000 entries across `fields` and `optionalFields`. More answers 400 `ILLEGAL_QUERY_PARAMETER_VALUE`. A repeated record id counts toward the limit and gets its own entry. | 2,000 documented; 200, 5, 1,000, repeated ids and the code assumed | REF states 200 only for batch writes; 5 hops is SOQL's limit. **Differs from REF** on entries: it sets no count limit; ours bounds the work of one request |
| D99-09 | Supported objects: object info serves every object REST describe serves to the caller; the record resources serve every object REST retrieve serves. A flow view has object info, and its records answer 404. | assumed | OBJ lists Salesforce's own objects, not a rule SalesCompel's objects can follow |
| D99-10 | Records are read through the SOQL engine as the caller, after REST's retrieve check, so sharing, field-level security and relationship paths hold as in a REST query. Each path is checked hop by hop against the caller's describe; the query is a syntax tree built from the paths that passed, and no request text is ever joined into query text. Every engine error becomes a fixed body. | assumed | `.userrules` 4: one access path. The pages are silent on sharing for reads |
| D99-11 | A path in `fields` that is unknown, or hidden at any hop, answers 400 `INVALID_FIELD` with one message for both. | that it is an error documented; the code and one message assumed | REF; the code as in SOQL |
| D99-12 | A path in `optionalFields` that fails the same check is left out without an error. | documented for a hidden field; for an unknown one assumed | REF |
| D99-13 | A requested name starts with its object (`Contact.Account.Name`). In a record batch an entry applies only to records of its object. A `fields` entry that fails fails that object's entries alone; a `fields` entry for an object not among the records fails the request, an `optionalFields` one is dropped. When no id names a record of an object the caller can see, every entry is the not-found one and the names are not checked against an object, as on a single-record read (D99-05). | the `Object.Field` form documented; the rest assumed | REF |
| D99-14 | At least one of `fields`, `optionalFields` and `layoutTypes` is required, else 400 `INVALID_INPUT`. | the rule documented; the code assumed | REF |
| D99-15 | `layoutTypes=Full` adds the fields of the caller's layout in each requested mode (`View` by default), as `layout/{object}` places them in that mode: `Create` leaves out fields no one can create (D99-38). The layout is picked by profile, not by record type. `modes` without `layoutTypes` is ignored; an unknown mode answers 400. | `Full`, the modes and ignoring `modes` documented; the rest assumed | REF; SalesCompel assigns layouts by profile only |
| D99-16 | `childRelationships`, `pageSize` and `layoutTypes=Compact` answer 400 `ILLEGAL_QUERY_PARAMETER_VALUE`, so a client never takes a missing list for an empty one. | assumed | G99-01, G99-07 |
| D99-17 | A Record carries `apiName, childRelationships, eTag, fields, id, lastModifiedById, lastModifiedDate, recordTypeId, recordTypeInfo, systemModstamp, weakEtag`. Each field is `{displayValue, value}`; `value` is the JSON value REST returns; a relationship path adds the relationship name with a nested Record as its `value`. `childRelationships` is `{}`. | the keys documented; values and nesting assumed | REF; its samples show only flat strings |
| D99-18 | `displayValue` is the label for picklist and multi-select picklist fields (labels joined with `;`) and `null` for every other type. | assumed | G99-08 |
| D99-19 | `recordTypeId` and `recordTypeInfo` come from the record's record type; both are `null` for an object without record types. | the keys documented; `null` assumed | REF |
| D99-20 | `eTag` is a hash of the representation, equal for equal input. `weakEtag` is the record's `SystemModstamp` in milliseconds. | `eTag` as a hash documented; `weakEtag`'s value assumed | INTRO says only that `weakEtag` orders versions of a record |
| D99-21 | `updateMru=true` records a view as REST's recent items do; without it nothing is recorded. | the parameter and its default documented; how it is recorded assumed | REF (v47.0) |
| D99-22 | Every `GET` sends an `ETag` header, a hash of the body, and answers 304 to a matching `If-None-Match`. `records/{id}` also sends `Last-Modified` from `LastModifiedDate`; `records/batch` and `record-ui` don't, as they hold several records; object info, picklists and layouts don't, because they depend on the caller. `If-Modified-Since` is not honoured on reads, as on REST describe (G30-14). | `ETag` and 304 documented; the rest assumed | INTRO |
| D99-23 | `POST records` takes `{apiName, fields}`, `PATCH records/{id}` takes `{fields}`. `apiName` is required on create and refused on update. Values use REST's encodings. | the bodies and encodings documented; refusing `apiName` on update assumed | REF |
| D99-24 | Writes run through the store's create, update and delete, one transaction each, so permissions, hooks, history and sharing apply as on REST. A read-only field in a body is refused as REST refuses it. A write the write path refuses answers with REST's status and `errorCode`, other than a 404 (D99-47). | that a read-only field is an error documented; the rest assumed | REF; `.userrules` 4 |
| D99-25 | The answer to a create or update is the saved record with the fields of the caller's `Full` layout in `View` mode, plus every field of the body when `includeFieldsInBody=true`. | the body fields documented; the layout type and mode assumed | REF implies the layout fields and doesn't name the layout |
| D99-26 | `handleOwnerChange`: when the caller can't read the record after the write, `true` answers 204 and `false` 404; the write is kept either way. The write commits before the answer is read in a new transaction. | the statuses documented; the order assumed | REF; a 404 inside the write's transaction would roll it back |
| D99-27 | A UI API write ignores `Sforce-Auto-Assign` and `Sforce-Duplicate-Rule-Header`. Only `useDefaultRule` (assignment rules) and `allowSaveOnDuplicate` (duplicate rules) count, both false by default; they replace the options a header set, they aren't merged with them. A `DELETE` takes neither, so the saves its automation makes run no assignment rule and accept no duplicate alert (`allowSave` false), whatever the headers say; a REST delete follows them. When an alert fires on such a save, the whole delete is refused with REST's `DUPLICATES_DETECTED` and nothing is deleted. | the parameters and their defaults documented; ignoring the headers assumed | REF. A header that changed a write unseen would make the same request behave differently through a proxy that adds it |
| D99-28 | `triggerUserEmail` and `triggerOtherEmail` are accepted and ignored. | the parameters documented; ignoring them assumed | REF; G99-12 |
| D99-29 | A write with `If-Match`, `If-None-Match`, `If-Modified-Since` or `If-Unmodified-Since` answers 400 `BAD_HEADER` and writes nothing. | assumed | INTRO names `If-Modified-Since` on `PATCH` but not what it compares or what a failure returns. **Differs from INTRO:** ignoring the header would let a client believe its write was guarded; G99-11 |
| D99-30 | A request with an `Idempotency-Key` header answers 400 and writes nothing. | 400 where idempotency isn't supported documented; the `errorCode` assumed | IDEM; G99-05 |
| D99-31 | ObjectInfo is built from the caller's describe and carries the reference's keys; keys SalesCompel has no data for are `false`, `null` or empty. `themeInfo` is `null`. A hidden field is absent from `fields`, `nameFields` and `referenceToInfos[].nameFields` (checked against the target's describe). `createable` and `updateable`, on the object and on each field, follow the caller's permissions. Values from the describe where it has them; `custom` by the `__c` suffix; `deleteable` equals `deletable`; `layoutable` true (every object has a `Full` layout, generated when none is stored); `mruEnabled`, `feedEnabled`, `compactLayoutable`, `searchLayoutable`, `highScaleNumber`, `searchPrefilterable` false; a field's `required` is true when it is not nillable, not defaulted on create and the caller may set it; `externalId` is REST's boolean; a lookup to a target the caller can't describe keeps its `apiName` (REST's `referenceTo` names it too) with no `nameFields`. `defaultRecordTypeId` is the caller's default record type, the master when there is none. | the keys documented; the rest assumed | REF is silent on hidden fields; **differs from REF**, whose sample gives `externalId` as a string. `themeInfo` null: no icons (`CLEAN_ROOM.md`) |
| D99-32 | The directory lists only objects the caller can read, keyed by object name. | readable only documented; the key assumed | OBJ, REF |
| D99-33 | `object-info/batch` answers 200 with one `{statusCode, result}` per name in request order; a failed entry's `result` is the error array's entry. | the `results` key documented; the entry shape and order assumed | REF shows the entry only as `{}` |
| D99-34 | `dataType` maps the describe type as in the table above. | names documented; pairing assumed | REF |
| D99-35 | `recordTypeInfos` is keyed by record type id and holds the master record type, `012000000000000AAA`. | documented | REF, DEP |
| D99-36 | Picklist values: every record type gets the field's active values, in order, with its default. The master id and every existing record type of the object answer 200, also one the caller isn't assigned. An unknown id, another object's or another tenant's answers 404. A hidden picklist field is absent from the map; its single-field resource answers as an unknown field's. Each value's `attributes` is `null`. | the shape documented; the rest assumed | REF; REST's `describe/layouts/{recordTypeId}` accepts any existing record type; G99-09 |
| D99-37 | Every field is answered as independent: `controllerValues` `{}`, each value's `validFor` `[]`, `controllingFields` `[]`, the object's `dependentFields` `{}`. | the shape of an independent field documented; treating all as independent assumed | DEP; the catalog stores no controlling field; G99-10 |
| D99-38 | `layout/{object}` takes `layoutType` `Full`, `mode` `View`, `Edit` or `Create` (default `View`), `recordTypeId` (default the caller's default record type) and `formFactor` `Large`. Any other layout type, mode or form factor answers 400. A RecordLayout carries the reference's keys; `View` uses the detail sections, `Edit` and `Create` the edit sections, or the detail sections where the caller sees no edit section (seeded layouts store none, and a stored section whose fields are all hidden from the caller counts as none), as the app's own forms do. `Edit` keeps read-only items with `editableForUpdate: false`; `Create` leaves out only fields no one can create (formulas, auto-numbers, system fields). Only fields the caller can read appear, in every mode. `saveOptions` is `[]`. `record-ui` takes `formFactor` the same way: `Large`, any other value 400. | parameters, defaults and keys documented; that formulas stay out of `Create` documented; the rest assumed | REF; G99-01 to G99-03 |
| D99-39 | A layout item's `layoutComponents` is a list of `{apiName, componentType: "Field", label}`. | assumed | REF renders it as a single object with other component types |
| D99-40 | `record-ui/{ids}` returns the records with their layout fields and `optionalFields`; the object info of their objects and of the objects their lookups point to, only where the lookup field and the target object are both visible; `layouts` nested as object, record type id, layout type, mode; `layoutUserStates` `{}`. One id the caller can't see fails the whole request with the 404 of an unknown id. It takes no `fields`. | the keys and the missing `fields` documented; the nesting, the targets and the whole-request 404 assumed | REF shows one level of `layouts`; G99-13 |
| D99-41 | A Composite subrequest to a `ui-api` path keeps answering 404. | assumed | G99-14 |
| D99-42 | In a RecordLayout, a section's `id` is the layout id, `-`, `D` for a detail section or `E` for an edit section, and its 1-based place among the sections of that kind that the caller sees (a section whose fields are all hidden from the caller takes no place), counted before the sections that `Create` empties are left out (`00h000000000000AAA-E2`); `collapsible` is `false` and `tabOrder` `LeftRight`. An item's `uiBehavior` is `Required` when it is editable in the mode (`editableForNew` in `Create`, `editableForUpdate` in `View` and `Edit`) and required, `Edit` when editable and not required, `Readonly` otherwise. `lookupIdApiName` is the field's name for a lookup, else `null`; `sortable` comes from describe. `layoutType`, `mode` and `formFactor` match without regard to case; any of `layoutType`, `mode`, `formFactor` and `recordTypeId` given twice answers 400; parameter names match exactly, and a parameter of another name is ignored. The object is checked before the record type id. | assumed | REF names the keys only |
| D99-43 | A write body is one JSON object whose members are `apiName`, `fields` and `allowSaveOnDuplicate`, matched exactly; another member answers 400 `INVALID_INPUT`. `fields` is required and must be an object; its values are decoded as REST decodes a body, so a field named twice in other case keeps the last. Malformed JSON answers 400 `JSON_PARSER_ERROR`. | the members documented; refusing others assumed | REF; an ignored member (an `Id` in an update body) would let a client think it took effect |
| D99-44 | `allowSaveOnDuplicate` counts when either the query parameter or the body member is true. | both places documented; the OR assumed | REF lists it as a parameter and as a RecordInput member |
| D99-45 | The write parameters take `true` or `false` in any case; another value answers 400 `ILLEGAL_QUERY_PARAMETER_VALUE`; given twice, the last counts. Other parameters on a write are ignored. `DELETE` takes no option. | assumed | as `updateMru` on reads |
| D99-46 | A refused write header (D99-29, D99-30) answers 400 `BAD_HEADER` with a fixed message, also with an empty value, before the id, the parameters and the body are read, on `POST`, `PATCH` and `DELETE`. | assumed | IDEM, INTRO name no code |
| D99-47 | A write's object is the caller's describe of `apiName` (create) or of the id's prefix (update, delete); a hidden or unknown one answers the fixed 404 of D99-05. A 404 from the write path itself (a record hidden by sharing, deleted or unknown) answers the same fixed body. A flow view (describe lists it, retrieveable false, no key prefix) can be named only by a create, which the write path refuses with REST's status and body; an update or a delete of its id finds no object and answers the fixed 404. | assumed | D99-04, D99-05 |
| D99-48 | Every check of a write request runs before the write. The answer is read after the commit, so it can still fail although the record is saved: a 500 when the read fails, and a 400 when `includeFieldsInBody` names so many fields that, with the layout's, the read passes the 1,000-entry limit of D99-08. A client that retries a failed create should look for the record first. | assumed | D99-26: a read inside the write's transaction would roll the write back |

## Gaps

What a client sees for each part of the UI API this plan doesn't serve.

| ID | Gap |
|---|---|
| G99-01 | Only the `Full` layout type. `Compact` (SalesCompel has no compact layouts), `Mdp`, `Path_Assistant`, `Search` and `Service_Document` answer 400 (D99-16, D99-38). |
| G99-02 | No `Clone` mode: it answers 400 as an unknown mode (D99-15, D99-38). |
| G99-03 | Only the `Large` form factor; `Medium` and `Small` answer 400 (D99-38). |
| G99-04 | No batch writes: `POST records/batch` isn't served and answers 404, as every unserved `ui-api` path. Nothing is written. |
| G99-05 | No idempotent writes: a request with `Idempotency-Key` answers 400 and writes nothing, so a retry is never taken as safe (D99-30). |
| G99-06 | No record defaults: `record-defaults/...` answers 404. A client that builds a create form from it gets no defaults. |
| G99-07 | No child records. Plan 100 left them open (its "Decisions needed" 2, G100-17); they are a follow-up item. Until then a Record's `childRelationships` is always `{}`; `childRelationships` and `pageSize` answer 400 (D99-16); the child-relationship resource answers 404. |
| G99-08 | No formatted `displayValue`: numbers, currencies, dates, lookups and the rest carry `null`; only picklists carry their labels (D99-18). |
| G99-09 | No picklist values per record type: every record type gets the field's active values (D99-36). |
| G99-10 | No dependent picklists: every field is answered as independent, so a client offers every value whatever the controlling field holds (D99-37). |
| G99-11 | No conditional writes: `If-Match`, `If-None-Match`, `If-Modified-Since` and `If-Unmodified-Since` on a write answer 400 and write nothing (D99-29). |
| G99-12 | `triggerUserEmail` and `triggerOtherEmail` are accepted and ignored: no email goes out because of them (D99-28). |
| G99-13 | No layout user states: `layoutUserStates` is always `{}`, since no collapsed section is stored (D99-40). |
| G99-14 | No `ui-api` in Composite: such a subrequest answers 404 (D99-41). |
| G99-15 | Closed by #262. REST used to answer a hidden and an unknown field in a write body with different messages; both now answer 400 `INVALID_FIELD` with `Field is unavailable` (D33-04), here as on REST. |

## Not checked

- Nothing was compared with a Salesforce org: none is authorized.
- Every point the pages are silent on is `assumed` above; that a page is
  silent means only that the reading found nothing.

## Changed while building

Each change is in the decision it names; the design is not rewritten.

- `Edit` and `Create` layouts fall back to the detail sections when a layout
  has no edit sections, as the app's forms do. Seeded layouts store none, so
  without this both modes would be empty (D99-38, Task 9).
- How section ids are counted and how `uiBehavior` is chosen were not in the
  design (D99-42, Task 9).
- Each picklist value's `attributes` is `null` (D99-36, Task 8).
- `externalId` in object info is REST's boolean, although the reference's
  sample shows a string (D99-31, Task 7).
- In a record batch whose ids match no object the caller can see, every
  entry is the fixed 404, given before the field check, so hidden and
  unknown still answer alike (D99-13, Tasks 5 and 6).
- Writes added D99-43 to D99-48 (Task 10): the body decoder, where
  `allowSaveOnDuplicate` may stand, the parameter values, the refused
  headers (`If-None-Match` among them: REST's `PATCH` honours it, so
  ignoring it would leave a write unguarded), the write's object lookup and the read-back after the commit.
- A `record-ui` request that fails as a whole is rolled back, so `updateMru`
  keeps no view for it (D99-40, Task 11).
- Dependent picklists became a gap (G99-10), and child relationships were
  left for Plan 100 (G99-07). Plan 100 did not build them either: they stay
  a gap for a follow-up item, answering 400 and 404 as before.
- A record read with `modes=Create` left out of its layout fields nothing
  that the `Create` layout leaves out; it now leaves out the same fields
  (D99-15, Task 14).
- A `DELETE` passed the headers' save options to the saves of its
  automation; it now replaces them as create and update do (D99-27,
  Task 14).
- D99-38's fallback goes by the edit sections the caller sees, as the
  code and the app's forms always did; the wording said "where the layout
  has none" (Task 14).
- The final review's test of a hidden field in a write body found that
  REST's messages for a hidden and an unknown field differ, so D99-04 no
  longer says they match, and G99-15 records it (Task 14). Pull request #262
  then gave both REST's `Field is unavailable`, which closed G99-15.

## Tests

Go, without a database (`internal/uiapi`, all with `t.Parallel()`):

| Test | What it shows |
|---|---|
| `TestParseRecordParams`, `TestParseFieldList`, `FuzzParseFieldList`, `TestParseObjectNames`, `TestParseIDs` | Parameters and ids: refused forms, repeats, case (D99-07, D99-11 to D99-16) |
| `TestLimits`, `TestTooMany` | The fixed limits refuse larger input before any query (D99-08) |
| `TestFieldPathChecks` | Paths hop by hop against the caller's describe: hidden at each hop, name-traversable hops, six hops (D99-10 to D99-13) |
| `TestRecordQueryTree` | The query is a syntax tree; no caller text reaches query text |
| `TestBuildRecord`, `TestDataType` | The Record shape and the `dataType` table (D99-17 to D99-20, D99-34) |
| `TestObjectInfoShape`, `TestObjectInfoRecordTypes`, `TestObjectInfoAccess`, `TestObjectInfoHidesFields`, `TestObjectInfoETag`, `TestDirectory` | Object info from the caller's describe; hidden fields absent everywhere (D99-31 to D99-35) |
| `TestPicklistValues`, `TestPicklistFieldValues` | Picklist values by record type (D99-36, D99-37) |
| `TestRecordLayout`, `TestParseLayoutParams`, `TestLayoutPaths` | Layout modes, the fallback, section ids, layout fields of a record read (D99-15, D99-38, D99-42) |
| `TestParseRecordUIParams`, `TestLookupTargets`, `TestRecordUIBody` | record-ui parameters, lookup targets and the body (D99-40) |
| `TestParseWrite`, `TestParseWriteOptions`, `TestRefuseWriteHeaders`, `TestFieldNames` | Write bodies, options and refused headers (D99-23, D99-27 to D99-30, D99-43 to D99-46) |

Go, on a throwaway PostgreSQL 17 (`internal/platform`):

| Test | What it shows |
|---|---|
| `TestUIRecordRead`, `TestUIRecordType`, `TestUIRecordBatch` | One record and batches, record types, ETags and 304 (D99-17 to D99-22) |
| `TestUIHiddenLooksMissing`, `TestUIHiddenLooksMissingBatch`, `TestUIHiddenLooksMissingRecordUI`, `TestUIHiddenLooksMissingWrites` | Hidden and unknown answer byte for byte alike on every resource; for a field named in a write body, both get REST's body (D99-04, D99-05, D33-04) |
| `TestUIRecordHiddenPaths` | No hidden field through a relationship path |
| `TestUITenantIsolation`, `TestUITenantIsolationRecordUI`, `TestUITenantIsolationWrites` | Another tenant's ids answer 404 (D99-06) |
| `TestUIRefusedOptions`, `TestUIRefusedWriteOptions` | Refused options answer 400 and write nothing (D99-16, D99-29, D99-30) |
| `TestUIEngineErrorsMappedOnRead` | An engine error on a real read becomes the fixed body |
| `TestUIObjectInfo`, `TestUIPicklistValues`, `TestUILayout` | Object info, picklist values and layouts over HTTP |
| `TestUIRecordUI`, `TestRecordUIHiddenTarget` | record-ui, and no object info for a hidden lookup target (D99-40) |
| `TestUIWrites`, `TestUIWritesUseWritePath`, `TestUIWriteOptions`, `TestUIOwnerChange` | Writes through the write path, history and sharing; headers ignored; the owner change (D99-24 to D99-27) |

Go, without a database (`internal/platform`): `TestUIEngineErrorsMapped`
(every engine error becomes a fixed body) and `TestWriteUIResults` (the
streamed batch body and its ETag equal the buffered ones, and 304).

Clients (`compat/clients/node`): the steps `ui-api/object-info` and
`ui-api/write` drive the API with an unmodified JSforce connection
(`candidate-ui-api-steps.ts`), and `ui-api/traffic` validates a real answer
of every UI API operation, its 304 and its errors against the OpenAPI
document (`candidate-ui-api-http.ts`). Both run in the candidate acceptance
in Actions; their unit tests run offline.
