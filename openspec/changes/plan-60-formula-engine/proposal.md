# Change: plan-60-formula-engine

## Why

Formula fields need the same type, blank and error semantics when reading a stored record and evaluating a proposed record inside a transaction.

## What Changes

Add a metadata-aware formula compiler, PostgreSQL value/error types, a resolver for stored rows, and batch evaluation for transient rows. Verify both evaluation paths against public API observations. The [compatibility record](../../../docs/compat/plan-60-formula-engine.md) identifies supported functions, limits and open gaps.

## Capabilities

### New Capabilities

- `formula-engine` provides checked expressions and transaction-scoped evaluation for formula consumers.

## Impact

The implementation adds the internal Go formula package and a database migration. Plan 61 consumes the engine for formula fields.
