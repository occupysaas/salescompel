# GraphQL API

## Why

Salesforce's GraphQL API lets a client fetch exactly the records and fields it needs in one request, and newer clients and code generators use it. SalesCompel has no GraphQL endpoint, so those clients cannot talk to it.

## What Changes

Serve read-side GraphQL at `/services/data/v65.0/graphql` over a `uiapi` schema built from the caller's catalog. Record queries support filters, ordering, `first`/`after` paging, parent and child relationships, `totalCount` and per-field aggregates. `objectInfos` describes readable objects and fields, and standard introspection is answered. Every query runs as the caller through the SOQL engine, so sharing and field-level security apply. Mutations are not implemented.

## Impact

No migration and no stored data. One new API route, one new internal package (`internal/graphql`) and a per-object schema generated per request. The schema is built from describe, so hidden objects and fields never appear. The [compatibility record](../../../docs/compat/plan-101-graphql-api.md) lists the gaps, including mutations, a cross-request schema cache and cursors not bound to their query.
