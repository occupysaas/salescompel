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
  in one request. Each graph is a list of Composite subrequests (nodes) on
  sObject routes that may reference earlier nodes of the same graph, and
  each graph commits or rolls back as a unit, without affecting the other
  graphs.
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
  references only between nodes of the same graph; nodes limited to sObject
  routes (Decision 10); graph, node, depth and distinct-kind limits
  (Decisions 2 and 11); the halt after more than 14 failed graphs
  (Decision 12); per-graph `isSuccessful`.
- `POST /services/data/v65.0/composite/batch`: independent subrequests in
  array order; `haltOnError` (default `false`); at most 25 subrequests;
  `hasErrors` plus one `{statusCode, result}` per subrequest.
- Every node and every batch subrequest is exactly a Plan 31 Composite
  subrequest underneath: same request/item/storage error classes, same
  permission checks, same hidden-object rule (D33-02), same tenant
  isolation. Batch subrequests have Plan 31's supported routes; graph nodes
  only its sObject routes, every other route being an unsupported route
  (Decision 10). The one other deliberate difference: in Batch, problems
  confined to one subrequest are that subrequest's item error, never a
  whole-request error (Decision 9).
- `POST /composite/batch` counts one API request per subrequest; a Graph
  request counts one (Decision 6).
- OpenAPI operations with status-labelled `x-source`, validated by the
  traffic validator.
- Black-box acceptance: raw HTTP and JSforce, run in CI only.
- A compatibility record for Plan 51 and R21 in the Plan 31 record marked
  implemented.

## Non-goals

- Subrequest types Plan 31 does not support (sObject describe, limits,
  search, Connect/Chatter, actions, QueryAll, blob reads, and so on). They
  answer the same item `404 NOT_FOUND` Plan 31 gives, and are listed as
  gaps. In Graph, GET, POST and DELETE on the external-id path
  (`sobjects/{Type}/{field}/{value}`), which g1s lists, are the same item
  `404` (gap).
- Batch subrequest versions other than v65.0, the XML format and the
  10-minute batch timeout (gap).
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
  with the error codes the guide names (g2, g1s, b1q).
- Full candidate acceptance and Playwright run only in CI.

## Evidence status (2026-12-09)

No authorized org exists, so nothing here is `observed`. When this spec
was first written, `WebFetch` of developer.salesforce.com returned HTTP 403,
and per the project rules that is a stop, not something to work around.

