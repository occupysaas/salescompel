# Plan 56 — Composite Tree compatibility record

## Reference review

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

## Decisions

| ID | Decision |
|---|---|
| D56-01 | Approach 1 (flatten into Composite), approved by the maintainer. |
| D56-02 | HTTP 201 on success and 400 on failure, assumed (not on the pages read). |
| D56-03 | Error codes for request-level problems are assumed (`INVALID_INPUT`, `DUPLICATE_VALUE`, `INVALID_FIELD`, `LIMIT_EXCEEDED`) and recorded as gaps until observed on an authorized org. |
| D56-04 | Request-level problems other than duplicates use the standard REST error array; duplicates and per-record problems use the Tree failure body (T8). |
| D56-05 | A child's own value for its parent lookup is ignored in favor of the tree link (assumed). |
| D56-06 | XML is refused with the same answer Composite gives for XML today. |
| D56-07 | Account `childAccounts` works only once Plan 57 adds `Account.ParentId`; acceptance uses Account → Contacts and Opportunities. |
| D56-08 | **User values are literal.** A field value that contains `@{...}` is stored as sent; it is never substituted or rejected as a reference. Only the parent link the tree adds is a reference. For example, a field value of `@{x.id}` round-trips unchanged. |
| D56-09 | **Internal subrequest IDs.** Subrequests are named `r1`, `r2`, … in creation order and mapped back to the caller's `referenceId` in the response, so Composite's 80-character `referenceId` cap never applies. The Tree rule (T4) has no length cap. |
| D56-10 | **Routing.** POST accepts a URL-decoded object name at `composite/tree/{sObject}`. `composite/tree` without an object answers 404. Any method but POST answers 405 with `Allow: POST`. |
| D56-11 | **Failure body.** `errors[].fields` is always present, `[]` when empty. The response identifies the first record whose create failed and omits `PROCESSING_HALTED` entries. |
| D56-12 | **One problem step at a time.** Checks run in the listed order and the request reports only the first step that fails. Within step 4 every instance of every duplicate is reported (T8), in breadth-first request order; in the other steps only the first offending record is. |
| D56-13 | **Relationship keys.** In a record, a key whose value is a JSON object is a child relationship and must be `{"records": [...]}` (an empty array creates nothing); anything else in that object, or a non-array `records`, is `INVALID_INPUT`. Every other key is a field. `attributes` keys other than `type` and `referenceId` (such as `url`) are ignored. |
| D56-14 | **Field access on the link.** The injected lookup goes through the record service like any sent field, so a user without create access to that field fails the child with the usual field error. |
| D56-15 | **Counting.** The five types are distinct canonical object names (case-insensitive) including the root's. The root is level 1, so level 6 breaks the depth limit. |
| D56-16 | **Non-JSON bodies.** XML or any non-JSON body answers `JSON_PARSER_ERROR` 400, as Composite does today. |

## Gaps

| ID | Assumption or coverage gap | Resolution |
|---|---|---|
| G56-01 | HTTP 201 on success | Verify on an authorized org. |
| G56-02 | HTTP 400 on validation or record failure | Verify on an authorized org. |
| G56-03 | `INVALID_INPUT` for a root type mismatch, bad or missing type or referenceId, or malformed relationship value | Verify on an authorized org. |
| G56-04 | `DUPLICATE_VALUE` for duplicate reference IDs | Verify on an authorized org. |
| G56-05 | `INVALID_FIELD` for an unknown child relationship or a child type mismatch | Verify on an authorized org. |
| G56-06 | `LIMIT_EXCEEDED` for record, type or depth limits | Verify on an authorized org. |
| G56-07 | The tree link overrides a lookup value sent on the child | Verify on an authorized org. |
| G56-08 | The guide includes XML. The candidate serves JSON and returns HTTP 400 with `JSON_PARSER_ERROR` for non-JSON bodies | JSON only in Plan 56. |
| G56-09 | Account `childAccounts` requires `Account.ParentId` | Deferred to Plan 57. |
| G56-10 | Automation grouping by level requires triggers, processes or workflow rules | Inapplicable until those features exist. |
| G56-11 | Routing answers are assumed: a method other than POST on the object route returns 405 with `Allow: POST`, and a missing object returns 404. | Verify on an authorized org. |
| G56-12 | The candidate assumes unknown `attributes` keys are ignored. | Verify on an authorized org. |
| G56-13 | The candidate treats an object-valued record key other than `attributes` as a relationship. It accepts only an object containing a single `records` array, which may be empty. Malformed relationship objects return `INVALID_INPUT`. Non-object values are treated as fields. | Verify on an authorized org. |
| G56-14 | Error message wording is SalesCompel's own. | Exact Salesforce wording awaits an authorized observation. |
| G56-15 | Tree resolves child relationship names before checking child object read access. | The error can reveal that a relationship exists. The record service still refuses unauthorized creation. |
| G56-16 | An empty root array (`{"records":[]}`) returns 201 with empty results. | The reviewed pages do not specify this case. |
| G56-17 | Tree passes share-object relationships to the record service. | The record service decides whether creation is permitted. |

## Evidence

Go tests in `internal/platform` cover the following behavior.

- [composite_tree_seam_test.go](../../internal/platform/composite_tree_seam_test.go) — `TestLiteralBodyWithLink`, `TestLinkToMissingReferenceHalts`, `TestCompositeUnchangedWithoutLinks`.
- [composite_tree_test.go](../../internal/platform/composite_tree_test.go) — `TestTreeNestedCreates`, `TestTreeFailureWritesNothing`, `TestTreeLiteralValues`, `TestTreeLinkWins`, `TestTreeChildFieldAccess`, `TestTreeChildObjectAccess`, `TestTree200Records`, `TestTreeCountsOnce`.
- [http_composite_tree_http_test.go](../../internal/platform/http_composite_tree_http_test.go) — `TestTreeHTTP`.
- [http_composite_tree_openapi_test.go](../../internal/platform/http_composite_tree_openapi_test.go) — `TestCompositeTreeOpenAPI`.
- [http_composite_tree_test.go](../../internal/platform/http_composite_tree_test.go) — `TestTreePlanning`, `TestTreeRootAccessBeforeValidation`.

The `candidate/composite/tree` journey checks breadth-first results for two roots, rollback after a child fails, and rejection of 201 records. The CLI steps `cli/tree-files` and `cli/tree-plan` run `sf data import tree` and query each Account to verify its linked Contact. [Journey implementation](../../compat/clients/node/src/candidate-composite-tree.ts).

CI run: [48730053843](https://github.com/occupysaas/salescompel/actions/runs/48730053843) (PR #77), all groups passed. `candidate/composite/tree`, `cli/tree-files` and `cli/tree-plan` passed: the CLI found the plan's data files in a subdirectory and accepted `saveRefs` and `resolveRefs`.
