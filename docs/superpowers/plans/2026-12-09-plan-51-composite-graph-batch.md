# Plan 51 — Composite Graph and Composite Batch Implementation Plan

> **For agentic workers:** work task by task (the project's own planner and
> `coder` agent; this fork does not use the Superpowers plugin). Steps use
> checkbox (`- [ ]`) syntax for tracking.

**Goal:** `POST /composite/graph` (several all-or-nothing graphs per request,
references only within a graph) and `POST /composite/batch` (independent
subrequests, `haltOnError`), built on Plan 31's subrequest grammar, routing,
executor, error classes and permission checks, reachable through raw HTTP
and an unmodified JSforce `Connection`.

**Architecture:** Two new envelopes (decoders and prevalidation in
`http_composite_graph.go` and `http_composite_batch.go`) and two thin
executors (`composite_graph.go`, `composite_batch.go`) that reuse Plan 31's
`decodeSubrequest`, `parseSubrequestURL`, `runSubrequest`, `runInSavepoint`
and `haltAll`. One request transaction per HTTP request; one savepoint per
graph or per batch subrequest. Seams in Plan 31 code (`planSubrequests`,
`subPlan.literal`, `subPlan.itemErr`, `runComposite` taking precomputed
plans) change nothing for `POST /composite`.

**Tech Stack:** Go 1.25, PostgreSQL 17 with RLS, pgx v5; Node TypeScript
acceptance harness (JSforce 3.11.0).

**Spec:** `docs/superpowers/specs/2026-12-09-plan-51-composite-graph-batch-design.md`.
Read it first. Where the plan and the spec differ, the spec wins and the plan
is corrected.

**Builds on:** `docs/compat/plan-31-composite-collections.md` (R21 becomes
implemented) and the Plan 31 code in `internal/platform/composite*.go`,
`http_composite.go`, `http_collections.go`.

## Global Constraints

- CLEAN_ROOM.md: behaviour comes from public documentation, standards or an
  authorized observation. There is no authorized org. developer.salesforce.com
  answered `WebFetch` with HTTP 403 when the spec was written: that is a stop,
  never worked around (no other fetcher, proxy or mirror). Every Graph/Batch
  claim is `assumed` until a human reads the page (Task 1); without that
  reading the plan runs unchanged and the claims are listed as gaps. No
  Salesforce URL is cited for a page nobody read. Never read Salesforce CLI,
  plugin, JSforce or simple-salesforce source. No Salesforce prose or
  examples copied; halt messages are the candidate's own text.
- Spec decisions 1 to 9 were decided by the planner 2026-12-09 and are
  followed as written.
- Paths: `/services/data/v65.0/composite/graph` and `/composite/batch`
  (`apiBase` in `internal/platform/http.go`). Other methods: `405
  METHOD_NOT_ALLOWED`.
- Limits: Graph 500 nodes per graph, depth 15, 75 graphs, 500 nodes per
  request in total, 5 query/Collections nodes per graph. Batch 25
  subrequests, no query sub-cap. Limit breaches are `400
  INVALID_COMPOSITE_REQUEST`.
