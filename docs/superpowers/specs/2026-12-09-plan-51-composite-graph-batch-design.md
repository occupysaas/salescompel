# Plan 51 — Composite Graph and Composite Batch: design

Issue: [#58](https://github.com/occupysaas/salescompel/issues/58).
Brief: [docs/paths/plan-51-composite-graph-batch.md](../../paths/plan-51-composite-graph-batch.md).
Roadmap: §4, "If ready, never waited for" (Track W, independent; Size: Short).
Builds on: [Plan 31 design](2026-11-15-plan-31-composite-collections-design.md)
and its [reference record](../../compat/plan-31-composite-collections.md)
(gap R21 becomes implemented).

## Intent

Integration tools that write a header record with its children, or that
fire off many unrelated REST calls in one round trip, use two Composite
resources that SalesCompel does not serve yet:

- **Composite Graph** (`POST /composite/graph`): several independent graphs
  in one request. Each graph is a list of Composite subrequests (nodes) that
  may reference earlier nodes of the same graph, and each graph commits or
  rolls back as a unit, without affecting the other graphs.
- **Composite Batch** (`POST /composite/batch`): up to 25 unrelated
  subrequests run in order, each succeeding or failing on its own, with an
  optional `haltOnError` that skips the rest after the first failure.

Plan 31 already has everything a node or a subrequest needs: the envelope
decoder, URL routing that cannot be re-routed by a reference, the
reference grammar, the per-subrequest executor with savepoints, the error
classes, and the permission and isolation behaviour of every supported
route. Plan 51 adds two envelopes and two thin executors on top of it. No
new storage, no new subrequest types.

Success: an unmodified JSforce `Connection` (its generic, documented
`request` method) and raw HTTP send Graph and Batch requests to the
candidate and get the result shapes, statuses and committed effects this
design describes, in CI acceptance.

## Goals

- `POST /services/data/v65.0/composite/graph`: several graphs per request;
  each graph all-or-nothing in its own savepoint of the request transaction;
  references only between nodes of the same graph; graph, node and depth
  limits; per-graph `isSuccessful`.
- `POST /services/data/v65.0/composite/batch`: independent subrequests in
  array order; `haltOnError` (default `false`); at most 25 subrequests;
  `hasErrors` plus one `{statusCode, result}` per subrequest.
- Every node and every batch subrequest is exactly a Plan 31 Composite
  subrequest underneath: same supported routes, same request/item/storage
  error classes, same permission checks, same hidden-object rule (D33-02),
  same tenant isolation. The one deliberate difference: in Batch, problems
  confined to one subrequest are that subrequest's item error, never a
  whole-request error (Decision 9).
- OpenAPI operations with status-labelled `x-source`, validated by the
  traffic validator.
- Black-box acceptance: raw HTTP and JSforce, run in CI only.
- A compatibility record for Plan 51 and R21 in the Plan 31 record marked
  implemented.

## Non-goals

- Subrequest types Plan 31 does not support (sObject describe, limits,
  search, Connect/Chatter, QueryAll, blob reads, and so on). They answer the
  same item `404 NOT_FOUND` Plan 31 gives, and are listed as gaps.
- Composite Tree (`/composite/tree`) and the `GET /composite` resource list.
  Gaps.
- Batch binary parts (`binaryPartName`, `binaryPartNameAlias`, multipart
  bodies). Refused, gap.
- Subrequest headers beyond what Plan 31 accepts (none or `{}` in effect).
- Bulk API (Plan 32).
- Any UI: these are API-only resources, so there is no locale text.

## Anti-goals

- A second write path. Every write still goes through
  `records.Tx` `Create`/`Update`/`Delete`/`UpsertBy` via Plan 31's
  `runSubrequest`, so permissions, hooks, history and sharing apply. A node
  that writes without passing through `runSubrequest` is a failure even if
  the rows land.
- A graph whose failure leaves any of its writes committed, or one graph's
  failure undoing another graph's writes.
- A reference that crosses graphs, or a batch subrequest that resolves a
  reference: in Batch, `@{...}` text has no meaning and is never substituted.
- A storage failure reported as a partial success. Any storage failure
  (an unmapped database error, a failed savepoint, a cancelled context)
  rolls back the whole HTTP request and answers `500 SERVER_UNAVAILABLE`,
  as Plan 31 does.
- A request error turned into a `500`: a `4xx` `*APIError` produced before
  the transaction always reaches the client as that `4xx`.
- Error messages that echo request values (project rule).

## Constraints

- Go 1.25, PostgreSQL 17, pgx v5, API v65.0 only. Standard library and
  existing dependencies only.
- One PostgreSQL transaction per HTTP request (`Store.within`); partial
  success through pgx nested `Begin` (savepoints), as Plan 31.
- Every REST request's database work runs under the 15 s request context
  (`boundRequest` in `internal/platform/context.go`). The server's 30 s
  `WriteTimeout` (`cmd/salescompel/serve.go`) is not the binding limit. The
  largest allowed Graph and Batch requests must finish inside the 15 s
  bound; the large-graph HTTP test (plan Task 5) runs through the real
  handler, so it fails if they do not.
- No source file over 500 lines. `internal/platform/http.go` is 482 lines:
  its Composite branch moves out first (pure move), then dispatch for the
  two new paths is added in the moved function. `composite.go` (312) and
  `http_composite.go` (222) take only small seams; the new code goes into new
  files.
- The 1 MiB REST request-body limit in `http.go` stays as it is for both
  resources (decided: raising a guard is out of scope; a larger body fails
  to decode and answers `400 JSON_PARSER_ERROR`).
- CLEAN_ROOM: behaviour comes from public documentation, standards or an
  authorized observation. There is no authorized Salesforce org for this
  plan. Never read Salesforce CLI, plugin or JSforce source. No Salesforce
  prose or examples are copied; halt messages are the candidate's own text,
  with the error codes the guide is recalled to use.
- Full candidate acceptance and Playwright run only in CI.

## Evidence status (2026-12-09)

No authorized org exists, so nothing here is `observed`. The two
documentation pages could not be read when this spec was written:
`WebFetch` of developer.salesforce.com returned HTTP 403 for both, and per
the project rules that is a stop, not something to work around. So:

- Rules that Graph and Batch inherit from Plan 31 (subrequest grammar,
  reference syntax, `referenceId` syntax, allowed Composite routes,
  `PROCESSING_HALTED`) keep the status the Plan 31 record gives them
  (`documented`, sources c1 to c4 there).
- Every Graph- or Batch-specific rule below is **`assumed`**: it is the
  author's recollection of the public REST API Developer Guide, not a
  reading made for this plan. Each names the page it is expected to come
  from. Task 1 turns a row into `documented` only when someone reads that
  page in an ordinary browser session and records an independent summary
  (as Plan 31 did). Without that reading every row stays `assumed`, is
  listed as a gap, and the plan proceeds unchanged: the roadmap rule says
  Task 1 never blocks the plan.
- No Salesforce URL is cited as a source (in the record, `sources.yaml` or
  OpenAPI) unless Task 1 actually read that page.

Expected sources, by title only until Task 1 confirms a reading:

| Id | Page (REST API Developer Guide) | Covers |
| --- | --- | --- |
| g1 | "Composite Graph" resource | Graph request and response bodies |
| g2 | "Composite Graph Limits" | Graphs per request, nodes per graph, depth |
| g3 | "Composite Graph" introduction / "Using Composite Graph" | All-or-nothing per graph, references within a graph |
| b1 | "Composite Batch" resource ("Batch Request Body", "Batch Response Body") | Batch envelope, `haltOnError`, result shape |
| r1 | Salesforce release notes since Spring '26 (API v65.0+) | Any change to Graph or Batch |

| # | Claim | Status | Expected source |
| --- | --- | --- | --- |
| A1 | Graph request body is `{"graphs":[{"graphId", "compositeRequest":[...]}]}`; each node has the Composite subrequest shape (`method`, `url`, `referenceId`, `body`, `httpHeaders`) | assumed | g1 |
| A2 | Graph response is `{"graphs":[{"graphId", "graphResponse":{"compositeResponse":[...]}, "isSuccessful"}]}` (the candidate writes the keys in this order), one entry per graph in request order, HTTP 200 for a well-formed request | assumed | g1 |
| A3 | Each graph is all-or-nothing; a failed graph does not affect other graphs | assumed | g3 |
| A4 | In a failed graph, the failing node keeps its own error and every other node reports `PROCESSING_HALTED` (the same shape as Composite with `allOrNone: true`) | assumed | g1, c3 (Plan 31) |
| A5 | A node may reference only nodes of its own graph; `referenceId` values are unique within a graph and may repeat across graphs | assumed | g3 |
| A6 | `graphId` values are unique in a request | assumed | g1 |
| A7 | At most 500 nodes in one graph | assumed | g2 |
| A8 | A graph's depth (longest chain of references, counting nodes) is at most 15 | assumed | g2 |
| A9 | A limit on graphs per request exists; the author recalls 75, unverified | assumed | g2 |
| A10 | Graph has no `allOrNone` or `collateSubrequests` property | assumed | g1 |
| A11 | Graph nodes support the Composite subrequest resources | assumed | g1 |
| B1 | Batch request body is `{"batchRequests":[{"method","url","richInput"?}], "haltOnError"?}`; `haltOnError` defaults to `false` | assumed | b1 |
| B2 | Batch subrequest `url` is relative to `/services/data/` and starts with the version (`v65.0/sobjects/...`) | assumed | b1 |
| B3 | At most 25 subrequests per batch | assumed | b1 |
| B4 | Subrequests run serially in array order and are independent: a failure does not roll back earlier ones or stop later ones; references between subrequests are not supported | assumed | b1 |
| B5 | With `haltOnError: true`, after the first subrequest that fails, every remaining one reports status 412 with `BATCH_PROCESSING_HALTED` | assumed | b1 |
| B6 | Batch response is `{"hasErrors": bool, "results":[{"statusCode", "result"}]}`, HTTP 200 for a well-formed request; `result` is the body the standalone resource returns (`null` for 204), or the error array | assumed | b1 |
| B7 | `binaryPartName`/`binaryPartNameAlias` exist for multipart binary uploads | assumed | b1 |
| B8 | Batch supports more resource types than Composite (limits, describe, search, Connect) | assumed | b1 |
| B9 | How Graph and Batch count toward the daily API request limit | assumed (unknown); the candidate counts one per HTTP request | g1, b1 |

## Design

### Wire surface

Both paths are served only under `apiBase` (`/services/data/v65.0/`),
with the existing bearer auth, `Sforce-Limit-Info` header, API usage
count (one per HTTP request, unchanged; Decision 6) and error envelope
`[{"errorCode","message"}]`. Other methods answer `405 METHOD_NOT_ALLOWED`
as `POST /composite` does today.

#### `POST /composite/graph`

Request:

```json
{"graphs": [
  {"graphId": "g1", "compositeRequest": [
    {"method": "POST", "url": "/services/data/v65.0/sobjects/Account",
     "referenceId": "acct", "body": {"Name": "Synthetic"}},
    {"method": "POST", "url": "/services/data/v65.0/sobjects/Contact",
     "referenceId": "c", "body": {"LastName": "Synthetic", "AccountId": "@{acct.id}"}}
  ]},
  {"graphId": "g2", "compositeRequest": [ ... ]}
]}
```

- Top level: exactly `graphs` (required, non-empty array). Unknown keys,
  including `allOrNone` and `collateSubrequests`, are request errors (A10).
- Graph: exactly `graphId` (required string) and `compositeRequest`
  (required, non-empty array). `graphId` must match Plan 31's reference-ID
  pattern `^[A-Za-z0-9][A-Za-z0-9_]{0,79}$` (candidate choice; A6 only says
  unique) and be unique in the request.
- Node: decoded by Plan 31's `decodeSubrequest` unchanged, so the node
  shape, body rules, `httpHeaders` rules and reference syntax are exactly
  Composite's. `referenceId` is unique within its graph and may repeat in
  another graph (A5).
- References: Plan 31's grammar, resolved only against earlier nodes of the
  same graph. A reference to a node of another graph is the same request
  error as a reference to an unknown node (Decision 3).

Limits (all request errors, `400 INVALID_COMPOSITE_REQUEST`):

| Limit | Value | Status |
| --- | --- | --- |
| Nodes per graph | 500 | assumed (A7) |
| Depth per graph | 15 | assumed (A8) |
| Graphs per request | 75 | assumed (A9) |
| Nodes per request, all graphs together | 500 | candidate guard (Decision 2) |
| Query or Collections nodes per graph | 5 | Plan 31's Composite rule, applied per graph (Decision 2) |

Depth: a node with no reference has depth 1; a node that references nodes
has depth one more than the deepest node it references. The graph's depth
is the largest node depth.

Response (HTTP 200; keys in this order, matching A2 and the Go structs):

```json
{"graphs": [
  {"graphId": "g1",
   "graphResponse": {"compositeResponse": [
     {"body": {"id": "001...", "success": true, "errors": []}, "httpHeaders": {}, "httpStatusCode": 201, "referenceId": "acct"}, ...]},
   "isSuccessful": true},
  {"graphId": "g2",
   "graphResponse": {"compositeResponse": [
     {"body": [{"errorCode": "PROCESSING_HALTED", "message": "Composite transaction rolled back"}], "httpHeaders": {}, "httpStatusCode": 400, "referenceId": "a2"},
     {"body": [{"errorCode": "INVALID_FIELD", "message": "..."}], "httpHeaders": {}, "httpStatusCode": 400, "referenceId": "bad"}]},
   "isSuccessful": false}
]}
```

`compositeResponse` entries are Plan 31's `CompositeSubresponse` values,
produced by the same code, so a node's result equals what the same
subrequest returns inside `POST /composite` with `allOrNone: true`.

#### `POST /composite/batch`

Request:

```json
{"haltOnError": false, "batchRequests": [
  {"method": "POST", "url": "v65.0/sobjects/Account", "richInput": {"Name": "Synthetic"}},
  {"method": "GET", "url": "v65.0/sobjects/Account/001...?fields=Name"}
]}
```

- Top level: `batchRequests` (required array, 1 to 25 items, B3) and
  `haltOnError` (optional boolean, default `false`, B1). `null` or a
  non-boolean `haltOnError` and unknown keys are request errors.
- Subrequest: `method` (required: `GET`, `POST`, `PATCH`, `DELETE`, as
  Plan 31), `url` (required), `richInput` (required object for `POST` and
  `PATCH`, absent for `GET` and `DELETE`, the same rule as Plan 31's
  `body`). `binaryPartName` and `binaryPartNameAlias` are request errors
  (unsupported, gap). Any other key, including `referenceId`, `body` and
  `httpHeaders`, is a request error.
- `url`: `vNN.N/...` (B2) is prefixed with `/services/data/` and then
  parsed by Plan 31's `parseSubrequestURL`. A `url` that already starts
  with `/services/data/` is accepted as is (Decision 5). Anything else is a
  request error.
- No references (B4): a URL whose parsed route contains a reference is a
  request error, exactly like malformed URL syntax in Plan 31. `richInput`
  is never scanned or substituted, so a string such as `"@{a.id}"` is
  stored literally.
- Collections subrequests: a malformed Collections body or parameter, and
  an unknown or unreadable retrieve field, are that subrequest's item error
  (`400`, the code the standalone Collections route gives for the same
  input), not a whole-request error; the other subrequests run
  (Decision 9).
- Limits: 25 subrequests (B3). Plan 31's "at most 5 query or Collections
  subrequests" is a Composite rule and does not apply to Batch
  (Decision 4).

Response (HTTP 200):

```json
{"hasErrors": true, "results": [
  {"statusCode": 201, "result": {"id": "001...", "success": true, "errors": []}},
  {"statusCode": 400, "result": [{"errorCode": "INVALID_FIELD", "message": "..."}]},
  {"statusCode": 412, "result": [{"errorCode": "BATCH_PROCESSING_HALTED", "message": "Batch processing halted"}]}
]}
```

- `result` is the subrequest's success body, `null` for 204, or the
  one-element error array (B6).
- `hasErrors` is true when any result has `statusCode >= 400`, halted
  entries included. A `300` (upsert with several matches) is not an error,
  as in Plan 31.
- With `haltOnError: true`, the first result with `statusCode >= 400`
  stops execution; every later subrequest gets `412` and
  `BATCH_PROCESSING_HALTED` with the candidate's own message (B5). Earlier
  subrequests stay committed.

### Error classes (shared with Plan 31)

| Class | When | Answer |
| --- | --- | --- |
| Request error | Bad JSON or trailing data; unknown or missing keys; wrong types; bad `referenceId` syntax; duplicate `graphId` or `referenceId` within a graph; malformed subrequest URL; a reference that is malformed, forward, unknown or in another graph; a reference in a Batch URL; any limit. Graph only: Plan 31's Collections prevalidation (a malformed Collections body, a literal retrieve field that is unknown or unreadable) | Whole request `400`, nothing runs. `JSON_PARSER_ERROR` for unparseable JSON and bad `referenceId` syntax (Plan 31 decision 2), `INVALID_COMPOSITE_REQUEST` for the rest except the Collections checks, which keep Plan 31's codes (Decision 7) |
| Item error | Anything Plan 31 classifies as an item error: unsupported route `404`, wrong method `405`, record, field, permission and validation errors, `PROCESSING_HALTED` for an unresolvable reference at run time. Batch only: the Collections checks above (Decision 9) | Graph: the graph fails (`isSuccessful: false`), its writes roll back. Batch: that subrequest's result; the others run unless `haltOnError` |
| Storage error | Unmapped database error, savepoint failure, cancelled context (including the 15 s request bound) | Whole request `500 SERVER_UNAVAILABLE`; the request transaction rolls back, so nothing from any graph or subrequest is committed |

A graph-local prevalidation failure (for example a cross-graph reference in
graph 3) fails the whole request, not just graph 3 (Decision 3).

### Execution

Both run inside one request transaction (`Store.within`), which loads the
principal's access, catalog and sharing once, as `Store.Composite` does.

**Shared seams in Plan 31 code (no behaviour change for `/composite`):**

- `planComposite` becomes a call to `planSubrequests(subs, limits)`, where
  `limits` carries the subrequest cap, the query/Collections cap, a depth
  cap (0 = none), whether references are allowed, and whether Collections
  validation errors are item errors. `/composite` passes 25, 5, 0, allowed,
  request errors.
- `subPlan` gains `literal bool` (no reference resolution, no body
  substitution in `runSubrequest`) and `itemErr error` (returned by
  `runSubrequest` as the item error without dispatching).
- `executeComposite` is split. A new
  `runComposite(ctx, s, p, req, plans, begin) (CompositeResponse, halted bool, error)`
  takes the **already computed** plans and neither plans nor prevalidates:
  it opens the transaction with `begin`, runs the subrequests, and commits
  or rolls back. `executeComposite` keeps its checks (catalog present,
  `planComposite`, `prevalidateRetrieveFields`) and then calls
  `runComposite`, dropping `halted`, so `POST /composite` is unchanged. The
  25-subrequest cap therefore never applies to a graph: a graph's plans come
  from the graph limits.

**Graph.** `executeGraph` checks the catalog, plans every graph with the
graph limits, runs `prevalidateRetrieveFields` per graph (a `4xx`
`*APIError` is returned as is, before any transaction), then opens the
request-level transaction with `begin`. For each graph in request order it
calls `runComposite` with `AllOrNone: true`, that graph's plans, and
`begin` returning a savepoint of the request-level transaction. A graph
whose first item error halts it rolls back to its savepoint (Plan 31's
`haltAll` builds the entries) and is `isSuccessful: false`; a graph without
item errors releases its savepoint and is `isSuccessful: true`. Later graphs
then run in the same request transaction, which commits after the last
graph. Error mapping: an `*APIError` with status below 500 passes through
unchanged; anything else rolls back the request transaction and answers
`compositeUnavailable()` (`500`).

**Batch.** `executeBatch` checks the catalog and plans the subrequests
with the batch limits (no references, Collections checks as item errors).
It does not call `prevalidateRetrieveFields`: a bad retrieve field is found
at run time by the Collections executor (the same check Plan 31 uses for
fields that hold a reference) and becomes that subrequest's item error.
Each subrequest then runs through Plan 31's `runInSavepoint` in array
order, with an empty reference map. An item error rolls back only that
subrequest's savepoint; success releases it, so later subrequests see
earlier writes (B4: serial order). This is one request transaction, not one
transaction per subrequest (Decision 1): the visible result of a request
that completes equals independent commits, and a storage failure rolls back
everything instead of leaving a prefix committed.

### Permissions and isolation

Nothing new: every node and subrequest reaches records only through
`runSubrequest`, which applies Plan 33 object and field permissions, the
hidden-object rule (an object the user cannot read answers the same item
`404 NOT_FOUND` as an object that does not exist, D33-02), Plan 34 sharing
and RLS tenant isolation. Tests prove each on the new paths by comparing
answers that would differ if a check were missing:

- an object the user cannot read (`sobjects/Account/<id>` with Account
  revoked) against an object that does not exist (`sobjects/Nope__c/<id>`):
  the same item `404` body, in a graph and in a batch;
- another tenant's record ID against an unknown ID, both on an object the
  caller can read: the same item `404` body.

No recursion: a Composite, Graph node or Batch subrequest whose URL is
`/composite`, `/composite/graph` or `/composite/batch` is Plan 31's
unsupported route, an item `404` (already true today; pinned by a
regression test).

### OpenAPI

`api/candidate-openapi.yaml` gains `candidateCompositeGraph` and
`candidateCompositeBatch`, with closed schemas:

- `CompositeGraphRequest` (graphs 1–75, nodes 1–500, nodes reusing the
  Composite subrequest item schema) and `CompositeGraphResponse` (graph
  results reusing `CompositeResponse`);
- `CompositeBatchRequest` with its own subrequest item schema (`method`,
  `url`, `richInput`; no `referenceId`, `body` or `httpHeaders`;
  `batchRequests` 1–25) and `CompositeBatchResponse` with a result item
  schema: `statusCode` plus `result`, where `result` is `null` (204), a
  success body, or an error array; `412` entries carry
  `BATCH_PROCESSING_HALTED`.

`x-source` follows the status labels of `candidate-openapi-bulk.ts` and
`candidate-openapi-lifecycle.ts`: a scalar label, `assumed` for both
operations (from A1 to B9), `documented` only for an operation whose page
Task 1 actually read, never a Salesforce URL for an unread page. A new
`compat/clients/node/src/candidate-openapi-composite-graph.ts` holds the two
operations with their labels and a policy function, wired into the
operation list (`candidate-openapi-operations.ts`) and into
`operationPolicy` (`candidate-openapi-shell.ts`, beside `bulkPolicy`), so
the contract check `validateCandidateOpenAPI` enforces the labels. A Go
traffic test validates real exchanges, as `TestBulkOpenAPI` does. The API
file is not safety-critical.

### Code layout

| File | Content | Safety-critical |
| --- | --- | --- |
| `internal/platform/http.go` | Composite branch replaced by one dispatch call | yes (HTTP) |
| `internal/platform/http_composite_serve.go` (new) | `serveComposite`: dispatch for `/composite`, `/composite/graph`, `/composite/batch` | yes (HTTP) |
| `internal/platform/http_composite.go` | `planSubrequests` seam | yes (HTTP) |
| `internal/platform/http_composite_graph.go` (new) | Graph types, decoder, prevalidation (graph limits, depth) | yes (HTTP) |
| `internal/platform/http_composite_batch.go` (new) | Batch types, decoder, URL normalisation | yes (HTTP) |
| `internal/platform/composite.go` | `runComposite` split; `literal` and `itemErr` in `runSubrequest` | treat as yes (request transaction and write path) |
| `internal/platform/composite_graph.go` (new) | Graph executor, `Store.CompositeGraph` | treat as yes |
| `internal/platform/composite_batch.go` (new) | Batch executor, `Store.CompositeBatch` | treat as yes |
| `api/candidate-openapi.yaml` | Two operations, their schemas | no |
| `compat/clients/node/...` | OpenAPI label guard, acceptance tests, acceptance wiring | no, except that the acceptance contract and its tests are checks: tighten only |

`.userrules` 1.5 names the `internal/platform` HTTP files; the executor
files are on the same request path and hold the transaction boundary, so
the planner treats them the same way: full diff read, checks run by the
planner, and a `risk-reviewer` pass with no must-fix.

### Tests and acceptance

- Go unit tests (no database) for both decoders and prevalidation: every
  request-error case, every limit at its boundary (accepted at the limit,
  rejected one above), depth 15 and 16, cross-graph references, literal
  `@{...}` in `richInput`, and messages that never echo a request value.
- Go database tests: the seams (a literal plan stores `@{a.id}` as text);
  graphs above Composite's 25 (26 nodes, 500 nodes, 500 nodes over several
  graphs, the last through the real handler and so inside the 15 s bound);
  independence of graphs (a failed graph before and after a successful
  one); batch serial visibility, `haltOnError`, Collections item errors;
  storage failure rolls back everything (reusing `failingSavepointTx`);
  permissions and tenant isolation compared as above; HTTP shapes and
  `405`; the no-recursion regression pin.
