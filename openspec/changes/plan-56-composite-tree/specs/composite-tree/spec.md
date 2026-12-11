# Composite Tree

## ADDED Requirements

### Requirement: Tree endpoint and envelope

POST to `/services/data/vNN.N/composite/tree/{sObject}` SHALL accept a JSON object with a `records` array. Each record SHALL carry `attributes.type` and `attributes.referenceId`. Roots SHALL match the URL-decoded object name. Fields, types and relationship names SHALL match case-insensitively. Object-valued keys other than `attributes` SHALL identify child relationships containing only a `records` array. Empty child arrays SHALL create nothing. Extra attribute keys SHALL be ignored.

#### Scenario: Routing

- **WHEN** a caller sends GET to `composite/tree/Account`
- **THEN** the response is 405 with `Allow: POST`. A request to `composite/tree` without an object returns 404.

### Requirement: Request limits

A request SHALL contain at most 200 records across all trees, at most five distinct canonical object types including the root, and at most five levels counting roots as level one.

#### Scenario: Boundary values

- **WHEN** a valid request contains 200 unrelated Accounts
- **THEN** all 200 are created. A request with 201 records, six distinct types or a sixth level fails before any write with a message naming the limit.

### Requirement: Reference identifiers

Each record SHALL have a case-sensitive referenceId unique across the request matching `^[A-Za-z0-9][A-Za-z0-9_]*$` with no length cap. Internal IDs SHALL be r1, r2, … in creation order and map back to the caller's IDs.

#### Scenario: Long referenceId

- **WHEN** two valid IDs exceed 80 characters and differ only by case
- **THEN** both appear in the results exactly as supplied.

### Requirement: Atomic creation and results

Every record SHALL use ordinary create permissions, sharing and validation in one all-or-nothing transaction. Success SHALL return HTTP 201 with `hasErrors: false` and one result containing referenceId and id per record in breadth-first request order. A record failure SHALL return HTTP 400 with `hasErrors: true` and results containing the failing referenceId and errors with statusCode, message and fields (always present, [] when empty). Storage failure or cancellation SHALL roll back the request and return the standard Composite 500 response.

#### Scenario: Several roots

- **WHEN** two roots each have one child
- **THEN** success lists both roots followed by their respective children. If the last child fails creation, only its own error is returned and none of the four records persist.

### Requirement: Validation codes

The handler SHALL check URI object access as for ordinary create, then root type match, required type and referenceId syntax, duplicate IDs, child relationships and child types, and finally limits. It SHALL report only the first failing step. Root mismatch, bad or missing referenceId or type, and malformed relationship values SHALL use INVALID_INPUT. Duplicate IDs SHALL use DUPLICATE_VALUE. Unknown child relationships and mismatched child types SHALL use INVALID_FIELD. Limit breaches SHALL use LIMIT_EXCEEDED.

#### Scenario: Non-JSON body

- **WHEN** the request body is XML or otherwise invalid JSON
- **THEN** the response is HTTP 400 with JSON_PARSER_ERROR.

### Requirement: Validation error envelopes

Request-level errors except duplicates SHALL return the standard REST error array. Duplicate IDs and per-record errors including child relationship errors SHALL use the Tree failure body. Only the first offending record SHALL be reported except for duplicates. PROCESSING_HALTED placeholders SHALL be omitted.

#### Scenario: Repeated IDs

- **WHEN** three records use the same referenceId and two others repeat another referenceId
- **THEN** HTTP 400 carries five Tree results, in breadth-first request order, one per duplicate instance, each with DUPLICATE_VALUE.

#### Scenario: Child type does not match the relationship

- **WHEN** an Account's Contacts relationship contains an Opportunity with referenceId `opp`
- **THEN** HTTP 400 returns the Tree failure body with `hasErrors: true` and a single result for `opp`. Its error has statusCode `INVALID_FIELD`, a message and an empty fields array. No records are created.

### Requirement: Literal user fields

User field values SHALL be literal. Only the injected parent link SHALL be resolved as a reference.

#### Scenario: Reference-like text

- **WHEN** a record supplies Description equal to `@{x.id}`
- **THEN** its stored Description reads back as `@{x.id}`.

### Requirement: Parent lookup

The tree link SHALL override any value the child supplies for its parent lookup. The record service SHALL enforce ordinary field create access on the injected link.

#### Scenario: Conflicting lookup

- **WHEN** a nested Contact supplies an AccountId different from its tree parent's ID
- **THEN** its stored AccountId is the tree parent's ID. If the caller lacks create access to AccountId, the child fails with the ordinary field error and the request rolls back.

### Requirement: API usage

The request SHALL count once on arrival. Tree SHALL add no usage count.

#### Scenario: Multiple creates

- **WHEN** one Tree request creates two Accounts and three Contacts
- **THEN** API usage increases by one.

### Requirement: Existing Composite resources

POST /composite, /composite/graph, /composite/batch and /composite/sobjects SHALL preserve their existing behavior.

#### Scenario: Composite reference substitution

- **WHEN** a regular Composite subrequest uses a valid reference to an earlier create
- **THEN** Composite substitutes the earlier result as before.
