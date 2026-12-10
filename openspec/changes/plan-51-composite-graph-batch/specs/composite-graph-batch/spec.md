# Composite Graph and Composite Batch

## ADDED Requirements

### Requirement: Graph envelope

`POST /services/data/v65.0/composite/graph` SHALL accept a body whose only top-level key is `graphs`, a non-empty array of graphs. Each graph SHALL have exactly `graphId` and `compositeRequest`, a non-empty array of nodes decoded as Plan 31 Composite subrequests. `graphId` SHALL match Plan 31's reference-ID pattern and be unique in the request. `referenceId` SHALL be unique within its graph and MAY repeat in another graph. A reference SHALL resolve only against earlier nodes of the same graph. Any other method SHALL answer `405 METHOD_NOT_ALLOWED`. Envelope errors SHALL answer `400` with `INVALID_COMPOSITE_REQUEST`, or `JSON_PARSER_ERROR` for unparseable JSON, trailing data and bad `referenceId` syntax, and SHALL never echo a request value.

#### Scenario: Same referenceId in two graphs

- **WHEN** a request has graphs `g1` and `g2`, each with a node whose `referenceId` is `a`
- **THEN** the request is accepted.

#### Scenario: Cross-graph reference

- **WHEN** a node in graph `g2` uses `@{acct.id}` and `acct` exists only in graph `g1`
- **THEN** the whole request answers `400 INVALID_COMPOSITE_REQUEST` and no row is created.

#### Scenario: Unknown keys

- **WHEN** the body has the top-level key `allOrNone` or a graph has the key `collateSubrequests`
- **THEN** the request answers `400 INVALID_COMPOSITE_REQUEST`.

#### Scenario: Bad JSON and other methods

- **WHEN** the body is `{`, or `GET` is sent to `composite/graph`
- **THEN** the answer is `400 JSON_PARSER_ERROR`, or `405 METHOD_NOT_ALLOWED` respectively.

### Requirement: Graph limits

A Graph request SHALL hold at most 75 graphs, at most 500 nodes per graph, at most 500 nodes across all graphs, a depth of at most 15 per graph, and at most 15 distinct node kinds across all graphs. A node without references SHALL have depth 1, and a node with references SHALL have depth one more than the deepest node it references. A node's kind SHALL be its URL's version segment, its method and its object type (for a node that is not an sObject route, the first path segment after the version). A breach SHALL answer `400 INVALID_COMPOSITE_REQUEST` before anything runs. Composite's 25-subrequest cap and its 5 query or Collections cap SHALL NOT apply to a graph.

#### Scenario: Limits accepted at the boundary

- **WHEN** a request holds 75 graphs of one node, or one graph of 26 nodes, or one graph of 500 nodes, or a reference chain of depth 15, or 15 distinct node kinds (creates on `K1__c` to `K15__c`, each twice)
- **THEN** the request is accepted.

#### Scenario: Limits refused one above

- **WHEN** a request holds 76 graphs, or 501 nodes in one graph, or 300 and 201 nodes in two graphs, or a chain of depth 16, or 16 distinct node kinds (creates on `K1__c` to `K16__c`)
- **THEN** the request answers `400 INVALID_COMPOSITE_REQUEST`.

#### Scenario: Kinds differ by method and version

- **WHEN** a request holds 15 distinct kinds and one more node that differs from one of them only by method (`PATCH sobjects/K1__c/<id>`)
- **THEN** the request answers `400 INVALID_COMPOSITE_REQUEST`.

#### Scenario: Large graphs run

- **WHEN** one graph of 26 Account creates, one graph of 500, or five graphs of 100 each are sent
- **THEN** every graph has `isSuccessful` true, every node answers `201`, and 26, 500 and 500 rows exist respectively.

### Requirement: Graph node routes

A graph node SHALL be served only on the sObject routes the candidate supports: create (`POST sobjects/{Type}`), read, update and delete (`GET`, `PATCH`, `DELETE sobjects/{Type}/{id}`) and upsert (`PATCH sobjects/{Type}/{field}/{value}`). Any other route, including query, queryMore, every Collections route and `GET`, `POST` or `DELETE` on the external-id path, SHALL be an unsupported route: an item `404 NOT_FOUND` that fails and rolls back only its graph. Such a node SHALL NOT be a request error.

