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
- `assumed`: a candidate choice or the author's recollection of the public
  documentation, not a reading made for this plan. Each such row is listed as
  a gap (G51-01) until a person reads the page it is expected to come from.

## Reference review

- **Documentation pages.** The REST API Developer Guide pages on Composite
  Graph and Composite Batch could not be read by the agent: the site
  developer.salesforce.com answered the automated reader with HTTP 403 on
  2026-12-09. Per the project rules that refusal is a stop; no other fetcher,
  proxy or mirror was used.
- **Browser reading.** On 2026-12-09 the Director was asked whether a person
  can read pages g1, g2, g3, b1 and r1 (below) in an ordinary browser session
  and give an independent summary. The reading was requested and is pending;
  no answer had arrived when this record was written. Task 11 folds it in if
  it arrives, turning confirmed rows into `documented` with the page address
  and date.
- **Inherited rules.** What Graph nodes and Batch subrequests inherit from
  Plan 31 (subrequest grammar, reference syntax, `referenceId` syntax, the
  supported Composite routes, `PROCESSING_HALTED`) keeps the status the
  Plan 31 record gives it (`documented`, sources c1 to c4 there).
- **JSforce.** pending: JSforce public documentation not yet checked;
  acceptance uses Connection.request. JSforce source is never read.
- **Release notes.** Not reviewed (r1 pending, G51-01).
- **Org observation.** None; there is no authorized org.

## Sources

No page address is given for a page nobody read. Pages are named by title
only, with the ids the spec uses:

| Id | Page (REST API Developer Guide, by title) | Expected to cover | Read |
| --- | --- | --- | --- |
| g1 | "Composite Graph" resource | Graph request and response bodies | no (HTTP 403; browser reading pending) |
| g2 | "Composite Graph Limits" | Graphs per request, nodes per graph, depth | no (HTTP 403; browser reading pending) |
| g3 | "Composite Graph" introduction / "Using Composite Graph" | All-or-nothing per graph, references within a graph | no (HTTP 403; browser reading pending) |
| b1 | "Composite Batch" resource (request body, response body) | Batch envelope, `haltOnError`, result shape | no (HTTP 403; browser reading pending) |
| r1 | Salesforce release notes since API v65.0 | Any change to Graph or Batch | no (browser reading pending) |
| c1–c4 | Composite pages listed in the [Plan 31 record](plan-31-composite-collections.md) | Rules inherited from Plan 31 | as recorded there |

## Status table

| # | Claim | Status | Expected source |
| --- | --- | --- | --- |
| A1 | A Graph request holds a `graphs` array; each graph has a `graphId` and a `compositeRequest` array whose nodes have the Composite subrequest shape (`method`, `url`, `referenceId`, `body`, `httpHeaders`) | assumed | g1 |
| A2 | A Graph response holds a `graphs` array with one entry per graph in request order, each with `graphId`, `graphResponse` (holding `compositeResponse`) and `isSuccessful`, in that key order; HTTP 200 for a well-formed request | assumed | g1 |
| A3 | Each graph commits or rolls back as a unit; one graph's failure leaves the other graphs untouched | assumed | g3 |
| A4 | In a failed graph the failing node keeps its own error and every other node reports `PROCESSING_HALTED`, as Composite does with `allOrNone: true` | assumed | g1, c3 (Plan 31) |
| A5 | References reach only nodes of the same graph; `referenceId` is unique inside a graph and may repeat in another graph | assumed | g3 |
| A6 | `graphId` is unique within a request | assumed | g1 |
| A7 | A graph holds at most 500 nodes | assumed | g2 |
| A8 | A graph's depth (longest reference chain, counted in nodes) is at most 15 | assumed | g2 |
| A9 | The number of graphs per request is limited; 75 is recalled, not verified | assumed | g2 |
| A10 | A Graph request has no `allOrNone` and no `collateSubrequests` property | assumed | g1 |
| A11 | Graph nodes may use the Composite subrequest resources | assumed | g1 |
| B1 | A Batch request holds a `batchRequests` array of `{method, url, richInput?}` and an optional `haltOnError`, which defaults to `false` | assumed | b1 |
| B2 | A Batch subrequest `url` is relative to `/services/data/` and begins with the version (`v65.0/...`) | assumed | b1 |
| B3 | A batch holds at most 25 subrequests | assumed | b1 |
| B4 | Batch subrequests run one after another in array order and stand alone: a failure neither undoes earlier ones nor stops later ones; no references between them | assumed | b1 |
| B5 | With `haltOnError: true`, every subrequest after the first failure answers 412 with `BATCH_PROCESSING_HALTED` | assumed | b1 |
| B6 | A Batch response holds `hasErrors` and a `results` array of `{statusCode, result}`; HTTP 200 for a well-formed request; `result` is the standalone resource's body (`null` for 204) or its error array | assumed | b1 |
| B7 | Batch has `binaryPartName` and `binaryPartNameAlias` for multipart binary uploads | assumed | b1 |
| B8 | Batch accepts more resource types than Composite (for example limits, describe, search, Connect) | assumed | b1 |
| B9 | How Graph and Batch count toward the daily API request limit; the candidate counts one per HTTP request | assumed (unknown) | g1, b1 |