- Halt codes and messages: graph nodes `PROCESSING_HALTED` / `Composite
  transaction rolled back` (Plan 31's `haltAll`, unchanged); batch `412
  BATCH_PROCESSING_HALTED` / `Batch processing halted`.
- Error mapping in the new executors: a `4xx` `*APIError` passes through
  unchanged; only storage failures become `500 SERVER_UNAVAILABLE`.
- Time: every REST request's database work runs under the 15 s request
  context (`boundRequest`, `internal/platform/context.go`), not the 30 s
  server `WriteTimeout`. No wall-clock assertion in any test; the bound is
  exercised by running the largest request through the real handler.
- One write path: every write goes through `runSubrequest` and so through
  `records.Tx`. No SQL into record tables from the new files.
- Plan 24 and Plan 31 tests stay unchanged and green. No assertion is edited
  or removed. Regression pattern used below:
  `REGRESSION='Composite|Collections|TestRef|TestPlan31'` (covers
  `composite*_test.go`, `composite_ref_test.go`, `http_composite_test.go`,
  `permissions_plan31_test.go`).
- No source file over 500 lines. `http.go` (482) only shrinks: Task 2 moves
  its Composite branch out. `composite.go` (312) and `http_composite.go`
  (222) take only the seams. In `compat/clients/node`,
  `src/candidate-acceptance-contract.ts` (496) and the helpers in
  `test/candidate-collections.test.ts` (399) get pure moves first (Task 9);
  `src/candidate-acceptance-run.ts` (494) grows by two lines.
- Safety-critical (`.userrules` 1.5, internal/platform HTTP files):
  `http.go`, `http_composite.go`, `http_composite_serve.go`,
  `http_composite_graph.go`, `http_composite_batch.go`. Treated the same:
  `composite.go`, `composite_graph.go`, `composite_batch.go` (request
  transaction and write path). For every task touching them the planner reads
  the full staged diff, runs the checks itself and gets a `risk-reviewer`
  pass with no must-fix. The acceptance contract files and their unit tests
  are checks: they may only tighten, and get the same review.
  `api/candidate-openapi.yaml` is not safety-critical.
- Every commit: `git commit -s`, the message names `Refs #58`, and ends with
  `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Local checks only (acceptance and Playwright run in CI only, never
  locally):
  - focused tests: `TEST_DATABASE_URL=<throwaway PG17> TEST_IDENTITY_URL=<identity URL> go test -p 2 ./internal/platform -run '<Pattern>' -count=1 > "${TMPDIR:-/tmp}/salescompel-p51-t<N>.log" 2>&1; echo rc=$?`,
    then read the tail. A database test skipped for want of the URLs did not
    pass;
  - `gofmt -l .` prints nothing; `go vet ./...`;
  - `sh scripts/check-file-size.sh`;
  - for `compat/clients/node/`: `npm run typecheck`, `npm run format:check`
    and the focused unit tests named in the task;
  - after each commit: `sh scripts/check-dco.sh upstream/main HEAD`.

## Review Focus

- **Graphs above 25 nodes.** A graph of 26 and of 500 nodes, and 500 nodes
  over several graphs, answer `200` with every row present; the planner's
  25 cap never reaches a graph. `TestCompositeGraphLimits`,
  `TestHTTPCompositeGraphLarge` (Task 5).
- **Graph independence.** A failed graph before and after a successful one:
  only the successful graphs' rows exist. `TestCompositeGraphIndependent`.
- **Storage failure is never partial, request errors are never 500.**
  `TestCompositeGraphStorageFailure`, `TestCompositeBatchStorageFailure`,
  and the retrieve-field `400` in `TestCompositeGraphLimits`.
- **No cross-graph reference.** `@{acct.id}` in graph 2 where `acct` exists
  only in graph 1 is a whole-request `400`. `TestDecodeCompositeGraph`.
- **Batch independence.** One bad Collections subrequest is its own `400`,
  the others run (Decision 9). `TestCompositeBatchCollectionsItemError`.
- **Batch never substitutes.** `richInput` text `@{a.id}` is stored as is.
  `TestRunCompositeLiteralPlan` (Task 3), `TestCompositeBatchLiteralText`.
- **Same access on every path.** Unreadable object vs nonexistent object,
  and other tenant's ID vs unknown ID, give equal item `404` bodies.
  `TestCompositeGraphPermissions`, `TestCompositeBatchPermissions`.
- **`/composite` unchanged.** The `REGRESSION` set passes after every task
  without edits.

## File map

| Files | Responsibility |
| --- | --- |
| `internal/platform/http_composite_serve.go` (new) | `serveComposite`: dispatch for `/composite`, `/composite/graph`, `/composite/batch` |
| `internal/platform/http_composite.go` | `planSubrequests(subs, limits)` seam |
| `internal/platform/composite.go` | `runComposite(…, plans, begin)` returning `halted`; `literal` and `itemErr` in `runSubrequest` |
| `internal/platform/http_composite_graph.go` (+ test) | Graph types, `decodeCompositeGraph`, `planGraph` |
| `internal/platform/composite_graph.go` (+ test) | `executeGraph`, `Store.CompositeGraph` |
| `internal/platform/http_composite_batch.go` (+ test) | Batch types, `decodeCompositeBatch`, `batchURL` |
| `internal/platform/composite_batch.go` (+ test) | `executeBatch`, `Store.CompositeBatch` |
| `internal/platform/http_composite_graph_openapi_test.go` (new) | Traffic validation of real exchanges |
| `api/candidate-openapi.yaml`, `compat/clients/node/src/candidate-openapi-composite-graph.ts` (new), `candidate-openapi-operations.ts`, `candidate-openapi-shell.ts` | Operations, schemas, label guard |
| `compat/clients/node/src/candidate-acceptance-names.ts`, `candidate-acceptance-database-coverage.ts`, `candidate-composite-acceptance-support.ts` (new, Task 9 moves) | Room under 500 lines |
| `compat/clients/node/test/candidate-composite-graph.test.ts`, `candidate-composite-batch.test.ts` (new), acceptance wiring and its unit tests | Acceptance |
| `docs/compat/plan-51-composite-graph-batch.md` (new), `docs/compat/plan-31-composite-collections.md`, `openspec/changes/plan-51-composite-graph-batch/` | Records |

---

### Task 1: Documentation review, compatibility record, OpenSpec change

**Files:**
- Create: `docs/compat/plan-51-composite-graph-batch.md`
- Create: `openspec/changes/plan-51-composite-graph-batch/proposal.md`, `tasks.md`, `specs/composite-graph-batch/spec.md`

- [ ] **Step 1: Ask the Director** whether someone can read, in an ordinary
  browser session, the REST API Developer Guide pages the spec lists as g1
  ("Composite Graph"), g2 ("Composite Graph Limits"), g3 (Composite Graph
  introduction), b1 ("Composite Batch", request and response body) and the
  release notes since API v65.0 (r1). The agent does not fetch
  developer.salesforce.com another way. The task does not wait: without a
  reading (no, or no answer before Step 4), every row A1 to B9 stays
  `assumed` and becomes a gap, and the rest of the plan is unchanged. A
  reading that arrives later is folded in by Task 11.
- [ ] **Step 2: If pages were read,** record an independent summary per page
  (no copied prose or examples), the exact URL and the date. A row the page
  confirms becomes `documented`. A page that differs from the spec wins:
  write it as decision D51-nn and correct the spec and this plan in the same
  commit, unless it widens scope, which goes to the Director (for example
  graph nodes needing resources Plan 31 does not support).
- [ ] **Step 3: Check JSforce's public documentation** (jsforce.github.io,
  never its source) for a dedicated Graph or Batch method. Record the
  result. If one exists, Task 10 uses it as well as `Connection.request`.
- [ ] **Step 4: Write the compatibility record** in the style of
  `docs/compat/plan-53-quotes.md` (no org was observed): Reference review
  (with the 403 noted), Sources (titles; URLs only for pages read), Status
  table (A1 to B9 with status and source), Decisions D51-01 to D51-09 (the
  spec's nine decisions, "decided by the planner 2026-12-09"), Gaps G51-nn
  (every gap in the spec's list, plus every row still `assumed`), and an
  empty Implementation record section.
- [ ] **Step 5: Write the OpenSpec change** like
  `openspec/changes/plan-53-quotes/`: `proposal.md` (Why, What Changes,
  Impact, link to the record), `tasks.md` (Tasks 1 to 11 of this plan as
  unticked boxes), and `specs/composite-graph-batch/spec.md` with
  `## ADDED Requirements`, one `### Requirement:` per spec section (Graph
  envelope, Graph limits, Graph execution, Batch envelope, Batch execution,
  haltOnError, Batch independence, Error classes, Permissions and isolation,
  OpenAPI), each with a `#### Scenario:` in WHEN/THEN form whose values
  match the tests below.
- [ ] **Step 6: Check:** every `developer.salesforce.com` URL in the record
  belongs to a page Step 2 recorded as read (`grep -n 'developer\.salesforce\.com' docs/compat/plan-51-composite-graph-batch.md`);
  `sh scripts/check-file-size.sh`.
- [ ] **Step 7: Commit** `docs(compat): Plan 51 documentation review and OpenSpec change`.

### Task 2: Move the Composite dispatch out of `http.go` (pure move)

**Files:**
- Create: `internal/platform/http_composite_serve.go`
- Modify: `internal/platform/http.go:296-311` (the `parts[0] == "composite" && len(parts) == 1` block)

**Interfaces:**
- Produces `func serveComposite(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string)` holding exactly the moved block (the `method(w, r, "POST")` check, `decodeComposite`, `s.Composite`, `writeJSON(w, 200, ...)`).
- `http.go` keeps one call in place of the block: `if parts[0] == "composite" && len(parts) == 1 { serveComposite(s, ctx, p, w, r, parts); return }` (formatted by gofmt).

- [ ] **Step 1: Move the block.** No other change. Review with
  `git diff --color-moved=zebra`.
- [ ] **Step 2: Run** `-run "$REGRESSION"`. Expected: PASS, no test edited.
  `wc -l internal/platform/http.go` is below 482.
- [ ] **Step 3: Checks** (gofmt, vet, file size). Planner reads the full diff;
  `risk-reviewer` on the staged diff (pure move: expect no must-fix).
- [ ] **Step 4: Commit** `refactor(composite): move the Composite dispatch out of http.go`.

### Task 3: Shared seams in the Plan 31 planner and executor

**Files:**
- Modify: `internal/platform/http_composite.go` (`planComposite` →
  `planSubrequests`), `internal/platform/composite.go` (`runComposite`,
  `literal`, `itemErr`)