**Reading of 2026-12-09.** At the Director's request the REST API Developer
Guide pages g1, g1s, g2, g3, b1, b1q and b1r below were then read
2026-12-09 in a browser session (the agent's built-in browser). The
release notes (r1) were not read. The record
([plan-51-composite-graph-batch.md](../../compat/plan-51-composite-graph-batch.md))
holds the independent summary per page. Where a page differs from the
first version of this design, the page won and the difference is a
decision (10 to 12 below); the design sections below already follow it.

- Rules that Graph and Batch inherit from Plan 31 (subrequest grammar,
  reference syntax, `referenceId` syntax, the Composite result shape,
  `PROCESSING_HALTED`) keep the status the Plan 31 record gives them
  (`documented`, sources c1 to c4 there).
- A row a page read on 2026-12-09 states is `documented` with that page's
  id. What the pages do not state stays `assumed` and is a gap.
- A Salesforce URL is cited as a source (in the record, `sources.yaml` or
  OpenAPI) only for a page that was read.

Sources:

| Id | Page (REST API Developer Guide) | Covers | Read |
| --- | --- | --- | --- |
| g1 | [Composite Graph](https://developer.salesforce.com/docs/platform/api-rest/guide/resources-composite-graph.html) | Graph request and response bodies, call counting | 2026-12-09, browser session |
| g1s | [Composite Subrequest (graph node)](https://developer.salesforce.com/docs/platform/api-rest/guide/resources-composite-graph-composite-subrequest.html) | Node properties and supported node URLs | 2026-12-09, browser session |
| g2 | [Composite Graph Limits](https://developer.salesforce.com/docs/platform/api-rest/guide/resources-composite-graph-limits.html) | Graphs, nodes, depth, distinct node kinds, failure limit | 2026-12-09, browser session |
| g3 | [Using Composite Graphs](https://developer.salesforce.com/docs/platform/api-rest/guide/resources-composite-graph-introduction.html) | All-or-nothing per graph, references within a graph, depth | 2026-12-09, browser session |
| b1 | [Composite Batch](https://developer.salesforce.com/docs/platform/api-rest/guide/resources-composite-batch.html) | Limits, execution, resource groups, versions, formats, counting | 2026-12-09, browser session |
| b1q | [Batch Request Body](https://developer.salesforce.com/docs/platform/api-rest/guide/requests-composite-batch.html) | `batchRequests`, `haltOnError`, subrequest properties | 2026-12-09, browser session |
| b1r | [Batch Response Body](https://developer.salesforce.com/docs/platform/api-rest/guide/responses-composite-batch.html) | `hasErrors`, `results` | 2026-12-09, browser session |
| r1 | Salesforce release notes since API v65.0 (by title only) | Any change to Graph or Batch | not read |

| # | Claim | Status | Source |
| --- | --- | --- | --- |
| A1 | Graph request body is `{"graphs":[{"graphId", "compositeRequest":[...]}]}`, JSON only, no request parameters; each node has `method` (DELETE, GET, PATCH, POST), `url` (v50.0+), `referenceId` and an optional `body`. `httpHeaders` is not listed; the candidate keeps it (Decision 13) | documented, except `httpHeaders` (assumed) | g1, g1s |
| A2 | Graph response is `{"graphs":[{"graphId", "graphResponse":{"compositeResponse":[...]}, "isSuccessful"}]}` in that key order, one entry per graph in request order. The top-level status is not stated; the candidate answers 200 for a well-formed request | documented, except status 200 (assumed) | g1 |
| A3 | Each graph is all-or-nothing; a failed graph does not stop other graphs | documented | g3 |
| A4 | A graph behaves as Composite with `allOrNone: true`: the failing node keeps its own error and every other node reports `PROCESSING_HALTED` | documented | g3, c3 (Plan 31) |
| A5 | A node may reference only nodes of its own graph; `referenceId` values are unique within a graph (Plan 31's rule). That they may repeat across graphs is not stated | documented, except the repeat (assumed) | g3, c1 (Plan 31) |
| A6 | `graphId` values are unique in a request | assumed | g1 does not state it |
| A7 | At most 500 nodes in one graph | documented | g2 |
| A8 | A graph's depth is at most 15; a node with no parents has depth 1 and each reference edge adds one | documented | g2, g3 |
| A9 | At most 75 graphs per request | documented | g2 |
| A10 | Graph has no `allOrNone` or `collateSubrequests` property | documented | g1 |
| A11 | Graph nodes support only the sObject routes: `sobjects/{Type}` (POST), `sobjects/{Type}/{id}` (GET, PATCH, DELETE), `sobjects/{Type}/{field}/{value}` (GET, PATCH, POST, DELETE; PATCH upserts) | documented | g1s |
| A12 | At most 500 nodes per request across all graphs | documented | g2 |
| A13 | At most 15 distinct node kinds per request; nodes differ when API version, HTTP method or object type differ | documented | g2 |
| A14 | When more than 14 graphs fail, the remaining graphs are not processed and show `PROCESSING_HALTED`; the failed graphs keep their errors. The exact shape is not given | documented, except the shape (assumed) | g2, g1s |
| B1 | Batch request body is `{"batchRequests":[{"method","url","richInput"?}], "haltOnError"?}`; `haltOnError` defaults to `false`; no headers at subrequest level | documented | b1q |
| B2 | Batch subrequest `url` is relative and starts with the version (`v65.0/sobjects/...`) | documented | b1q |
| B3 | At most 25 subrequests per batch | documented | b1 |
| B4 | Subrequests run serially in array order by the same user and are independent: each success commits and later ones see it; a failure does not roll back earlier ones; no information passes between subrequests | documented | b1 |
| B5 | With `haltOnError: true`, after a subrequest with a 400- or 500-range status every remaining one reports 412 with `BATCH_PROCESSING_HALTED`; top level 200 with `hasErrors: true`. A request that cannot be deserialized answers 400 as a whole, nothing runs | documented | b1q |
| B6 | Batch response is `{"hasErrors": bool, "results":[{"statusCode", "result"}]}`; `result` is the subrequest's body (`null` for 204) or a collection of `message` and `errorCode` | documented | b1r |
| B7 | `binaryPartName` and `binaryPartNameAlias` are optional and come together | documented | b1q |
| B8 | Batch supports more resource groups than Composite (limits, sObject resources, query, queryAll, search, Connect, Chatter, actions) | documented | b1 |
| B9a | A Graph request counts as one API call | documented | g1 |
| B9b | Each Batch subrequest counts toward the rate limits. Whether the outer Batch request is counted too is not stated | documented, except the outer count (assumed) | b1 |
| B10 | A Batch subrequest's version lies between 34.0 and the top-level Batch version | documented | b1 |
| B11 | Batch accepts JSON and XML; a batch stops after 10 minutes and the rest is not run | documented | b1 |

## Design

### Wire surface

Both paths are served only under `apiBase` (`/services/data/v65.0/`),
with the existing bearer auth, `Sforce-Limit-Info` header, API usage
count (Graph: one per HTTP request; Batch: one per subrequest; Decision 6)
and error envelope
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
  Composite's. g1s does not list `httpHeaders` for graph nodes; the
  candidate keeps accepting it under Plan 31's rules (Decision 13).
  `referenceId` is unique within its graph and may repeat in another graph
  (A5; the repeat is assumed).
- Routes (A11, Decision 10): a node may use only the sObject routes the
  candidate already serves: create (`POST sobjects/{Type}`), read, update
  and delete (`GET`, `PATCH`, `DELETE sobjects/{Type}/{id}`) and upsert
  (`PATCH sobjects/{Type}/{field}/{value}`). Any other route (query,
  queryMore, every Collections route, `GET`, `POST` or `DELETE` on the
  external-id path, anything else) is planned as an unsupported route: an
  item `404 NOT_FOUND` that fails and rolls back only its graph.
- References: Plan 31's grammar, resolved only against earlier nodes of the
  same graph. A reference to a node of another graph is the same request
  error as a reference to an unknown node (Decision 3).

Limits (all request errors, `400 INVALID_COMPOSITE_REQUEST`):

| Limit | Value | Status |
| --- | --- | --- |
| Nodes per graph | 500 | documented (A7, g2) |
| Depth per graph | 15 | documented (A8, g2) |
| Graphs per request | 75 | documented (A9, g2) |
| Nodes per request, all graphs together | 500 | documented (A12, g2; Decision 2) |
| Distinct node kinds per request | 15 | documented (A13, g2; Decision 11) |

Plan 31's cap of 5 query or Collections subrequests does not apply to a
graph: such nodes are unsupported routes there (Decision 2).

Depth: a node with no reference has depth 1; a node that references nodes
has depth one more than the deepest node it references. The graph's depth
is the largest node depth.

Distinct node kinds (Decision 11): the kind of a node is its URL's version
segment, its method and, for an sObject route, its object type; for a
node that is not an sObject route, the first path segment after the
version takes the place of the object type. More than 15 different kinds
across all graphs of a request is a request error. The error code is the
candidate's (Decision 7).

Failure limit (A14, Decision 12): graphs run in request order. Once more
than 14 graphs have failed (at the 15th failed graph), no later graph runs:
each later graph answers `isSuccessful: false`, and each of its nodes is
`400 PROCESSING_HALTED` with the same entry a halted node of a failed graph
gets. The exact shape Salesforce uses is not given (gap).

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
  request error. b1 allows subrequest versions from 34.0 up to the
  top-level version (B10); the candidate serves only v65.0, so any other
  version is Plan 31's item `404` (gap).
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
| Request error | Bad JSON or trailing data; unknown or missing keys; wrong types; bad `referenceId` syntax; duplicate `graphId` or `referenceId` within a graph; malformed subrequest URL; a reference that is malformed, forward, unknown or in another graph; a reference in a Batch URL; any limit, including more than 15 distinct node kinds in a Graph request (Decision 11) | Whole request `400`, nothing runs. `JSON_PARSER_ERROR` for unparseable JSON and bad `referenceId` syntax (Plan 31 decision 2), `INVALID_COMPOSITE_REQUEST` for the rest (Decision 7) |
| Item error | Anything Plan 31 classifies as an item error: unsupported route `404`, wrong method `405`, record, field, permission and validation errors, `PROCESSING_HALTED` for an unresolvable reference at run time. Graph only: a node that is not an sObject route is an unsupported route `404` (Decision 10). Batch only: Plan 31's Collections checks (a malformed Collections body or parameter, an unknown or unreadable retrieve field), with the codes the standalone Collections route gives (Decision 9) | Graph: the graph fails (`isSuccessful: false`), its writes roll back. Batch: that subrequest's result; the others run unless `haltOnError` |
| Storage error | Unmapped database error, savepoint failure, cancelled context (including the 15 s request bound) | Whole request `500 SERVER_UNAVAILABLE`; the request transaction rolls back, so nothing from any graph or subrequest is committed |

A graph-local prevalidation failure (for example a cross-graph reference in
graph 3) fails the whole request, not just graph 3 (Decision 3).

### Execution

Both run inside one request transaction (`Store.within`), which loads the
principal's access, catalog and sharing once, as `Store.Composite` does.

**Shared seams in Plan 31 code (no behaviour change for `/composite`):**

- `planComposite` becomes a call to `planSubrequests(subs, limits)`, where
  `limits` carries the subrequest cap, the query/Collections cap, a depth
  cap (0 = none), whether references are allowed, whether Collections
  validation errors are item errors, and whether only sObject routes are
  served (`sobjectOnly`: any other route is planned as unsupported, an item
  `404`, and is not counted toward the query/Collections cap).
  `/composite` passes 25, 5, 0, allowed, request errors, all routes.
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

**Graph.** `executeGraph` checks the catalog and plans every graph with the
graph limits (sObject routes only, so no plan is a Collections route and
Plan 31's `prevalidateRetrieveFields` has nothing to check in a graph); a
`4xx` `*APIError` from planning, including the distinct-kind limit, is
returned as is, before any transaction. It then opens the request-level
transaction with `begin`. For each graph in request order it
calls `runComposite` with `AllOrNone: true`, that graph's plans, and
`begin` returning a savepoint of the request-level transaction. A graph
whose first item error halts it rolls back to its savepoint (Plan 31's
`haltAll` builds the entries) and is `isSuccessful: false`; a graph without
item errors releases its savepoint and is `isSuccessful: true`. Later graphs
then run in the same request transaction, which commits after the last
graph. `executeGraph` counts failed graphs; once the count exceeds 14, every
later graph is not run and gets the halted entries described under
"Failure limit" (Decision 12). Error mapping: an `*APIError` with status
below 500 passes through unchanged; anything else rolls back the request
transaction and answers `compositeUnavailable()` (`500`).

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

**API usage (Decision 6).** Every `/services/data/` request is already
counted once on arrival, which sets `Sforce-Limit-Info`. A Graph request
adds nothing. For a Batch request whose body decodes into `n`
subrequests, the handler adds `n-1` more to the tenant's daily count
(`internal/platform/api_usage.go`) before it writes the response and sets
`Sforce-Limit-Info` again from the new total. A body that fails to decode
adds nothing. A counting failure is logged without values and never fails
the request, as today; the header from arrival then stays.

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
`candidate-openapi-lifecycle.ts`: a scalar label, `documented` only for an
operation whose page Task 1 actually read, otherwise `assumed`, never a
Salesforce URL for an unread page. Task 1 read both pages (g1 and b1,
2026-12-09), so the rule gives `documented` for both operations. A new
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
| `internal/platform/api_usage.go` | Add `n` requests to the daily count for a Batch (Decision 6) | treat as yes (request path, usage accounting) |
| `api/candidate-openapi.yaml` | Two operations, their schemas | no |
| `compat/clients/node/...` | OpenAPI label guard, acceptance tests, acceptance wiring | no, except that the acceptance contract and its tests are checks: tighten only |

`.userrules` 1.5 names the `internal/platform` HTTP files; the executor
files are on the same request path and hold the transaction boundary, so
the planner treats them the same way: full diff read, checks run by the
planner, and a `risk-reviewer` pass with no must-fix.

### Tests and acceptance

- Go unit tests (no database) for both decoders and prevalidation: every
  request-error case, every limit at its boundary (accepted at the limit,
  rejected one above), depth 15 and 16, 15 and 16 distinct node kinds,
  cross-graph references, query and Collections nodes planned as
  unsupported routes in a graph, literal `@{...}` in `richInput`, and
  messages that never echo a request value.
- Go database tests: the seams (a literal plan stores `@{a.id}` as text);
  graphs above Composite's 25 (26 nodes, 500 nodes, 500 nodes over several
  graphs, the last through the real handler and so inside the 15 s bound);
  independence of graphs (a failed graph before and after a successful
  one); a query or Collections node failing only its graph with item
  `404`; the halt after more than 14 failed graphs; batch serial
  visibility, `haltOnError`, Collections item errors; API usage (a batch
  of 3 counts 3, a graph counts 1);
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

1. Done 2026-12-09: the Director was asked whether the pages could be read
   in a browser session (the agent does not work around the 403). At the
   Director's request pages g1, g1s, g2, g3, b1, b1q and b1r were read
   2026-12-09 in a browser session; the release notes r1 were not read.
   Rows the pages confirm are `documented` with the exact URL; where a page
   differed from this design, the page won and the difference is recorded
   as Decisions 10 to 12 (D51-10 to D51-12), and Decisions 2 and 6 were
   revised. Rows the pages do not settle stay `assumed` and are gaps.
2. Checks JSforce's public documentation (not its source) for a dedicated
   Graph or Batch method. If one exists, acceptance uses it as well as
   `request`.
3. Writes `docs/compat/plan-51-composite-graph-batch.md` (sources, status
   table, decisions D51-01 to D51-13, gaps G51-nn), the `sources.yaml`
   entries for the pages read, and the OpenSpec change
   `openspec/changes/plan-51-composite-graph-batch/`.

## Decisions

Decisions 1 to 9 were decided by the planner 2026-12-09, as recommended.
After the browser reading of 2026-12-09 the planner revised Decisions 2
and 6 and added Decisions 10 to 13 the same day, where a page read shows
Salesforce behaves differently or leaves a point open. A revision that
widens scope goes to the Director.

1. **Batch transaction model.** Decided by the planner 2026-12-09: one
   request transaction with a savepoint per subrequest (Plan 31's model).
   The result of a completed request equals independent commits; a storage
   failure rolls back all subrequests, including ones Salesforce would have
   kept. The alternative, one tenant transaction per subrequest, would
   reload access and catalog per subrequest and need a partial-result
   answer for a mid-batch `500`. b1 documents a commit per successful
   subrequest (B4); for a completed request the candidate looks the same.
   Recorded as a gap for the storage-failure case.
2. **Graph limits.** Decided by the planner 2026-12-09, revised 2026-12-09
   after the reading: 75 graphs, 500 nodes per graph, depth 15 and **500
   nodes per request across all graphs** are all documented (g2; A7, A8,
   A9, A12). Plan 31's cap of 5 query/Collections nodes per graph is
   dropped, because graph nodes can no longer be query or Collections
   routes (Decision 10). The whole request is one transaction under the
   15 s request context and the 1 MiB body limit, so the large-graph HTTP
   test (500 nodes over several graphs through the real handler, so inside
   the 15 s bound) confirms that 500 is reachable; if that test cannot pass
   reliably at 500, the cap is lowered to what it passes at, and the record
   says so.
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
   `vNN.N/...` (documented, B2) and `/services/data/vNN.N/...` (what Plan
   31's parser takes; candidate choice); refuse everything else as a
   request error. Only v65.0 is served, so another version is an item
   `404` (gap against B10).
6. **API usage counting.** Decided by the planner 2026-12-09, revised
   2026-12-09 after the reading: a Graph request counts once per HTTP
   request (documented, g1). A Batch request counts once per subrequest
   (documented, b1): it is counted once on arrival as today, and after the
   body is parsed `n-1` more are added for `n` subrequests, before
   `Sforce-Limit-Info` is set from the total. Whether Salesforce also
   counts the outer Batch request is a gap.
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
   Composite nothing changes; in Graph a Collections node is an unsupported
   route (Decision 10). The basis is documented: b1 says Batch subrequests
   are independent (B4). Pinned by a test.
10. **Graph node routes.** Documented (g1s, A11); the page differs from the
    first version of this design. Decided by the planner 2026-12-09: a
    graph node whose route is not an sObject route (query, queryMore, any
    Collections route, or anything else) is an unsupported route: item
    `404 NOT_FOUND`, which fails and rolls back only that graph (Plan 31's
    mechanism for unsupported routes). The sObject routes served are the
    candidate's existing create, read, update, delete and PATCH upsert;
    GET, POST and DELETE on the external-id path stay unsupported (item
    `404`, gap).
11. **Distinct node kinds.** Documented (g2, A13). Decided by the planner
    2026-12-09: more than 15 distinct node kinds (API version, method,
    object type) in one request is a request error, a whole-request
    `400 INVALID_COMPOSITE_REQUEST` before anything runs (the code is the
    candidate's, Decision 7).
12. **Graph failure limit.** Documented (g2, g1s, A14); the shape is
    assumed. Decided by the planner 2026-12-09: graphs run in request
    order; once the number of failed graphs exceeds 14 (at the 15th
    failure), every later graph is not run: it answers
    `isSuccessful: false` and each of its nodes is `400 PROCESSING_HALTED`,
    the same entry a halted node of a failed graph gets. Gap for the exact
    shape.
13. **Graph node headers.** Candidate choice. Decided by the planner
    2026-12-09: graph nodes keep accepting `httpHeaders` under Plan 31's
    rules, although g1s does not list it. Gap.

## Gaps and follow-ups (recorded, not built)

The record's gap table (G51-01 to G51-14) is the full list.

- Release notes (r1) not read; rows that stay `assumed`: Graph status 200
  (A2), `referenceId` repeating across graphs (A5), unique `graphId` (A6).
- Composite Tree; `GET /composite` resource list.
- Batch binary parts and multipart.
- Batch subrequest types beyond Plan 31's set (B8); in Graph, GET, POST and
  DELETE on the external-id path (Decision 10).
- Per-subrequest commits in Batch under storage failure (Decision 1).
- Whether 500 nodes per request run inside the 15 s bound (Decision 2).
- Graph/Batch-specific error codes and messages (Decisions 7 and 11).
- Whether Salesforce counts the outer Batch request (Decision 6).
- Request bodies over 1 MiB.
- simple-salesforce and `sf` E2E coverage (Decision 8).
- The exact shape of graphs halted after more than 14 failures
  (Decision 12).
- `httpHeaders` on graph nodes (Decision 13).
- Batch subrequest versions other than v65.0, the XML format and the
  10-minute batch timeout (B10, B11).

## Left to the builder

- Exact Go type and helper names, within the files above.
- How depth is computed (any linear pass over the earlier-only reference
  rule works).
- Field order inside Go structs, provided the JSON key order of the
  responses matches the examples above (for graph results: `graphId`,
  `graphResponse`, `isSuccessful`).
