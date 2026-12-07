# Metadata

## ADDED Requirements

### Requirement: Metadata SOAP endpoint

SalesCompel SHALL serve `POST /services/Soap/m/65.0` with the operations `describeMetadata`, `listMetadata`, `deploy`, `checkDeployStatus`, `retrieve` and `checkRetrieveStatus`, taking the session id from the `SessionHeader`. Problems in a deploy or retrieve SHALL come back inside the result, not as faults. A missing session, an unsupported version, malformed XML, an unknown job id and an unsupported operation SHALL be SOAP faults.

#### Scenario: Version check

- **WHEN** a client posts to `/services/Soap/m/64.0`
- **THEN** the response is the fault `sf:UNSUPPORTED_API_VERSION`.

### Requirement: Metadata access

Deploy, retrieve, describeMetadata and listMetadata SHALL require `PermissionsModifyAllData` and `PermissionsApiEnabled`.

#### Scenario: Non-admin deploy

- **WHEN** a user without Modify All Data deploys
- **THEN** SOAP returns `sf:INSUFFICIENT_ACCESS` and REST returns 403 `INSUFFICIENT_ACCESS`.

### Requirement: Deploy jobs

A deploy SHALL return a job id starting `0Af` with state Queued, and `checkDeployStatus` SHALL report Pending, InProgress and then Succeeded, SucceededPartial or Failed, with `stateDetail` "Processing Type: X" while running. A tenant SHALL see only its own jobs, and a job from another tenant SHALL behave like an unknown id. Jobs SHALL be kept 30 days.

#### Scenario: Deploy status

- **WHEN** a client deploys a valid package and polls `checkDeployStatus` with `includeDetails`
- **THEN** it sees the job through to Succeeded, with a success per component and `package.xml` as a success with an empty type that is not counted in the totals.

### Requirement: Package layouts and limits

A deploy SHALL accept `package.xml` at the zip root (`singlePackage` true) or inside one top folder. A zip over 39 MB compressed, 400 MB uncompressed or 10,000 files, an unsafe or duplicate path, or a missing `package.xml` SHALL fail the whole deploy with status Failed and an `errorMessage`. Only the URL version SHALL be checked; the request `apiVersion` and the `package.xml` version are not.

#### Scenario: Unsafe path

- **WHEN** a zip contains an entry with `..` in its path
- **THEN** the deploy fails with "The deployment package is invalid: <reason>".

### Requirement: Deploy is all or nothing

With `rollbackOnError` true, a failure in any component SHALL give status Failed, `numberComponentsDeployed` 0, every failure listed, and no change to the org. `checkOnly` SHALL validate and change nothing. With `rollbackOnError` false, the components that passed SHALL be applied and the status SHALL be SucceededPartial.

#### Scenario: Failed deploy

- **WHEN** a package has one good field and one field with an invalid type
- **THEN** the deploy fails with "Error parsing file: 'NotARealType' is not a valid value for the enum 'FieldType'" on the parent CustomObject with line and column, and the good field does not exist afterwards.

#### Scenario: Dry run

- **WHEN** a client deploys with `checkOnly`
- **THEN** the result reports the components and the catalog is unchanged.

### Requirement: Applied types

Deploy SHALL apply CustomObject, CustomField, RecordType, Profile, PermissionSet and Layout as described in the compatibility record. A custom field whose type has no column, a formula, and a reference to a standard object or field SalesCompel lacks SHALL be stored and not applied. A reference to a missing custom component SHALL fail.

#### Scenario: Missing custom reference

- **WHEN** a permission set grants a field of a custom object that does not exist
- **THEN** the component fails with "In field: object - no CustomObject named X found".

### Requirement: Stored components

A component of a type SalesCompel does not apply SHALL be stored verbatim, reported as a success whose problem reads "Stored by SalesCompel and returned on retrieve; not applied.", and returned on retrieve.

#### Scenario: Stored component

- **WHEN** a package contains a CustomObjectTranslation
- **THEN** the deploy succeeds, reports the stored text, and a later retrieve returns the same file.

### Requirement: Destructive changes