- Existing Plan 24 and Plan 31 Composite and reference tests stay unchanged
  and green.
- OpenAPI traffic test for real Graph and Batch exchanges, and the label
  guard.
- Candidate acceptance (CI only): `candidate/composite/graph` in
  `compat/clients/node/test/candidate-composite-graph.test.ts` and
  `candidate/composite/batch` in `candidate-composite-batch.test.ts`,
  mirroring Plan 31's `candidate/composite/partial`: raw HTTPS plus an
  unmodified JSforce `Connection.request`, every possible create journaled
  before dispatch, persisted state checked by query. Both names and six new
  Go tests become required coverage, with the acceptance unit tests
  (`candidate-acceptance-run.test.ts`, `-contract.test.ts`,
  `-results.test.ts`) updated to require them.

### Task 1: documentation review

There is no authorized org. Task 1:

1. Asks the Director whether someone can read pages g1, g2, g3, b1 and the
   release notes r1 in an ordinary browser session (the agent does not work
   around the 403). If yes, rows A1 to B9 that the pages confirm become
   `documented` with the exact URL; a page that differs from this design
   wins, and the difference is recorded as a decision (D51-nn) unless it
   widens scope, which goes to the Director. If no, or if no answer comes,
   every row stays `assumed`, is listed as a gap, and the plan goes on
   unchanged.
