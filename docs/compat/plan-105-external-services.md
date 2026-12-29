# Plan 105 — External Services: sources and decisions

Status: 2026-12-28, Tasks 1 to 32 of
[Plan 105](../superpowers/plans/2026-12-26-plan-105-external-services.md)
are built and merged
([#268](https://github.com/occupysaas/salescompel/pull/268)). The
record was written in Task 1, before any code, and finished in Task 32. The
[spec](../superpowers/specs/2026-12-26-plan-105-external-services-design.md)
holds the design and the plan holds the tasks. This record holds the sources,
the marks, the decisions D105-01 to D105-18 with the spec's own decisions,
the gaps G105-01 to G105-21, the changes met while building and the tests.
Issue [#201](https://github.com/occupysaas/salescompel/issues/201).

Builds on [Plan 104](plan-104-named-credentials-callouts.md) (Named
Credentials and the callout runtime; the flow HTTP Callout moved here, D104-40,
G104-15), [Plan 35](plan-35-metadata-subset.md) (metadata subset), Plan 44
(dry run), Plan 76 (a table-backed metadata type) and the flow plans.

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). The maintainer has authorized
no Salesforce org for this plan, so nothing here is observed. No Salesforce
implementation, CLI, plugin or library source was read.

- `documented`: read in the official document named.
- `assumed`: a SalesCompel choice, or our own reading where the documents
  are silent. Its reason is given.

## How the sources were read

All on 2026-12-26. Every page was opened in a headless browser and its
visible text was saved and searched for the subjects of this plan. The
Metadata API and Apex pages showed "Spring '27 (API version 69.0)", release
preview.

- **Metadata API and Apex pages** on `developer.salesforce.com`: read in full
  where they cover this plan.
- **Help pages** on `help.salesforce.com`: the article body of each, read in
  full. Some further pages of the same help section were read (the External
  Services overview, considerations index, register, asynchronous operations,
  delete, the flow example index, the Apex name example, invoking from Apex,
  the `ExternalServicesSettings` and `RegisteredExternalService` metadata
  types); they add nothing this plan relies on.
- Three pages loaded no article text (the Actions API page for external
  service actions, a flow transaction-control page and an enhanced schema
  support page). They are the basis of nothing here.
- **OpenAPI specifications** (S16): not opened in this fetch. Every claim the
  spec takes from them is marked `assumed` below.
- **Release notes:** see "Release notes". No usable page was found.

## Sources

| Ref | Source | What it says, in our words | Mark |
|---|---|---|---|
| S1 | Metadata API, [ExternalServiceRegistration](https://developer.salesforce.com/docs/atlas.en-us.api_meta.meta/api_meta/meta_externalserviceregistration.htm) | Since API 39.0; files `externalServiceRegistrations/*.externalServiceRegistration`. Fields: `label` (required), `description`, `namedCredential` (by name), `namedCredentialReference` (57.0, by id; wins over `namedCredential` when both are set), `operations` (a list of `ExternalServiceOperation`: `name` and `active`, both required), `schema` (the 2.0 or 3.0 document as JSON or YAML text, optional), `schemaType` (`OpenApi`; derived from the content when absent), `schemaUrl` (a path starting with `/`, relative to the Named Credential), `schemaAbsoluteUrl`, `schemaUploadFileName`, `schemaUploadFileExtension`, `serviceBinding` (53.0, maps unsupported media types to supported ones), `status` (required; the field list spells the values `complete` and `incomplete`, the sample `Complete`), `systemVersion` (55.0, read-only, 1 to 9, see below), `registrationProviderType` (66.0; among others `Custom`, `Standard` and `SchemaInferred`, the last since 57.0 for registrations made by the HTTP Callout), `registrationProvider`, `registrationProviderAsset` (66.0), `catalogedApiVersion` (65.0), `providerAssetEndpoint`, `serviceDescriptor`, `serviceName` (63.0, removed in 65.0). `systemVersion`: 2 limits name lengths, 3 fits developer names into 80 characters, 4 drops the default charset, 5 adds Apex callbacks, 6 adds discriminator mapping, 7 allows property names that start with a digit and turns an invocable input `connection` into `reconnection`, 8 is internal, 9 is current and adds enums. A registration can't be moved to a newer version. `serviceBinding` is JSON `{"compatibleMediaTypes":{"<type>":"<supported type>"}}`; the mapped type governs serialization, the original one the headers. | documented |
| S2 | Help, [OpenAPI 2.0 and 3.0 support](https://help.salesforce.com/s/articleView?id=platform.external_services_intro_openapi_2_3_support.htm&language=en_US&type=5) | 2.0 and 3.0, each as JSON or YAML. Nested objects become dynamic Apex-defined types; named, anonymous and inline arrays become lists (collections in Flow); `additionalProperties` becomes a map in Apex. Header and form parameters are supported. Supported media types: `application/json`, `application/x-www-form-urlencoded`, `text/plain`; others can be mapped. 2.0 `consumes`/`produces` at document and operation level; 3.0 `content`. Any Java-supported character set, UTF-8 by default. Not supported: hyper-schema, the 3.0 `not` keyword, media types such as XML, PNG or PDF, and 3.0 server variables, which register but give broken URLs at run time. | documented |
| S3 | Help, [OpenAPI 3.0 schema examples](https://help.salesforce.com/s/articleView?id=platform.external_services_examples_openapi_3_0.htm&type=5) | A named schema `Phone` of registration `Bank` is `ExternalService__Bank_Phone`; an inline object under a 200 response's property `phones` of operation `getUsers` is `ExternalService__Bank_getUsers_OUT_200_phones`. Derived names must stay under 255 characters; shorten the service name, add an `operationId` or move the object to `components/schemas`. One example lists `ExternalService__BankAtm_getBalance_200` without `OUT_`, the other examples have it. A header parameter appears as a string input and is sent as a header. Form bodies use `application/x-www-form-urlencoded`. Enum parameters and responses are shown. Example 15 accepts `schema: {}` (any type) only with Data 360. | documented |
| S4 | Help, [System limits](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_schema_def_limits.htm), [Track usage and limits](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_manage_usage.htm) | Per org: 700 registrations; a schema of at most 10,000,000 characters of JSON or 3,000,000 of YAML; 3,000 active and 10,000 total operations; 3,000 active and 10,000 total objects; 400,000 object properties; files up to 100 MB. An object is active when an active operation or an active parent uses it. Inactive operations and objects count against the totals. | documented |
| S5 | Help, [Schema definitions](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_schema_def_definition.htm) | Methods GET, PATCH, PUT, POST and DELETE. The page says a GET with an *empty* request body is a validation error (see "What an observation should check"). Every parameter has a name. Request headers yes, response headers no. Form parameters yes. Security, tags and external docs are ignored; the Named Credential's security applies. Types: binary, boolean, date, datetime, double, enum, float, integer, long, string, any type (`{}`), named and nested anonymous objects, named and anonymous lists, `additionalProperties` maps, `allOf`, and in 3.0 `anyOf` and `oneOf` with `discriminator`. Nested anonymous arrays make `List<List<T>>`, which a Flow Apex-defined variable can't hold as a field. | documented |
| S6 | Help, [Operation output parameters](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_schema_def_operation_output_params.htm) | Every operation has the output `responseCode`. A response declared under a status code or `default` gives an output of that name. With no status declared, an output `default` of type String carries the body as text. Response media types: `application/json`, `application/octet-stream`, `application/x-www-form-urlencoded`, `text/plain`. | documented |
| S7 | Help, [Apex class names](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_schema_def_apex_class_names.htm), [Naming and descriptions](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_schema_def_naming_description.htm) | A derived class name has at most 255 characters; developer names at most 80, shortened automatically. The operation name is the `operationId`, else derived from the method and path (the form is not given). Names need valid Apex identifier characters. Descriptions beyond 1,333 characters are cut. | documented |
| S8 | Help, [Apex reserved keywords](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_schema_def_apex_reserved_keywords.htm); Apex Developer Guide, [Reserved keywords](https://developer.salesforce.com/docs/atlas.en-us.apexcode.meta/apexcode/apex_reserved_words.htm) | A schema name equal to a reserved word gets the prefix `z0` (its example: property `type` becomes `z0type`); the wire keeps the original name. Characters that aren't valid in an identifier are written as `x` and their UTF-8 hex code (`5getOpen-bankingV2.2Atms` becomes `x35getOpenx2dbankingV2x2e2Atms`, so a leading digit is encoded too); `_` is encoded as `x5f` because it separates the parts of derived names. The Apex guide lists the reserved words (below). | documented |
| S9 | Help, [Media type directives](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_schema_def_media_type_schema_directives.htm), [Media type mapping](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_mime_type_mapping.htm) | An unsupported media type directive invalidates the registration unless it is mapped. A missing directive defaults to `application/json` for an object or array body and `text/plain` for a primitive. POST, PUT and PATCH without a body parameter send their form parameters as `application/x-www-form-urlencoded`. The `produces` entry, the 3.0 response media type or the default becomes the `Accept` header. A `+json` suffix counts as `application/json`. The mapping is chosen in Setup when the document needs one, or written into `serviceBinding`; the value must stay on one line. | documented |
| S10 | Help, [properties and additionalProperties](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_schema_def_properties_additional_properties.htm), [Null values](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_schema_def_null_values.htm), [Defaults](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_schema_apex_defaults.htm) | Typed `additionalProperties` become one field `properties` of type `Map<String, T>`; an object property type that declares both keeps only one of them; untyped ones (`true`, `false`, `{}`) are ignored. Flow can't read or change a map field but keeps it when the value is assigned to a variable of the same type. Since system version 7 a property may start with a digit (encoded for Flow and Apex). Nulls are accepted in requests and responses for 2.0 and 3.0. Defaults: 2.0 uses the property's own default; 3.0 the outermost; a default whose type doesn't match is dropped; an integer default needs a `format` (`int32` or `int64`) to apply. | documented |
| S11 | Help, [Callouts and callbacks: limits and usage](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_schema_def_usage_considerations.htm) | No External Service callout while the transaction has uncommitted work; a flow must end the transaction (with a Pause element) first. A callout times out after 120 s. Callbacks are Apex only. | documented |
| S12 | Help, [Named Credential for External Services](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_define_named_credential.htm), [Register by pasting the schema](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_register_json.htm) | 2.0: the Named Credential URL followed by `basePath`. 3.0: the server URL's path is appended to the Named Credential URL; the server URL must be literal, a path starting with `/` or an `http`/`https` URL; no server variables. OpenAPI security schemes are ignored. Registering needs Customize Application. Validation errors must be fixed; syntax errors give a line and column; warnings leave the named components out but let the registration complete. | documented |
| S13 | Help, [Schema update support](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_appendix_update_schema.htm) | Allowed: adding operations, objects, properties and parameters; deleting inactive operations, required parameters of inactive operations, optional parameters, required properties of inactive objects and optional properties; changing descriptions, examples and the case of a name; changing the type of an optional item. Refused: deleting active operations, required parameters of active operations, required properties of active objects, objects active operations reference; changing the type of a required item of an active operation or object. A rename is a delete plus an add. | documented |
| S14 | Help, [HTTP Callout](https://help.salesforce.com/s/articleView?id=platform.flow_http_callout.htm&type=5), [Configure](https://help.salesforce.com/s/articleView?id=platform.flow_http_callout_configure.htm&type=5), [Configuring](https://help.salesforce.com/s/articleView?type=5&id=platform.flow_http_callout_configuring.htm), [Considerations](https://help.salesforce.com/s/articleView?id=platform.flow_http_callout_considerations.htm&type=5), [Manage](https://help.salesforce.com/s/articleView?type=5&id=platform.flow_http_callout_manage.htm), [Update](https://help.salesforce.com/s/articleView?type=5&id=platform.flow_http_callout_update.htm) | Flow Builder makes an External Service registration and one invocable action from the form; needs Customize Application. Service name: starts with a letter, letters and digits only. Label: free text. Path: starts with `/`, no `?`, letters, digits, `_`, `/` and `{}` variables of letters, digits and `_`. Query keys with a type and a required flag. A sample request body for POST, PUT, PATCH and DELETE, a sample response for every method, both editable before saving. Class names: the convention is written `ExternalServiceName__HTTP Callout Label_IN_body` and `..._OUT_2XX`; the example is `MyCustomES_Getx20Accounts_IN_body` and `MyCustomES_Getx20Accounts_OUT_2XX` for service `MyCustomES` and label `Get Accounts`, `x20` standing for the space. Lists need one element type; an empty response should be `{}` or `[]`, not `""`; enums are inferred as strings; float and long aren't offered (integer or double instead); no request headers (put them in the credential); a status of 300 or more is an error for the fault path; reserved names are encoded; at most 15 levels of nesting. Edits (path, keys, samples, Named Credential) are made on the External Services page; a registration used by a flow can't be deleted. | documented |
| S15 | Help, [Testing External Services](https://help.salesforce.com/s/articleView?type=5&id=platform.external_services_test_actions_in_flow.htm), [End-to-end example with Flow](https://help.salesforce.com/s/articleView?type=5&id=platform.enhanced_external_services_example_create_flow_end_to_end.htm) | A 2.0 registration with `basePath` `/`, a path parameter and an integer header parameter `pin` calls `callout:<NamedCredential>/<path value>` with `pin` as a header; its 200 output type is `MyAtmExternalService_getBalance_OUT_200` in the `ExternalService` Apex namespace; the Apex test sets `z0type`, the flow test on the same page `type`. In Flow, variables of data type Apex-Defined pick classes such as `ExternalService__BankService_Phone`, single or as a collection; fields are read as `{!WorkPhone.phone}`; the Add operator appends to a collection; the action is found under the External Service type by its operation name. | documented |
| S16 | OpenAPI Specification [2.0](https://spec.openapis.org/oas/v2.0.html), [3.0.3](https://spec.openapis.org/oas/v3.0.3.html), [3.2.0](https://spec.openapis.org/oas/v3.2.0.html) | The conversion rules of the spec ("Conversion" 3 and 4): `collectionFormat` to `style`/`explode`, `nullable` and `x-nullable` to a `null` type, boolean to numeric exclusive bounds, the reserved header names. Not opened in this fetch. | assumed |

### Apex reserved words

The Apex Developer Guide (S8) lists 121 words usable only as keywords. The
model's `z0` rule uses them; Apex identifiers ignore case, so they are matched
in any case *(assumed)*:

```text
abstract activate and any array as asc autonomous begin bigdecimal blob
boolean break bulk by byte case cast catch char class collect commit const
continue currency date datetime decimal default delete desc do double else
end enum exception exit export extends false final finally float for from
global goto group having hint if implements import in inner insert
instanceof int integer interface into join like limit list long loop map
merge new not null nulls number object of on or outer override package
parallel pragma private protected public retrieve return rollback select
set short sObject sort static string super switch synchronized system
testmethod then this throw time transaction trigger true try undelete
update upsert using virtual void webservice when where while
```

The same page names ten special words that are not reserved and may be
identifiers: `after before count excludes first includes last order sharing
with`.

**`type` is not on the list,** yet S8's own example and S15's Apex test encode
`type` as `z0type`. External Services therefore prefixes at least one word
beyond the Apex list; which others is not documented (G105-04, "What an
observation should check").

### HTTP Callout class names (S14)

For the label `Get Accounts` the documented example is
`MyCustomES_Getx20Accounts_IN_body`: a space is `x20`, so `Get Order` gives
`Getx20Order`, as Task 10 expects. The example has no `ExternalService__`
prefix and joins service and label with one `_`, while the written convention
shows `__` there; registrations of S3 and S15 carry the prefix. The spec's
`ExternalService__<Registration>_Getx20Order_IN_body` keeps the prefix
*(assumed)*.

## Release notes

The roadmap dates from 2026-11-04 and the plan from 2026-12-26. No release
note about External Services or the HTTP Callout since API 66.0 (Spring '26)
was read: the one address tried served a "page not found" page. S1 shows
fields and provider types added up to API 67.0, none of them in this plan's
subset. Reading these notes is an observation item.

## Decisions

The Director decided two on 2026-12-26: the YAML module and the core subset
with its exclusions. D105-01 to D105-18 are the plan's. The spec's own
decisions follow in a second table. Three rows were changed while building,
and say so: D105-03 (the cache key), D105-14 (the edit form) and D105-16
(Setup writes). The other changes are under "Changes met while building".

| ID | Decision | Mark | Source or reason |
|---|---|---|---|
| D105-01 | Packages `internal/openapi` (no database), `internal/extsvc` (model, update rules, inference, request and response, tables; imports none of `metadata`, `formula`, `callout`, `flow`), `internal/calloutpath`. Requests are `extsvc.Request{Method, Path, Header, Body}`; values are `any` trees that `flow/run` converts. | assumed | Our design; no import cycle |
| D105-02 | Tables `sc_setup.external_service_registrations` (name unique per tenant ignoring ASCII case; Named Credential by name; `status` (`Complete` or `Incomplete`, accepted in any case because S1 lists the values in lower case while its sample capitalises them, stored capitalised), `provider_type`, `system_version` default 9, `service_binding`; source bytes, version and format; the canonical 3.2 document as `text`; property count; notes; stored-only fields; `revision`) and `sc_setup.external_service_operations` (`active`, cascade); `sc_flow.interviews` gains `busy_token` and `busy_until`. One migration, numbered at merge. | assumed | Fields from S1; our design |
| D105-03 | `LoadSnapshot` reads no document; a process-wide model cache keyed by tenant, registration id, revision and the row's transaction id (`xmin`), bounded at 256 entries and 2,000,000 properties, least recently used first. | assumed | The bound's numbers are ours; the `xmin` keeps a rolled-back write's model from being served (changed while building) |
| D105-04 | Fault codes `CALLOUT_UNCOMMITTED_WORK`, `CALLOUT_NOT_AVAILABLE_HERE`, `CALLOUT_FAILED`, `CALLOUT_INVALID_PARAMETER`, `CALLOUT_CATALOG_CHANGED`, `CALLOUT_UNEXPECTED_STATUS`, `CALLOUT_INVALID_RESPONSE`; the conversion codes listed in the plan. Nested anonymous arrays are no blocker; flow activation refuses such a field. | the ≥ 300 fault of HTTP Callout documented (S14); the nested array limit documented (S5); the codes assumed | Our names |
| D105-05 | Dry run: `external-service-converted` (Supported, Info) with source version and active count; `external-service-blocked` (Unsupported, Blocker) per blocker, as `<code> at <pointer>`. | assumed | The contract asks for the source version |
| D105-06 | Action `actionType` `externalService`, `actionName` `<Registration>.<operation>`; outputs `responseCode`, each declared status, `<n>XX` and `default`; a merge name may have a segment of letters, digits and `_` after a dot, so `{!Call.200}` works. | output names documented (S6, S14 `2XX`); the metadata form and the reference form assumed | Not on the pages read |
| D105-07 | `records.Segments` owns one interview's transactions; only a callout graph ends a segment; holders keep a handle whose transaction is swapped; `Callout` checks the written flag, commits, calls out, begins and reloads, and reports a changed fingerprint. | the rule documented (S11); the mechanism assumed | Approach A of the spec |
| D105-08 | The fingerprint is SHA-256 over the flow version, each used registration's id and revision, and each used object's flags and used field definitions, sorted. | assumed | Our design |
| D105-09 | Invalid UTF-8 is refused before counting; a BOM is ignored for parsing and kept in the source; `{` first means JSON, else YAML; a failed JSON parse is not retried as YAML. | assumed; **differs** from S2 (any Java charset) | The schema reaches us as XML text, already decoded |
| D105-10 | Limits as fields: `openapi.Limits{JSONChars 10,000,000, YAMLChars 3,000,000, Depth 64, Nodes 1,000,000}`, `extsvc.Limits{Registrations 700, ActiveOperations 3000, TotalOperations 10000, ActiveObjects 3000, TotalObjects 10000, Properties 400000}` (S4 counts operations and objects separately; an object is active when an active operation or active parent object uses it), `callout.Limits.InFlight` 64; lowered in tests. | sizes and counts documented (S4); depth, nodes and in-flight assumed | S4; tests use small values |
| D105-11 | The scheduler worker opens the identity pool with the logins-differ check and gets the key ring; without keys an action faults `CALLOUT_FAILED` and reads no secret. | assumed | Asynchronous paths need the credential |
| D105-12 | Only the process-wide limit waits, within the callout's deadline and before the budget starts; the per-tenant limit of 20 fails at once (D104-06). The slot is held until `Response.Release()` (idempotent, nil-safe); the runtime releases the responses the caller never sees. The slot is still held while the next segment opens its transaction and reloads access, because the response it bounds is not read yet; when the records pool is saturated, callouts of other tenants then wait for a slot, as every other request waits for that pool (final review, kept). | assumed | Bounds memory without stalling a tenant |
| D105-13 | Stored rows are converted by the metadata worker and `import load` under the deploy's locks, bump both revisions, skip the update rules, and stay stored and reported when blocked or over a count limit. | assumed | Never drop a customer's registration |
| D105-14 | The HTTP Callout edit form is filled with the stored method, path and query parameters; no sample is stored, so an edit asks for the samples again and infers anew. | S14 documents editing the sample; not storing it assumed | The document holds the inferred types (changed while building Task 30: the form does not rebuild samples from the document) |
| D105-15 | A registration validated in a deploy joins the deploy's snapshot, so a flow in the same bundle compiles against it. | assumed | Rank 46 before Flow 70 |
| D105-16 | Every registration write bumps `sc_catalog.revisions` and `sc_setup.revisions` in its transaction, in the caller (`extsvc` can't import `metadata`). A Setup write converts once with no transaction open, then queues a deploy and waits for the metadata worker, which writes and bumps under the deploy's locks. | assumed | Running flows must see changes; the records login can't write `sc_catalog` (changed while building Task 29) |
| D105-17 | Each callout's timeout is 120 s, capped by the interview budget left. A queued item's lease is renewed to that timeout plus 60 s; the screen busy mark expires at the callout's deadline plus 60 s. | 120 s documented (S11); the 60 s margins assumed | Plan 104's 10 s default would cut documented callouts short |
| D105-18 | Plan 104's path check moves unchanged to `internal/calloutpath`; `callout` and `extsvc` both use it, with no copy. | assumed | One SSRF check |

**The spec's decisions:**

| Spec section | Decision | Mark | Source or reason |
|---|---|---|---|
| Approaches | YAML through `go.yaml.in/yaml/v3`, the plan's only new module. | **Director, 2026-12-26** | |
| Not in this plan | Core subset; `allOf`, `oneOf`, `anyOf`, `discriminator`, callbacks, binary bodies and the any-type schema refused by name (G105-01). | **Director, 2026-12-26**; S5, S2 and S3 document them as supported there | |
| Approaches | Original bytes and the 3.2 document in one row; retrieve returns the original. | assumed | A Salesforce tool round-trips; an org rejects 3.2 |
| Approaches | Callouts only between segments owned by a driver; no transaction during a callout. | rule documented (S11); mechanism assumed | A held transaction would stall every org's metadata changes |
| Approaches | YAML: aliases expanded under a 1,000,000-node budget; tags outside the core schema and duplicate keys refused; YAML 1.2 core scalars (`yes`, `on` stay strings); non-string keys as text. | assumed | Parser safety; Salesforce's parser may differ |
| Metadata | Fields kept: S1's list minus the refused ones; `schema` required. | fields documented (S1); `schema` required assumed | No network fetch of `schemaUrl` |
| Metadata | `namedCredentialReference` wins and is resolved as a name. | the precedence documented (S1); the name assumed | S1 says id; there are no Salesforce ids |
| Metadata | Refused: `schemaUrl`/`schemaAbsoluteUrl` without `schema`; non-empty `registrationProvider`, `registrationProviderAsset`, `catalogedApiVersion`, `serviceName`, `providerAssetEndpoint`, `serviceDescriptor`; provider types other than `Custom`, `Standard`, `SchemaInferred`. | assumed | Outside the subset (G105-02) |
| Metadata | `Incomplete` is stored and gives no actions. | values documented (S1); behavior assumed | S1: not ready to use |
| Metadata | `systemVersion` stored as deployed, default 9, behaving as 9. | values documented (S1); behavior assumed | G105-03 |
| Metadata | `serviceBinding` must map only to the three supported types. | documented (S1, S9) | |
| Metadata | An `operations` entry naming no operation is refused; an operation not listed is inactive. | assumed | Setup's operation picker |
| Metadata | Rank 46; deploy order size, parse, conversion, model, counts, update rules; first error fails the component, by construct and pointer, never a value. | limits documented (S4); order assumed | |
| Metadata | Warnings become deploy warnings on a successful component. | documented (S12) | |
| Metadata | Update rules as S13; changing the Named Credential allowed. | rules documented (S13); credential change assumed | S13 is silent |
| Metadata | Delete refused while a flow uses the registration; a Named Credential a registration names can't be deleted; destructive order flows, registrations, credentials. | the flow guard documented for HTTP Callout (S14), applied to all registrations assumed; the rest assumed | |
| Metadata | Retrieve generated from the table: original `<schema>` byte for byte, `schemaType` `OpenApi`, operations sorted. | assumed | |
| Conversion | Versions `2.0`, `3.0.x`, native `3.2.x`; 3.1 and others refused; JSON depth 64. | 2.0 and 3.0 documented (S1, S2); the rest assumed | |
| Conversion | Local references only; a cycle allowed only through a named schema. | assumed | |
| Conversion | 2.0: `basePath` becomes the server path; `host`/`schemes` kept as an extension; components moved and `$ref`s rewritten; body parameter to `requestBody` with its name as `x-salescompel-body-name` and flow input `body`; form parameters to a form body; `produces` to response content; S9 defaults; `collectionFormat` table; exclusive bounds; `x-nullable`. | `basePath` documented (S12); defaults and form bodies documented (S9); the mapping from S16 assumed; the input name `body` assumed | |
| Conversion | 3.0: `nullable` to a `null` type; exclusive bounds; keys beside `$ref` dropped with a note; server variables refused; only `servers[0]` used; `servers` on a path or operation refused; `Accept`, `Content-Type`, `Authorization` header parameters ignored with a warning; a parameter with `content` refused; security, tags and external docs kept without effect. | server variables unsupported documented (S2, S12); security, tags, docs documented (S5); refusing early, one server, the rest assumed | S16 not opened; G105-11 |
| Conversion | Native 3.2 checked against an allowlist; outside it refused by name. | assumed | |
| Conversion | Blocked: the exclusions; `not`; `tsv`; cookie parameters; GET with a body; type names over 255 characters; unmapped unsupported media types. | `not` documented (S2); 255 documented (S3, S7); media types documented (S9); GET body read from S5's wording (see observations); `tsv`, cookies assumed | |
| Conversion | Canonical JSON, `openapi: 3.2.0`, original `info`, document order, with notes. | assumed | |
| Model | Operations for GET, PATCH, PUT, POST, DELETE; others ignored with a warning; name `operationId`, else lower-case method plus encoded path segments; unique ignoring case. | methods and `operationId` documented (S5, S7); the rest assumed | S7 gives no derived form |
| Model | Inputs: path, query, header parameters; body as `body`; form parameters as separate inputs. Outputs: `responseCode`, each status, range or `default`; none declared: `default` String. | header and form documented (S2, S9, S15); outputs documented (S6); `body` assumed | |
| Model | Types `ExternalService__<Registration>_<Schema>` and `..._<operation>_<IN\|OUT>_<code or body>[_<property>...]`. | documented (S3, S15) | |
| Model | Encoding: invalid characters, `_` and a leading digit to `x<hex>`; reserved words prefixed `z0`. | documented (S8) | |
| Model | Data types: string, date, date-time, integer (Number, scale 0), number, boolean, enum as its base type, arrays, objects, typed `additionalProperties` as `properties`; untyped ignored with a warning; defaults per S10 (an `integer` default counts only when the property has a `format`); nulls allowed. | the OpenAPI types documented (S5, S10); the Flow types and enum as base type assumed | S1: version 9 adds enums; S14: HTTP Callout infers strings |
| Flow | Apex-defined values and variables (`dataType` `Apex`, `apexClass`), field references, assignment, loops, `IsNull`, `IsBlank`, add, count. | variables, collections, field references and Add documented (S15); the rest assumed | |
| Flow | Refused at activation: unknown class or field, the map field, a nested-array field, an Apex variable as flow input or output. | map and nested array documented (S10, S5); the rest assumed | G105-07 |
| Flow | Callout graphs run through the driver on REST, screen and queued paths; elsewhere `CALLOUT_NOT_AVAILABLE_HERE`. | assumed | G105-06 |
| Flow | A callout after a write faults `CALLOUT_UNCOMMITTED_WORK`. | documented (S11) | G105-08 |
| Flow | The segment's transaction also refuses a callout once it holds a transaction id: after a write that was rolled back (a handled fault of a save) or a row lock a save took before it failed. This fails closed. | assumed | |
| Flow | A changed fingerprint after a callout faults `CALLOUT_CATALOG_CHANGED`. | assumed | |
| Flow | Path parameters encoded per segment; a value Plan 104's check refuses faults `CALLOUT_INVALID_PARAMETER`. | assumed | |
| Flow | URL `callout:<NamedCredential>` + server path + operation path. | documented (S12, S15) | |
| Flow | `Accept` and `Content-Type` from the media types, with `serviceBinding`. | documented (S9) | |
| Flow | Generated headers and bodies are sent verbatim, never merge-field expanded. | assumed | Record data must not pull a secret into a request |
| Flow | Response: declared code, then range, then `default`; unknown properties ignored; a type mismatch and an undeclared status fault. | assumed | S6 is silent |
| Flow | One budget per interview: 100 callouts, 120 s; a REST request shares one across its interviews and loses batched queries. | numbers documented (Plan 104 S16); the scope assumed | G105-09 |
| Flow | 20 callouts per tenant, 64 per process, 12 MiB each way. | 20 from D104-36; 64 and its memory bound assumed | |
| Flow | Asynchronous callouts are at least once. | assumed | G105-10 |
| Flow | Running user: the requester for REST and screens; the queued user, else the deployer. | assumed | As Plan 104 |
| HTTP Callout | Form fields, name, path and method rules; depth 15; mixed lists and `""` refused; `2XX` output; ≥ 300 faults. | documented (S14) | |
| HTTP Callout | `null` becomes String; an integer is Integer and a fraction or exponent Double. | S14 documents only that float and long aren't offered; the split and `null` assumed | |
| HTTP Callout | Type names with `x20` for spaces and the `ExternalService__` prefix. | `x20` documented (S14); the prefix assumed | One rule across registrations |
| Setup | External Services page with list, detail, create, edit, HTTP Callout and downloads; ModifyAllData for all of it. | the page documented (S12, S14); ModifyAllData assumed; **differs** from S12, S14 (Customize Application) | G104-14 |
| Setup | Request bodies capped at 12 MB before reading. | assumed | G105-12 |
| Data | Two tables with forced row-level security, records grants, the privilege matrix and a tenant-isolation test; stored rows converted once. | assumed | Project rules |

## Gaps

| ID | Gap |
|---|---|
| G105-01 | Excluded by the Director: `allOf`, `oneOf`, `anyOf`, `discriminator`, callbacks and asynchronous operations, binary bodies and file transfer, the any-type schema. Each is refused by name. |
| G105-02 | Also not built: Apex use of External Services; agent, bot and OmniStudio actions; provider types other than `Custom`, `Standard`, `SchemaInferred`; `schemaUrl` or `schemaAbsoluteUrl` without `schema`; the REST `actions` resources; the Flow Builder canvas; Transform; `NewTransaction`; Pause in autolaunched flows. |
| G105-03 | `systemVersion` 1 to 8 behave as 9 (S1 lists naming, charset and the `connection` encoding of version 7 as differences). |
| G105-04 | Closed 2026-12-26: the Apex reserved word list was read (121 words, above). Still open: External Services also prefixes `type` (S8, S15), which isn't on that list, and no page lists its other extra words. |
| G105-05 | A registration created in Setup retrieves with a 3.2 document, which a Salesforce org rejects. |
| G105-06 | A callout subflow called from a flow that is not a callout graph faults `CALLOUT_NOT_AVAILABLE_HERE`. |
| G105-07 | No Apex-defined flow inputs or outputs over REST describe and invoke. |
| G105-08 | No Pause, so a flow can't call out after a write (S11 asks for a Pause in between). |
| G105-09 | A REST batch of a callout graph runs its interviews one by one and loses batched queries. |
| G105-10 | Asynchronous callouts are at least once: a crash after a callout and before the commit runs it again. |
| G105-11 | Server URLs with variables are refused; Salesforce registers them and fails at run time (S2). |
| G105-12 | Setup request bodies are capped at 12 MB while a JSON document may hold 10,000,000 characters; a multi-byte document under the character limit but over 12 MB is refused by Setup and accepted by a deploy. Also, a Setup write runs as a deploy whose registration file may hold at most 5 MiB of XML, so a Setup document over about 5 MB fails at the deploy although the body cap is 12 MB (met while building Task 29). |
| G105-13 | The web app and the Node client don't handle the 409 `STEP_IN_PROGRESS` answer of a screen flow step that is still calling out (start, next, previous, pause, resume, discard, get): they show it as any other failure. |
| G105-14 | A Setup edit is built from the registration as read when the request arrives, and its deploy carries no expected revision: of two edits at the same time the later one wins and the earlier one's change is lost; two creates of one name are both accepted, the second applied as an update of the first. |
| G105-15 | When no metadata worker answers, a Setup write answers 503 and nothing is stored yet, but its deploy stays queued and is applied when a worker runs. |
| G105-16 | Setup page: Edit External Service doesn't show the stored document (an empty text keeps it); Edit HTTP Callout asks for the samples again, since none is stored (D105-14), and keeps, without showing it, an action label that differs from the registration's (a deployed one: the detail gives each operation's `label`), so a save keeps the operation a flow calls. Where the two labels are equal (every callout made on the page), a new label renames the operation too, and a deployed callout whose operation has no `operationId` takes the label as its new operation name: in both cases a flow that calls the old operation fails, and nothing refuses the save; any 400 answer to a delete is shown as "in use by a flow", the server's `INVALID_FIELD` refusal. |
| G105-17 | Screen steps: the busy mark is renewed before a callout, not after it. A last segment that runs more than about 60 s past the callout's deadline lets a resubmit after the expiry send the callout again (only one result is saved). A run error after a callout leaves the mark set and saves no failure; the mark ends at its expiry. |
| G105-18 | Queued items: an item that called out and then failed is failed for good, not retried (stricter than the plan, so no callout is repeated). Later items of the same group have their lease renewed only to the usual lease from now, so a long interview can let another worker claim them; that claim is counted. |
| G105-19 | A schema object with a property named `properties` and typed `additionalProperties` gives an Apex-defined class with the field `properties` twice; a flow that makes a value of that class fails when it runs. |
| G105-20 | Closed in the final review: a deploy's apply now counts the limits again in its own transaction, so a conversion of stored rows by `import load` between validate and apply can't leave a tenant over a count limit (`TestExternalServiceApplyRechecksCounts`). |
| G105-21 | The model cache (D105-03) assumes that a row's transaction id is not reused while the process runs; a database failover or transaction id wraparound under a running process could serve an old model for one revision. |

## What an observation should check

With an authorized org, these would turn an `assumed` into `observed`:

- The flow metadata form of the action: `actionType`, `actionName`, the
  output names, and whether `{!Call.200}` is the reference form (D105-06).
- Whether a 2.0 body parameter's `name` becomes the flow input name instead
  of `body`.
- Whether merge fields such as `{!$Credential.Password}` in flow data are
  expanded in an External Service request (verbatim sending).
- Enum support of `systemVersion` 9: how an enum input or output looks in a
  flow, and whether version 9 is what a new registration gets.
- Path parameter values with `/`, `@` and `%`: encoded, refused or sent.
- The `servers` interaction with the Named Credential URL
  (`external-servers-vs-named-credential`), several `servers` entries,
  `servers` on a path or operation, and `external-server-variables`.
- YAML 1.1 booleans (`yes`, `on`) and other YAML scalars in a document.
- A status the document doesn't declare: fault, empty outputs or `default`.
- The per-callout timeout of an External Service action, and whether a flow's
  callouts share 120 s in total (D105-17).
- S5's wording: whether a GET *with* a body or one *without* a body is the
  validation error.
- Which words besides `type` get the `z0` prefix (G105-04), and whether the
  match ignores case.
- The case of `status` values a retrieve returns (`Complete` or `complete`)
  and whether a deploy takes both; what an `Incomplete` registration offers.
- Whether an `operations` entry naming no operation is refused, and whether an
  unlisted operation is inactive.
- The derived name of an operation without `operationId`, and a case clash
  between two operation names.
- Methods other than the five (HEAD, OPTIONS, TRACE): ignored or refused.
- Cookie parameters, `collectionFormat` `tsv`, and 3.1 or 3.2 input.
- Changing the Named Credential in a redeploy.
- An integer default without `format` (S10), and a default of the wrong type.
- A response body whose type doesn't match the declared one.
- `null` and number samples in the HTTP Callout (String; Integer or Double)
  and whether its classes carry the `ExternalService__` prefix in metadata.
- Whether an asynchronous callout can run twice after a failure.
- `namedCredentialReference` as a retrieve writes it (an id or a name).
- A document in a character set other than UTF-8 (D105-09).
- The release notes since API 66.0 for External Services, HTTP Callout and
  callout limits.

SalesCompel's own bounds have no Salesforce counterpart to observe: the YAML
node budget, two YAML decodes at once, JSON depth 64, 100 digits in a
number, the canonical document size, Apex-defined values 64 levels deep,
the model cache bound (D105-03), the in-flight limit of 64 with its memory
bound, `CALLOUT_CATALOG_CHANGED`, and the REST batch difference. An org
can only show whether such a document or flow is accepted.

## Changes met while building

Found while building the YAML reader (Task 3).
The first four are our own parser bounds (assumed):
- An octal or hexadecimal integer with more than 64 significant digits is
  refused (`syntax`): converting it to a decimal JSON number costs more than
  linear time.
- Beside the node budget, the document after alias expansion may hold at most
  `JSONChars` characters of map keys and string and number text, counted per
  copy (`nodes`). Quotes, escapes, separators, `true`, `false` and `null` are
  not counted, so this bounds the expansion, not the exact size of the JSON
  written from it.
- The YAML reader checks `YAMLChars` itself (`size`), whoever calls it.
- A pointer in a refusal that is longer than 1,024 bytes is cut at a character
  boundary to at most 1,024 bytes and ends with `…`.

One **differs** from YAML 1.2, which makes a scalar with the non-specific tag
`!` a string (documented, YAML 1.2.2 core schema): here `! 123` resolves as if
it had no tag, because the parser (`go.yaml.in/yaml/v3` v3.0.6) drops that
tag, as its source shows.

From the reader of versions and references (Task 4), assumed:
- A local reference whose target does not exist is refused with its own
  code, `ref-missing` (D105-04 names none for it).
- Every `$ref` key with a string value is a reference, wherever it stands,
  also inside an example: a reference is never left unchecked.
- Besides a cycle that passes no named schema, a loop of references that
  never reaches a schema (`A: {$ref: B}`, `B: {$ref: A}`) is refused
  (`ref-cycle`); so is `#`, the whole document, which contains itself.
- `swagger: 2.0` written as a number (unquoted YAML) is read as `"2.0"`.

From the 2.0 conversion (Task 5), assumed:
- A reference to a place the conversion moves (anything but
  `#/definitions/...`, `#/parameters/<name>` and `#/responses/<name>`, each
  where it may stand) blocks the registration (`ref-target`), so no
  reference can silently point elsewhere.
- Form parameters are inlined into each operation's
  `application/x-www-form-urlencoded` body and not kept as components; a body
  parameter used through `$ref` stays a shared `requestBodies` entry only
  where the operation's media types equal the document's.
- A key outside the 2.0 vocabulary (other than `x-`) blocks (`keyword`).
- At most 1,000 conversion notes are kept; one more note gives the count.

From the model (Task 8), assumed:
- Model warnings are not capped as conversion notes are.
- An inline object inside a shared `components/responses` entry gets one type
  per operation that uses it.
- A character outside ASCII in a name is encoded as `x` and the hex code of
  each byte of its UTF-8 form.

From the flow and value work (Tasks 16, 17 and 20), assumed:
- A field of a nested anonymous array type is left out of the flow's
  Apex-defined class, so a flow can't reach it; activation refuses a flow that
  names it (S5).
- A schema property named `properties` beside typed `additionalProperties`
  repeats a field name (G105-19).

From the snapshot and its cache: the model cache key also holds the row's
transaction id (D105-03, G105-21). Cached models are shared read-only by
every snapshot that reads them. Only `extsvc.Store` writes the operations
table, and every such write rewrites the registration row, so its revision
and transaction id move with it.

From the callout runtime (Task 21): `Runtime.Do` gives the credential read a
context derived from the request's, with the callout's deadline, so a
cancelled request also ends the read (the spec said "not the request's
context" and was aligned with the code). The credential is read on the
callout's own small records pool; its secrets are read on the shared identity
pool. Found in the final review: callouts never reuse a connection, so Go's
transport can't send a GET again after the server read it and dropped the
connection; a callout reaches the server at most once
(`TestCalloutNotResent`).

From the written flag (Task 22): approval processing and emptying the recycle
bin don't set the flag. No flow can reach them today.

From the screen and queued paths (Tasks 27 and 28): the busy mark and the
queued lease behave as G105-17 and G105-18 say. The queued path's tests sit in
`internal/platform` (`scheduled_callouts_test.go`), beside the driver they
need, and not in `internal/flow/schedule`.

From the Setup endpoints (Task 29, D105-16 changed): the records login can
only read `sc_catalog`, so a Setup write converts the document once with no
transaction open to refuse early, then queues a Metadata API deploy and waits
for the metadata worker, which writes, checks the counts and the update rules
and bumps both revisions under the deploy's locks. The planned tests of a lock
held by Setup were replaced by `TestExternalServiceSetupRevisions`,
`TestExternalServiceSetupWithoutWorker` and
`TestSetupConvertsOutsideTransaction`. Consequences: G105-12 (5 MiB file),
G105-14 (no expected revision) and G105-15 (a 503 leaves the deploy queued).
The validate endpoint's usage count builds every model of the tenant under
the shared catalog lock.

From the Setup page (Task 30): see G105-16. Save needs a fresh, valid answer
of Validate for the form as it stands.

From the clients (Task 31): the JSforce journey deploys a Legacy Named
Credential without authentication that points at a local listener, a Swagger
2.0 registration and an autolaunched flow; it retrieves the registration byte
for byte, invokes the flow over REST and checks that the listener was called
exactly once, and checks the dry run codes. For that the acceptance candidate
runs with `SALESCOMPEL_CALLOUT_ALLOW=127.0.0.1/32`. This closes Plan 104's
open journey (G104-15). G105-13 was found here.

From the final review (Task 32), each fixed with a test that failed before,
all assumed (our own bounds and rules):
- An Apex-defined value nests at most 64 levels (`value.MaxApexDepth`);
  making, reading from the wire or decoding a deeper one is refused, so
  saved screen state stays readable and encoding can't run out of stack.
- A field of an Apex-defined value that holds a collection is copied before
  it is changed in place, so `b = a` and then a change to `a.tags` leaves
  `b` as it was. An output bound to an Apex field path is typed by that
  field.
- A default or a response number with more than 100 digits before its
  exponent is dropped (a default) or doesn't match (a response), since
  parsing it costs time that grows with the square of its digits.
- A local `$ref` must point at a place conversion walks and at the kind of
  object expected there (a schema, a parameter, a response, a path item);
  a schema below a named one is reached through `properties`, `items` and
  `additionalProperties` only. One into `x-` extensions, examples, a
  composition keyword or another kind is refused
  (`ref-target`), so a blocker can't be hidden behind it. A schema `type`
  other than `string`, `integer`, `number`, `boolean`, `array` or
  `object`, or one of them beside `null`, is refused (`keyword`).
- The canonical document is refused (`size`) when it exceeds `JSONChars`,
  as the source is. At most two YAML documents are decoded at once in the
  process, because the parser builds its whole tree before the node budget
  is counted; JSON takes no slot. The conversion of stored rows takes its
  slot before the catalog lock and holds it to the end, so it never waits
  for a slot while every tenant's records transactions wait for it.
- A deploy's apply counts the limits again (G105-20 closed) and takes the
  Named Credential lock and looks for the credential again, so a Setup
  delete of the credential at the same time can't leave a registration
  without it.
- Registrations may be named `validate`, `httpCallout` or `new`: the Setup
  endpoints and pages that use those words are routed apart from a
  registration's own. A download checks the name before it goes into the
  `Content-Disposition` header.
- A REST flow action or a screen step whose flow calls out keeps the
  request's 15 s for its own work, and its deadline stands still while a
  callout runs, at most the callout limits' total time (120 s) in all.
- Edit HTTP Callout keeps a deployed callout's action label (G105-16).

From the maintainer's review of the pull request (2026-12-28), each fixed with
a test that failed before, except the lookup by key, a matter of time only:

- Properties of one object whose flow names are equal ignoring case (`id` and
  `ID`) block the registration (`property-name`), as do inputs of one operation
  (`input-name`: a path and a query `id`, or a query `body` beside a request
  body). Before, a flow failed after it had called out, or sent one value in
  both places. The case of G105-19 is unchanged (`TestModelNameClashes`).
- An input is converted to the operation's declared type, as an assignment
  converts it: a Number for a String body is sent as text, and one for an
  integer is rounded. A null input is not sent (`TestExternalServiceInputTypes`).
- A response is charged for the memory its value takes before it is built, and
  ends the interview with `LIMIT_EXCEEDED` past the interview's limit: an empty
  object takes room for every field of its class (`TestFromWireWithinLimit`,
  `TestExternalServiceResponseLimit`).
- An object's `default`, a form's `encoding` and a response's fields are looked
  up by key, not scanned for every property (`TestModelManyProperties`).
- A flow with a variable of a registration's type can be activated. Activation
  first compiles without the catalog, and that compile refused the class as
  unknown, so a deploy with such an active flow failed (found by the `api`
  acceptance group; `TestApexCompile`, `TestExternalServiceFlowBundle`).

## Tests

These tests use synthetic documents, a local listener and synthetic marker
values; a check reports only whether a marker was found. Nothing here was
observed on an org.

The plan's "Security analysis and Review Focus", item by item. Where the plan
named a test that is called otherwise in the code, the row gives the name in
the code.

| Item | Threat | Tests |
| --- | --- | --- |
| 1 | Parser exhaustion | `TestYAMLSlots`, `TestYAMLHeldSlot`, `TestConvertDocumentSize`, `TestYAMLAliasBomb`, `TestYAMLDepthLimit`, `TestYAMLDuplicateKey`, `TestYAMLTags`, `TestYAMLCharBudget`, `TestYAMLRadixDigits`, `TestJSONDepthLimit`, `TestJSONDuplicateKey`, `TestJSONNodeBudget`, `TestSizeLimit`, `TestRefCycles` (`internal/openapi`); `TestSetupBodyCap` (`internal/platform`) |
| 2 | Moving the call to another host | `TestPathParameterEncoding`, `TestServerURLPathOnly`, `TestRequestOnTheWire` (`internal/extsvc`); `TestCheckRest`, `TestIsHex` (`internal/calloutpath`) |
| 3 | Header injection | `TestHeaderParameterRefusals` (`internal/extsvc`); `TestVerbatimStillChecksHeaders` (`internal/callout`); `TestReservedHeaderParameters` (`internal/openapi`) |
| 4 | Memory from a response | `TestResponseDecodeLimits` (`internal/extsvc`); `TestFromWireWithinLimit` (`internal/flow/value`), `TestExternalServiceResponseLimit` (`internal/flow/run`); `TestInFlightLimit`, `TestInFlightReleasedInside` (`internal/callout`) |
| 5 | Database held during a callout | `TestNoTransactionDuringCallout` (`internal/records`); `TestSetupConvertsOutsideTransaction` (`internal/platform`) |
| 6 | Stale graph | `TestCatalogChangedDuringCallout`, `TestQueuedCalloutCatalogChanged`, `TestScreenFlowCalloutCatalogChanged` (`internal/platform`); `TestCatalogChangedStopsTheRun` (`internal/flow/run`); `TestFingerprintFieldType` (`internal/flow`) |
| 7 | Running twice | `TestLeaseLapsedDuringCallout`, `TestQueuedCalloutChunkErrorNoRepeat` (for the plan's `TestChunkErrorAfterCalloutNoRepeat`), `TestQueuedCalloutDriverErrorNoRepeat`, `TestQueuedCalloutRunsOnce`, `TestScreenFlowStepBusy` (`internal/platform`); `TestScreenStepBusy`, `TestScreenGetBusy`, `TestScreenStartBusy`, `TestScreenStepBusyExpired`, `TestScreenStepBusyPrune` (`internal/flow/interviews`); `TestCalloutNotResent` (`internal/callout`) |
| 8 | A callout after a write | `TestWrittenFlag` (`internal/records`); `TestCalloutAfterWriteFaults` (`internal/flow/run`: a save unit and a non-callout subflow); `TestFlowCalloutAfterWriteFaults`, `TestScreenFlowCalloutAfterWrite`, `TestQueuedCalloutAfterWrite`, `TestProcessLaunchCalloutFaults` (`internal/platform`: REST, screen, queued and process) |
| 9 | A secret through flow data | `TestVerbatimMergeFields` (`internal/callout`); `TestExternalServiceVerbatim` (`internal/flow/run`) |
| 10 | Another organization | `TestExternalServiceIsolation` (`internal/migration`); `TestModelCacheByTenant` (`internal/metadata`) |
| 11 | Principal access | `TestCalloutPrincipalAccess`, `TestCalloutAccessChangedDuringCallout`, `TestCalloutAccessLostDuringCallout`, `TestQueuedCalloutPrincipalAccess`, `TestScreenFlowCalloutAccessChanged`, `TestSchedulerWorkerWithoutKeys` (`internal/platform`) |
| 12 | Secrets in errors | `TestCalloutErrorsHideValues` (`internal/flow/run`); `TestErrorsHoldNoValue`, `TestConvert2NoValues`, `TestConvert3NoValues`, `TestNativeNoValues`, `TestConvertResultNoValues` (`internal/openapi`); `TestRequestErrorsHideValues` (`internal/extsvc`); `TestExternalServiceLogCodeQuoted` (`internal/metadeploy`) |
| 13 | A download rendered as a page | `TestExternalServiceDownloads`, `TestServiceAttachmentRefusesInvalidName` (`internal/platform`) |

Other coverage:

| Area | Tests |
| --- | --- |
| YAML and JSON reading | `TestYAMLCoreSchema`, `TestYAMLKeyOrder`, `TestYAMLSyntax`, `TestYAMLSize`, `TestYAMLPointerMemory`, `TestYAMLAliasCache`, `TestYAMLAliasCacheCounts`, `TestYAMLErrorPointerClip`, `TestNodeTypes`, `TestJSONKeyOrder`, `TestJSONSyntax`, `TestReadVersion`, `TestReadFormat`, `TestRefErrorOrder`, `TestExternalRefRefused`, `TestRefMissing`, `TestRefNotString`, `TestTreeDecodeJSON`, `TestTreeLookup`, `TestTreeResolve`, `TestTreeClipPointer` (`internal/openapi`) |
| Conversion to 3.2 | `TestConvert2Document`, `TestConvert2Components`, `TestConvert2RefTarget`, `TestConvert2Blockers`, `TestConvert2Family`, `TestConvert2Notes`, `TestConvert2NotesCap`, `TestConvert2NodeBudget`, `TestConvert2Tree`, `TestConvert2Parameters`, `TestConvert2CollectionFormat`, `TestConvert2Body`, `TestConvert2Operation`, `TestConvert2Form`, `TestConvert2Schemas`, `TestConvert2Responses`, `TestConvert3RefTargets`, `TestConvert3Document`, `TestConvert3Kept`, `TestConvert3Nullable`, `TestConvert3ExclusiveBounds`, `TestConvert3Example`, `TestConvert3RefSiblings`, `TestConvert3ServerRules`, `TestConvert3Family`, `TestConvert3NodeBudget`, `TestConvert3Tree`, `TestNativeDocument`, `TestNativeAccepted`, `TestNativeKeywords`, `TestNativeServerRules`, `TestNativeLeavesTask7`, `TestNativePassthrough`, `TestNativeFamily`, `TestNativeNodeBudget`, `TestNativeTree` (`internal/openapi`) |
| Blockers and the canonical document | `TestBlockSchemas`, `TestBlockOperations`, `TestBlockMediaTypes`, `TestBlockServiceBinding`, `TestBlockReachOfRules`, `TestBlockersNeverDropSilently`, `TestReservedHeaderWarningsCap`, `TestCanonicalStable`, `TestCanonicalCompact`, `TestCanonicalKeyOrder`, `TestCanonicalNoHTMLEscape`, `TestCanonicalNumbers`, `TestCanonicalInfo`, `TestConvertResultSource`, `TestConvertResultReadErrors`, `TestConvertResultLimits`, `TestConvertResultNotes` (`internal/openapi`) |
| Model and names | `TestModelDataTypes`, `TestModelTypeKinds`, `TestModelProperties`, `TestModelDefaults`, `TestModelDefaults2`, `TestModelInputs`, `TestModelOutputs`, `TestModelMedia`, `TestModelMethods`, `TestModelServer`, `TestModelMalformed`, `TestModelConvertedDepth`, `TestModelOperationLabel`, `TestNameEncoding`, `TestNameOperations`, `TestNameOperationClash`, `TestNameProperties`, `TestTypeNames`, `TestTypeNameLength`, `TestTypeNameClash`, `TestTypeNestedArray`, `TestEquivalence` (2.0 and 3.0 fixtures, JSON and YAML, give equal models), `TestEinsteinBot` (`internal/extsvc`) |
| Update rules | `TestUpdateRefused`, `TestUpdateAllowed`, `TestUpdateRefusalText`, `TestUpdateOrder` (`internal/extsvc`) |
| HTTP Callout inference | `TestInferRows`, `TestInferModelTypes`, `TestInferNames`, `TestInferDepth`, `TestInferMixedArray`, `TestInferEmptyBody`, `TestInferInvalidJSON`, `TestInferOverrides`, `TestInferInputs`, `TestInferRefused`, `TestInferDocument` (`internal/extsvc`) |
| Requests and responses | `TestRequestQueryStyles`, `TestRequestPathStyles`, `TestRequestHeaderObjects`, `TestRequestFormStyles`, `TestRequestRatNumbers`, `TestRequestBodyDepth`, `TestRequestBodies`, `TestRequestMediaBinding`, `TestResponseStatusOrder`, `TestResponseSchemaInferred`, `TestResponseMismatch` (`internal/extsvc`) |
| Tables | `TestExternalServicesUpgrade` (`internal/migration`); `TestExternalServicePrivileges` (`internal/platform`) |
| Metadata and deploy | `TestParseMetadata`, `TestParseMetadataOperations`, `TestParseMetadataNames`, `TestExternalServiceStore`, `TestExternalServiceUsage` (`internal/extsvc`); `TestExternalServiceRank`, `TestExternalServiceDeploy`, `TestExternalServiceDeployBumpsCatalog`, `TestExternalServiceRefusals`, `TestExternalServiceFlowBundle` (`internal/metadeploy`) |
| Retrieve, delete and dry run | `TestExternalServiceRetrieve`, `TestExternalServiceNodeEscapes`, `TestExternalServiceDelete` (a flow's action or type, and a Named Credential a registration names), `TestExternalServiceDestructiveOrder`, `TestExternalServiceApplyRechecksCounts`, `TestExternalServiceApplyRechecksCredential`, `TestLockCredentialsForRegistrations` (`internal/metadeploy`); `TestExternalServiceDryRun` (`internal/dryrun`) |
| Stored rows | `TestConvertExternalServices`, `TestConvertExternalServicesLimit`, `TestConvertExternalServicesConcurrent`, `TestConvertExternalServicesRowError`, `TestConvertExternalServicesPanic`, `TestConvertExternalServicesHeldSlot`, `TestConvertExternalServicesSlotBeforeLock` (`internal/metadeploy`) |
| Snapshot and cache | `TestExternalServiceSnapshot`, `TestModelCacheRolledBackWrite`, `TestModelCacheEntryBound`, `TestModelCachePropertyBound`, `TestModelCacheHeavyModel`, `TestModelCacheRevisions`, `TestModelCacheDefaults`, `TestModelCacheRowVersion`, `TestModelCacheWeight` (`internal/metadata`) |
| Flow values and compile | `TestApexDepthLimit`, `TestApexEncodeRoundTrip`, `TestApexDecodeRefusesDamage`, `TestApexWireRoundTrip`, `TestApexSize`, `TestApexWireMismatch`, `TestApexMembers`, `TestNewApexRefusesClass` (`internal/flow/value`); `TestApexCompile`, `TestExternalServiceCompile`, `TestExternalServiceRefusedBeforeSave`, `TestExternalServiceRefusedInProcess` (`internal/flow`); `TestApexVariablesRun` (subtest `copies own their collections`), `TestExternalServiceOutputToField` (`internal/flow/run`); `TestMergeNameDigitSegment` (`internal/formula`) |
| Running the action | `TestExternalServiceCall`, `TestExternalServiceFaults`, `TestExternalServiceActionOutsideDriver`, `TestCalloutBudgetSharedWithSubflow`, `TestCalloutTimeoutShrinksToBudget`, `TestSpentBudgetFaultsBeforeCallout`, `TestCalloutRunErrorsEndTheRun`, `TestJoinedCalloutErrorEndsTheRun` (`internal/flow/run`) |
| Callout runtime | `TestBudgetLeft`, `TestLoadUsesDeadline`, `TestWatchSpansCallout` (`internal/callout`); `TestCalloutSource`, subtest `side pool` (`internal/platform`, for the plan's `TestCalloutSourceSidePool`) |
| Segments | `TestSegments`, `TestSegmentHandleWithoutSegment` (`internal/records`) |
| Wiring | `TestCalloutsContext`, `TestSchedulerWorkerCallouts`, `TestSchedulerWorkerLoginsDiffer` (`internal/platform`); `TestServeSchedulerWorkerSharesClient`, `TestServeSchedulerWorkerLogins` (`cmd/salescompel`) |
| Entry points | `TestFlowCalloutREST`, `TestScreenFlowCallout`, `TestScreenFlowStartCallout`, `TestScreenFlowStartRefused`, `TestScreenFlowCalloutMarkRenewed`, `TestCalloutItemsNeedDriver`, `TestScheduledCalloutProgressPerInterview`, `TestCalloutRunDeadline`, `TestCalloutContext`, `TestCalloutStopPullsInWriteDeadline`, `TestFlowCalloutOutlivesRequestBound`, `TestScreenFlowCalloutOutlivesRequestBound` (`internal/platform`); `TestScreenStepLostMark`, `TestScreenCalloutsUnmark` (`internal/flow/interviews`); `TestProcessItemNeverSegmented` (`internal/flow/schedule`) |
| Setup endpoints | `TestExternalServiceSetupCRUD`, `TestExternalServiceSetupForbidden`, `TestExternalServiceSetupValidate`, `TestExternalServiceSetupInfer`, `TestExternalServiceSetupDeleteInUse`, `TestExternalServiceSetupRevisions`, `TestExternalServiceSetupWithoutWorker`, `TestExternalServiceSetupOpenAPI`, `TestExternalServiceRouteNames` (`internal/platform`); the inventory entries in `compat/clients/node/test/candidate-openapi-inventory-plan105.ts` |
| Setup page | `web/test/external-services-setup.test.ts` (list, detail, delete, switches, closing rules), `web/test/external-services-editors.test.ts` (both editors, the mapping step, Validate and Infer, labels), `web/test/external-services-api.test.ts` (client calls, request bodies, locale keys in all five catalogs) |
| JSforce | acceptance steps `external-services/deploy`, `external-services/retrieve`, `external-services/flow-callout` and `external-services/dry-run` (`compat/clients/node/src/candidate-external-services-steps.ts`; unit tests in `compat/clients/node/test/candidate-external-services-steps.test.ts`) |
| Browser | `web/test/external-services.spec.ts`, `external services journey en_US` and `external services journey iw` |
