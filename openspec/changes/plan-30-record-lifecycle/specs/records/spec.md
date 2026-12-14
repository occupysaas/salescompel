# Records

## ADDED Requirements

### Requirement: Audit fields

Every record object SHALL have `IsDeleted`, `CreatedDate`, `CreatedById`, `LastModifiedDate`, `LastModifiedById` and `SystemModstamp`, described as not createable, not updateable, filterable, sortable and not nillable, with `CreatedById` and `LastModifiedById` referencing User as `CreatedBy` and `LastModifiedBy`. The write path SHALL set all five on create and the last-modified pair with `SystemModstamp` on update. A request that supplies any of the six on create or update SHALL fail with HTTP 400 `INVALID_FIELD_FOR_INSERT_UPDATE`, message `Unable to create/update fields: <names>. Please check the security settings of this field and verify that it is read/write for your profile or permission set.` and `fields` listing them, and SHALL write nothing. Writes the server makes on the user's behalf SHALL move `SystemModstamp` only. A delete and a SetNull lookup clear SHALL set `LastModifiedDate` and `SystemModstamp` of the affected rows to the delete time.

#### Scenario: Client sets CreatedDate

- **WHEN** a client POSTs an Account with `CreatedDate`
- **THEN** the answer is 400 `INVALID_FIELD_FOR_INSERT_UPDATE` naming `CreatedDate` and no Account is created.

### Requirement: Recycle bin tables

Each table in `sc_records` SHALL have a table of the same name in `sc_bin` with the same columns and `deleted_date`, `deleted_by_id`, `delete_root` and `restore_links`, primary key `(tenant_id, id)`, no foreign keys and no unique indexes. One schema helper SHALL apply every create, add column, drop column, change type and drop of a record table to both tables in one transaction.

#### Scenario: Field added in a deploy

- **WHEN** a deploy adds a field to an object
- **THEN** its live table and its bin table both have the column in the same type.

### Requirement: Delete into the bin

Deleting a record SHALL move it and the rows its delete cascades to into the bin tables with one delete time and `delete_root` the deleted id, then run search removal, share removal and the delete hooks as before. Deleting an Account SHALL cascade to its Contacts, Opportunities and activities. An Account with a closed-won Opportunity SHALL fail with 400 `DELETE_FAILED` and the message in the compatibility record, and an Account with a Case likewise. A deleted record SHALL answer `GET` with 404 `NOT_FOUND`, `PATCH` and `DELETE` with 404 `ENTITY_IS_DELETED`, and a lookup to it on create or update with 400 `ENTITY_IS_DELETED`. No read path other than `queryAll`, `getDeleted` and the Recycle Bin SHALL return a deleted row.

#### Scenario: Account with Contacts

- **WHEN** an Account with two Contacts and an open Opportunity is deleted
- **THEN** all four rows are in the bin with the same delete time, none is returned by SOQL or search, and the Campaign totals have dropped.

### Requirement: Undelete

`undelete` of a bin root SHALL restore the root and the rows deleted with it, set cleared lookups back where the field is still empty, reindex search, run the restore hooks, move `SystemModstamp` and `LastModifiedDate` to now and keep `CreatedDate`. It SHALL fail per id, restoring nothing for that id, for an id not in the bin, a cascaded child alone, a deleted parent, missing access and a unique conflict, with the status codes in the compatibility record. A lookup cleared on delete whose target is no longer live SHALL come back empty and not refuse the restore. Manual shares SHALL NOT be restored.

#### Scenario: Child alone

- **WHEN** a Contact deleted with its Account is undeleted by its own id
- **THEN** that id fails with `UNDELETE_FAILED` and the Contact stays in the bin.

### Requirement: Leaving the bin

`emptyRecycleBin` SHALL remove bin roots and their cascaded rows the user may restore. Bin rows older than 15 days SHALL be purged by `salescompel recyclebin purge` and in each delete transaction for the same tenant, and SHALL be ignored by `queryAll`, `deleted` and restore before they are purged.

#### Scenario: Old row

- **WHEN** a bin row is 16 days old
- **THEN** `queryAll` does not return it and `undelete` of it fails.

### Requirement: queryAll

`GET /queryAll?q=` and `GET /queryAll/{locator}` SHALL run the SOQL over live rows (`IsDeleted false`) and bin rows (`IsDeleted true`) of the base object, with sharing and field permissions applied. `nextRecordsUrl` SHALL be `/services/data/v65.0/query/<locator>-<offset>` and following it SHALL keep the all-rows mode. `IsDeleted=true` in `query` SHALL return no rows. A bad locator SHALL answer 400 `INVALID_QUERY_LOCATOR` `bad id <locator>`; a missing `q` 400 `MALFORMED_QUERY` `A query string has to be specified`.