- Create: `internal/platform/composite_seams_test.go`

**Interfaces:**
- `type planLimits struct{ subrequests, queries, depth int; references, itemCollections bool }`;
  `var compositeLimits = planLimits{subrequests: 25, queries: 5, depth: 0, references: true, itemCollections: false}`.
- `func planSubrequests(subs []CompositeSubrequest, l planLimits) ([]subPlan, error)`:
  today's `planComposite` body with the limits taken from `l`:
  - `l.depth > 0`: a graph deeper than `l.depth` is `compositeInvalid()`;
  - `!l.references`: a route reference (`route.refs()` non-empty) is
    `compositeInvalid()`, `bodyRefs` is not called, and every plan gets
    `literal: true`;
  - `l.itemCollections`: an error from `validateCollectionsSubrequest` is
    stored in that plan's `itemErr` instead of being returned.
- `planComposite(req)` becomes `planSubrequests(req.CompositeRequest, compositeLimits)`.
- `subPlan` gains `literal bool` and `itemErr error`. In `runSubrequest`:
  a non-nil `plan.itemErr` returns `fail(plan.itemErr)` before anything
  else; when `plan.literal`, the reference loop, the single-reference URL
  check and `substituteBody` are skipped and `sub.Body` is used as is.
- `func runComposite(ctx context.Context, s *Store, p Principal, req CompositeRequest, plans []subPlan, begin func(context.Context) (pgx.Tx, error)) (CompositeResponse, bool, error)`:
  today's `executeComposite` body from `begin` onwards. It takes the plans
  it is given and calls neither `planComposite` nor
  `prevalidateRetrieveFields`. It returns `halted == true` exactly when it
  returns through `haltAll`.
- `executeComposite` keeps the catalog check, `planComposite` and
  `prevalidateRetrieveFields` (`composite.go:62-72` today), then calls
  `runComposite` with those plans and drops `halted`.

- [ ] **Step 1: Write failing unit tests** (no database) in
  `composite_seams_test.go`:
  - `TestPlanSubrequestsLimits`: with
    `planLimits{subrequests: 3, queries: 1, references: true}`, 3 creates pass
    and 4 fail with `400 INVALID_COMPOSITE_REQUEST`; 2 query subrequests
    (`GET /services/data/v65.0/query?q=SELECT+Id+FROM+Account`) fail; with
    `subrequests: 500`, 26 creates pass.
  - `TestPlanSubrequestsDepth`: a chain where node `n0` creates an Account
    and node `i` creates a Contact with `AccountId: "@{n<i-1>.id}"`: with
    `planLimits{subrequests: 500, queries: 5, depth: 15, references: true}`,
    15 nodes pass and 16 fail with `INVALID_COMPOSITE_REQUEST`; with
    `depth: 0` the 16-node chain passes; two independent chains of 15 in one
    list (30 nodes) pass with `depth: 15`.
  - `TestPlanSubrequestsLiteral`: with `references: false`, a body
    `{"Name": "@{a.id}"}` passes and its plan has `literal == true`; the URL
    `/services/data/v65.0/sobjects/Account/@{a.id}` fails with
    `INVALID_COMPOSITE_REQUEST`.
  - `TestPlanSubrequestsCollectionsItemErr`: a Collections create
    (`POST /services/data/v65.0/composite/sobjects`) whose body is
    `{"records":[{"Name":"x"}]}` (no `attributes`): with
    `itemCollections: false` the call returns a `400`; with
    `itemCollections: true` it returns no error and that plan's `itemErr`
    is the same `400` error.
- [ ] **Step 2: Write failing database tests** in the same file, built like
  the storage part of `TestCompositePartialRecovery` (catalog loaded into
  `a.Catalog`, `begin` over `s.pool.Begin`):
  - `TestRunCompositeLiteralPlan`: `subs` = one `POST sobjects/Account` with
    body `{"Name":"@{a.id}"}`; `plans` from `planSubrequests(subs, planLimits{subrequests: 25, queries: 5, references: false})`;
    `runComposite(ctx, s, a, CompositeRequest{CompositeRequest: subs}, plans, begin)`
    returns status `201`, `halted == false`, and the record read back has
    `Name == "@{a.id}"`. Without the `literal` handling this subrequest is
    `400 PROCESSING_HALTED`.
  - `TestRunCompositeItemErrPlan`: a plan with `itemErr` set (from
    `itemCollections: true` as above) followed by an Account create named
    `P51 after itemErr`, run with `AllOrNone: false`: entry 0 is `400` with
    the stored error's code, entry 1 is `201`, and
    `countNamed("P51 after itemErr") == 1`.
- [ ] **Step 3: Run** `-run 'TestPlanSubrequests|TestRunComposite'`.
  Expected: FAIL (undefined `planSubrequests`, `runComposite`).
- [ ] **Step 4: Implement the seams.** Depth: keep `depth map[string]int` in
  the loop; a node's depth is 1 plus the largest depth among the IDs its
  references name (references only name earlier nodes, so one pass works).
- [ ] **Step 5: Run** `-run "TestPlanSubrequests|TestRunComposite|$REGRESSION"`.
  Expected: PASS; every existing test unchanged.
- [ ] **Step 6: Checks**, planner diff read, `risk-reviewer` pass.
- [ ] **Step 7: Commit** `refactor(composite): planner limits, literal and item-error plans, runComposite`.

### Task 4: Graph envelope and prevalidation

**Files:**
- Create: `internal/platform/http_composite_graph.go`, `internal/platform/http_composite_graph_test.go`

**Interfaces:**
- `type CompositeGraphRequest struct{ Graphs []CompositeGraph }`;
  `type CompositeGraph struct{ GraphID string; CompositeRequest []CompositeSubrequest }`.
