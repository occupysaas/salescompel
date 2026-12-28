# Plan 105 — External Services: design

Status: draft, 2026-12-26. Issue [#201](https://github.com/occupysaas/salescompel/issues/201).
Builds on Plan 104 ([design](2026-12-24-plan-104-named-credentials-callouts-design.md),
[record](../../compat/plan-104-named-credentials-callouts.md)). The flow HTTP
Callout action moved here from Plan 104 (maintainer, 2026-12-25; D104-40,
G104-15).

## Why

External Services turn an OpenAPI document into flow actions. Orgs that use
them can't move until their registrations deploy and their actions run. A
registration deployed today falls through to the stored-component path
(`metadeploy/stored.go`): it is kept as raw bytes, nothing checks it, and a
flow that calls one of its actions can't be activated (`flow/compile_calls.go`
accepts only `emailSimple`). The callout runtime from Plan 104 exists, but
nothing calls it.

## Goals

- `ExternalServiceRegistration` deploys, retrieves and deletes through the
  Metadata API and is managed in Setup, bound to a Named Credential.
- OpenAPI 2.0 and 3.0 input, as JSON or YAML, is converted to an equivalent
  OpenAPI 3.2 document. That document is what the server stores, serves and
  runs. The original is kept beside it. A construct that can't be converted
  without changing behavior blocks the registration by name.
- Each active operation is an invocable flow action. Its inputs and outputs are
  typed by Apex-defined types that the registration generates.
- The flow HTTP Callout: a registration with one operation, typed from sample
  JSON, created in Setup or deployed, whose action faults on a status of 300
  or more.
- A callout runs only when its transaction has no uncommitted work (S11), so
  it never follows a write in the same transaction, and no database
  transaction is open while it waits. One budget is shared per interview.

## Not in this plan

- **Excluded by the Director (2026-12-26),** who chose the core subset and
  refusing the rest by name:
  - `allOf`, `oneOf`, `anyOf` and `discriminator`;
  - callbacks and asynchronous operations (Apex only in Salesforce);
  - binary bodies (`format: binary`, `type: file`, `application/octet-stream`)
    and file upload or download;
  - the "any type" schema `{}`.
  Each is refused on deploy and in Setup with a message that names the
  construct and its location, and each is a gap in the record.
- **Out for other reasons:**
  - Apex use of External Services (roadmap item 6; Plan 119 and later).
  - Agent, bot and OmniStudio actions.
  - MuleSoft, Anypoint, Heroku and the other `registrationProviderType`
    sources except `Custom`, `Standard` and `SchemaInferred`.
  - `schemaUrl` and `schemaAbsoluteUrl` registrations without an inline
    `schema`: the server would have to fetch the document over the network.
  - The REST `actions` resources for external service actions.
  - The Flow Builder canvas (SalesCompel has none).
  - The Transform element.
  - `flowTransactionModel` `NewTransaction` (already refused).
  - The Pause element in autolaunched flows.

## Sources

Public Salesforce documentation, read 2026-12-26 with headless Chrome (the
pages showed API 69.0). The record gets the full URLs. Help ids are under
`https://help.salesforce.com/s/articleView?type=5&id=platform.<id>.htm`.

| Id | Source | What it settles |
| --- | --- | --- |
| S1 | Metadata API `ExternalServiceRegistration` | Fields, values, suffix `.externalServiceRegistration`, folder `externalServiceRegistrations`, `ExternalServiceOperation` (`name`, `active`), `systemVersion` 1–9, `serviceBinding` |
| S2 | `external_services_intro_openapi_2_3_support` | 2.0 and 3.0, JSON or YAML; nested objects become Apex-defined types; arrays become lists; `additionalProperties` becomes a map; header and form parameters; media types; `not` and server variables unsupported |
| S3 | `external_services_examples_openapi_3_0` | Type names `ExternalService__<Service>_<Schema>` and `..._<operation>_OUT_<code>_<property>`; the 255-character limit; header parameters; form bodies; enums |
| S4 | `external_services_schema_def_limits` | 700 registrations; 10 MB JSON, 3 MB YAML; 3,000 active and 10,000 total operations and objects; 400,000 properties |
| S5 | `external_services_schema_def_definition` | Methods GET, PATCH, PUT, POST and DELETE; GET with a request body is an error; request headers yes, response headers no; security, tags and external docs ignored; data types |
| S6 | `external_services_schema_def_operation_output_params` | `responseCode` output; one output per declared status or `default`; with no declared status, `default` is the body as a string; response media types |
| S7 | `external_services_schema_def_apex_class_names`, `..._naming_description` | Operation name from `operationId`, else from method and path; 255-character class names; descriptions cut at 1,333 characters |
| S8 | `external_services_schema_def_apex_reserved_keywords` | Reserved words get the prefix `z0`; invalid characters, `_` and a leading digit are encoded as `x` and their hex code; the wire keeps the original name |
| S9 | `external_services_schema_def_media_type_schema_directives`, `external_services_mime_type_mapping` | Defaults `application/json` for objects and arrays and `text/plain` for primitives; form parameters without a body are sent as `application/x-www-form-urlencoded`; `Accept` header; `+json` suffix; `serviceBinding` mapping |
| S10 | `external_services_schema_def_properties_additional_properties`, `..._null_values`, `external_services_schema_apex_defaults` | Maps as a `properties` field that flows can't read but carry along; untyped `additionalProperties` ignored; nulls allowed in both directions; which `default` wins |
| S11 | `external_services_schema_def_usage_considerations` ("Callouts and Callbacks: Limits and Usage") | No callout while the transaction has uncommitted work ("commit first, then Pause"); 120 s timeout |
| S12 | `external_services_define_named_credential`, `external_services_register_json` | 2.0: Named Credential URL plus `basePath`. 3.0: the server URL's path is appended. Server URLs must be literal. Errors block registration; warnings leave components out; Customize Application. |
| S13 | `external_services_appendix_update_schema` | Which schema changes a re-registration allows |
| S14 | `flow_http_callout`, `..._configure`, `..._considerations`, `..._manage`, `..._update` | One operation from sample JSON; GET, POST, PUT, PATCH and DELETE; path rules; `_IN_body` and `_OUT_2XX` type names; status ≥ 300 goes to the fault path; 15 levels of JSON; no request headers; can't delete while a flow uses it |
| S15 | `external_services_test_actions_in_flow`, `enhanced_external_services_example_create_flow_end_to_end` | Flow variables of type Apex-Defined with class `ExternalService__...`; the output class `..._OUT_200`; a header parameter sent as a header |
| S16 | OpenAPI 2.0, 3.0.3 and 3.2.0 specifications | Conversion rules |

