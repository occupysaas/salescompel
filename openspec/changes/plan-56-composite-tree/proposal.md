# Composite Tree

## Why

Teams use `sf data import tree` to seed related records. Its Tree endpoint currently returns 404.

## What Changes

Serve `POST /services/data/vNN.N/composite/tree/{sObject}` for JSON trees. Create parents before children through the existing Composite executor and record service, with one transaction covering every root. Describe the endpoint in OpenAPI and verify nested writes, rollback and CLI imports in CI.

## Impact

The change affects the REST API and reuses existing storage, permission checks and usage accounting. A later plan owns the composite resource list. The public reference review, assumptions and coverage gaps are in the [compatibility record](../../../docs/compat/plan-56-composite-tree.md).
