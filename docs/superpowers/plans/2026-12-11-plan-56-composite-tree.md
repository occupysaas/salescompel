# Plan 56 — Composite Tree Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Serve `POST /services/data/vNN.N/composite/tree/{sObject}`: nested record trees created all or nothing, with the documented request, response, limits and ordering, so `sf data import tree` works against SalesCompel.

**Architecture:** A Tree decoder and checker (`http_composite_tree.go`) turn the request into internal Composite subrequests, one `POST sobjects/{type}` per record in breadth-first order, named `r1`, `r2`, …. User field values stay literal; each child gets its parent lookup through a new `subPlan.links` seam, resolved from the parent's created ID. Plan 31's `runComposite` runs them with `allOrNone` in one request transaction (`composite_tree.go`), and the results are reshaped into Tree's response.

**Tech Stack:** Go 1.25, PostgreSQL 17 with RLS, pgx v5; Node TypeScript acceptance harness (JSforce, `sf` CLI).

**Spec:** `docs/superpowers/specs/2026-12-11-plan-56-composite-tree-design.md`. Read it first. Where this plan and the spec differ, the spec wins and the plan is corrected. Calls 1–16 in the spec are binding.

**Builds on:** Plan 31 (`internal/platform/composite.go`, `composite_ref.go`, `http_composite.go`) and Plan 51 (`http_composite_serve.go`, `composite_graph.go`).

## Global Constraints