#### Scenario: Query and Collections nodes fail only their graph

- **WHEN** graph `g1` creates Account `P51 gq` and then holds a query node, graph `g2` holds a Collections retrieve of `Account` with the field `Nope__c`, and graph `g3` creates Account `P51 gok`
- **THEN** the answer is `200`, `isSuccessful` is `[false,false,true]`, the query and retrieve nodes answer `404 NOT_FOUND`, `g1`'s create answers `400 PROCESSING_HALTED`, `P51 gq` does not exist and `P51 gok` exists.

### Requirement: Graph execution

All graphs SHALL run in one request transaction, in request order, each in its own savepoint, as Composite with `allOrNone: true`. A graph with an item error SHALL roll back to its savepoint, report the failing node's own error and `PROCESSING_HALTED` for every other node, and have `isSuccessful` false; other graphs SHALL be unaffected. The response SHALL be HTTP 200 with `graphs` entries whose keys are `graphId`, `graphResponse` and `isSuccessful`, in that order, and `graphResponse` SHALL hold only `compositeResponse`. A node's result SHALL equal the result of the same subrequest inside `POST /composite` with `allOrNone: true`, apart from new ids. Once more than 14 graphs have failed, no later graph SHALL run: each later graph SHALL have `isSuccessful` false and each of its nodes SHALL answer `400 PROCESSING_HALTED`.

#### Scenario: Independent graphs

- **WHEN** graph `g1` creates Account `P51 g1` and a Contact referencing it, graph `g2` creates Account `P51 g2` and a Contact with the unknown field `Bogus`, and graph `g3` creates Account `P51 g3`
- **THEN** `graphId` values are `["g1","g2","g3"]`, `isSuccessful` is `[true,false,true]`, `g1` statuses are `[201,201]`, `g2` statuses are `[400,400]` with codes `[PROCESSING_HALTED, INVALID_FIELD]`, `g3` status is `[201]`, every entry has `httpHeaders` `{}`, Accounts `P51 g1` and `P51 g3` exist, `P51 g2` does not, and the Contact's AccountId is `g1`'s Account id.

#### Scenario: Halt after more than 14 failed graphs

- **WHEN** graphs 1 to 15 each create a Contact with the unknown field `Bogus` and graph 16 creates Account `P51 halted`
- **THEN** graphs 1 to 15 have `isSuccessful` false with their own `INVALID_FIELD` error, graph 16 has `isSuccessful` false with every node `400 PROCESSING_HALTED`, and `P51 halted` does not exist.

#### Scenario: Fourteen failures do not halt

- **WHEN** graphs 1 to 14 fail the same way and graph 15 creates Account `P51 after 14`
- **THEN** graph 15 has `isSuccessful` true, its node answers `201`, and `P51 after 14` exists.

#### Scenario: Response key order

- **WHEN** a valid Graph request is sent
- **THEN** the answer is `200` and the raw body starts with `{"graphs":[{"graphId":`.

### Requirement: Batch envelope

`POST /services/data/v65.0/composite/batch` SHALL accept a body with `batchRequests` (required, 1 to 25 subrequests) and `haltOnError` (optional boolean, default false). Each subrequest SHALL have exactly `method` (GET, POST, PATCH or DELETE), `url` and `richInput`, where `richInput` is a required object for POST and PATCH and absent for GET and DELETE. A `url` of the form `vNN.N/...` SHALL be prefixed with `/services/data/`; a `url` starting with `/services/data/` SHALL be kept; any other form, and a URL holding a reference, SHALL be a request error. `binaryPartName`, `binaryPartNameAlias`, `referenceId`, `body`, `httpHeaders` and any other key SHALL be request errors. Request errors SHALL answer `400 INVALID_COMPOSITE_REQUEST`, or `JSON_PARSER_ERROR` for unparseable JSON and trailing data, and any other method SHALL answer `405 METHOD_NOT_ALLOWED`.

#### Scenario: Too many subrequests

- **WHEN** a batch holds 26 subrequests
- **THEN** the request answers `400 INVALID_COMPOSITE_REQUEST`.

