# Spec: ui-api

## ADDED Requirements

### Requirement: Serve object info

`GET ui-api/object-info`, `object-info/{object}` and
`object-info/batch/{objects}` SHALL answer from the caller's describe.

- **Directory.** The directory SHALL list only the objects the caller can
  read, keyed by object name (D99-32).
- **Object.** ObjectInfo SHALL carry the reference's keys. Hidden fields SHALL
  be absent from `fields`, `nameFields` and `referenceToInfos[].nameFields`.
  `createable` and `updateable` SHALL follow the caller's permissions.
  `themeInfo` SHALL be `null` (D99-31).
- **Record types.** `recordTypeInfos` SHALL be keyed by record type id and
  SHALL hold the master record type `012000000000000AAA` (D99-35).
- **Batch.** A batch SHALL answer 200 with one `{statusCode, result}` per name,
  in request order, and SHALL refuse more than 2,000 names with 400 before
  reading anything (D99-08, D99-33).
- **Supported objects.** Every object REST describe serves to the caller SHALL
  have object info (D99-09).
- **Caching.** The answer SHALL carry an `ETag` header and SHALL be 304 for a
  matching `If-None-Match` (D99-22).

#### Scenario: hidden field

- **WHEN** a field of Contact is hidden from the caller
- **THEN** it is absent from Contact's `fields` and from every
  `referenceToInfos[].nameFields` that points at Contact.

#### Scenario: too many names

- **WHEN** a client asks for 2,001 objects in one batch
- **THEN** the answer is 400 `ILLEGAL_QUERY_PARAMETER_VALUE`.

### Requirement: Serve picklist values

`GET object-info/{object}/picklist-values/{recordTypeId}` and its single-field
form SHALL answer the active values of each picklist field the caller can
read.

- **Record types.** The master id and every existing record type of the object
  SHALL answer 200, also one the caller isn't assigned; every record type
  SHALL get the field's active values (D99-36, G99-09).
- **Unknown ids.** An unknown record type id, another object's and another
  tenant's SHALL answer 404; a malformed one SHALL answer 400 (D99-07).
- **Dependencies.** Every field SHALL be answered as independent:
  `controllerValues` `{}` and `validFor` `[]` (D99-37, G99-10).

#### Scenario: unassigned record type

- **WHEN** the caller asks for the picklist values of a record type that
  exists on the object but isn't assigned to the caller
- **THEN** the answer is 200 with the field's active values.

#### Scenario: malformed record type id

- **WHEN** the record type id has the wrong length
- **THEN** the answer is 400 `ILLEGAL_QUERY_PARAMETER_VALUE`, and REST's
  `describe/layouts` with the same id still answers 404.

### Requirement: Serve layouts

`GET layout/{object}` SHALL answer the caller's `Full` layout in `View`, `Edit`
or `Create` mode (D99-38).

- **Modes.** `View` SHALL use the detail sections, `Edit` and `Create` the edit
  sections. `Edit` SHALL keep read-only items with `editableForUpdate: false`;
  `Create` SHALL leave out only fields that no one can create.
- **Fields.** Only fields the caller can read SHALL appear, in every mode.
- **Refusals.** Another layout type, an unknown mode and a form factor other
  than `Large` SHALL answer 400 (G99-01 to G99-03).

#### Scenario: formula field

- **WHEN** a layout holds a formula field
- **THEN** it appears in `View` and is absent from `Create`.

### Requirement: Read records

`GET records/{id}` and `records/batch/{ids}` SHALL answer Records with the
fields asked for (D99-17).

- **Selection.** At least one of `fields`, `optionalFields` and `layoutTypes`
  SHALL be given, else 400 `INVALID_INPUT` (D99-14). `layoutTypes=Full` SHALL
  add the fields of the caller's layout in each requested mode (D99-15).
- **Paths.** Each path SHALL be checked hop by hop against the caller's
  describe and SHALL have at most 5 hops. A failing path in `fields` SHALL
  answer 400 `INVALID_FIELD`; one in `optionalFields` SHALL be left out
  (D99-11, D99-12).
- **Query.** The read SHALL run through the SOQL engine as the caller, from a
  syntax tree built only from checked paths; no request text SHALL reach query
  text, and no engine message SHALL reach the answer (D99-10).
- **Batch.** A batch SHALL keep the request order, SHALL answer one entry per
  id with `hasErrors`, and SHALL refuse more than 200 ids, or more than 1,000
  entries across `fields` and `optionalFields`, with 400 before any query
  (D99-08, D99-13).
- **Refused options.** `childRelationships`, `pageSize` and
  `layoutTypes=Compact` SHALL answer 400 (D99-16).
- **Caching.** The answer SHALL carry `ETag` and SHALL be 304 for a matching
  `If-None-Match`; a single record's answer SHALL also carry `Last-Modified`
  (D99-22).
- **Recent items.** `updateMru=true` SHALL record a view; without it none
  SHALL be recorded (D99-21).

#### Scenario: relationship path

- **WHEN** a client reads a Contact with `fields=Contact.Account.Name`
- **THEN** the Record's `fields` holds `Account`, whose `value` is a Record
  with `Name`.

#### Scenario: hidden hop in an optional path

- **WHEN** the caller can't read `Account.Owner` and asks for
  `Contact.Account.Owner.Name` in `optionalFields`
