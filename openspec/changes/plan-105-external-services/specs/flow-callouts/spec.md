# Spec: flow-callouts

## ADDED Requirements

### Requirement: Call External Service actions from flows

A flow SHALL call an active operation as an action with `actionType` `externalService` and `actionName` `<Registration>.<operation>`.

- **Activation.** An unknown input name, a required input without a value, an unknown class or field, a reference to the map field, a field of a nested anonymous array type, and an Apex-defined variable marked as a flow input or output SHALL be refused at activation.
- **Values.** Flows SHALL hold Apex-defined values, single or collection, and SHALL read their fields in formulas, conditions, text templates and assignments, loop over them and test them with `IsNull` and `IsBlank`.
- **Request.** Path parameters SHALL be percent-encoded per segment; a value that would leave its segment SHALL fault with `CALLOUT_INVALID_PARAMETER`, naming the parameter and not the value. The URL SHALL be `callout:<NamedCredential>` followed by the server's path and the operation's path. Generated headers and bodies SHALL be sent verbatim and SHALL NOT be merge-field expanded; header names and values with CR, LF or NUL, a `Host` header and a path that would leave its segment SHALL still be refused. Each callout SHALL have a timeout of 120 s, capped by what is left of the interview's budget.
- **Response.** `responseCode` SHALL be set. The first declared status code, then range, then `default` that matches SHALL fill its output, decoded into the declared type. A status that matches nothing, and for a `SchemaInferred` registration any status of 300 or more, SHALL fault with `CALLOUT_UNEXPECTED_STATUS`; a body that doesn't match its declared type SHALL fault with `CALLOUT_INVALID_RESPONSE`. A callout error SHALL fault with `CALLOUT_FAILED` and a message that holds no query, header or body.
- **Running user.** The principal check SHALL use the requesting user for REST and screen flows, and the queued running user, else the deployer, for asynchronous and scheduled work.

#### Scenario: merge fields in flow data

- **WHEN** a flow sends the text `{!$Credential.Password}` as a body property
- **THEN** the endpoint receives that text unchanged.

#### Scenario: an HTTP Callout gets 404

- **WHEN** an HTTP Callout action receives status 404
- **THEN** the interview takes the fault path, or fails when the action has none.

### Requirement: Call out only between transaction segments

A flow with an External Service action SHALL run each interview through a segment driver on REST invocation, screen steps, and queued asynchronous and scheduled items. Every other flow SHALL run as before.

- **Uncommitted work.** Inside a segment driver a callout SHALL fault with `CALLOUT_UNCOMMITTED_WORK` when its segment has written records, queued email, an outbox row or a master save. Outside a segment driver (a save unit, a process, a callout subflow of a flow without callouts) it SHALL fault with `CALLOUT_NOT_AVAILABLE_HERE`, whether or not anything was written.
- **Nothing held.** During a callout no database transaction, catalog lock or records connection SHALL be held.
- **After the callout.** The next segment SHALL take the catalog lock again; when the graph's fingerprint (its flow version, the registrations it uses with their revisions, and the definitions of the objects and fields it uses) has changed the interview SHALL fault with `CALLOUT_CATALOG_CHANGED`, and otherwise continue.
- **Faults.** A fault SHALL roll back the segment's writes before the failure is logged and committed.
- **No repeat.** A callout graph SHALL NOT be replayed after a chunk error or a retryable database error. A queued item's lease SHALL be renewed before each callout to its timeout plus 60 s, and its final delete or fail SHALL do nothing when the lease was lost. A screen step SHALL refuse a second submit while its callout runs, until the callout's deadline plus 60 s.

#### Scenario: a write before a callout

- **WHEN** a flow creates a record and then calls an External Service action in the same segment
- **THEN** the interview faults with `CALLOUT_UNCOMMITTED_WORK` and no request is sent.

#### Scenario: a deploy during a callout

- **WHEN** a metadata deploy that changes a field the flow uses completes while the flow's callout waits
- **THEN** the deploy does not wait for the callout, and the interview faults with `CALLOUT_CATALOG_CHANGED` after it.

### Requirement: Limit callouts per interview and per process

- **Budget.** The callouts of one interview and its subflows SHALL share one budget of 100 callouts and 120 s; a REST request SHALL share one budget across its interviews. Each callout's timeout SHALL be 120 s capped by the budget left; a spent budget SHALL fault with the limit error before any request is sent.
- **Concurrency.** At most 20 callouts SHALL run at once per tenant in a process, and at most 64 in the process; a callout beyond the tenant limit SHALL fail at once; a callout beyond the process limit SHALL wait for a slot within its own deadline and fail with the limit error when none comes, its request timeout SHALL be what is left of the deadline after the wait, and it SHALL hold its slot until its response is decoded. A response the caller never receives (the first answer of a repeated request, a token response) SHALL free its slot inside the runtime.
- **Order.** The callouts of one interview SHALL run one after another.

#### Scenario: the 101st callout

- **WHEN** an interview and its subflows make a 101st callout
- **THEN** that callout fails with the limit error and no request is sent.

### Requirement: Create HTTP Callouts from sample JSON

An HTTP Callout SHALL be a `SchemaInferred` registration with one operation built from a service name, a label, a Named Credential, a method (GET, POST, PUT, PATCH or DELETE), a path, query parameters, a sample request body and a sample response body.

- **Inference.** An object SHALL become an Apex-defined type, an array a list of its first element's type, a string String, an integer Integer, a number with a fraction or exponent Double, `true` and `false` Boolean, and `null` String. Mixed array element types, `""` as the whole body and depth over 15 SHALL be refused.
- **Names.** The types SHALL be `ExternalService__<Registration>_<label>_IN_body` and `..._OUT_2XX`, with spaces in the label encoded as `x20`; the response output SHALL be `2XX`.

#### Scenario: a mixed array

- **WHEN** an admin gives the sample response `[1, "a"]`
- **THEN** Setup refuses it and names the array.