2. Checks JSforce's public documentation (not its source) for a dedicated
   Graph or Batch method. If one exists, acceptance uses it as well as
   `request`.
3. Writes `docs/compat/plan-51-composite-graph-batch.md` (sources, status
   table, decisions D51-01 to D51-09, gaps G51-nn) and the OpenSpec change
   `openspec/changes/plan-51-composite-graph-batch/`.

## Decisions

All nine were decided by the planner 2026-12-09, as recommended. Task 1
may revise one only where a page actually read shows Salesforce behaves
differently (recorded as D51-nn); a revision that widens scope goes to the
Director.

1. **Batch transaction model.** Decided by the planner 2026-12-09: one
   request transaction with a savepoint per subrequest (Plan 31's model).
   The result of a completed request equals independent commits; a storage
   failure rolls back all subrequests, including ones Salesforce would have
   kept. The alternative, one tenant transaction per subrequest, would
   reload access and catalog per subrequest and need a partial-result
   answer for a mid-batch `500`. Recorded as a gap against B4.
2. **Graph limits.** Decided by the planner 2026-12-09: 500 nodes per graph,
   depth 15 and 75 graphs (unverified recollections, A7 to A9), plus a
   candidate cap of **500 nodes per request across all graphs**, and Plan
   31's 5 query/Collections nodes per graph. Reason for the request cap: the
   whole request is one transaction under the 15 s request context and the
   1 MiB body limit. The cap is confirmed by the large-graph HTTP test (500
   nodes over several graphs through the real handler, so inside the 15 s
   bound); if that test cannot pass reliably at 500, the cap is lowered to
   what it passes at, and the record says so. Gap if Salesforce allows more.
3. **A prevalidation failure inside one graph** (bad URL syntax, a forward
   or cross-graph reference). Decided by the planner 2026-12-09: whole
   request `400`, Plan 31's request class (fail closed), rather than failing
   only that graph.
4. **Plan 31's 5 query/Collections cap in Batch.** Decided by the planner
   2026-12-09: not applied. The brief's "the same limits" is read as the
   shared per-subrequest rules; the cap is a documented Composite rule
   (Plan 31 record row 6), not a Batch one. Only the 25-subrequest limit
   applies.
5. **Batch URL forms.** Decided by the planner 2026-12-09: accept
   `vNN.N/...` (B2) and `/services/data/vNN.N/...` (what Plan 31's parser
   takes); refuse everything else as a request error.
6. **API usage counting.** Decided by the planner 2026-12-09: one count per
   HTTP request, as for `/composite`; gap (B9).
7. **Envelope error codes.** Decided by the planner 2026-12-09: reuse
   `JSON_PARSER_ERROR` and `INVALID_COMPOSITE_REQUEST` as Plan 31 does; gap
   (as R20 is for Collections).
8. **Unmodified client for E2E.** Decided by the planner 2026-12-09: raw
   HTTP plus JSforce `Connection.request` (as `candidate-search.ts` already
   does for `parameterizedSearch`), mirroring Plan 31's "JSforce and raw
   HTTP". simple-salesforce (`restful`) and `sf api request rest` are not
   added; follow-up.
9. **Batch independence for Collections checks.** Plan 31 checks a
   Collections subrequest's body, literal parameters and literal retrieve
   fields before the transaction, as a whole-request error. Reused as is in
   Batch, one bad Collections subrequest would fail the whole batch with
   `400`, against B4. Decided by the planner 2026-12-09: in Batch these are
   the subrequest's item error. `planSubrequests` stores the Collections
   validation error in that subrequest's plan (`itemErr`) instead of
   returning it, `executeBatch` skips `prevalidateRetrieveFields`, and the
   retrieve-field check happens at run time in the Collections executor. In
   Graph and Composite nothing changes (a graph is all-or-nothing, so a
   whole-request `400` loses nothing there). Pinned by a test.

## Gaps and follow-ups (recorded, not built)

- Every `assumed` row until a human reads the pages.
- Composite Tree; `GET /composite` resource list.
- Batch binary parts and multipart.
- Batch and Graph subrequest types beyond Plan 31's set (B8).
- Per-subrequest commits in Batch under storage failure (Decision 1).
- More than 500 nodes per request (Decision 2).
- Graph/Batch-specific error codes and messages (Decision 7).
- API usage counting for Graph and Batch (Decision 6).
- Request bodies over 1 MiB.
- simple-salesforce and `sf` E2E coverage (Decision 8).

## Left to the builder

- Exact Go type and helper names, within the files above.
- How depth is computed (any linear pass over the earlier-only reference
  rule works).
- Field order inside Go structs, provided the JSON key order of the
  responses matches the examples above (for graph results: `graphId`,
  `graphResponse`, `isSuccessful`).