No trial org is authorized. Task 1 therefore marks each claim `documented` or
`assumed` and lists what an observation should check. Below, *(assumed)*
marks a choice the documentation does not settle.

## Approaches

**Original and converted document** (the brief's open decision):

| | Trade-off |
| --- | --- |
| **A. Both in the registration row** (chosen) | The original bytes, their version and format, and the 3.2 document sit in one row. Retrieve returns the original byte for byte, so a Salesforce tool round-trips. The server runs only the 3.2 document. |
| B. Only 3.2, the original regenerated on retrieve | No second copy, but regenerating a 2.0 or 3.0 document is a down-conversion. A Salesforce org rejects 3.2 input. |
| C. Original in `metadata_components` as today, 3.2 in a table | Two places can disagree, and deletes must keep them in step. |

**Running a callout from a flow:**

| | Trade-off |
| --- | --- |
| **A. Segments owned by a driver, only for flows with a callout** (chosen) | Before a callout the driver commits a segment in which the flow wrote nothing, calls out with no connection or lock held, then begins a new segment. It takes the catalog lock again and checks the revision. Only the three entry points that run such flows change. Other flows run exactly as before. |
| B. Keep the transaction open during the callout | Rejected after review. The catalog lock is one global key held by every records transaction, so a callout would stall metadata changes in every organization, and each callout would hold pool connections. |
| C. Serialize the interview and resume it from the queue | Most general, but every element kind would need to round-trip through `run.State`, which today covers screens only. Too large for this plan. |

**YAML** (decided by the Director, 2026-12-26): add `go.yaml.in/yaml/v3`,
the maintained continuation of `gopkg.in/yaml.v3`. It is the plan's only new
module. YAML is decoded to a node tree, keeping document order.
- Anchors and aliases are allowed. Expansion is counted against a node budget
  of 1,000,000 nodes for the whole document *(assumed)*, so an alias can't
  blow it up.
- A tag other than the core schema's, or a duplicate key, refuses the
  document.
- Scalars resolve by YAML 1.2's core schema, so `yes` and `on` are strings
  *(assumed: Salesforce's parser may differ)*.
- A mapping key that isn't a string is written as text, so the status key
  `200:` becomes `"200"`.

## Metadata

**ExternalServiceRegistration** (`externalServiceRegistrations/*.externalServiceRegistration`).

**Fields kept:**
- `label` (required);
- `description`;
- `namedCredential` and `namedCredentialReference`, at least one, naming a
  Named Credential deployed before it or in the same deploy. When both are
  present the reference wins (S1). The reference is resolved as a name
  *(assumed: Salesforce documents it as an id reference; there are no
  Salesforce ids here)*.
- `schema` (required here, see "Not in this plan");
- `schemaType` (`OpenApi`, or omitted and derived);
- `schemaUploadFileName` and `schemaUploadFileExtension` (stored, no effect);
- `serviceBinding`;
- `status`;
- `operations` (`name`, `active`);
- `registrationProviderType` (`Custom`, `Standard`, `SchemaInferred`, or
  omitted for `Custom`);
- `systemVersion`.

**Fields refused:** `schemaUrl` and `schemaAbsoluteUrl` without a `schema`
(stored with one, no effect); `registrationProvider`,
`registrationProviderAsset`, `catalogedApiVersion`, `serviceName`,
`providerAssetEndpoint` and `serviceDescriptor` when not empty; any other
provider type.

**Rules:**
- `status` `Incomplete` is stored, and its operations are not actions
  *(assumed)*.
- `systemVersion` is stored and retrieved as deployed, default 9. Behavior
  follows version 9 for every value *(assumed: versions 1–8 differ in name
  derivation, charset and the `connection` to `reconnection` encoding of
  version 7; gap)*.
- `serviceBinding` must be JSON of the form `{"compatibleMediaTypes":{...}}`,
  mapping a media type to `application/json`,
  `application/x-www-form-urlencoded` or `text/plain`. Anything else is
  refused.
- An `operations` entry that names no operation of the document is refused
  *(assumed)*.
- An operation the document has but `operations` doesn't list is inactive
  *(assumed: Setup's operation picker)*.

**Deploy order.** The applier ranks after NamedCredential (44) and before
PermissionSet (50) and Flow (70), at 46.

**A deploy runs, in order:**
1. the size, before parsing: 10,000,000 characters of JSON or 3,000,000 of
   YAML (S4; counted in characters, not bytes);
2. parse;
3. conversion;
4. the model;
5. the counts (S4: 700 registrations; 3,000 active and 10,000 total
   operations and objects; 400,000 properties per organization, counted with
   this deploy);
6. the update rules.

The first error fails the component. Warnings (ignored components, S12) are
deploy warnings on a successful component. A failure names the construct and
its JSON pointer and never quotes a value.

**Update rules (S13).** A redeploy may:
- add operations, objects, properties and parameters;
- delete an inactive operation, an optional parameter or an optional
  property, and the required items of inactive operations and objects;
- change descriptions, examples and the case of a name;
- change the type of an optional item, and of any item of an inactive
  operation or object.

It is refused when it would:
- delete or deactivate an active operation;
- delete a required parameter of an active operation;
- delete a required property of an active object;
- delete an object that an active operation references;
- change the type of a required item of an active operation or object.

A rename counts as a delete. Changing the Named Credential is allowed
*(assumed: S13 is silent)*.

**Delete.** Refused while any stored flow version names one of the
registration's actions or types (S14). The message names one such flow.
A Named Credential that a registration names can't be deleted either, as
Plan 104 already refuses for External Credentials in use
(`metadeploy/credentials.go`). A destructive deploy deletes flows, then
registrations, then Named Credentials. That keeps the dependencies the
contract asks for.

**Retrieve** is generated from the table:
- the original document in `<schema>`, byte for byte;
- `schemaType` `OpenApi`;
- `operations` sorted by name;
- the other kept fields as stored.

A registration created in Setup has a native 3.2 document as its original. Its
retrieve carries 3.2, which a Salesforce org won't accept (gap).

**Dry run (Plan 44).** `ExternalServiceRegistration` becomes a known type. The
dry run converts each registration and reports its source version, its
blockers by code, and its count of active operations. The contract asks for
the source version.

## Conversion

A new package, `internal/openapi`. It needs no database and does nothing but
convert.

1. **Read.** Find the version: `swagger: "2.0"`, `openapi: "3.0.x"`, or
   `openapi: "3.2.x"` (native). Other versions, 3.1 included, are refused
   *(assumed: Salesforce refuses 3.1 and 3.2; SalesCompel takes native 3.2
   only, so a 3.1 document is refused rather than guessed at)*. JSON is
   decoded keeping key order, refusing duplicate keys, with depth at most 64
   *(assumed)*.

2. **References.** Only local `#/...` references are allowed. An external
   reference is refused. A cycle through named schemas is allowed. A cycle
   that never passes through a named schema is refused.

3. **2.0 to 3.2** (S16):
   - **Servers.** `basePath` becomes `servers[0].url` as a relative path
     (S12). `host` and `schemes` are kept as extension
     `x-salescompel-source-host` for the record, with no effect.
   - **Components.** `definitions`, `parameters` and `responses` move to
     `components`, and every `$ref` is rewritten: `#/definitions/` to
     `#/components/schemas/`, and `#/responses/` to
     `#/components/responses/`. A `#/parameters/` reference is rewritten to
     `#/components/parameters/`, or to `#/components/requestBodies/` for a
     body or form parameter.
   - **Non-body parameters.** `type`, `format`, `items`, `enum`, `default`
     and the validation keywords move into `schema`.
   - **Body parameter.** It becomes `requestBody` with the operation's or the
     document's `consumes`. Its `name` is kept as `x-salescompel-body-name`.
     The flow input is still `body` *(assumed: whether Salesforce uses the
     name is an observation item)*.
   - **Form parameters.** `formData` parameters become an
     `application/x-www-form-urlencoded` request body. `multipart/form-data`
     and `type: file` are refused (binary).
   - **Media types.** `produces` becomes each response's `content`. A missing
     `consumes` or `produces` takes S9's defaults: `application/json` for an
     object or array schema, `text/plain` for a primitive.
   - **Arrays in parameters.** A missing `collectionFormat` is `csv`. `csv`
     becomes `style: form, explode: false` in a query and `style: simple` in
     a path or header. `multi` becomes `style: form, explode: true` (query or
     form only). `ssv` and `pipes` become `spaceDelimited` and
     `pipeDelimited` (query only). Any other placement, and `tsv`, has no
     3.x equivalent and is refused.
   - **Exclusive bounds.** Boolean `exclusiveMinimum` and `exclusiveMaximum`
     (draft 4) become numbers.
   - **Nullable.** `x-nullable: true` becomes a `null` type member, as
     `nullable` does below.
   - `allowEmptyValue` is kept.

4. **3.0 to 3.2:**
   - **Nullable.** `nullable: true` becomes a `null` member of `type`, and
     `null` is added to an `enum`.
   - **Exclusive bounds.** Boolean `exclusiveMinimum` and `exclusiveMaximum`
     become numbers.
   - `example` is kept.
   - **Keys beside a `$ref`** are dropped, since 3.0 ignores them. This is
     recorded as a conversion note, not a blocker.
   - **Server URLs.** A server URL with a variable is refused. Salesforce
     accepts one and then fails at run time (S2), so refusing early changes
     no working registration. The contract's `external-server-variables`
     observation stays open. Only the first entry of the document's
     `servers` is used, and others give a warning *(assumed)*. `servers` on a
     path item or an operation is refused *(assumed)*.
   - **Header parameters named `Accept`, `Content-Type` or `Authorization`**
     are ignored with a warning, as OpenAPI 3.x requires. So a document
     can't override the credential's `Authorization`.
   - **A parameter with `content` instead of `schema`** is refused (gap).
   - **Ignored.** Security schemes, tags and external docs are kept and do
     nothing (S5).

   **Native 3.2 input** is checked against an allowlist of the keywords the
   model knows: the 3.0 vocabulary plus a `type` array of one type and
   `null`, and `$ref`. Anything else is refused by name, including:
   - several non-null types;
   - `const`, `prefixItems`, `if`/`then`/`else`, `$defs` and
     `unevaluated*`;
   - the `query` method and `additionalOperations`.

5. **Blocked**, each with a code and a JSON pointer:
   - the Director's exclusions: composition, discriminator, callbacks,
     binary, and any type, meaning a schema left with no type after
     resolution, not only `{}`;
   - the `not` keyword;
   - `tsv`;
   - cookie parameters *(assumed: not listed as supported)*;
   - a GET with a request body (S5; HTTP Callout allows a DELETE body);
   - nested anonymous arrays used where a flow can't hold them (S5 says
     Flow can't use `List<List<T>>`; the registration keeps them and the
     flow compiler refuses them);
   - a type name over 255 characters (S7);
   - a media type that is neither supported nor mapped by `serviceBinding`
     (S9: such a directive invalidates the registration).

6. **Result.** The 3.2 document is canonical JSON, with `openapi: 3.2.0`, the
   original `info`, and the document order kept. It comes with a list of
   conversion notes (what moved where) that Setup shows.

Equivalence, which the contract asks for, is shown by fixture pairs. The same
API, written once in 2.0 and once in 3.0, in JSON and in YAML, must produce
the same model (next section): operation names, parameters, types, media
types and outputs.

## Model

A model is derived from the 3.2 document. It is a pure function, cached by
organization, registration id and revision.

- **Operations.** Each `(path, method)` with GET, PATCH, PUT, POST or DELETE
  becomes an operation. Others are ignored with a warning *(assumed)*.
  - The name is `operationId`, else derived from method and path *(assumed:
    the method in lower case followed by each path segment, encoded as
    below)*.
  - Names must be unique ignoring case *(assumed)*.
- **Inputs.**
  - Path, query and header parameters, each with its type, `required` and
    default.
  - The request body as input `body`.
  - Form parameters as separate inputs (S9).
- **Outputs.**
  - `responseCode` (Integer).
  - One output per declared status code, range (`2XX`) or `default`, typed
    from its schema.
  - With no declared status, `default` as String (S6).
- **Types.**
  - A named schema is `ExternalService__<Registration>_<Schema>`.
  - An inline object is
    `ExternalService__<Registration>_<operation>_<IN|OUT>_<code or body>[_<property>...]`
    (S3, S14).
  - Properties keep their wire names. Flow names are encoded (S8):
    characters that aren't valid in an identifier, `_` and a leading digit
    become `x` and their hex code, and an Apex reserved word gets the prefix
    `z0`. The reserved word list comes from the Apex Developer Guide (Task 1;
    gap until read).
- **Data types.**

  | OpenAPI | Flow |
  | --- | --- |
  | `string` | String |
  | `string` with `format: date` or `date-time` | Date, DateTime |
  | `integer`, with or without `int32` or `int64` | Number with scale 0 |
  | `number` | Number |
  | `boolean` | Boolean |
  | an enum | its base type (S14; `systemVersion` 9 adds enum support, which needs observation) |
  | an array | a collection, recursing into the element type |
  | an object | its Apex-defined type |
  | `additionalProperties` with a schema | the map field `properties` (S10): flows can't read it, but it is carried in values and sent back unchanged |

  Untyped `additionalProperties` are ignored with a warning.

- **Defaults** follow S10: for 2.0, the property's default; for 3.0, the
  outermost one. A default whose type doesn't match is ignored.
- **Nulls** are allowed anywhere, in both directions (S10).

## Flow

**Apex-defined values.** `internal/flow/value` gains a kind for Apex-defined
types.
- Its `Type.Object` is the class name.
- A value is an ordered set of fields, each typed by the model, with
  collections and nested types. `Encode`/`Decode`, `Wire` and the interview
  byte limit cover it.
- Flow resources: a variable with `dataType` `Apex` and `apexClass`, single
  or collection.
- `internal/formula` gets field typing for these values through the flow's
  formula resources, so a formula sees `{!var.field}` with its type.

**Where the values can be used:**
- references `{!var.field}` and `{!var.a.b}` in formulas, conditions, text
  templates and assignments;
- assignment of a whole value of the same class, and of a field;
- loops over a collection;
- `IsNull` and `IsBlank`;
- collection operators (add, count).

**Refused at activation**, through the existing `CodeUnsupportedOption` path:
- a class name that no registration defines, or a field the class lacks;
- a reference to the map field (it can be passed along, S10);
- a field of a nested anonymous array type (S5);
- an Apex-defined variable marked as a flow input or output. REST
  describe and invoke have no shape for one; this is a gap.

**Actions.** `actionType` `externalService`, and `actionName`
`<Registration>.<operation>` *(assumed: the metadata form is not on the pages
read; Task 1 lists it for observation)*.

- **Inputs** by name, as the model lists them. A required input with no value
  fails activation. Unknown names are refused rather than skipped.
- **Outputs.** `outputParameters` bind `responseCode` and the status outputs.
  `storeOutputAutomatically` declares the outputs under the element name,
  through the same machinery as subflows. The reference grammar
  (`compile_calls.go`'s `formulaCallRef`) accepts an output name that starts
  with a digit, as in `{!Call.200}` and `{!Call.2XX}` *(assumed form;
  observation item)*. The outputs get real types instead of `TUnsupported`.

**Registrations in the snapshot.** `flow.Compile` runs on every invocation
(REST, screens, schedules, processes, subflows, triggered lists, interviews),
always from a `metadata.Snapshot`. So the snapshot carries the registration
models (`metadata.Load`), and no call site changes. `internal/metadata` is
safety-critical, so this change gets a `risk-reviewer` pass. A run always
compiles against the current models. When a registration change means a
flow no longer compiles, the run fails as any uncompilable flow does today
("The flow can't run"), and activation would refuse it.

**Wiring.** `serve` and the scheduler worker build one `callout.Runtime` with
`platform.calloutSource` (built in Plan 104, used by nothing yet). They hand
it to the records layer through `records.Automation`, as the flow emailer is
(`records.WithFlowEmailer`). Without one, an External Service action faults
with `CALLOUT_FAILED` ("callouts aren't available in this process").

**Callout graphs and the segment driver.** A graph with an External Service
action is a *callout graph*. Its interviews run alone, each through a segment
driver, on the three paths that start interviews outside a save: REST
invocation, a queued asynchronous or scheduled item, and a screen step.
- **Segment.** The driver owns the transaction. A segment is a records
  transaction opened like `WithTenantTx`: the tenant settings, the shared
  catalog lock, and a records unit.
- **Carried state.** The interview's state stays in memory across segments,
  and so do the unit's limit counters (queries, DML statements and rows).
  The interview therefore has one set of limits, as in one Salesforce
  transaction.
- **Elsewhere.** An External Service action reached outside a segment driver
  faults with `CALLOUT_NOT_AVAILABLE_HERE`. That covers a save unit, a
  process, and a callout subflow called from a flow that isn't a callout
  graph. The last is a gap.
- **No replay.** A callout graph doesn't run inside `RetryChunk`, because
  there is only one interview. A `ChunkError` or a retryable database error
  fails the interview. It is never replayed, so no callout is repeated.
- **Savepoint per segment.** Each segment opens a savepoint around the flow's
  work. On a fault or failure the driver rolls it back, so the flow's
  writes in that segment are undone, as `RetryChunk`'s savepoint does today.
  Then it writes the bookkeeping (failure log, item fail, run deletion) and
  commits. Writes of earlier segments can't exist, because a callout needs
  the written flag clear.

**Entry points.** The driver owns the transaction on each:
- **REST** (`platform/http_flow_actions.go`). The driver sits outside
  `s.within` and refuses to run when the store already has a bound
  transaction (`s.tx`). Each segment reloads the caller's access, the
  catalog and sharing, as `scoped` does, and flushes `Outcomes`. Composite
  doesn't route to actions, so no outer transaction exists there.
- **Screen** (`platform/http_screen_flows.go`, `flow/interviews`). The driver
  lives in the platform handler. `interviews.Start` and `Next` take a way to
  open a segment instead of one transaction.
- **Queued asynchronous and scheduled-path items** (`schedule/paths.go`). The
  chunk's `Within` becomes a loop of segments for a callout graph's item. A
  `process` item never takes the driver path: it reruns its chunk on
  `ErrProcessSourceChanged`, which would repeat callouts. A process that
  launches a callout graph faults instead.
- **Schedule-triggered flows** (`schedule/scheduled.go`). Today one item runs
  up to 200 records per transaction and moves `schedule_offset` in that
  transaction. For a callout graph, the offset moves past each record in
  that interview's last segment. A crash or a lost lease therefore reruns at
  most the record in hand.

**Running an action:**

1. **Pending work.** The unit gets a *written* flag. Every records write,
   `QueueEmail`, an outbox row and the masters queue set it. `resetChunk`
   never clears it, and only a rollback to a savepoint taken before the write
   restores it. Its scope is the segment. If the flag is set, the interview
   faults with `CALLOUT_UNCOMMITTED_WORK`, whose message says that a callout
   can't follow uncommitted work in the same transaction (S11). So a callout
   is allowed before any write and after a callout, but never after a write.
   That matches Salesforce's rule, which in a flow needs a Pause to commit
   (gap: no Pause here).

2. **End the segment.** The flag is clear, so the flow has nothing to commit.
   The driver commits the segment, which releases the connection and the
   catalog lock. The driver's own bookkeeping must survive the commit:
   - **REST.** Nothing to keep.
   - **Queued item.** The item is not locked across the callout. Before each
     callout its lease is renewed to the callout's timeout plus 60 s. The
     final delete or fail checks `lease_owner`, which `deleteItem` doesn't do
     today, and does nothing if the lease was lost.
   - **Screen step.** Before the commit, the interview row is marked busy
     with a step token and an expiry: the callout's deadline plus 60 s. A
     second submit of the same step before the expiry is refused ("step in
     progress"). It neither waits on a lock nor runs the step twice. The last
     segment clears the mark when it saves the step. After a crash or a
     cancelled request, a submit past the expiry, or `Prune`, clears the
     mark, and the step runs again from its saved state.

3. **Call out** with no transaction open and no records connection held. The
   credential is loaded on a small separate pool (as
   `platform/side_pool.go`), bounded by the callout's deadline.
   `callout.Runtime.Do` gives `Load` a context derived from the request's,
   with the callout's deadline added, so a cancelled request also ends the
   read. The secrets are read from the identity database on the shared
   identity pool, not on the side pool.

4. **Begin the next segment.** A new records transaction, with the catalog lock
   taken again. If the catalog revision changed during the callout, the
   driver compiles the graph again from the new snapshot.
   - **Unchanged.** If the graph's fingerprint is the same (its flow version,
     the registration models and the objects and fields it uses), it
     continues.
   - **Changed.** The interview faults with `CALLOUT_CATALOG_CHANGED`
     *(assumed)*. The callout's result is then lost, and the fault message
     says so. An unrelated Setup change in a busy organization therefore
     doesn't fault the interview.
   - **Also changed** *(assumed, stricter)*. A change to any External Service
     registration, used by the graph or not, and a change to the caller's
     access (permissions, profile, currency, time zone, sharing) fault the
     interview the same way: a subflow's registrations are not in the
     graph's fingerprint, and the interview's records transaction keeps the
     access of its first segment.

   A metadata deploy never waits on a callout. The interview keeps the catalog
   of its first segment *(assumed; gap)*: the metadata of objects outside the
   graph's fingerprint, and the record-triggered flows cached with that
   catalog, are read as they were before the callout.

5. **Request.** Built from the model:
   - Path parameters are substituted and percent-encoded per segment. Plan
     104's path check refuses `%2F`, `%40`, `%25`, a raw `@` and `.` or `..`
     segments. So a value such as `a/b`, an e-mail address or `50%` faults
     with `CALLOUT_INVALID_PARAMETER`, which names the parameter but not the
     value *(assumed; Salesforce's handling is an observation item)*.
   - Query parameters are written with their style and explode.
   - Header parameters go through Plan 104's header rules.
   - The body is JSON (wire names), form or text.
   - The URL is `callout:<NamedCredential>` + the server's path + the
     operation's path (S12).
   - `Accept` comes from the response media types, and `Content-Type` from
     the request media type, with `serviceBinding` applied (S9).

   The request goes through `callout.Runtime.Do` with the flow's budget and
   the running user. **Verbatim.** `Call` gains an option, set for External
   Services, that sends generated headers and bodies as they are. Flow data
   that contains `{!$Credential...}` is never expanded and never makes the
   callout fail, whatever `allowMergeFieldsInHeader` and
   `allowMergeFieldsInBody` say. Record data then can't pull a secret into a
   request *(assumed: whether Salesforce expands merge fields in External
   Service requests is an observation item)*. The credential's own header
   formulas still run. A test sends the value `{!$Credential.Password}` and
   finds it unchanged on the wire.

6. **Response.**
   - `responseCode` is set.
   - A status that matches a declared code, then a declared range, then
     `default`, fills that output. A JSON body is decoded into the declared
     type: unknown properties are ignored, and a type mismatch faults,
     naming the property *(assumed)*. A text body fills a String output.
   - A status that matches nothing faults with a message naming the
     operation and the status *(assumed; S6 does not say)*.
   - For a `SchemaInferred` registration (HTTP Callout), any status of 300
     or more faults (S14).
   - A callout error (address, timeout, size, limit, access, configuration)
     faults with `CALLOUT_FAILED` and the runtime's message, which never
     holds a query string, header or body (Plan 104).
   - With no fault connector, a fault fails the interview, as for other
     actions.

**Budget and limits** (G104-15):
- **One `callout.Budget` per interview:** at most 100 callouts and 120 s in
  total, the documented per-transaction limits. An interview of a callout
  graph is one logical transaction, and its subflows share its budget.
- **A REST request** with many inputs runs its interviews one after another.
  It shares one budget across them as well, so the request can't wait on more
  than 120 s of callouts. Its interviews lose today's batched queries:
  each runs its own Get Records, under its own limits *(documented in the
  record as a difference: Salesforce would batch them in one transaction)*.
- **Concurrency.** The per-organization limit of 20 concurrent callouts
  stays. A new process-wide limit of 64 callouts in flight bounds memory:
  12 MiB in and out each *(assumed)*. No callout holds a records connection,
  so neither limit depends on the pool. A callout waits for a slot within its
  own deadline, and fails with the limit error if none comes. This changes
  Plan 104's `internal/callout`: one more limiter beside `PerTenant`.
- Callouts of one interview run one after another.

**Where callouts can run:**

| Context | Transaction today | With this plan |
| --- | --- | --- |
| Record-triggered, immediate path | Save unit | Always faults (no segment driver; the save is uncommitted work) |
| Before-save flows | Save unit | Refused at activation (actions aren't allowed there) |
| Asynchronous path, scheduled paths | One records transaction per chunk | A callout graph's items run one per segment driver. Other flows are unchanged. |
| Schedule-triggered flows | Per chunk | As the asynchronous path |
| Autolaunched flows invoked through REST | One transaction per request | A callout graph's inputs run one after another, each through the segment driver |
| Screen flows | One transaction per step | A step of a callout graph runs through the segment driver |
| Processes and workflow launching flows | Save unit | Fault (no segment driver) |

A crash after a callout and before the commit re-runs a queued item, and its
callout with it. Asynchronous callouts are therefore at least once *(assumed:
Salesforce documents no delivery guarantee)*. The record says so.

**Running user.** The principal check (Plan 104) uses the interview's running
user:
- the requesting user for REST and screen flows;
- the queued `run_as` user, else the deployer, for asynchronous and
  scheduled work, as today.

## HTTP Callout

A `SchemaInferred` registration has one operation and a 3.2 document built
from:
- a service name (letters and digits, starting with a letter; S14);
- an action label, which may contain spaces;
- a Named Credential;
- a method (GET, POST, PUT, PATCH, DELETE);
- a path (starting with `/`, no `?`, letters, digits, `_`, `/` and `{}`
  variables);
- query parameters (name, type, required);
- a sample request body (POST, PUT, PATCH, DELETE);
- a sample response body.

**Inference** (pure, table-tested):
- a JSON object becomes an object type;
- an array becomes a list of its first element's type, and mixed element
  types are refused (S14);
- a string becomes String;
- an integer becomes Integer, and a number with a fraction or exponent
  becomes Double, never long or float (S14);
- `true` and `false` become Boolean;
- `null` becomes String *(assumed)*;
- `""` as the whole body is refused (S14: use `{}` or `[]`);
- depth is at most 15 (S14).

The admin may change a field's type before saving, among the types above.
Types are named `ExternalService__<Registration>_<label>_IN_body` and
`..._OUT_2XX`, with spaces in the label encoded as `x20` (S14). The pages
show the class names with and without the `ExternalService__` prefix; the
prefix is used here for one rule across registrations *(assumed)*. The
response output is `2XX`. A status of 300 or more faults.

Created in Setup (below) or deployed as metadata; both are stored the same
way.

## Setup

**External Services**, a page under Setup, with create, edit and delete in
modals (`docs/ui-ux.md`):
- **List:** name, label, Named Credential, source version, active operation
  count, status.
- **Detail:**
  - operations, each with an active switch (subject to the update rules) and
    its inputs, outputs and types;
  - the conversion notes and warnings;
  - downloads of the original and the 3.2 document.
- **New External Service:** name, label, description, Named Credential, a text
  area for JSON or YAML, and a media type mapping step that is shown only
  when the document needs one (S9). Validation shows each error and warning
  with its location (S12). Then operations are picked.
- **New HTTP Callout:** the form from the previous section with an inferred
  type preview. **Edit HTTP Callout:** the same form, subject to the update
  rules.
- **Delete** is refused while a flow uses the registration (S14).

**Access.** Viewing and changing registrations needs ModifyAllData, as for
credentials (G104-14: Customize Application doesn't exist here).

**Endpoints** under `candidate/externalServices`:
- list and create;
- `{name}`: get, update, delete;
- `{name}/document` (the 3.2 document) and `{name}/source` (the original);
- `validate` and `httpCallout/infer`: no side effects.

Request bodies are capped at the document limit plus a margin (12 MB) before
they are read.

Each is in `api/candidate-openapi.yaml` with `x-source` pointing at the
record. Strings go in every locale catalog. Setup writes bump
`sc_setup.revisions` and the registration's revision.

## Data

One forward-only migration, numbered at merge.

- **`sc_setup.external_service_registrations`:**
  - tenant, id, name, label, description;
  - the Named Credential name (resolved at callout time, like Plan 104's
    principals, so a deploy has no cycle);
  - status, provider type, system version, service binding;
  - source bytes, source version (`2.0`, `3.0.x` or `3.2.x`) and source
    format (`json` or `yaml`);
  - the 3.2 document as canonical JSON text (`text`, not `jsonb`, which would
    lose the key order);
  - conversion notes;
  - the stored-only fields;
  - revision, created and changed by and at.
- **`sc_setup.external_service_operations`:** tenant, registration id, name,
  active.

Both tables:
- have row-level security enabled and forced, with the `tenant_isolation`
  policy;
- grant the records role SELECT, INSERT, UPDATE and DELETE;
- appear in the privilege matrix (`platform/runtime_privileges.go`), which is
  safety-critical;
- have a tenant-isolation test;
- cascade deletes from the registration.

Rows of type `ExternalServiceRegistration` already in
`sc_setup.metadata_components` are converted once by the metadata worker
after the migration, like Plan 104's credentials:
- a document that converts becomes a row;
- one that doesn't stays where it is and is reported in the worker's log and
  the dry run, never dropped.

The upgrade test covers both.

## Security review

| Threat | Control | Test |
| --- | --- | --- |
| A YAML or JSON document exhausts memory or CPU | Size limit before parsing, also on the Setup endpoints' request bodies; a node budget that counts alias expansion; no custom tags; duplicate keys refused; depth limit; reference cycles checked | An alias bomb, a deep nest, a document one character over the limit, a duplicate key, a reference cycle |
| A document points the callout at another host | Only the Named Credential's host; the server URL contributes only its path; path parameters encoded per segment; values Plan 104's path check refuses fault with `CALLOUT_INVALID_PARAMETER` | Parameter values with `../`, `%2F`, `?`, `#`, `@` and `//`: each either stays inside its segment or faults |
| Header injection through a header parameter | Plan 104's header rules apply to every generated header | CRLF and `Host` as header parameter values |
| A response exhausts memory | 12 MiB per response (Plan 104); the process-wide limit; JSON decoded with a depth limit into the declared type only | An oversized body; a deep body; a process at the limit |
| A callout holds the database or stalls other organizations | No transaction, lock or records connection held during a callout; the credential loads on a separate small pool under the deadline | A listener that blocks while the test runs a metadata change and checks that no transaction of the tenant is open |
| A stale graph runs after a deploy | The catalog lock is taken again after the callout; the graph is compiled again and its fingerprint compared | A deploy during a callout: a change to the graph faults the interview with `CALLOUT_CATALOG_CHANGED`, other changes don't |
| A queued item or a screen step runs twice | Lease renewed before each callout; delete and fail check `lease_owner`; a busy mark on the interview row | A clock moved past the old lease; a second submit during a callout is refused |
| A callout repeats a write, or follows one | The written flag; no savepoint replay for callout graphs; asynchronous items at least once, documented | A write then a callout faults; a `ChunkError` after a callout sends no second request |
| Flow data pulls a secret into a request | Generated headers and bodies are sent verbatim, never merge-field expanded | `{!$Credential.Password}` as a value arrives unchanged |
| Another organization's registration or model is used | Row-level security; model cache keyed by organization and id | Two organizations with the same names |
| A user without access to the principal calls out | Plan 104's principal check per callout, for the running user | Users with and without access, from REST and from the asynchronous path |
| A secret reaches the document or an error | Registrations hold no secrets; errors never quote values, bodies or queries | A known secret header value searched for in errors and logs |

The final diff gets a `risk-reviewer` pass. The reviewer reads the `go.mod`
change, the privilege matrix, the `metadata.Snapshot` change and the callout
limiter with particular care.

## Tests

- **No database, with `t.Parallel()`:**
  - conversion: one small document per construct, in 2.0, 3.0 and 3.2, JSON
    and YAML, including every blocker and note;
  - the model: names, encoding, types, defaults, outputs;
  - the update rules, as a diff of two models (one database subtest on
    redeploy);
  - request building and response mapping against a TLS listener;
  - HTTP Callout inference;
  - Apex-defined values (encode, decode, wire, references).
- **Fixture pairs** for equivalence:
  - the existing `compat/fixtures/openapi/external-service.{json,yaml}`
    (3.0);
  - a new 2.0 form of the same API;
  - `einstein-bot-v5.yaml` as a large real 3.0 document that must convert,
    or be blocked by name.
- **Database, few requests on one tenant:**
  - deploy, retrieve and delete;
  - the refusals;
  - a delete refused while a flow uses the registration;
  - Setup endpoints;
  - the worker's conversion;
  - isolation and upgrade.
- **Flow:**
  - one REST-invoked flow and one asynchronous path, each calling a listener
    once;
  - faults for uncommitted work, on each path of the table, an undeclared
    status, a status ≥ 300 for HTTP Callout, an unusable path parameter, and
    a callout error;
  - the written flag: set by each kind of write (records write, email,
    outbox, masters), kept across `resetChunk`, restored by a rollback;
  - a `ChunkError` after a callout: the interview fails and no second request
    arrives;
  - a lease that would have lapsed during a callout;
  - a screen step submitted twice while its callout runs: the second is
    refused;
  - a metadata deploy during a callout: it completes, and the interview
    faults with `CALLOUT_CATALOG_CHANGED` when the change touches the graph,
    and continues when it doesn't;
  - a write, then a fault in the same segment: the write is gone and the
    failure is logged;
  - a busy mark past its expiry is cleared by the next submit and by
    `Prune`;
  - the REST driver refuses to run inside a bound transaction;
  - a schedule-triggered run commits its progress per interview;
  - a `process` item never takes the driver path;
  - a user who loses access to the principal during a callout is refused at
    the next callout, because access is reloaded per segment;
  - no records connection is held during a callout;
  - the budget shared by a REST request, the carried limit counters, and the
    process limit, with a clock passed in;
  - every other flow runs as before: the existing flow tests stay unchanged.

  No test waits for a real timeout.
- **Acceptance:**
  - deploy and retrieve of a registration with an unmodified client in the
    existing metadata steps;
  - one callout journey: a flow invoked over REST calls a local listener that
    the acceptance environment allowlists. This closes Plan 104's open
    journey.
- **Browser:** the Setup page (list, create from a pasted document, HTTP
  Callout, delete refused while in use) in the Playwright suite, run in CI.

## Risks

- **The flow metadata form of the action is assumed**: the `actionType`, the
  `actionName` and the output names. An observation may change the parser,
  not the runtime.
- **The segment driver changes transaction boundaries** for callout graphs:
  three entry points get a second way to run an interview. Every other flow
  runs exactly as before, and the existing flow tests stay unchanged. A
  REST batch of a callout graph loses batched queries (recorded).
- **Apex-defined types touch the flow value core**, which every flow uses. The
  new kind is additive, and the existing value tests stay unchanged.
- **The new module** is the YAML parser. A YAML document is decoded to a
  tree under a node budget, and only the core schema is accepted.
- **Plan size.** Comparable to Plan 104, in one pull request (Director,
  2026-12-26).

## Left to the builder

Package layout, table and column names, the cache, the conversion note
wording, Setup wording and layout, the exact fault messages, and the order of
the Setup steps, within the rules above.