#### Scenario: Deleted record found

- **WHEN** a deleted Contact is queried by id with `query` and with `queryAll`
- **THEN** `query` returns no rows and `queryAll` returns it with `IsDeleted true`.

### Requirement: updated and deleted

`GET /sobjects/{Object}/updated/?start=&end=` SHALL answer `{"ids", "latestDateCovered"}` and `.../deleted/` SHALL answer `{"deletedRecords": [{"deletedDate", "id"}], "earliestDateAvailable", "latestDateCovered"}`, entries sorted by id, only rows the user can see, deleted rows only in `deleted` and cascaded rows included. Missing `start` or `end` SHALL give 400 `MISSING_ARGUMENT`, an unparsable date 400 `INVALID_DATE_FORMAT`, a `start` more than 30 days back 400 `INVALID_REPLICATION_DATE` `startDate cannot be more than 30 days ago`, and a `start` before `earliestDateAvailable` 400 `INVALID_REPLICATION_DATE` `startDate before org replication enabled date`. `start` not before `end` SHALL give an empty list. `latestDateCovered` SHALL be the smaller of `end` and now cut down to the minute.

#### Scenario: Start too old

- **WHEN** `start` is 40 days ago
- **THEN** the answer is 400 `INVALID_REPLICATION_DATE`.

### Requirement: Partner SOAP endpoint

`POST /services/Soap/u/65.0` SHALL serve `undelete`, `emptyRecycleBin`, `getDeleted` and `getUpdated` for a `SessionHeader` carrying an access token, answering a `result` per id for the first two, and SHALL answer every other operation, a bad session and malformed XML with the faults in the compatibility record.

#### Scenario: Unsupported operation

- **WHEN** a client calls `describeGlobal` on the endpoint
- **THEN** the answer is HTTP 500 with a `soapenv:Client` fault saying the operation is not supported.

### Requirement: IDs

Every place that accepts a record ID SHALL accept the 15-character and the 18-character form, and every response SHALL carry 18 characters.

#### Scenario: Short id

- **WHEN** a client reads, updates and undeletes a record with its 15-character id
- **THEN** each call succeeds and responses carry the 18-character id.

### Requirement: Limits and usage header

`GET /limits` SHALL answer the 65 keys in the compatibility record, each `{"Max", "Remaining"}` (`PermissionSets` with `CreateCustom`), with `DailyApiRequests` counted per tenant per UTC day, its `Max` set by `SALESCOMPEL_DAILY_API_REQUESTS` through `salescompel org set`. Every response to a counted REST or SOAP request SHALL carry `Sforce-Limit-Info: api-usage=<used>/<max>`. What is counted, and the answer when the allowance is passed or counting fails, SHALL be as Plan 48 requires ("Daily API allowance enforced" in `openspec/changes/plan-48-security-review/specs/security-hardening/spec.md`).

#### Scenario: Usage counted

- **WHEN** a client makes three requests
- **THEN** `api-usage` grows by one per request and `/limits` `DailyApiRequests.Remaining` equals `Max` minus the count.

### Requirement: Conditional headers

A record `GET` SHALL send `ETag`, a strong quoted tag that is the base64 of the sha256 of the id, a colon and `SystemModstamp`, and `Last-Modified`. `If-None-Match` matching and `If-Modified-Since` not earlier than the record SHALL answer 304 without a body. `PATCH` SHALL answer 412 `MATCH_PRECONDITION_FAILED` for a mismatched `If-Match` or an `If-None-Match` that matches, 412 `ENTITY_FAILED_IFLASTMODIFIED_ON_UPDATE` for an `If-Unmodified-Since` earlier than the record, and 400 `BAD_HEADER` for an `If-Unmodified-Since` in the future, writing nothing. `DELETE` SHALL ignore all four headers. Describe SHALL answer 304 to a matching `If-None-Match`; `If-Modified-Since` on describe SHALL be ignored because no metadata change time is stored. A present `If-None-Match` SHALL decide alone on `GET`.

#### Scenario: Stale PATCH

- **WHEN** a client PATCHes with an `If-Match` that is not the current tag
- **THEN** the answer is 412 `MATCH_PRECONDITION_FAILED` and the record is unchanged.

### Requirement: Recycle Bin page

The web app SHALL have a Recycle Bin page listing the user's deleted roots (all for Modify All Data) with object, name and deleted date, with Restore and Empty actions that report each per-id failure, and the record delete confirmation SHALL say the record can be restored for 15 days.

#### Scenario: Restore from the page

- **WHEN** a user restores a deleted Account from the page
- **THEN** it and its Contacts are back in normal queries and the page no longer lists it.
