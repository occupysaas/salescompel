# Composite Graph and Composite Batch

## Why

Integration tools that save a parent record with its children, or that send many unrelated REST calls in one round trip, use two Composite resources the candidate does not serve yet: Composite Graph and Composite Batch. Plan 31 already provides the subrequest grammar, routing, executor, error classes and permission checks they need.

## What Changes

Add `POST /services/data/v65.0/composite/graph`: several graphs per request, each graph all-or-nothing in its own savepoint of one request transaction, nodes only on sObject routes (any other route is an item `404`), references only within a graph, graph, node, depth and distinct-kind limits, a halt after more than 14 failed graphs, and a per-graph `isSuccessful`. Add `POST /services/data/v65.0/composite/batch`: up to 25 independent subrequests in array order, an optional `haltOnError`, `hasErrors` and one `{statusCode, result}` per subrequest, counted as one API request per subrequest. Both reuse Plan 31's subrequest code, so every write still goes through the records service. Describe both in the candidate OpenAPI document with status-labelled `x-source`, and cover them with raw HTTP and JSforce acceptance in CI.

## Impact

API only: no storage, migration or UI change, and no locale text. `POST /composite` is unchanged; Plan 31 code gains small seams only. Composite Tree, Batch binary parts, subrequest types beyond Plan 31's set and request bodies over 1 MiB are outside this change. The [compatibility record](../../../docs/compat/plan-51-composite-graph-batch.md) gives the documentation review (no org was observed; the Graph and Batch pages of the REST API Developer Guide were read 2026-12-09 in a browser session, so most rows are `documented` and the rest `assumed`; the release notes were not read), the decisions D51-01 to D51-13 and the gaps G51-01 to G51-14.