`destructiveChangesPre.xml`, `destructiveChanges.xml` and `destructiveChangesPost.xml` SHALL delete components. A record type in use, an assigned permission set, a custom profile with users and an assigned layout SHALL NOT be deleted, and standard profiles SHALL never be. Deleting a missing component SHALL be a Warning with success true.

#### Scenario: Record type in use

- **WHEN** a destructive change deletes a record type that a record uses
- **THEN** the component fails with "This record type is in use and can't be deleted".

### Requirement: Retrieve

Retrieve SHALL build the zip from live state merged over each component's remainder, with `fileName` prefixed `unpackaged/` and `package.xml` listed as a Package file. A named member that is missing, or a type not in describeMetadata, SHALL be a `messages` entry and success SHALL stay true. A wildcard on a known type with nothing stored SHALL return nothing and no message.

#### Scenario: Unknown type

- **WHEN** a client retrieves a type SalesCompel does not know
- **THEN** the result is Succeeded with the message "Entity type '<Type>' is not available in this organization".

### Requirement: describeMetadata and listMetadata

describeMetadata SHALL list the applied types, CustomObjectTranslation, Translations and every type the tenant has stored components for, with directory, suffix and child names. listMetadata SHALL return one entry per component, with 1970-01-01 dates and an empty id for standard objects, and an empty response for a type with nothing.

#### Scenario: Empty type

- **WHEN** a client lists a type with no components
- **THEN** the response is empty and the CLI exits 0 with a warning.

### Requirement: REST deploy

`POST /services/data/v65.0/metadata/deployRequest` SHALL take a multipart request with the zip part `file` and the JSON part `entity_content` or `json`, and return 201 with `{id, deployOptions, deployResult, validatedDeployRequestId}`. `GET .../deployRequest/{id}?includeDetails=true` SHALL return the same shape with every nullable key present as null.

#### Scenario: REST deploy

- **WHEN** a client posts a valid zip and polls the id
- **THEN** it receives 201 and then the same result shape as SOAP in JSON.

### Requirement: Source tracking probe

`GET /services/data/v65.0/tooling/sobjects/SourceMember/describe` SHALL keep answering 404 `NOT_FOUND`.

#### Scenario: Source member probe

- **WHEN** the CLI probes SourceMember
- **THEN** it receives 404 and continues without source tracking.

### Requirement: Record type object

`RecordType` SHALL be readable through SOQL, REST and describe with the fields Id, Name, DeveloperName, Description, SobjectType, IsActive, BusinessProcessId, NamespacePrefix and the audit fields, and SHALL NOT be writable through the data API.

#### Scenario: Record type read

- **WHEN** a client queries RecordType after a deploy created one
- **THEN** the row has an id starting `012` and the deployed developer name.

### Requirement: RecordTypeId

An object with at least one record type SHALL expose `RecordTypeId` as a filterable, createable and updateable reference. Omitted on create, it SHALL take the user's default for the object, otherwise stay null. An id that is inactive, belongs to another object or is not visible to the user SHALL fail with 400 `INVALID_CROSS_REFERENCE_KEY` on `RecordTypeId`.

#### Scenario: Invalid record type id

- **WHEN** a client creates a record with a record type of another object
- **THEN** the response is 400 with "Record Type ID: this ID value isn't valid for the user: <id>".

### Requirement: Record type info in describe

Describe SHALL list `recordTypeInfos` with Master (`012000000000000AAA`, `master` true) and every record type of the object, each with `active`, `available`, `defaultRecordTypeMapping`, `developerName`, `name`, `recordTypeId` and `urls.layout`.

#### Scenario: Describe record types

- **WHEN** a client describes an object with a record type
- **THEN** `recordTypeInfos` lists Master and the record type with its layout URL.

### Requirement: Record type in the app

When the user has more than one available record type, the record page SHALL show Record Type and New SHALL first ask which one in a standard modal. With one or none, there SHALL be no question.

#### Scenario: Choose a record type

- **WHEN** a user with two available record types clicks New
- **THEN** a modal asks for the record type before the form opens.
