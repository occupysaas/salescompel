# Reconciliation and export

## Why

Load counts tell operators how many rows were processed. To verify a migration they need to compare the stored records and files with the source and identify discrepancies. Operators also need a portable export they can verify against their own tenant.

## What Changes

Add `salescompel import reconcile` to check a complete load or a tenant's own export and report explained and unexplained differences. Add `salescompel export` to produce an extractor bundle through the platform HTTP handler.

## Impact

Both commands run locally. Reconcile shares the load's mapping and conversion rules and reads the tenant in short transactions. Export reuses the extractor and existing platform permissions. The existing schema, endpoints and OpenAPI contract suffice. See the [compatibility record](../../../docs/compat/plan-46-reconciliation-export.md) for decisions and gaps.