- `type CompositeGraphResponse struct{ Graphs []CompositeGraphResult `json:"graphs"` }`;
  `type CompositeGraphResult struct{ GraphID string `json:"graphId"`; GraphResponse CompositeResponse `json:"graphResponse"`; IsSuccessful bool `json:"isSuccessful"` }`
  (field order gives the key order `graphId`, `graphResponse`,
  `isSuccessful`, as in the spec's example and A2).
- `const maxGraphs = 75; maxGraphNodes = 500; maxGraphRequestNodes = 500; maxGraphDepth = 15`;
  `var graphLimits = planLimits{subrequests: maxGraphNodes, queries: maxCompositeQueries, depth: maxGraphDepth, references: true}`.
- `func decodeCompositeGraph(r io.Reader) (CompositeGraphRequest, error)`:
  raw-map decoding like `decodeComposite` (trailing data and bad JSON:
  `compositeJSONError()`; top keys exactly `graphs`; graph keys exactly
  `graphId`, `compositeRequest`); `graphId` must match `compositeRefID` and
  be unique; each node through `decodeSubrequest` with the same
  `referenceId` check `decodeComposite` does (`compositeRefIDError()`);
  total nodes over `maxGraphRequestNodes` and graphs over `maxGraphs` are
  `compositeInvalid()`; then `planGraph`.
- `func planGraph(req CompositeGraphRequest) ([][]subPlan, error)`: one
  `planSubrequests(g.CompositeRequest, graphLimits)` per graph, so
  `referenceId` uniqueness and reference resolution are per graph.

- [ ] **Step 1: Write failing tests** in `http_composite_graph_test.go`.
  Helper `graphJSON(graphs ...string)` builds `{"graphs":[...]}`; node
  `create(ref, name)` is `{"method":"POST","url":"/services/data/v65.0/sobjects/Account","referenceId":"<ref>","body":{"Name":"<name>"}}`.
  - `TestDecodeCompositeGraph` accepts:
    - two graphs `g1`, `g2`, each with a node `a` (same `referenceId` in two graphs);
    - a graph with `acct` and a Contact node `{"LastName":"x","AccountId":"@{acct.id}"}`;
    - 75 graphs of 1 node; 1 graph of 26 nodes; 1 graph of 500 nodes; a
      depth-15 chain; 5 query nodes in each of two graphs.
  - `TestDecodeCompositeGraph` rejects with `400` and the code shown, and the
    message never contains `private_marker`:
    - `{}`, `{"graphs":[]}`, `{"graphs":null}`, `{"graphs":[null]}` → `INVALID_COMPOSITE_REQUEST`;
    - an extra top key `"allOrNone":true`, and `"private_marker":1` → `INVALID_COMPOSITE_REQUEST`;
    - an extra graph key `"collateSubrequests":false` → `INVALID_COMPOSITE_REQUEST`;
    - missing `graphId`, `graphId` `""`, `"bad-id"`, `123`, a duplicate `graphId` → `INVALID_COMPOSITE_REQUEST`;
    - `"compositeRequest":[]` → `INVALID_COMPOSITE_REQUEST`;
    - 76 graphs; 501 nodes in one graph; 300 + 201 nodes in two graphs; a
      depth-16 chain; 6 query nodes in one graph → `INVALID_COMPOSITE_REQUEST`;
    - `@{acct.id}` in `g2` where `acct` is only in `g1` → `INVALID_COMPOSITE_REQUEST`;
    - a forward reference inside one graph → `INVALID_COMPOSITE_REQUEST`;
    - a duplicate `referenceId` inside one graph → `INVALID_COMPOSITE_REQUEST`;
    - `referenceId` `"bad-ref"` → `JSON_PARSER_ERROR`;
    - `{` and a valid body followed by ` {}` → `JSON_PARSER_ERROR`.
- [ ] **Step 2: Run** `-run 'TestDecodeCompositeGraph'`. Expected: FAIL
  (undefined `decodeCompositeGraph`).
- [ ] **Step 3: Implement** the types, decoder and `planGraph`.
- [ ] **Step 4: Run** `-run "TestDecodeCompositeGraph|$REGRESSION"`. Expected: PASS.
- [ ] **Step 5: Checks**, planner diff read, `risk-reviewer` pass.
- [ ] **Step 6: Commit** `feat(composite): Composite Graph envelope and limits`.

### Task 5: Graph execution and endpoint

**Files:**
- Create: `internal/platform/composite_graph.go`, `internal/platform/composite_graph_test.go`
- Modify: `internal/platform/http_composite_serve.go` (route `/composite/graph`), `internal/platform/http.go` (the Task 2 dispatch condition becomes `parts[0] == "composite" && (len(parts) == 1 || len(parts) == 2 && (parts[1] == "graph" || parts[1] == "batch"))`; `batch` answers `404 NOT_FOUND` until Task 7)

**Interfaces:**
- `func (s *Store) CompositeGraph(ctx context.Context, p Principal, req CompositeGraphRequest) (CompositeGraphResponse, error)`:
  `s.within(...)` then `executeGraph(ctx, s, p, req, s.begin)`, as `Store.Composite` does.
- `func executeGraph(ctx context.Context, s *Store, p Principal, req CompositeGraphRequest, begin func(context.Context) (pgx.Tx, error)) (CompositeGraphResponse, error)`:
  1. `p.Catalog == nil` → `compositeUnavailable()`;
  2. `plans, err := planGraph(req)`; then `prevalidateRetrieveFields` per
     graph with that graph's plans. Any error here is returned as is (a
     `4xx` `*APIError`), before any transaction;
  3. `tx, err := begin(ctx)`;
  4. for each graph `g`:
     `resp, halted, err := runComposite(ctx, &st, p, CompositeRequest{AllOrNone: true, CompositeRequest: g.CompositeRequest}, plans[g], func(ctx context.Context) (pgx.Tx, error) { return tx.Begin(ctx) })`,
     `IsSuccessful = !halted`;
  5. on `err`: an `*APIError` with `Status < 500` is returned unchanged;
     anything else rolls back `tx` and returns `compositeUnavailable()`;
  6. commit `tx`.
- `serveComposite` for `graph`: `POST` only, `decodeCompositeGraph`,
  `s.CompositeGraph`, `writeJSON(w, 200, result)`.

