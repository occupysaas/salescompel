# Spec: external-services

## ADDED Requirements

### Requirement: Deploy, retrieve and delete registrations

`ExternalServiceRegistration` components SHALL be stored in their own tables: one row per registration with its original document, the converted 3.2 document and its conversion notes, and one row per operation with its active flag.

- **Fields.** `label` and `schema` SHALL be required. At least one of `namedCredential` and `namedCredentialReference` SHALL name a Named Credential deployed before or in the same deploy; when both are present the reference SHALL win. `registrationProviderType` SHALL be `Custom`, `Standard`, `SchemaInferred` or absent. `serviceBinding` SHALL be JSON of the form `{"compatibleMediaTypes":{...}}` mapping only to `application/json`, `application/x-www-form-urlencoded` or `text/plain`. `systemVersion` SHALL be stored as deployed, default 9. `schemaType` SHALL be `OpenApi` or absent. `status` SHALL be `Complete` or `Incomplete` in any case.
- **Refusals.** `schemaUrl` or `schemaAbsoluteUrl` without `schema`, a non-empty `registrationProvider`, `registrationProviderAsset`, `catalogedApiVersion`, `serviceName`, `providerAssetEndpoint` or `serviceDescriptor`, another provider type, and an `operations` entry naming no operation of the document SHALL fail the component. A refused component SHALL write nothing.
- **Order.** A deploy SHALL check, in order: the size (10,000,000 characters of JSON or 3,000,000 of YAML), parsing, conversion, the model, the counts (700 registrations; 3,000 active and 10,000 total operations; 3,000 active and 10,000 total objects; 400,000 properties) and the update rules. The first error SHALL fail the component with the construct and its JSON pointer and SHALL NOT quote a value. Registrations SHALL be applied after Named Credentials and before permission sets and flows.
- **Operations.** An operation the document has but `operations` doesn't list SHALL be inactive. A registration with `status` `Incomplete` SHALL have no actions.
- **Retrieve.** A retrieve SHALL return the original document in `<schema>` byte for byte, `schemaType` `OpenApi`, `operations` sorted by name and the other kept fields as stored.
- **Delete.** Deleting a registration SHALL be refused while any stored flow version names one of its actions or types, with a message naming one such flow. Deleting a Named Credential that a registration names SHALL be refused. A destructive deploy SHALL delete flows, then registrations, then Named Credentials.
- **Dry run.** Each registration SHALL be reported with its source version and its count of active operations, or with each blocker by code.
- **Revisions.** Every deploy, delete, conversion and Setup change of a registration SHALL raise the tenant's catalog and setup revisions in the same transaction.
- **Stored rows.** Registrations stored as raw metadata before this change SHALL be converted once per tenant, without the update rules; one that doesn't convert, or that would pass a count limit, SHALL stay, be logged and be reported, never dropped.

#### Scenario: retrieve after deploy

- **WHEN** an admin deploys a registration whose `schema` is an OpenAPI 2.0 YAML document and then retrieves it
- **THEN** the retrieved `<schema>` is the deployed document byte for byte.

#### Scenario: registration in use

- **WHEN** a destructive deploy deletes a registration that a stored flow version calls, without deleting that flow
- **THEN** the component fails with a message that names the flow, and nothing is deleted.

### Requirement: Convert OpenAPI documents to 3.2

OpenAPI 2.0 and 3.0 documents, as JSON or YAML, SHALL be converted to an equivalent OpenAPI 3.2 document; native 3.2 documents SHALL be accepted when they use only the keywords the model knows.

