# Plan 56 — Composite Tree: design

Issue: [#73](https://github.com/occupysaas/salescompel/issues/73) ·
Brief: [docs/paths/plan-56-composite-tree.md](../../paths/plan-56-composite-tree.md) ·
Closes gap G51-02 (first half: `composite/tree`).

## Intent

Serve `POST /services/data/vNN.N/composite/tree/{sObject}` so that
`sf data import tree` and direct API callers can create nested record trees in
one all-or-nothing request. It is one of the most common ways teams seed data
with the CLI, and today SalesCompel answers it with a 404.

## Goals

- The documented request and response shapes, limits and ordering (below).
- Every record created through the same record path, permissions, sharing and
  validation as a single REST create.
- All or nothing: one failing record writes nothing and reports that record.
- `sf data import tree` works against SalesCompel in CI, with a plan file and
  with `--files`.

## Non-goals

- `sf data export tree` beyond what already works (it only runs SOQL).
- The `GET /composite` resource list (the other half of G51-02).
- XML request and response bodies.
- Automation grouping (the documented trigger and workflow batches by level):
  SalesCompel has no triggers, processes or workflow rules yet.

## Anti-goals

- A second write path. Tree records must not bypass the record service, its
  permission and sharing checks or its validation.
- A partial write. No request may leave some of its records behind.

## What the documentation says

Read on 2026-12-11 in a browser session at the maintainer's request, because
developer.salesforce.com refuses automated readers (HTTP 403, as for Plan 51).
Paraphrased; nothing is reproduced. Pages: sObject Tree (`t1`), sObject Tree
Request Body (`t2`), sObject Tree Response Body (`t3`), Create Nested Records
(`t4`), Create Multiple Records (`t5`), all under
`https://developer.salesforce.com/docs/platform/api-rest/guide/`
(`resources-composite-sobject-tree.html`, `requests-composite-sobject-tree.html`,
`responses-composite-sobject-tree.html`, `dome-composite-sobject-tree-create.html`,
`dome-composite-sobject-tree-flat.html`).

| # | Statement | Source |
|---|---|---|
| T1 | URI `/services/data/vXX.X/composite/tree/{sObjectName}`, method POST, formats JSON and XML. | t1 |
| T2 | The body is `{"records": [...]}`. Each tree's root record type must match the sObject in the URI. | t2 |
| T3 | Each record has `attributes` with required `type` and `referenceId`, its field values, and child relationships whose value is `{"records": [...]}` of child trees. Child relationships are master-detail or lookup relationships. | t2 |
| T4 | `referenceId` is case-sensitive, unique within the request, starts with a letter or digit, and contains only letters, digits and underscores. | t2 |
| T5 | Limits: at most 200 records across all trees, at most five different record types, trees at most five levels deep. A tree may be a single record, so 200 unrelated records of one type are allowed. | t1, t5 |
| T6 | Records are created in the order listed. Any failure fails the whole request. | t1 |
| T7 | Success: `hasErrors: false` and `results` with one `{referenceId, id}` per record. | t3, t4 |
| T8 | Failure: `hasErrors: true` and `results` with only the record that caused the error: `{referenceId, errors: [{statusCode, message, fields}]}`. With duplicate reference IDs, `results` has one item per instance of the duplicate. | t3 |
| T9 | The whole request counts as one API call. | t1 |
| T10 | The success example lists results level by level: both roots, then tree 1's second-level records, then tree 2's, in request order. | t4 |
| T11 | The examples write field and relationship names in mixed case (`name`, `lastname`, `childAccounts`), so names match case-insensitively. | t4 |

Not stated on those pages, so assumed here and recorded as gaps:
the HTTP statuses (201 on success, 400 on failure), the error codes for a
broken limit, a bad `referenceId`, a root type mismatch or an unknown child
relationship, and what happens when a child also sets its parent lookup field
itself.

## Approaches

1. **Flatten into an all-or-nothing Composite request (chosen).** Decode and
   check the tree, then turn it into internal Composite subrequests: one
   `POST sobjects/{type}` per record, level by level, each child's parent
   lookup set to `@{parentRef.id}`. Plan 31's executor runs them with
   `allOrNone` in one transaction, and the results are reshaped into Tree's
   response. Reuses the planner, references, permission checks, sharing,
   validation, transaction handling and usage counting that Plan 31 and Plan
   51 already test.
2. **A dedicated Tree executor** that calls the record service directly in a
   savepoint. It would duplicate Plan 31's transaction, error-mapping and
   reference code for no behavioral gain.
3. **Rewrite the request as a Composite Graph.** Graph's 500-node limit and
   response shape don't fit, and a tree is all or nothing across all trees,
   not per graph.

The maintainer approved approach 1 on 2026-12-11.

## Design

### Endpoint

The REST dispatch routes `composite/tree/{sObject}` (call 10) (POST only; other methods
answer 405 with `Allow: POST`, like the other Composite resources). The
request goes through the same API-version check and arrival usage count as
every REST call; Tree adds no extra count (T9).

### Decoding and checks (before any transaction)

`decodeTree` reads the JSON body strictly (`decodeExact`, as Composite does)
into a tree of nodes `{type, referenceId, fields, children map[relationship][]node}`.
A JSON body that isn't an object with a `records` array is the standard
`JSON_PARSER_ERROR` / `INVALID_INPUT` 400 that Composite already uses.

`planTree` then checks, in this order, and stops at the first problem:

1. The URI object exists and is createable through the API for this user
   (else the usual `NOT_FOUND` / `INSUFFICIENT_ACCESS` answers).
2. Each root's `attributes.type` equals the URI object, case-insensitively
   (assumed code `INVALID_INPUT`, 400, standard error array).
3. Each record has `attributes.type` and `attributes.referenceId`;
   `referenceId` matches `^[A-Za-z0-9][A-Za-z0-9_]*$` (assumed
   `INVALID_INPUT`).
4. Duplicate `referenceId` values: the Tree failure body (T8) with one
   result per instance, each with an error (assumed code `DUPLICATE_VALUE`),
   HTTP 400.
5. Each child relationship name resolves through
   `Snapshot.ChildRelationship(parentType, name)` (case-insensitive), and the
   child records' `type` equals the relationship's child object (assumed
   `INVALID_FIELD` on the record, Tree failure body).
6. Limits (T5): more than 200 records, more than five distinct types or a
   depth over five: assumed `LIMIT_EXCEEDED`, 400, standard error array,
   with a message naming the limit.

Field names are left for the record service, which already matches them
case-insensitively (`canonicalFields`).

### Execution

The plan is a list of internal subrequests in breadth-first order: level 1
(all roots, request order), then level 2 (each tree's children in request
order), and so on (T10). Each is `POST /services/data/vNN.N/sobjects/{type}`
with `referenceId` equal to the record's `referenceId`, and its body is the
record's fields plus, for a child, `{lookupField: "@{parentRef.id}"}`. If a
child already sets that lookup field, the tree link wins and the sent value is
ignored (assumed; gap). The subrequests are planned by the Tree code itself (call 8) under a
`treeLimits` value (200 subrequests, references allowed, sObject routes only)
and run through `runComposite` with `allOrNone: true`, in one request transaction, as Graph
runs one graph.

### Response

- All created: HTTP 201 (assumed), `{"hasErrors": false, "results":
  [{"referenceId", "id"}...]}` in creation order (T7, T10).
- A record failed: HTTP 400 (assumed), `{"hasErrors": true, "results":
  [{"referenceId": <failing record>, "errors": [{"statusCode", "message",
  "fields"}]}]}` (T8). The Composite error's `errorCode` becomes
  `statusCode`. Nothing is written.
- Storage failure or a cancelled request: the standard 500 Composite answer,
  everything rolled back.

### API description and records

- `api/candidate-openapi.yaml`: the path, request and response schemas, with
  `x-source` naming t1–t5.
- `docs/compat/plan-56-composite-tree.md`: the reference review (the table
  above), decisions D56-01…, gaps G56-01…, and evidence. G51-02 in the Plan 51
  record is updated to point at Plan 56 for its first half.
- `docs/paths/README.md` and the roadmap get an implementation record when
  the plan merges.

### Tests

Go (database tests, `internal/platform`):

- Nested trees: two Account trees with Contacts and Opportunities, links set,
  results in breadth-first order, HTTP 201.
- 200 unrelated records of one type succeed; 201 fail with the limit error
  and write nothing; six distinct types and depth six fail the same way.
- `referenceId` rules: missing, bad characters, duplicates (one result per
  instance); root type mismatch; unknown child relationship; child type that
  doesn't match the relationship.
- A failing record (for example a required field missing) in the third tree:
  400, only that record in `results`, nothing written.
- Permissions: a user without create on the child object fails the request
  with the record's access error; sharing is enforced on the parent lookup as
  for a single create.
- The tree link wins over a child's own lookup value.
- API usage counts the request once.
- Case-insensitive field and relationship names.

Acceptance (CI only, `compat/clients/node`):

- `sf data import tree --files` with an Account file containing nested
  Contacts, and `sf data import tree --plan` with Account and Contact files
  linked by references; the created records are queried back.
- Raw HTTP or JSforce `Connection.request`: a nested tree (201 shape), a
  failing tree (400 shape, nothing created) and a limit failure.

## Settled after the builder check

8. **User values are literal.** A field value that contains `@{...}` is
   stored as sent; it is never substituted or rejected as a reference. Only
   the parent link the tree adds is a reference. The plan step therefore
   builds each record's `subPlan` itself, with exactly one reference (the
   link) for a child and none for a root, instead of running
   `planSubrequests`' body scan over user values. Test: a field value of
   `@{x.id}` round-trips unchanged.