- [ ] **Step 1: Write failing tests** in `composite_graph_test.go`, using
  `testStore`, `principals`, `countNamed`, `entryCode` and
  `failingSavepointTx` from the Plan 31 tests, and `newReadFixture`,
  `f.profile`, `f.revoke`, `f.do`, `wantFailure` for HTTP and permissions:
  - `TestCompositeGraphLimits` (fails without Task 3's precomputed plans,
    because a 26-node graph would hit the 25 cap inside `runComposite` and
    answer `500`):
    - one graph of 26 Account creates named `P51 L26` → `isSuccessful: true`,
      26 entries of `201`, `countNamed("P51 L26") == 26`;
    - one graph of 500 Account creates named `P51 L500` → `isSuccessful: true`,
      `countNamed("P51 L500") == 500`;
    - five graphs of 100 Account creates each named `P51 L5x100` → all
      `isSuccessful: true`, `countNamed("P51 L5x100") == 500`;
    - a graph whose Collections retrieve names a literal unknown field
      (`POST /services/data/v65.0/composite/sobjects/Account`,
      `{"ids":["<id>"],"fields":["Nope__c"]}`) → `executeGraph` returns an
      `*APIError` with `Status 400` and code `INVALID_FIELD` (not `500`).
  - `TestHTTPCompositeGraphLarge`: through the real handler (`f.do`, so the
    15 s request context applies), five graphs of 100 Account creates →
    `200`, every graph `isSuccessful: true`, 500 rows. No timing assertion;
    the step records the observed duration in the compat record. If this test
    cannot pass reliably, lower `maxGraphRequestNodes` to the size it passes
    at and record that (spec Decision 2).
  - `TestCompositeGraphIndependent`: graphs, in order:
    `g1` = Account `P51 g1` (`acct`) + Contact `{"LastName":"P51 c1","AccountId":"@{acct.id}"}`;
    `g2` = Account `P51 g2` (`a2`) + Contact `{"Bogus":true}` (`bad`);
    `g3` = Account `P51 g3`.
    Expected: `graphs[*].graphId == ["g1","g2","g3"]`;
    `isSuccessful == [true,false,true]`; `g1` statuses `[201,201]`; `g2`
    statuses `[400,400]` with codes `[PROCESSING_HALTED, INVALID_FIELD]`;
    `g3` status `[201]`; every entry has `httpHeaders == {}`;
    `countNamed` is 1 for `P51 g1` and `P51 g3`, 0 for `P51 g2`; the Contact
    read back has `AccountId` equal to `g1`'s Account id.
  - `TestCompositeGraphNodeResultsMatchComposite`: the same two-node graph
    sent as `POST /composite` with `allOrNone: true` and as one graph gives
    equal `compositeResponse` entries apart from the new ids.
  - `TestCompositeGraphStorageFailure`: `executeGraph` with `begin`
    returning `&failingSavepointTx{Tx: tx, after: 1}` and two graphs of one
    Account each named `P51 storage`: error is `*APIError` with `Status 500`
    and code `SERVER_UNAVAILABLE`, the response has no graphs, and
    `countNamed("P51 storage") == 0`.
  - `TestCompositeGraphPermissions`: `newReadFixture`,
    `f.profile("Standard User")`, `f.revoke("Standard User", "Account")`; as
    the limited user, graph `g1` = `GET /services/data/v65.0/sobjects/Account/<f.account>`,
    graph `g2` = `GET /services/data/v65.0/sobjects/Nope__c/<f.account>`.
    Expected: both `isSuccessful: false`, both nodes `404 NOT_FOUND`, and
    the two error bodies are equal (a missing readability check would make
    `g1` a `200`). Tenant isolation: tenant B's admin (`principals`) gets,
    for `GET sobjects/Account/<tenant A's account id>` and for
    `GET sobjects/Account/<an unknown id with the 001 prefix>`, equal
    `404 NOT_FOUND` bodies (a missing isolation would make the first a `200`).
  - `TestHTTPCompositeGraph`: `POST composite/graph` returns `200`; the
    raw body starts with `{"graphs":[{"graphId":` and each graph object's
    keys appear in the order `graphId`, `graphResponse`, `isSuccessful`;
    `graphResponse` keys are exactly `["compositeResponse"]`.
    `GET composite/graph` → `405 METHOD_NOT_ALLOWED`. `{` → `400
    JSON_PARSER_ERROR`. A request with a cross-graph reference → `400
    INVALID_COMPOSITE_REQUEST` and no row created.
  - `TestCompositeNoNesting` (regression pin, not new behaviour: Plan 31's
    `classify` already makes these unsupported routes, so this test passes
    before the change and must keep passing): inside `POST /composite`, the
    subrequest URLs `/services/data/v65.0/composite`, `/composite/graph`
    and `/composite/batch` are item `404 NOT_FOUND`; the same for a graph
    node.
- [ ] **Step 2: Run** `-run 'TestCompositeGraph|TestHTTPCompositeGraph'`.
  Expected: FAIL (undefined `executeGraph`, route `404`).
  `-run TestCompositeNoNesting` passes already (regression pin).
- [ ] **Step 3: Implement** `executeGraph`, `Store.CompositeGraph` and the
  route.
- [ ] **Step 4: Run** `-run "TestCompositeGraph|TestHTTPCompositeGraph|TestCompositeNoNesting|$REGRESSION"`.
  Expected: PASS.
- [ ] **Step 5: Checks**, planner diff read, `risk-reviewer` pass.
- [ ] **Step 6: Commit** `feat(composite): Composite Graph execution and endpoint`.

### Task 6: Batch envelope and prevalidation

**Files:**
- Create: `internal/platform/http_composite_batch.go`, `internal/platform/http_composite_batch_test.go`

**Interfaces:**
- `type CompositeBatchRequest struct{ HaltOnError bool; BatchRequests []CompositeSubrequest }`
  (subrequests carry a synthetic, never-returned `ReferenceID` `b0`…`b24`
  so the Plan 31 planner accepts them).
- `type CompositeBatchResponse struct{ HasErrors bool `json:"hasErrors"`; Results []CompositeBatchResult `json:"results"` }`;
  `type CompositeBatchResult struct{ StatusCode int `json:"statusCode"`; Result any `json:"result"` }`.
- `const maxBatchSubrequests = 25`;
  `var batchLimits = planLimits{subrequests: maxBatchSubrequests, queries: maxBatchSubrequests, depth: 0, references: false, itemCollections: true}`.
- `func decodeCompositeBatch(r io.Reader) (CompositeBatchRequest, error)`:
  top keys `batchRequests` (required, 1 to 25) and `haltOnError` (optional,
  `decodeBool`); subrequest keys `method`, `url`, `richInput`;
  `binaryPartName`, `binaryPartNameAlias` and any other key →
  `compositeInvalid()`; `richInput` follows Plan 31's body rule (required
  object for POST/PATCH, absent for GET/DELETE, decoded with `decodeExact`);
  `url` normalised by `batchURL`; then `planSubrequests(subs, batchLimits)`.
- `func batchURL(raw string) (string, bool)`: `v<digits>.<digits>/...` →
  `"/services/data/" + raw`; a URL starting with `/services/data/` is kept;
  anything else is `false` (request error).

- [ ] **Step 1: Write failing tests** in `http_composite_batch_test.go`:
  - `TestDecodeCompositeBatch` accepts:
    - `{"batchRequests":[{"method":"GET","url":"v65.0/sobjects/Account/001000000000000AAA"}]}` (`HaltOnError == false`);
    - the same with `"haltOnError":true` (`HaltOnError == true`);
    - `{"method":"POST","url":"/services/data/v65.0/sobjects/Account","richInput":{"Name":"x"}}`;
    - `{"method":"POST","url":"v65.0/sobjects/Account","richInput":{"Name":"@{a.id}"}}`, kept literally in `Body`;
    - 25 subrequests; 25 query subrequests (`v65.0/query?q=SELECT+Id+FROM+Account`);
    - a Collections create with `{"records":[{"Name":"x"}]}` (no
      `attributes`): accepted, its plan has `itemErr` set (Decision 9).
  - `TestDecodeCompositeBatch` rejects with `400 INVALID_COMPOSITE_REQUEST`
    (message without `private_marker`):
    - `{}`, `{"batchRequests":[]}`, `{"batchRequests":null}`, 26 subrequests;
    - `"haltOnError":null`, `"haltOnError":"true"`, an extra top key `"private_marker":1`;
    - subrequest keys `referenceId`, `body`, `httpHeaders`, `binaryPartName`, `binaryPartNameAlias`;
    - POST without `richInput`, GET with `richInput`, `"richInput":null`, `"richInput":[]`;
    - method `PUT`; url `sobjects/Account`, `/v65.0/sobjects/Account`, `""`;
    - url `v65.0/sobjects/Account/@{a.id}`.
  - `{` and a valid body followed by ` {}` → `400 JSON_PARSER_ERROR`.
  - `TestBatchURL`: `v65.0/query?q=x` → `/services/data/v65.0/query?q=x`;
    `v64.0/sobjects/Account` is accepted (later an item `404`, as Plan 31
    does for other versions); `vX/sobjects` and `services/data/v65.0` are
    refused.