- **Format.** Invalid UTF-8 SHALL be refused before characters are counted. A leading byte order mark SHALL be ignored for parsing and kept in the stored original. A document whose first character after it and whitespace is `{` SHALL be read as JSON and refused if it isn't valid JSON; any other document SHALL be read as YAML.
- **Reading.** JSON and YAML SHALL be decoded keeping key order, refusing duplicate keys, with depth at most 64. YAML SHALL resolve scalars by the YAML 1.2 core schema, refuse other tags, and count alias expansion against a budget of 1,000,000 nodes. Only local references SHALL be allowed; a reference cycle that never passes through a named schema SHALL be refused.
- **Versions.** `swagger: "2.0"`, `openapi: 3.0.x` and `openapi: 3.2.x` SHALL be accepted; any other version, 3.1 included, SHALL be refused.
- **Equivalence.** The same API written in 2.0 and in 3.0, as JSON and as YAML, SHALL give the same operation names, parameters, types, media types and outputs.
- **Blockers.** `allOf`, `oneOf`, `anyOf`, `discriminator`, callbacks, binary bodies, a schema with no type after resolution, `not`, `collectionFormat` `tsv`, cookie parameters, a parameter with `content`, a GET with a request body, a server URL with a variable, `servers` on a path item or operation, a type name over 255 characters, and a media type neither supported nor mapped by `serviceBinding` SHALL block the registration with a code and a JSON pointer, never be dropped silently.
- **Reserved headers.** Header parameters named `Accept`, `Content-Type` or `Authorization` SHALL be ignored with a warning, whatever the input version.
- **Output.** The 3.2 document SHALL be canonical JSON with `openapi: 3.2.0`, the original `info` and document order, and SHALL come with conversion notes.

#### Scenario: an alias bomb

- **WHEN** a YAML document's aliases would expand past the node budget
- **THEN** the registration is refused with the code for the node budget, before the expansion completes.

#### Scenario: a composed schema

- **WHEN** a 3.0 document uses `oneOf` in a response schema
- **THEN** the registration is refused with the composition code and the pointer of that schema.

### Requirement: Derive operations and types

Each `(path, method)` with GET, PATCH, PUT, POST or DELETE SHALL become an operation named by `operationId`, else by its method and path.

- **Names.** Flow names SHALL encode characters invalid in an identifier, `_` and a leading digit as `x` and their hex code, and prefix an Apex reserved word, and `type`, with `z0`; the wire SHALL keep the original names. Operation names, the property names of one object and the input names of one operation SHALL be unique ignoring case; a clash SHALL block the registration.
- **Types.** A named schema SHALL be the type `ExternalService__<Registration>_<Schema>`; an inline object SHALL be named from its operation, direction, status or `body`, and property path. `string`, `date`, `date-time`, `integer`, `number`, `boolean`, enums, arrays, objects and `additionalProperties` with a schema SHALL map to String, Date, DateTime, Number with scale 0, Number, Boolean, the base type, a collection, an Apex-defined type and the map field `properties`.
- **Outputs.** Each operation SHALL have `responseCode`, one output per declared status code, range or `default`, and, with none declared, `default` as String.
- **Updates.** A re-registration SHALL be refused when it would delete or deactivate an active operation, delete a required parameter of an active operation or a required property of an active object, delete an object an active operation references, or change the type of a required item of an active operation or object. A rename SHALL count as a delete.

#### Scenario: a reserved word

- **WHEN** a schema has a property named `class`
- **THEN** its flow name is `z0class` and requests and responses use `class` on the wire.

### Requirement: Manage registrations in Setup

Setup SHALL list, show, create, edit and delete External Services and HTTP Callouts, show conversion notes, warnings and errors with their locations, let an admin choose the active operations, and offer the original and the 3.2 document for download. Each of these SHALL need Modify All Data. Request bodies SHALL be capped at 12 MB before they are read. Downloads of the original and the 3.2 document SHALL be sent as attachments with a fixed content type and `X-Content-Type-Options: nosniff`. A Setup change SHALL convert the document before it takes the exclusive catalog lock, and SHALL check the update rules against the row it re-reads under that lock.

#### Scenario: a document that needs a media type mapping

- **WHEN** an admin pastes a document whose responses use `application/vnd.example+xml`
- **THEN** Setup shows the mapping step, and the registration saves only once that media type is mapped to a supported one.

#### Scenario: a Setup change reaches running flows

- **WHEN** an admin changes a registration's active operations in Setup
- **THEN** the tenant's catalog revision rises, and the next flow compile sees the new model.