9. **Internal subrequest IDs.** Subrequests are named `r1`, `r2`, … in
   creation order and mapped back to the caller's `referenceId` in the
   response, so Composite's 80-character `referenceId` cap never applies. The
   Tree rule (T4) has no length cap.
10. **Routing.** The dispatch in `internal/platform/http.go` sends
    `composite/tree/{sObject}` (three path parts, the object URL-decoded) to
    the Tree handler. `composite/tree` without an object answers 404. Any
    method but POST answers 405 with `Allow: POST`.
11. **Failure body.** `errors[].fields` is always present, `[]` when empty.
    The failing record is the first entry `haltAll` reports with its own
    error; the `PROCESSING_HALTED` entries are dropped.
12. **One problem step at a time.** Checks run in the listed order and the
    request reports only the first step that fails. Within step 4 every
    instance of every duplicate is reported (T8); in the other steps only the
    first offending record is.
13. **Relationship keys.** In a record, a key whose value is a JSON object is
    a child relationship and must be `{"records": [...]}` (an empty array
    creates nothing); anything else in that object, or a non-array
    `records`, is `INVALID_INPUT`. Every other key is a field. `attributes`
    keys other than `type` and `referenceId` (such as `url`) are ignored.
14. **Field access on the link.** The injected lookup goes through the
    record service like any sent field, so a user without create access to
    that field fails the child with the usual field error.