- [ ] **Step 2: Run** `-run 'TestDecodeCompositeBatch|TestBatchURL'`.
  Expected: FAIL.
- [ ] **Step 3: Implement** the types, `batchURL` and the decoder.
- [ ] **Step 4: Run** `-run "TestDecodeCompositeBatch|TestBatchURL|$REGRESSION"`. Expected: PASS.
- [ ] **Step 5: Checks**, planner diff read, `risk-reviewer` pass.
- [ ] **Step 6: Commit** `feat(composite): Composite Batch envelope`.

### Task 7: Batch execution and endpoint

**Files:**
- Create: `internal/platform/composite_batch.go`, `internal/platform/composite_batch_test.go`
- Modify: `internal/platform/http_composite_serve.go` (route `/composite/batch`), `internal/platform/composite_graph_test.go` (extend `TestCompositeNoNesting`)

**Interfaces:**
- `func (s *Store) CompositeBatch(ctx context.Context, p Principal, req CompositeBatchRequest) (CompositeBatchResponse, error)`:
  `s.within(...)` then `executeBatch(ctx, s, p, req, s.begin)`.
- `func executeBatch(ctx context.Context, s *Store, p Principal, req CompositeBatchRequest, begin func(context.Context) (pgx.Tx, error)) (CompositeBatchResponse, error)`:
  `p.Catalog == nil` → `compositeUnavailable()`;
  `planSubrequests(req.BatchRequests, batchLimits)` (a `4xx` is returned as
  is); **no** `prevalidateRetrieveFields` (Decision 9); `begin`; for each
  subrequest `runInSavepoint(ctx, &st, p, sub, plan, map[string]any{})`; a
  storage error rolls back and returns `compositeUnavailable()`; the result
  entry is built the way `runComposite` builds a partial-mode entry
  (`Result` = success body, `nil` for 204, or `[]*APIError{api}`); once an
  entry has `StatusCode >= 400` and `HaltOnError` is set, every later entry
  is `{412, []*APIError{{Status: 412, Code: "BATCH_PROCESSING_HALTED", Message: "Batch processing halted"}}}`
  without running; `HasErrors` is true when any entry has
  `StatusCode >= 400`; commit at the end.