- CLEAN_ROOM.md: behavior comes from the documentation pages t1–t5 listed in the spec (read 2026-12-11 in a browser session at the maintainer's request) and from what CI observes. Never read the Salesforce CLI's or any plugin's source. developer.salesforce.com refuses automated readers; don't work around that.
- Limits: at most **200** records across all trees, at most **5** distinct record types (root included, canonical names, case-insensitive), depth at most **5** (root is level 1).
- `referenceId`: required, case-sensitive, unique in the request, matches `^[A-Za-z0-9][A-Za-z0-9_]*$`, no length cap.
- Success: HTTP **201**, `{"hasErrors": false, "results": [{"referenceId", "id"}]}` in creation order. Failure: HTTP **400**, `{"hasErrors": true, "results": [{"referenceId", "errors": [{"statusCode", "message", "fields"}]}]}`, `fields` always present (`[]` when empty).
- Assumed codes (spec call 3): `INVALID_INPUT` (root type mismatch, bad or missing `referenceId`/`type`, malformed relationship value), `DUPLICATE_VALUE` (duplicate `referenceId`, one result per instance), `INVALID_FIELD` (unknown child relationship, child type that doesn't match it), `LIMIT_EXCEEDED` (limits). Non-JSON bodies: `JSON_PARSER_ERROR` 400.
- Request-level problems other than duplicates use the standard REST error array; duplicates and per-record problems use the Tree failure body (spec call 4).
- Usage: the request counts once (the arrival count); Tree adds none.
- `POST /composite`, `/composite/graph`, `/composite/batch` and `/composite/sobjects` behave exactly as before.
- No source file over 500 lines (`sh scripts/check-file-size.sh`); every commit `git commit -s`; no wall-clock limits in tests; no migration.
- Local checks per task: the task's Go tests with `-p 1` and the `TEST_*` URLs, `go vet ./...`, `gofmt -l .`, Node `npm run typecheck` when Node files change, `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh`. Never run the acceptance script, Playwright or the whole Go suite locally (AGENTS.md).

## Review Focus

1. A user field value containing `@{x.id}` (or any `@{`) is stored unchanged, never substituted or rejected — Task 2 and Task 4 tests.
2. A failure in the last tree of several writes nothing from the earlier trees — Task 4 test.
3. A child that also sends its own parent lookup value gets the tree link, and a user without create access to the lookup field fails that child with the usual field error — Task 4 tests.
4. Exactly 200 records succeed and 201 fail before any write; six types and level six fail the same way — Task 3 and Task 4 tests.
5. `GET composite/tree/Account` answers 405 with `Allow: POST`; `composite/tree` with no object answers 404; the object segment is URL-decoded — Task 5 tests.

---

### Task 1: Compatibility record and OpenSpec change

**Files:**
- Create: `docs/compat/plan-56-composite-tree.md`
- Create: `openspec/changes/plan-56-composite-tree/proposal.md`, `tasks.md`, `specs/composite-tree/spec.md`
- Modify: `docs/compat/plan-51-composite-graph-batch.md` (G51-02 row)

**Interfaces:** none (docs only).

- [ ] **Step 1:** Write the record: the reference review (the spec's T1–T11 table with page ids t1–t5 and the browser-session note), decisions D56-01… (spec calls 1–16, one row each), gaps G56-01… for every assumed value (HTTP statuses, each assumed code, the tree link overriding a sent lookup, XML not served, `childAccounts` waiting on Plan 57, automation grouping by level not applicable), and an empty Evidence section.
- [ ] **Step 2:** In the Plan 51 record, change G51-02's resolution to: "`composite/tree`: Plan 56; `GET /composite` resource list: a later plan".
- [ ] **Step 3:** OpenSpec change in the same shape as `openspec/changes/plan-51-composite-graph-batch/`: proposal, tasks mirroring this plan, and a spec with one requirement per Global Constraint bullet about behavior.
- [ ] **Step 4:** `sh scripts/check-file-size.sh` passes. Commit: `docs(compat): Plan 56 record and OpenSpec change`.

### Task 2: Literal bodies with injected links (`subPlan.links`)

**Files:**
- Modify: `internal/platform/http_composite.go` (`subPlan`), `internal/platform/composite.go` (`runSubrequest`)
- Test: `internal/platform/composite_tree_seam_test.go`

**Interfaces:**
- Produces: `subPlan.links map[string]*reference` — field name → reference. Applied only when `literal` is true: after the literal body is copied, each `links[field]` is resolved against `bodies` and set as `data[field]`; a missing reference fails the item with `refHalted()`. `nil` for every existing envelope.

- [ ] **Step 1: Write the failing tests**

```go
func TestLiteralBodyWithLink(t *testing.T) {
	// A literal plan whose body has "Description": "@{x.id}" and a link
	// AccountId -> r1.id: after r1 creates an Account, the Contact gets
	// AccountId = r1's id and Description == "@{x.id}" exactly.
}
func TestLinkToMissingReferenceHalts(t *testing.T) {
	// links["AccountId"] names r9, never run: the item fails with refHalted's code.
}
func TestCompositeUnchangedWithoutLinks(t *testing.T) {
	// An existing POST /composite request with @{ref.id} in a body still substitutes.
}
```

- [ ] **Step 2:** Run `go test -count=1 -p 1 ./internal/platform -run 'LiteralBodyWithLink|LinkToMissingReference|CompositeUnchangedWithoutLinks'`. Expected: the first two FAIL (no `links` field).
- [ ] **Step 3:** Add the field and apply it in `runSubrequest` right after `data = map[string]any(sub.Body)` for literal plans (clone the map before writing to it).
- [ ] **Step 4:** Rerun Step 2's command, then `-run 'Composite|Graph|Batch'`. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(composite): literal subrequest bodies with injected links`.

### Task 3: Tree decoding and checks

**Files:**
- Create: `internal/platform/http_composite_tree.go`
- Test: `internal/platform/http_composite_tree_test.go`

**Interfaces:**
- Consumes: `subPlan.links` (Task 2), `decodeExact`, `metadata.Snapshot.ChildRelationship(parent, name string) (Object, Field, error)`, `isSObjectRoute`/route parsing used by `planSubrequests`.
- Produces:
  - `type treeNode struct { Type, RefID string; Fields map[string]any; Children []treeChild }`, `type treeChild struct { Relationship string; Field string /* parent lookup on the child */; Nodes []treeNode }`
  - `func decodeTree(r io.Reader) ([]treeNode, error)` — strict JSON; spec call 13 for relationship keys and `attributes`.
  - `type treePlan struct { Req CompositeRequest; Plans []subPlan; RefIDs []string /* index i ↔ subrequest r(i+1) */ }`
  - `func planTree(snap metadata.Snapshot, object, version string, roots []treeNode) (treePlan, *treeFailure, error)` — `error` is a standard REST error (array body); `*treeFailure` is a Tree failure body for duplicates and per-record problems.
  - `type treeFailure struct { Results []treeResult }` with `treeResult{ReferenceID string; Errors []treeError}`, `treeError{StatusCode, Message string; Fields []string}` (JSON `fields` never omitted).
  - `var treeLimits = planLimits{subrequests: 200, references: true, sobjectOnly: true}` (`depth` 0, spec call 15).

- [ ] **Step 1: Write the failing tests** (table-driven, no database; build a `metadata.Snapshot` the way existing `http_composite_*_test.go` files do):

```go
// Each case: body, want kind ("ok", "rest", "tree"), want code, and for "ok"
// the subrequest order as referenceIds and each child's link field.
{"nested two trees", `{"records":[{"attributes":{"type":"Account","referenceId":"a1"},"Name":"A","Contacts":{"records":[{"attributes":{"type":"Contact","referenceId":"c1"},"LastName":"S"}]}},{"attributes":{"type":"Account","referenceId":"a2"},"Name":"B","Opportunities":{"records":[{"attributes":{"type":"Opportunity","referenceId":"o1"},"Name":"O","StageName":"Prospecting","CloseDate":"2027-01-01"}]}}]}`, "ok", "", []string{"a1","a2","c1","o1"}},
{"root type mismatch", /* root type Contact on URI Account */, "rest", "INVALID_INPUT"},
{"missing referenceId", ..., "rest", "INVALID_INPUT"},
{"bad referenceId", /* "_x" and "a-b" */, "rest", "INVALID_INPUT"},
{"duplicate referenceId", /* a1 twice */, "tree", "DUPLICATE_VALUE"}, // two results, both a1
{"unknown relationship", /* "Nope":{"records":[...]} */, "tree", "INVALID_FIELD"},
{"child type mismatch", /* Contacts holding an Opportunity */, "tree", "INVALID_FIELD"},
{"relationship value without records", /* "Contacts":{"x":1} */, "rest", "INVALID_INPUT"},
{"empty records array", /* "Contacts":{"records":[]} */, "ok", "", []string{"a1"}},
{"200 records", /* 200 flat Accounts */, "ok", "", /* r order = request order */},
{"201 records", ..., "rest", "LIMIT_EXCEEDED"},
{"six types", ..., "rest", "LIMIT_EXCEEDED"},
{"depth six", ..., "rest", "LIMIT_EXCEEDED"},
{"case-insensitive relationship", /* "contacts" and type "account" */, "ok", ...},
{"attributes url ignored", /* attributes has "url" */, "ok", ...},
{"value with @{ kept literal", /* "Description":"@{x.id}" */, "ok", /* plan literal, body unchanged */},
{"xml body", "<records/>", "rest", "JSON_PARSER_ERROR"},
```

Also assert: every plan has `literal: true`; a root has no `links`; a child's `links` has exactly its lookup field pointing at the parent's `rN`; subrequest URLs are `/services/data/<version>/sobjects/<Type>` and IDs `r1…rN`.

- [ ] **Step 2:** Run `go test -count=1 -p 1 ./internal/platform -run 'Tree'`. Expected: FAIL (undefined).
- [ ] **Step 3:** Implement `decodeTree` and `planTree`, checking in the spec's order (steps 1–6) and stopping at the first failing step; breadth-first order with request order inside each level (spec T10). Build each `subPlan` directly (route parsed as `planSubrequests` parses a `POST sobjects/{type}` URL), never scanning user values for references.
- [ ] **Step 4:** Rerun Step 2. Expected: PASS. `go vet ./internal/platform`, `gofmt -l .`.
- [ ] **Step 5:** Commit: `feat(composite): Composite Tree decoding, checks and plan`.

### Task 4: Tree execution and response

**Files:**
- Create: `internal/platform/composite_tree.go`
- Test: `internal/platform/composite_tree_test.go`

**Interfaces:**
- Consumes: `planTree`, `treeLimits` (Task 3), `runComposite(ctx, s, p, req, plans, begin) (CompositeResponse, bool, error)`.
- Produces:
  - `type CompositeTreeResponse struct { HasErrors bool \`json:"hasErrors"\`; Results []treeResult \`json:"results"\` }` with success results `{referenceId, id}` (`id` omitted on failure, `errors` omitted on success).
  - `func (s *Store) CompositeTree(ctx context.Context, p Principal, object string, roots []treeNode, version string) (CompositeTreeResponse, int, error)` — returns the HTTP status (201 or 400) with the body; `error` for request-level and storage failures.

- [ ] **Step 1: Write the failing database tests:**

```go
func TestTreeNestedCreates(t *testing.T)        // two Account trees with Contacts and Opportunities: 201, results a1,a2,c1,c2,o1 in that order, each child's lookup = its parent's id
func TestTreeFailureWritesNothing(t *testing.T) // third tree's Contact misses LastName: 400, results only that referenceId with REQUIRED_FIELD_MISSING and fields ["LastName"]; no Account or Contact from trees 1–3 exists
func TestTreeLiteralValues(t *testing.T)        // Description "@{a1.id}" stored exactly
func TestTreeLinkWins(t *testing.T)             // child sends AccountId of another account: stored AccountId is the tree parent's
func TestTreeChildFieldAccess(t *testing.T)     // user without create access on Contact.AccountId: 400 with that child's field error
func TestTreeChildObjectAccess(t *testing.T)    // user without create on Contact: 400 with the child's access error, nothing written
func TestTree200Records(t *testing.T)           // 200 flat Accounts: 201 and 200 rows
func TestTreeCountsOnce(t *testing.T)           // through the HTTP handler: api_usage rises by 1
```

- [ ] **Step 2:** Run `go test -count=1 -p 1 ./internal/platform -run 'TestTree'`. Expected: FAIL.
- [ ] **Step 3:** Implement `CompositeTree` inside `s.within` like `CompositeGraph`: `planTree`, then `runComposite` with `AllOrNone: true` on the request transaction. On `halted`, take the first entry whose error isn't `PROCESSING_HALTED`, map `errorCode → statusCode`, `fields → fields` (`[]` when empty), and the subrequest ID back to the caller's `referenceId`; status 400. Otherwise read each entry's created `id`; status 201. A Go error from `runComposite` returns `compositeUnavailable()`.
- [ ] **Step 4:** Rerun Step 2, then `-run 'Composite|Graph|Batch|Tree'`. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(composite): Composite Tree execution`.

### Task 5: Endpoint

**Files:**
- Modify: `internal/platform/http.go` (dispatch condition near line 296), `internal/platform/http_composite_serve.go`
- Modify: `internal/platform/http_test.go` (line 51 expects 404 for `composite/tree`)
- Test: `internal/platform/http_composite_tree_http_test.go`

**Interfaces:**
- Consumes: `decodeTree`, `Store.CompositeTree`.

- [ ] **Step 1: Write the failing HTTP tests:** POST nested tree → 201 and body shape; failing tree → 400 Tree failure body; root mismatch → 400 standard error array; `GET composite/tree/Account` → 405 with `Allow: POST`; `POST composite/tree` (no object) → 404; `composite/tree/Unknown__c` → 404 `NOT_FOUND`; object segment `Acc%6Funt` decodes to `Account`; XML body → 400 `JSON_PARSER_ERROR`; `Sforce-Limit-Info` present. Change `http_test.go` line 51 to expect `composite/tree` (no object) still 404 and add `composite/tree/Account` with `{}` as served (400 for an empty body).
- [ ] **Step 2:** Run `go test -count=1 -p 1 ./internal/platform -run 'TreeHTTP|TestHTTP'`. Expected: FAIL.
- [ ] **Step 3:** Route three-part `composite/tree/{sObject}` paths to `serveComposite`; in it, handle `tree` before the two-part 404, 404 when the object is missing, then the POST check, `decodeTree`, `CompositeTree`, and `writeJSON(w, status, body)`.
- [ ] **Step 4:** Rerun Step 2, then `-run 'Composite|Graph|Batch|Tree|Boundary|HTTP'`. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(composite): serve composite/tree`.

### Task 6: OpenAPI and inventories

**Files:**
- Modify: `api/candidate-openapi.yaml`
- Modify: the inventory and label lists Plan 51 updated for Graph (follow `candidate-openapi-composite-graph.ts`, `candidate-acceptance-names.ts`, `candidate-acceptance-results.ts` and their tests)
- Test: the OpenAPI tests Plan 51 added (`http_composite_graph_openapi_test.go` pattern) and the Node contract tests

- [ ] **Step 1:** Add a failing OpenAPI test that the path `/services/data/{version}/composite/tree/{sObject}` exists with POST, request schema `records` (recursive tree with `attributes.type` and `attributes.referenceId`), 201 and 400 response schemas, and `x-source` naming t1–t5.
- [ ] **Step 2:** Run it. Expected: FAIL.
- [ ] **Step 3:** Add the path and schemas; update the inventories and counts the same way Plan 51 did for Graph.
- [ ] **Step 4:** Run the Go OpenAPI tests, `npm run typecheck` and `node --import tsx --test test/candidate-acceptance-contract.test.ts` in `compat/clients/node`. Expected: PASS.
- [ ] **Step 5:** Commit: `feat(composite): describe Composite Tree in OpenAPI`.

### Task 7: Acceptance journeys (CI only)

**Files:**
- Create: `compat/clients/node/src/candidate-composite-tree.ts`
- Create: fixtures under `compat/fixtures/plan-56/` (a `--files` Account file with nested Contacts; a plan file with Account and Contact files linked by `@` references)
- Modify: where Plan 51's Graph journey is registered (names, results, gate steps)
- Test: `compat/clients/node/test/` contract test for the new step names

- [ ] **Step 1:** Journeys `candidate/composite/tree` with steps:
  - `sf data import tree --files <accounts.json>` → exit 0, then a SOQL query returns the Accounts with their Contacts linked;
  - `sf data import tree --plan <plan.json>` → exit 0, the Contacts point at the plan's Accounts;
  - raw HTTP (or JSforce `Connection.request`) nested tree → 201 with results in breadth-first order;
  - a failing tree → 400 with one result, and a count query shows nothing created;
  - 201 flat records → 400 `LIMIT_EXCEEDED`.
  Notes print only exit codes, statuses, codes and counts, never record values.
- [ ] **Step 2:** Register the journey and its step ids like Plan 51's Graph journey; update the contract test's expected names.
- [ ] **Step 3:** `npm run typecheck`, `npx prettier --check` on the changed files, and the Node contract tests pass. Don't run the acceptance script locally.
- [ ] **Step 4:** Commit: `test(acceptance): Composite Tree journeys`.

### Task 8: Records and finish

**Files:**
- Modify: `docs/compat/plan-56-composite-tree.md` (Evidence), `openspec/changes/plan-56-composite-tree/tasks.md`
- Modify: `docs/paths/README.md`, `docs/superpowers/specs/2026-11-04-salescompel-first-release-roadmap-design.md` (implementation record, "CI run: pending")

- [ ] **Step 1:** Evidence: the Go tests by name, the journey and step ids, and "CI run: pending" (filled after the branch is pushed).
- [ ] **Step 2:** Implementation record in the roadmap after the Plan 55 record, and a Plan 56 paragraph in the paths README, both marked pending CI.
- [ ] **Step 3:** Tick the OpenSpec tasks. `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh <base> HEAD`.
- [ ] **Step 4:** Commit: `docs(compat): Plan 56 evidence and records`.