## Decisions

All nine are the spec's decisions, decided by the planner 2026-12-09. A
page read later may revise one only where it shows different behaviour; a
revision that widens scope goes to the Director.

| ID | Basis | Decision |
| --- | --- | --- |
| D51-01 | assumed (B4) | Batch transaction model, decided by the planner 2026-12-09: one request transaction with a savepoint per subrequest, as Plan 31 does. A completed request looks like independent commits; a storage failure rolls back every subrequest (G51-06). |
| D51-02 | assumed (A7–A9) | Graph limits, decided by the planner 2026-12-09: 500 nodes per graph, depth 15, 75 graphs, plus a candidate cap of 500 nodes per request across all graphs and Plan 31's 5 query or Collections nodes per graph. The request cap keeps one request inside the 15 s request bound and the 1 MiB body limit; the large-graph HTTP test confirms it, and the cap is lowered and recorded if that test cannot pass at 500 (G51-07). |
| D51-03 | candidate choice | Prevalidation failure inside one graph (bad URL syntax, forward or cross-graph reference), decided by the planner 2026-12-09: the whole request answers `400`, Plan 31's request class, failing closed instead of failing only that graph. |
| D51-04 | candidate choice | Plan 31's 5 query or Collections cap in Batch, decided by the planner 2026-12-09: not applied. That cap is a Composite rule (Plan 31 record row 6); Batch keeps only its 25-subrequest limit. |
| D51-05 | assumed (B2) | Batch URL forms, decided by the planner 2026-12-09: `vNN.N/...` and `/services/data/vNN.N/...` are accepted; any other form is a request error. |
| D51-06 | assumed (B9) | API usage counting, decided by the planner 2026-12-09: one count per HTTP request, as for `/composite` (G51-09). |
| D51-07 | candidate choice | Envelope error codes, decided by the planner 2026-12-09: reuse `JSON_PARSER_ERROR` and `INVALID_COMPOSITE_REQUEST` as Plan 31 does (G51-08). |
| D51-08 | candidate choice | Unmodified client for end-to-end tests, decided by the planner 2026-12-09: raw HTTP plus JSforce `Connection.request`; simple-salesforce and `sf api request rest` are a follow-up (G51-11). |
| D51-09 | candidate choice (B4) | Batch independence for Collections checks, decided by the planner 2026-12-09: a malformed Collections body or parameter, or an unknown or unreadable retrieve field, is that subrequest's item error in Batch, not a whole-request error; the other subrequests run. Graph and Composite keep Plan 31's whole-request error. |

## Gaps

| ID | Gap | What would settle it |
| --- | --- | --- |
| G51-01 | Rows A1 to A11 and B1 to B9 stay `assumed` until a person reads pages g1, g2, g3, b1 and r1 (browser reading requested 2026-12-09, pending) | a person reads the pages in a browser and records an independent summary; Task 11 folds it in |
| G51-02 | Composite Tree (`/composite/tree`) and the `GET /composite` resource list are not served | a later plan |
| G51-03 | Batch binary parts and multipart bodies (`binaryPartName`, `binaryPartNameAlias`) are refused | a later plan |
| G51-04 | Graph and Batch subrequest types beyond Plan 31's set (B8) answer item `404 NOT_FOUND` | a later plan |
| G51-05 | JSforce public documentation not yet checked for a dedicated Graph or Batch method | a reading of the JSforce documentation site (never its source) |
| G51-06 | Under a storage failure Batch rolls back every subrequest instead of keeping per-subrequest commits (D51-01) | an observation on an authorized org; a later plan if it matters |
| G51-07 | More than 500 nodes per request is refused (D51-02) | page g2 or an observation, and a load test inside the 15 s bound |
| G51-08 | Graph- and Batch-specific envelope error codes and messages (D51-07) | pages g1 and b1 or an observation |
| G51-09 | API usage counting for Graph and Batch (D51-06, B9) | pages g1 and b1 or an observation |
| G51-10 | Request bodies over 1 MiB are refused (the REST body limit stays) | a later decision on the body limit |
| G51-11 | simple-salesforce and `sf` end-to-end coverage (D51-08) | a follow-up plan |

## Implementation record