- [ ] **Step 1: Write failing tests** in `composite_batch_test.go`:
  - `TestCompositeBatchIndependent`: subrequests
    `POST v65.0/sobjects/Account {"Name":"P51 b1"}`,
    `POST v65.0/sobjects/Contact {"Bogus":true}`,
    `POST v65.0/sobjects/Account {"Name":"P51 b3"}`.
    Expected: `HasErrors == true`; statuses `[201,400,201]`; result 1 code
    `INVALID_FIELD`; `countNamed` 1 for `P51 b1` and `P51 b3`.
  - `TestCompositeBatchHaltOnError`: the same with `HaltOnError: true`.
    Expected: statuses `[201,400,412]`; result 2 is exactly
    `[{"errorCode":"BATCH_PROCESSING_HALTED","message":"Batch processing halted"}]`
    after JSON encoding; `countNamed("P51 b1") == 1`, `countNamed("P51 b3") == 0`.
  - `TestCompositeBatchCollectionsItemError` (Decision 9): subrequests
    (1) `POST v65.0/composite/sobjects` with `{"records":[{"Name":"P51 cbad"}]}`
    (no `attributes`), (2) `POST v65.0/composite/sobjects/Account` with
    `{"ids":["<existing id>"],"fields":["Nope__c"]}`, (3)
    `POST v65.0/sobjects/Account {"Name":"P51 cok"}`. Expected: `200`, not a
    request error; result 1 is `400` with the code the standalone
    `POST composite/sobjects` route returns for the same body (asserted by
    calling that route in the test); result 2 is `400 INVALID_FIELD`;
    result 3 is `201`; `countNamed("P51 cok") == 1`,
    `countNamed("P51 cbad") == 0`. Without Decision 9 the whole batch is a
    `400`.
  - `TestCompositeBatchSerialOrder`: `POST Account {"Name":"P51 seen"}`, then
    `GET v65.0/query?q=SELECT+Name+FROM+Account+WHERE+Name='P51 seen'` (URL
    encoded). Expected: statuses `[201,200]`, query `totalSize == 1`;
    `HasErrors == false`.
  - `TestCompositeBatchResults`: `PATCH v65.0/sobjects/Account/<id> {"Name":"P51 renamed"}`
    → `204` with `Result == nil` (JSON `null`); `GET v65.0/sobjects/Account/<id>?fields=Name`
    → `200` with `Name == "P51 renamed"`; `DELETE` → `204`; an unsupported
    route `GET v65.0/limits` → `404 NOT_FOUND`; `GET v64.0/sobjects/Account/<id>` → `404`.
  - `TestCompositeBatchLiteralText`: `POST Account {"Name":"@{a.id}"}` →
    `201`; the record's Name reads back as `@{a.id}`.
  - `TestCompositeBatchStorageFailure`: `executeBatch` with
    `&failingSavepointTx{Tx: tx, after: 1}` and two creates named
    `P51 bstorage`: `500 SERVER_UNAVAILABLE`, no results,
    `countNamed("P51 bstorage") == 0`.
  - `TestCompositeBatchPermissions`: limited user with Account revoked:
    `GET v65.0/sobjects/Account/<f.account>` and
    `GET v65.0/sobjects/Nope__c/<f.account>` give equal `404 NOT_FOUND`
    results, and a following Contact query
    (`v65.0/query?q=SELECT+Id+FROM+Contact+LIMIT+1`) still answers `200`
    (`HaltOnError` false). Tenant B's admin: `GET sobjects/Account/<tenant A's id>`
    and `GET sobjects/Account/<unknown 001 id>` give equal `404` results.
  - `TestHTTPCompositeBatch`: `POST composite/batch` → `200`, top-level keys
    exactly `["hasErrors","results"]`, each result's keys exactly
    `["result","statusCode"]` (sorted); `GET composite/batch` →
    `405 METHOD_NOT_ALLOWED`; 26 subrequests → `400 INVALID_COMPOSITE_REQUEST`.
  - Extend `TestCompositeNoNesting` (regression pin) with a Batch
    subrequest whose url is `v65.0/composite/graph` → item `404`.
- [ ] **Step 2: Run** `-run 'TestCompositeBatch|TestHTTPCompositeBatch'`.
  Expected: FAIL.
- [ ] **Step 3: Implement** `executeBatch`, `Store.CompositeBatch` and the
  route.
- [ ] **Step 4: Run** `-run "TestCompositeBatch|TestHTTPCompositeBatch|TestCompositeNoNesting|TestCompositeGraph|$REGRESSION"`.
  Expected: PASS.
- [ ] **Step 5: Checks**, planner diff read, `risk-reviewer` pass.
- [ ] **Step 6: Commit** `feat(composite): Composite Batch execution and endpoint`.

### Task 8: OpenAPI, label guard and traffic validation

**Files:**
- Modify: `api/candidate-openapi.yaml`, `compat/clients/node/src/candidate-openapi-operations.ts`, `compat/clients/node/src/candidate-openapi-shell.ts`
- Create: `compat/clients/node/src/candidate-openapi-composite-graph.ts`, `compat/clients/node/test/candidate-openapi-composite-graph.test.ts`, `internal/platform/http_composite_graph_openapi_test.go`

**Interfaces:**
- Operations `candidateCompositeGraph` (`post /services/data/v65.0/composite/graph`)
  and `candidateCompositeBatch` (`post .../composite/batch`), responses
  `200`, `400`, `401`, `403`, `404`, `405` (`MethodError`), `500`, as
  `candidateCompositeAtomic`.
- Schemas, all closed (`additionalProperties: false`):
  - `CompositeGraphRequest`: `graphs` 1–75 items of
    `{graphId, compositeRequest}`, `compositeRequest` 1–500 items reusing the
    Composite subrequest item schema;
  - `CompositeGraphResponse`: `graphs` items `{graphId, graphResponse, isSuccessful}`,
    `graphResponse` reusing `CompositeResponse`;
  - `CompositeBatchSubrequest`: `method` (enum GET, POST, PATCH, DELETE),
    `url`, `richInput` (object); no `referenceId`, `body` or `httpHeaders`;
    `CompositeBatchRequest`: `batchRequests` 1–25 of it, `haltOnError`
    boolean;
  - `CompositeBatchResult`: `statusCode` (integer) and `result`, where
    `result` is `null` (204), a success body, or an error array
    (`[{errorCode, message, fields?}]`); a `412` entry's `errorCode` is
    `BATCH_PROCESSING_HALTED`; `CompositeBatchResponse`: `hasErrors`
    boolean and `results` array of `CompositeBatchResult`.
- `x-source` is a status label, as for the Plan 32 and Plan 30 operations:
  `assumed` for both operations, or `documented` for one whose page Task 1
  actually read. No Salesforce URL for an unread page.
- `candidate-openapi-composite-graph.ts`, modelled on
  `candidate-openapi-bulk.ts` (header comment naming the label meaning and
  `docs/compat/plan-51-composite-graph-batch.md`):
  `export const compositeGraphOperations = [[path, "post", id, ["200"], label], …]`
  and `export function compositeGraphPolicy(path, id, operation): boolean`
  that throws when `operation["x-source"]` differs from the label.
  `candidate-openapi-operations.ts` spreads the operations (without the
  label) beside `candidateCompositeAtomic`; `operationPolicy` in
  `candidate-openapi-shell.ts` calls `compositeGraphPolicy` beside
  `bulkPolicy`. `validateCandidateOpenAPI` (`candidate-openapi-contract.ts`)
  then enforces both lists unchanged.

- [ ] **Step 1: Write failing tests.**
  - `test/candidate-openapi-composite-graph.test.ts`: the served document
    passes `validateCandidateOpenAPI`; changing either operation's
    `x-source` to another label, or to a URL, makes it throw.
  - `TestCompositeGraphBatchOpenAPI` in Go, modelled on `TestBulkOpenAPI`
    (skips only when `compat/clients/node/node_modules/tsx` is missing; a
    skip is reported as not run): real exchanges for a successful and a
    failed graph, a batch with `haltOnError` (a `201`, a `400`, a `412`), a
    batch with a `204` (`result: null`), `405` on GET for both, and a `400`
    envelope error each, validated with the candidate traffic validator.
- [ ] **Step 2: Run** the Node test
  (`node --import tsx --test test/candidate-openapi-composite-graph.test.ts`)
  and `-run 'TestCompositeGraphBatchOpenAPI'` with Node dependencies
  installed. Expected: FAIL (no operations for the paths).
- [ ] **Step 3: Add** the operations, schemas, label module and wiring.
- [ ] **Step 4: Run** both again, then in `compat/clients/node`
  `npm run typecheck`, `npm run format:check` and
  `node --import tsx --test test/candidate-openapi*.test.ts`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(composite): describe Composite Graph and Batch in OpenAPI`.

### Task 9: Acceptance room (pure moves)

**Files:**
- Create: `compat/clients/node/src/candidate-acceptance-names.ts`,
  `compat/clients/node/src/candidate-acceptance-database-coverage.ts`,
  `compat/clients/node/src/candidate-composite-acceptance-support.ts`
- Modify: `compat/clients/node/src/candidate-acceptance-contract.ts` (`candidateNames`, `:34-43`; `requiredCoverage.database`, `:46-117`),
  `compat/clients/node/test/candidate-collections.test.ts` (helpers `context`, `journal`, `connect`, `count`, `:22-120`)

**Interfaces:**
- `candidateNames` moves unchanged to `candidate-acceptance-names.ts`;
  the `database` array of `requiredCoverage` moves unchanged to
  `candidate-acceptance-database-coverage.ts` as
  `export const databaseCoverage`, and `requiredCoverage.database` becomes
  `databaseCoverage`. `candidate-acceptance-contract.ts` re-exports
  `candidateNames`, so every importer is unchanged.
- The four helpers move unchanged (now exported) to
  `src/candidate-composite-acceptance-support.ts`;
  `candidate-collections.test.ts` imports them.

- [ ] **Step 1: Move** the arrays and the helpers. No value or logic changes.
- [ ] **Step 2: Run** in `compat/clients/node`: `npm run typecheck`,
  `npm run format:check`, and
  `node --import tsx --test test/candidate-acceptance-contract.test.ts test/candidate-acceptance-run.test.ts test/candidate-acceptance-results.test.ts`.
  Expected: PASS. `wc -l src/candidate-acceptance-contract.ts` is about 420
  and `test/candidate-collections.test.ts` about 300.
- [ ] **Step 3:** The contract is a check: planner reads the diff and gets a
  `risk-reviewer` pass (pure move: expect no must-fix).
- [ ] **Step 4: Commit** `refactor(acceptance): move candidate names, database coverage and Composite helpers`.

### Task 10: Acceptance journeys

