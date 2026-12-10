# Plan 51 — Composite Graph and Composite Batch: documentation review and decisions

Status: 2026-12-09. Task 1 (documentation review) of
[Plan 51](../superpowers/plans/2026-12-09-plan-51-composite-graph-batch.md);
design in the
[spec](../superpowers/specs/2026-12-09-plan-51-composite-graph-batch-design.md).
Builds on the [Plan 31 record](plan-31-composite-collections.md), whose gap
R21 this plan implements. No Salesforce org was contacted: there is no
authorized org for this plan. No row is `observed`.

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). Nothing is copied from a
Salesforce page; every statement below is written in the project's own words.

- `documented`: a public Salesforce page, read for this plan, states the fact.
- `assumed`: a candidate choice, or a point the pages read for this plan do
  not state. Each such row or part of a row is listed as a gap (G51-01 or a
  more specific gap).

## Reference review

- **Documentation pages.** The automated reader was refused by
  developer.salesforce.com with HTTP 403 on 2026-12-09. Per the project rules
  that refusal was a stop; no other fetcher, proxy or mirror was used.
- **Browser reading.** At the Director's request, the REST API Developer
  Guide pages g1, g1s, g2, g3, b1, b1q and b1r (below) were then read
  2026-12-09 in a browser session (the agent's built-in browser). The
  statements below are independent summaries of what those pages say; no
  page prose or example is reproduced. Rows the pages confirm are
  `documented` with the page id; where a page differs from the original
  design, the page wins and the difference is a decision (D51-10 to D51-12).
- **Inherited rules.** What Graph nodes and Batch subrequests inherit from
  Plan 31 (subrequest grammar, reference syntax, `referenceId` syntax, the
  Composite result shape, `PROCESSING_HALTED`) keeps the status the Plan 31
  record gives it (`documented`, sources c1 to c4 there).
- **JSforce.** pending: JSforce public documentation not yet checked;
  acceptance uses Connection.request. JSforce source is never read.
- **Release notes.** Not read (r1, G51-01).
- **Org observation.** None; there is no authorized org.

## Sources

Page addresses are given only for pages that were read.

| Id | Page (REST API Developer Guide) | Used for | Read |
| --- | --- | --- | --- |
| g1 | [Composite Graph](https://developer.salesforce.com/docs/platform/api-rest/guide/resources-composite-graph.html) | Graph endpoint, request and response bodies, API call counting | yes, 2026-12-09, browser session |
| g1s | [Composite Subrequest (graph node)](https://developer.salesforce.com/docs/platform/api-rest/guide/resources-composite-graph-composite-subrequest.html) | Node properties, supported node URLs, failure limit | yes, 2026-12-09, browser session |
| g2 | [Composite Graph Limits](https://developer.salesforce.com/docs/platform/api-rest/guide/resources-composite-graph-limits.html) | Graphs, nodes, depth, distinct nodes, failure limit | yes, 2026-12-09, browser session |
| g3 | [Using Composite Graphs](https://developer.salesforce.com/docs/platform/api-rest/guide/resources-composite-graph-introduction.html) | All-or-nothing per graph, references within a graph, depth counting | yes, 2026-12-09, browser session |
| b1 | [Composite Batch](https://developer.salesforce.com/docs/platform/api-rest/guide/resources-composite-batch.html) | Batch resource, limits, execution, resource groups, versions, formats, counting | yes, 2026-12-09, browser session |
| b1q | [Batch Request Body](https://developer.salesforce.com/docs/platform/api-rest/guide/requests-composite-batch.html) | `batchRequests`, `haltOnError`, subrequest properties | yes, 2026-12-09, browser session |
| b1r | [Batch Response Body](https://developer.salesforce.com/docs/platform/api-rest/guide/responses-composite-batch.html) | `hasErrors`, `results` | yes, 2026-12-09, browser session |
| r1 | Salesforce release notes since API v65.0 (by title only) | Any change to Graph or Batch | no |
| c1–c4 | Composite pages listed in the [Plan 31 record](plan-31-composite-collections.md) | Rules inherited from Plan 31 | as recorded there |

## Status table

| # | Claim | Status | Source |
| --- | --- | --- | --- |
| A1 | A Graph request (`POST .../composite/graph`, JSON only, no request parameters) holds a `graphs` array; each graph has a `graphId` and a `compositeRequest` array of nodes with `method` (required; `DELETE`, `GET`, `PATCH`, `POST`, case-sensitive), `url` (required; version 50.0 or later), `referenceId` (required; Plan 31's syntax, case-sensitive) and an optional `body`. `httpHeaders` is not listed for nodes; the candidate keeps accepting it (D51-13) | documented, except `httpHeaders` (assumed, G51-13) | g1, g1s |
| A2 | A Graph response holds a `graphs` array, each entry with `graphId`, `graphResponse` (holding `compositeResponse`) and `isSuccessful`, in that key order. The top-level HTTP status is not stated; the candidate answers 200 for a well-formed request | documented, except the status 200 (assumed, G51-01) | g1 |
| A3 | Each graph commits or rolls back as a unit, never leaving a mix inside a graph; one graph's failure does not stop the other graphs | documented | g3 |
| A4 | A graph behaves as Composite with `allOrNone: true`: in a failed graph the failing node keeps its own error and every other node answers 400 (`PROCESSING_HALTED`) | documented | g3, c3 (Plan 31) |
| A5 | Nodes of one graph cannot reference nodes of another graph; `referenceId` is unique inside a graph (Plan 31's Composite rule). That a `referenceId` may repeat in another graph is not stated | documented, except the repeat across graphs (assumed, G51-01) | g3, c1 (Plan 31) |
| A6 | `graphId` is unique within a request | assumed (G51-01) | g1 does not state it |
| A7 | A graph holds at most 500 nodes | documented | g2 |
| A8 | A graph's depth is at most 15; a node with no parents is depth 1, and each reference edge adds one | documented | g2, g3 |
| A9 | A request holds at most 75 graphs | documented | g2 |
| A10 | A Graph request has no `allOrNone` and no `collateSubrequests` property (the body is only the `graphs` array) | documented | g1 |
| A11 | Graph nodes support only the sObject routes: `sobjects/{Type}` (POST), `sobjects/{Type}/{id}` (GET, PATCH, DELETE) and `sobjects/{Type}/{field}/{value}` (GET, PATCH, POST, DELETE; PATCH upserts). Query and Collections routes are not graph nodes (D51-10) | documented | g1s |
| A12 | A request holds at most 500 nodes across all its graphs | documented | g2 |
| A13 | A request holds at most 15 distinct node kinds, where two nodes differ when their API version, HTTP method or object type differ (D51-11) | documented | g2 |
| A14 | When more than 14 graphs fail, the remaining graphs are not processed: the failed graphs keep their errors and the remaining graphs show `PROCESSING_HALTED` (D51-12). The exact response shape of a halted graph is not given | documented, except the shape (assumed, G51-12) | g2, g1s |
| B1 | A Batch request holds `batchRequests` (required) and `haltOnError` (optional, default `false`); a subrequest has `method` (required), `url` (required), `richInput` (optional body) and the binary-part properties of B7. No headers at subrequest level | documented | b1q |
| B2 | A Batch subrequest `url` is relative and begins with the version (`vNN.N/...`) | documented | b1q |
| B3 | A batch holds at most 25 subrequests | documented | b1 |
| B4 | Batch subrequests run by the same user, one after another in array order, and are independent: no information passes between them; each successful one commits and later ones see it; a failure does not undo earlier commits | documented | b1 |
| B5 | With `haltOnError: true`, after a subrequest ends with a 400- or 500-range status every later one answers 412 with `BATCH_PROCESSING_HALTED`; the top level stays 200 with `hasErrors: true`. `haltOnError` applies only while processing: a request that cannot be deserialized (for example an invalid method or url in a subrequest) answers 400 as a whole and nothing runs | documented | b1q |
| B6 | A Batch response holds `hasErrors` (true when any result is in the 400 or 500 range) and a `results` array of `{statusCode, result}`; `result` is the subrequest's body (`null` for 204) or, for an error, a collection of `message` and `errorCode` | documented | b1r |
| B7 | `binaryPartName` and `binaryPartNameAlias` are optional and must be given together | documented | b1q |
| B8 | Batch supports more resource groups than Composite: limits, sObject resources (except blob and rich-text image retrieval), query, queryAll, search, Connect, Chatter (v34.0+) and actions (v35.0+) | documented | b1 |
| B9a | A Graph request counts as one call toward the API limits | documented | g1 |
| B9b | Each Batch subrequest counts toward the rate limits. Whether the outer Batch request is counted as well is not stated | documented, except the outer count (assumed, G51-09) | b1 |
| B10 | A Batch subrequest's version must lie between 34.0 and the version of the top-level Batch request | documented | b1 |
| B11 | Batch accepts JSON and XML, and a batch that runs longer than 10 minutes stops: the subrequests not yet run are not run | documented | b1 |

## Decisions

D51-01 to D51-09 are the spec's decisions, decided by the planner
2026-12-09; after the browser reading of 2026-12-09 the planner revised
D51-02 and D51-06 and added D51-10 to D51-13 the same day. A revision that
widens scope goes to the Director.

| ID | Basis | Decision |
| --- | --- | --- |
| D51-01 | documented (B4: per-subrequest commits) | Batch transaction model, decided by the planner 2026-12-09: one request transaction with a savepoint per subrequest, as Plan 31 does. b1 documents a commit per successful subrequest; for a request that completes, the candidate's savepoints look the same. A storage failure rolls back every subrequest (G51-06). |
| D51-02 | documented (A7, A8, A9, A12) | Graph limits, decided by the planner 2026-12-09, revised 2026-12-09 after the reading: 75 graphs, 500 nodes per graph, depth 15 and 500 nodes per request are all documented (g2). Plan 31's cap of 5 query or Collections nodes per graph is dropped, because graph nodes can no longer be query or Collections routes (D51-10). The large-graph HTTP test checks that 500 nodes finish inside the 15 s request bound; if it cannot pass at 500, the cap is lowered and recorded (G51-07). |
| D51-03 | candidate choice | Prevalidation failure inside one graph (bad URL syntax, forward or cross-graph reference), decided by the planner 2026-12-09: the whole request answers `400`, Plan 31's request class, failing closed instead of failing only that graph. |
| D51-04 | candidate choice | Plan 31's 5 query or Collections cap in Batch, decided by the planner 2026-12-09: not applied. That cap is a Composite rule (Plan 31 record row 6); Batch keeps only its 25-subrequest limit (B3). |
| D51-05 | documented for `vNN.N/...` (B2); candidate choice for `/services/data/vNN.N/...` | Batch URL forms, decided by the planner 2026-12-09: `vNN.N/...` (documented, b1q) and `/services/data/vNN.N/...` (candidate choice) are accepted; any other form is a request error. The candidate serves only v65.0, so a subrequest with another version is an item `404` (G51-14, against B10). |
| D51-06 | documented (B9a, B9b); outer Batch count assumed | API usage counting, decided by the planner 2026-12-09, revised 2026-12-09 after the reading: a Graph request counts once per HTTP request (g1). A Batch request counts once per subrequest (b1): the request is counted once on arrival as today, and after the body is parsed `n-1` more are added for `n` subrequests, before `Sforce-Limit-Info` is set from the total. Whether Salesforce also counts the outer request is G51-09. |
| D51-07 | candidate choice | Envelope error codes, decided by the planner 2026-12-09: reuse `JSON_PARSER_ERROR` and `INVALID_COMPOSITE_REQUEST` as Plan 31 does (G51-08). |
| D51-08 | candidate choice | Unmodified client for end-to-end tests, decided by the planner 2026-12-09: raw HTTP plus JSforce `Connection.request`; simple-salesforce and `sf api request rest` are a follow-up (G51-11). |
| D51-09 | documented (B4: subrequests independent) | Batch independence for Collections checks, decided by the planner 2026-12-09: a malformed Collections body or parameter, or an unknown or unreadable retrieve field, is that subrequest's item error in Batch, not a whole-request error; the other subrequests run. Composite keeps Plan 31's whole-request error; in Graph a Collections node is an unsupported route (D51-10). |
| D51-10 | documented (A11); the page differs from the original design | Graph node routes, decided by the planner 2026-12-09: a graph node whose route is not an sObject route (query, queryMore, any Collections route, or anything else) is an unsupported route: item `404 NOT_FOUND`, which fails and rolls back only that graph (Plan 31's mechanism for unsupported routes). The supported sObject routes are the candidate's existing create, read, update, delete and PATCH upsert; GET, POST and DELETE on the external-id path stay unsupported (item `404`, G51-04). |
| D51-11 | documented (A13) | Distinct node kinds, decided by the planner 2026-12-09: more than 15 distinct node kinds (API version, method, object type) in one request is a request error, a whole-request `400 INVALID_COMPOSITE_REQUEST` before anything runs (the error code is the candidate's, G51-08). |
| D51-12 | documented (A14); shape assumed | Graph failure limit, decided by the planner 2026-12-09: graphs run in request order; once the number of failed graphs exceeds 14 (at the 15th failure), every later graph is not run: it answers `isSuccessful: false` and each of its nodes is `400 PROCESSING_HALTED`, the same entry a halted node of a failed graph gets (G51-12). |
| D51-13 | candidate choice | Graph node headers, decided by the planner 2026-12-09: graph nodes keep accepting `httpHeaders` under Plan 31's rules, although g1s does not list the property (G51-13). |

## Gaps

| ID | Gap | What would settle it |
| --- | --- | --- |
| G51-01 | The release notes (r1) were not read. Parts that stay `assumed`: the Graph top-level status 200 (A2), a `referenceId` repeating across graphs (A5), unique `graphId` (A6); see also G51-09, G51-12 and G51-13 | a reading of the release notes since v65.0, and an observation on an authorized org |
| G51-02 | Composite Tree (`/composite/tree`) and the `GET /composite` resource list are not served | a later plan |
| G51-03 | Batch binary parts and multipart bodies (`binaryPartName`, `binaryPartNameAlias`, B7) are refused | a later plan |
| G51-04 | Batch subrequest types beyond Plan 31's set (B8: limits, describe, search, Connect, Chatter, actions and so on) answer item `404 NOT_FOUND`. In Graph, GET, POST and DELETE on the external-id path `sobjects/{Type}/{field}/{value}` (A11) answer item `404` | a later plan |
| G51-05 | JSforce public documentation not yet checked for a dedicated Graph or Batch method | a reading of the JSforce documentation site (never its source) |
| G51-06 | Under a storage failure Batch rolls back every subrequest instead of keeping per-subrequest commits (D51-01, B4) | an observation on an authorized org; a later plan if it matters |
| G51-07 | The 500-nodes-per-request limit is documented (A12); open is only whether 500 nodes run inside the candidate's 15 s request bound (D51-02) | the large-graph HTTP test (plan Task 5) |
| G51-08 | Graph- and Batch-specific envelope error codes and messages (D51-07, D51-11); the pages read do not name them | an observation |
| G51-09 | Whether Salesforce counts the outer Batch request in addition to its subrequests (D51-06, B9b) | an observation |
| G51-10 | Request bodies over 1 MiB are refused (the REST body limit stays) | a later decision on the body limit |
| G51-11 | simple-salesforce and `sf` end-to-end coverage (D51-08) | a follow-up plan |
| G51-12 | The exact response of graphs halted after more than 14 failures (D51-12, A14) | an observation |
| G51-13 | Graph nodes accept `httpHeaders`, which g1s does not list (D51-13, A1) | an observation |
| G51-14 | Not served: Batch subrequest versions other than v65.0 (B10; item `404`), the XML format and the 10-minute batch timeout (B11; the candidate's request bound is 15 s) | a later plan |

## Implementation record