#### Scenario: Limits accepted

- **WHEN** a batch holds 25 subrequests, or 25 query subrequests
- **THEN** the request is accepted.

#### Scenario: Refused keys and values

- **WHEN** `haltOnError` is `null` or `"true"`, or a subrequest has `referenceId`, `body`, `httpHeaders`, `binaryPartName` or `binaryPartNameAlias`, or the method is `PUT`, or the url is `sobjects/Account`, `/v65.0/sobjects/Account`, `""` or `v65.0/sobjects/Account/@{a.id}`
- **THEN** the request answers `400 INVALID_COMPOSITE_REQUEST`.

#### Scenario: URL forms

- **WHEN** a subrequest url is `v65.0/query?q=x`
- **THEN** it is run as `/services/data/v65.0/query?q=x`.

### Requirement: Batch execution

Batch subrequests SHALL run in array order in one request transaction, each in its own savepoint with no reference resolution, so later subrequests see earlier writes. The response SHALL be HTTP 200 with exactly `hasErrors` and `results`; each result SHALL have exactly `statusCode` and `result`, where `result` is the success body, `null` for 204, or the error array. `hasErrors` SHALL be true when any result has `statusCode` of 400 or more. `richInput` SHALL never be scanned or substituted.

#### Scenario: Serial order

- **WHEN** a batch creates Account `P51 seen` and then queries Accounts named `P51 seen`
- **THEN** the statuses are `[201,200]`, the query has `totalSize` 1 and `hasErrors` is false.

#### Scenario: Results

- **WHEN** a batch updates an Account's Name to `P51 renamed`, reads it, deletes it, calls `v65.0/limits` and reads `v64.0/sobjects/Account/<id>`
- **THEN** the results are `204` with `result` null, `200` with Name `P51 renamed`, `204`, `404 NOT_FOUND` and `404`.

#### Scenario: Literal text

- **WHEN** a batch creates an Account with Name `@{a.id}`
- **THEN** the answer is `201` and the stored Name reads back as `@{a.id}`.

### Requirement: API usage counting

A Graph request SHALL count as one API request. A Batch request whose body decodes into `n` subrequests SHALL count as `n` API requests: one on arrival and `n-1` more after decoding, before the response is written, with `Sforce-Limit-Info` showing the total. A Batch body that fails to decode SHALL count as one.

#### Scenario: Batch counts each subrequest

- **WHEN** a batch of 3 subrequests is sent
- **THEN** the tenant's daily API request count rises by exactly 3 and the response's `Sforce-Limit-Info` shows the new total.

#### Scenario: Graph counts once

- **WHEN** a Graph request with two graphs of two nodes is sent
- **THEN** the tenant's daily API request count rises by exactly 1.

### Requirement: haltOnError

With `haltOnError` true, after the first result with `statusCode` of 400 or more, every later subrequest SHALL NOT run and SHALL answer `412` with the single error `{"errorCode":"BATCH_PROCESSING_HALTED","message":"Batch processing halted"}`. Earlier subrequests SHALL stay committed.

#### Scenario: Halt after a failure

- **WHEN** a batch with `haltOnError` true creates Account `P51 b1`, then a Contact with the unknown field `Bogus`, then Account `P51 b3`
- **THEN** the statuses are `[201,400,412]`, result 2 is exactly `[{"errorCode":"BATCH_PROCESSING_HALTED","message":"Batch processing halted"}]`, `P51 b1` exists and `P51 b3` does not.

### Requirement: Batch independence

A failed batch subrequest SHALL NOT undo earlier subrequests or stop later ones when `haltOnError` is false. A malformed Collections body or parameter, and an unknown or unreadable retrieve field, SHALL be that subrequest's item error with the code the standalone Collections route gives, not a whole-request error.

#### Scenario: Independent subrequests

- **WHEN** a batch creates Account `P51 b1`, then a Contact with the unknown field `Bogus`, then Account `P51 b3`
- **THEN** `hasErrors` is true, the statuses are `[201,400,201]`, result 1 has code `INVALID_FIELD`, and `P51 b1` and `P51 b3` both exist.

#### Scenario: Collections item errors