15. **Counting.** The five types are distinct canonical object names
    (case-insensitive) including the root's. The root is level 1, so level 6
    breaks the depth limit. `treeLimits.depth` stays 0: that limit is about
    reference chains, not tree depth.
16. **Non-JSON bodies.** XML or any non-JSON body answers
    `JSON_PARSER_ERROR` 400, as Composite does today.

## Constraints

- Clean room: behavior comes from the public pages above and from what CI
  observes on the wire; never read the Salesforce CLI's source.
- No source file over 500 lines; every commit signed off.
- No wall-clock limits in tests.
- No migration is needed.

## Left to the builder

- File layout under `internal/platform` (likely `composite_tree.go` and
  `http_composite_tree.go` with their tests).
- The exact messages of the assumed errors, kept short and value-free.

## Calls made in this design

1. Approach 1 (flatten into Composite), approved by the maintainer.
2. HTTP 201 on success and 400 on failure, assumed (not on the pages read).
3. Error codes for request-level problems are assumed (`INVALID_INPUT`,
   `DUPLICATE_VALUE`, `INVALID_FIELD`, `LIMIT_EXCEEDED`) and recorded as gaps
   until observed on an authorized org.
4. Request-level problems other than duplicates use the standard REST error
   array; duplicates and per-record problems use the Tree failure body (T8).
5. A child's own value for its parent lookup is ignored in favor of the tree
   link (assumed).
6. XML is refused with the same answer Composite gives for XML today.
7. Account `childAccounts` works only once Plan 57 adds `Account.ParentId`;
   acceptance uses Account → Contacts and Opportunities.