- **THEN** the path is absent and the answer is 200; the same path in
  `fields` answers 400.

#### Scenario: two objects in a batch

- **WHEN** a batch holds an Account and a Contact with
  `fields=Account.Name,Contact.LastName`
- **THEN** each entry holds only the field of its own object.

### Requirement: Write records

`POST records`, `PATCH records/{id}` and `DELETE records/{id}` SHALL create,
update and delete one record (D99-03, D99-23).

- **Answers.** Create SHALL answer 201 and update 200 with the saved Record and
  the fields of the caller's `Full` layout in `View` mode, plus the body's
  fields with `includeFieldsInBody=true`; delete SHALL answer 204 (D99-25).
- **Bodies.** `apiName` SHALL be required on create and refused on update.
- **Options.** Assignment rules SHALL run only with `useDefaultRule=true` and
  duplicate rules SHALL allow a save only with `allowSaveOnDuplicate=true`.
  `Sforce-Auto-Assign` and `Sforce-Duplicate-Rule-Header` SHALL be ignored
  (D99-27). `triggerUserEmail` and `triggerOtherEmail` SHALL be accepted and
  ignored (D99-28).
- **Owner change.** When the caller can't read the record after the write,
  `handleOwnerChange=true` SHALL answer 204 and `false` 404, and the write
  SHALL be kept either way (D99-26).
- **Refused options.** `Idempotency-Key`, `If-Match`, `If-None-Match`,
  `If-Modified-Since` and `If-Unmodified-Since` SHALL answer 400 and SHALL
  write nothing (D99-29, D99-30, D99-46).

#### Scenario: auto-assign header

- **WHEN** a Lead is created through the UI API with `Sforce-Auto-Assign: true`
  and without `useDefaultRule`
- **THEN** the caller stays the owner.

#### Scenario: duplicate header

- **WHEN** a duplicate is created under an alert rule with
  `Sforce-Duplicate-Rule-Header: allowSave=true` and without
  `allowSaveOnDuplicate`
- **THEN** the answer is `DUPLICATES_DETECTED` and nothing is saved.

#### Scenario: owner change out of sight

- **WHEN** an update gives the record to an owner whose records the caller
  can't see, with `handleOwnerChange=false`
- **THEN** the answer is 404 and the record exists with the new owner.

#### Scenario: idempotency key

- **WHEN** a create carries an `Idempotency-Key` header
- **THEN** the answer is 400 and no record is created.

### Requirement: Serve record-ui

`GET record-ui/{ids}` SHALL answer the records, their object info and their
layouts in one body (D99-40).

- **Records.** Each record SHALL carry the layout fields and the
  `optionalFields`.
- **Object info.** `objectInfos` SHALL hold the records' objects and the
  targets of their lookups, only where the lookup field and the target object
  are both visible to the caller.
- **Layouts.** `layouts` SHALL be nested by object, record type id, layout type
  and mode. `layoutUserStates` SHALL be `{}` (G99-13).
- **Whole request.** One id the caller can't see SHALL fail the whole request
  with the 404 of an unknown id; more than 200 ids SHALL answer 400.

#### Scenario: hidden lookup target

- **WHEN** a record's lookup points at an object the caller can't read
- **THEN** that object is absent from `objectInfos`.

### Requirement: Hidden looks like missing

A hidden object, record, field, picklist field or record type SHALL give the
status and body that an unknown one gives, on every resource and in every
batch entry, except a field named in a write body (D99-05, G99-15). No error
body of a read, an id check or a lookup SHALL repeat a name or an id from the
request; a refusal by the write path keeps REST's status and body, other than
a 404, which SHALL answer the fixed body (D99-04, D99-47). For a field named
in a write body, REST's message tells a hidden field from an unknown one.
A well-formed id of another tenant SHALL answer as an unknown one, and a
malformed id SHALL answer 400 `ILLEGAL_QUERY_PARAMETER_VALUE` on every resource (D99-06, D99-07).

#### Scenario: hidden record

- **WHEN** the caller reads a record that sharing hides, and an id that
  matches no record
- **THEN** both answers are 404 with byte-equal bodies.

#### Scenario: hidden field

- **WHEN** the caller names a hidden field and an unknown field in `fields`
- **THEN** both answers are 400 `INVALID_FIELD` with byte-equal bodies.

#### Scenario: hidden object in a batch

- **WHEN** an object info batch names a hidden object and an unknown one
- **THEN** their two entries are equal.

#### Scenario: hidden record on a write

- **WHEN** the caller updates or deletes a hidden record and an unknown one
- **THEN** the answers are equal, and nothing is written.

### Requirement: Writes use the write path

Every UI API write SHALL run through the store's create, update and delete in
one transaction, so permissions, hooks, history and sharing apply as on REST
(D99-24).

- A read-only field in a body SHALL be refused as REST refuses it.
- An object the caller may not create SHALL be refused as REST refuses it.
- Each write SHALL leave a history row as a REST write does.
- The answer SHALL be read after the write commits, in a new transaction, as
  the caller (D99-26).

#### Scenario: history

- **WHEN** a record is created, updated and deleted through the UI API
- **THEN** each write leaves the history row a REST write leaves.

#### Scenario: read-only field

- **WHEN** an update sets a field the caller may read but not edit
- **THEN** the write is refused as REST refuses it, and nothing changes.