- **WHEN** a batch holds a Collections create of `{"records":[{"Name":"P51 cbad"}]}` without `attributes`, a Collections retrieve of the field `Nope__c`, and a create of Account `P51 cok`
- **THEN** the answer is `200`, result 1 is `400` with the code the standalone `composite/sobjects` route gives for that body, result 2 is `400 INVALID_FIELD`, result 3 is `201`, `P51 cok` exists and `P51 cbad` does not.

### Requirement: Error classes

Graph and Batch SHALL use Plan 31's three error classes. A request error SHALL answer a whole-request `400` before anything runs, and a `4xx` produced before the transaction SHALL never become a `500`. An item error SHALL fail its graph or be its batch subrequest's result. A storage error (an unmapped database error, a failed savepoint or a cancelled context, including the 15 s request bound) SHALL roll back the whole request and answer `500 SERVER_UNAVAILABLE` with nothing committed.

#### Scenario: Graph planning error is never a 500

- **WHEN** a Graph request with a cross-graph reference reaches the graph executor without passing through the decoder
- **THEN** the answer is `400 INVALID_COMPOSITE_REQUEST`, not `500`, and no row is created.

#### Scenario: Graph storage failure

- **WHEN** a savepoint fails while two graphs each create an Account named `P51 storage`
- **THEN** the answer is `500 SERVER_UNAVAILABLE` with no graphs and no `P51 storage` row exists.

#### Scenario: Batch storage failure

- **WHEN** a savepoint fails while a batch creates two Accounts named `P51 bstorage`
- **THEN** the answer is `500 SERVER_UNAVAILABLE` with no results and no `P51 bstorage` row exists.

### Requirement: Permissions and isolation

Every Graph node and Batch subrequest SHALL reach records only through Plan 31's subrequest executor and the records service, so object and field permissions, the hidden-object rule, sharing and tenant isolation apply as on every other path. A Composite, Graph node or Batch subrequest whose URL is `/composite`, `/composite/graph` or `/composite/batch` SHALL answer an item `404 NOT_FOUND`.

#### Scenario: Unreadable object answers like a missing one

- **WHEN** a user without read on Account requests `sobjects/Account/<id>` and `sobjects/Nope__c/<id>` as two graph nodes or two batch subrequests
- **THEN** both answer `404 NOT_FOUND` with equal error bodies, and in Graph both graphs have `isSuccessful` false.

#### Scenario: Other tenant's record answers like an unknown one

- **WHEN** tenant B's administrator requests tenant A's Account id and an unknown id with prefix `001`
- **THEN** both answer `404 NOT_FOUND` with equal error bodies, in a graph and in a batch.

#### Scenario: Batch continues after a hidden object

- **WHEN** a batch without `haltOnError` reads a hidden Account and then queries `SELECT Id FROM Contact LIMIT 1`
- **THEN** the query still answers `200`.

#### Scenario: No nesting

- **WHEN** a Composite subrequest, a graph node or a batch subrequest targets `composite`, `composite/graph` or `composite/batch`
- **THEN** that item answers `404 NOT_FOUND`.

### Requirement: OpenAPI

`api/candidate-openapi.yaml` SHALL describe `candidateCompositeGraph` and `candidateCompositeBatch` with closed request and response schemas (graphs 1 to 75, nodes 1 to 500, batch subrequests 1 to 25 without `referenceId`, `body` or `httpHeaders`) and responses `200`, `400`, `401`, `403`, `404`, `405` and `500`. Each operation's `x-source` SHALL be the status label `assumed`, or `documented` only for an operation whose page was actually read, and never a Salesforce URL for an unread page; both pages were read 2026-12-09, so both operations carry `documented`. The contract check SHALL enforce the labels, and real exchanges SHALL pass the candidate traffic validator.

#### Scenario: Label guard

- **WHEN** either operation's `x-source` is changed to another label or to a URL
- **THEN** the contract check fails.

#### Scenario: Traffic validation

- **WHEN** a successful and a failed graph, a batch with `haltOnError` answering `201`, `400` and `412`, a batch with a `204`, `GET` on both paths and an envelope error on each are sent
- **THEN** every exchange passes the candidate traffic validator.