**Files:**
- Create: `compat/clients/node/test/candidate-composite-graph.test.ts`, `compat/clients/node/test/candidate-composite-batch.test.ts`
- Modify:
  - `compat/clients/node/src/candidate-acceptance-run.ts` (`candidateNodeTestArgs`);
  - `compat/clients/node/src/candidate-acceptance-names.ts`;
  - `compat/clients/node/src/candidate-acceptance-database-coverage.ts`;
  - `compat/clients/node/src/candidate-acceptance-results.ts` (the bare-name list at `:129`);
  - `compat/schemas/candidate-acceptance.schema.json` (`allowedSkipped` enum);
  - `compat/clients/node/test/candidate-acceptance-run.test.ts` (`:8-23`, the `deepEqual` of `candidateNodeTestArgs`);
  - `compat/clients/node/test/candidate-acceptance-contract.test.ts` (`:43-56`, the required-coverage list);
  - `compat/clients/node/test/candidate-acceptance-results.test.ts` (the reporter case near `:190-215`).

**Interfaces:**
- Test names `candidate/composite/graph` (graph file) and
  `candidate/composite/batch` (batch file), skipped unless
  `RUN_CANDIDATE=1`, using the Task 9 helpers (owned HTTPS candidate on
  localhost, `CANDIDATE_RUN_ID`, fixture journal).
- New required Go tests in the database gate: `TestCompositeGraphLimits`,
  `TestCompositeGraphIndependent`, `TestCompositeGraphStorageFailure`,
  `TestCompositeBatchHaltOnError`, `TestCompositeBatchStorageFailure`,
  `TestHTTPCompositeBatch`.

- [ ] **Step 1: Write the failing unit assertions first:**
  - `candidate-acceptance-run.test.ts`: the expected args list adds
    `"test/candidate-composite-graph.test.ts"` and
    `"test/candidate-composite-batch.test.ts"` after
    `"test/candidate-collections.test.ts"`;
  - `candidate-acceptance-contract.test.ts`: the coverage table adds
    `["jsforce", "candidate/composite/graph"]`,
    `["jsforce", "candidate/composite/batch"]` and `["database", <each of the six Go tests>]`;
  - `candidate-acceptance-results.test.ts`: events named
    `candidate/composite/graph` (file `candidate-composite-graph.test.ts`)
    and `candidate/composite/batch` (file `candidate-composite-batch.test.ts`)
    are reported with the bare names as ids, not `<file>::<name>`.
  Run the three test files: Expected FAIL.
- [ ] **Step 2: Write the journeys.** Every possible create is journaled as
  an intent before dispatch, returned IDs are recorded before any assertion,
  and failed creates are proven absent by query before they are marked
  rejected (as `candidate-composite-fixtures.ts` does). Names carry the run
  ID.
  - `candidate/composite/graph`, raw HTTPS: two graphs, one Account with a
    Contact referencing it and one with a Contact holding an unknown field.
    Checks: `isSuccessful` `[true,false]`; by SOQL, the first graph's two
    records exist with the Contact linked, the second graph's Account does
    not exist. A cross-graph reference → `400 INVALID_COMPOSITE_REQUEST`.
    Then the same successful graph through JSforce
    `conn.request({ method: "POST", url: "/services/data/v65.0/composite/graph", body: JSON.stringify(req), headers: { "Content-Type": "application/json" } })`
    (and the dedicated method if Task 1 found one): same shape, records exist.
  - `candidate/composite/batch`, raw HTTPS and JSforce `conn.request`:
    create, a failing create, create, with `haltOnError` false then true.
    Checks: statuses `[201,400,201]` then `[201,400,412]`,
    `BATCH_PROCESSING_HALTED`, `hasErrors: true`, and by SOQL exactly the
    expected records. With the restricted token, a subrequest reading an
    object it cannot see answers the same item `404` as a nonexistent object.
- [ ] **Step 3: Wire the names**: the two files in `candidateNodeTestArgs`,
  the two names in `candidateNames`, the results bare-name list and the
  schema's `allowedSkipped` enum, and the six Go tests in
  `databaseCoverage`. Then run in `compat/clients/node`: `npm run typecheck`,
  `npm run format:check`,
  `node --import tsx --test test/candidate-acceptance-run.test.ts test/candidate-acceptance-contract.test.ts test/candidate-acceptance-results.test.ts`,
  and `sh scripts/check-file-size.sh` at the repository root. Expected: PASS,
  no output from the size check. Do not run the journeys, the acceptance
  script or Playwright locally.
- [ ] **Step 4:** Planner reads the diff of the contract files and their
  tests (tighten only) and gets a `risk-reviewer` pass.
- [ ] **Step 5: Commit** `test(acceptance): Composite Graph and Batch journeys`.

### Task 11: Records, docs, final review, push

**Files:**
- Modify:
  - `docs/compat/plan-51-composite-graph-batch.md`: final status per row
    (folding in a page reading that arrived after Task 1, if any), decisions
    D51-01 to D51-09 with outcomes, gaps, the large-graph duration from
    Task 5, the test names as evidence, local check commands and results;
  - `docs/compat/plan-31-composite-collections.md`: row 21 becomes
    "implemented by Plan 51" with a link; the R21 bullet under "Gaps" points
    to the Plan 51 record (existing text otherwise unchanged);
  - `docs/compat/sources.yaml`: append entries only for pages actually read
    (existing bytes unchanged);
  - `README.md:130`: Composite Graph and Batch are served, with a link to the
    Plan 51 record;
  - `openspec/changes/plan-51-composite-graph-batch/tasks.md`: tick the tasks.
  - The roadmap §4 implementation record line is written at merge, with the
    CI run URL, as for Plan 53.
- [ ] **Step 1: Write the docs.** Then run `gofmt -l .`, `go vet ./...`,
  the focused tests
  (`-run "TestPlanSubrequests|TestRunComposite|TestDecodeCompositeGraph|TestCompositeGraph|TestHTTPCompositeGraph|TestDecodeCompositeBatch|TestBatchURL|TestCompositeBatch|TestHTTPCompositeBatch|TestCompositeNoNesting|TestCompositeGraphBatchOpenAPI|$REGRESSION"`),
  `sh scripts/check-file-size.sh` and, after the commit,
  `sh scripts/check-dco.sh upstream/main HEAD`. Expected: no output, rc 0.
- [ ] **Step 2: Final review** of the whole branch diff against the spec by a
  strong model (planner, then `risk-reviewer` for the safety-critical files);
  findings get failing tests first.
- [ ] **Step 3: Commit** `docs(composite): Plan 51 records`.
- [ ] **Step 4: Push** the finished branch `plan-51-composite-graph-batch` to
  `origin` (the Director's fork). CI runs the acceptance. Report the run URL,
  each failed job and its real failure; fix on the branch and push again.
  Opening the pull request (`Closes #58`) is the Director's sign-off.
