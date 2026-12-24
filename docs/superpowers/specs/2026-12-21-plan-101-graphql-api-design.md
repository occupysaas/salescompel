# Plan 101 — GraphQL API: design

Brief: [docs/paths/plan-101-graphql-api.md](../../paths/plan-101-graphql-api.md).
Decisions, gaps and sources: [docs/compat/plan-101-graphql-api.md](../../compat/plan-101-graphql-api.md).

## Goal

Serve Salesforce's read-side GraphQL API at
`/services/data/v65.0/graphql`: one `uiapi` query shape that fetches records
with filters, ordering, paging, parent and child relationships, aggregate
values and object info, plus standard introspection so clients and code
generators can read the schema. Every query runs as the caller through the
SOQL engine, so sharing and field-level security apply exactly as on REST.

Mutations stay out (the brief allows it, the design keeps them out): a write
GraphQL surface would duplicate the REST write path before it is observed.

## Shape

```
POST /services/data/v65.0/graphql
  { query, operationName?, variables? }
        │
        ▼
internal/graphql                 (new, no database dependency)
  lexer ─▶ parser ─▶ document
  schema: named types, wrappers, arguments, resolvers
  executor: operations, variables, fragments, @skip/@include, errors
  introspection types driven by the schema itself
        │
        ▼
internal/platform
  graphql_schema.go     the uiapi schema from the caller's catalog
  graphql_inputs.go     where and orderBy inputs per object
  graphql_query.go      selection ─▶ SOQL AST (never text)
  graphql_resolve.go    connections, edges, aggregates, cursors
  graphql_objectinfo.go objectInfos
  http_graphql.go       the route
        │
        ▼
internal/soql  ── bind (FLS, sharing) ── compile ── execute
```

### Engine (D101-01 to D101-03)

`internal/graphql` is SalesCompel's own read-side engine, in the spirit of the
SOQL and formula engines: no third-party dependency, executable documents
only (no schema definition language), and no knowledge of Salesforce. It
parses operations, fragments and values; executes a query against a schema of
objects, scalars, enums and input objects; coerces variables and arguments;
honors `@skip` and `@include`; merges repeated fields; bubbles a failed
non-null field to its parent; and answers `__schema` and `__type` from the
same type model, so introspection lists exactly what the request can use.

### The uiapi schema (D101-04 to D101-08)

The schema is built per request from the caller's catalog and describe:

- `Query.uiapi`, with `api` (`versions`, `version`), `query` and
  `objectInfos(objects: [String!])`.
- `RecordQuery` has one field per readable object, named after it, taking
  `first`, `after`, `where` and `orderBy` and returning a connection:
  `edges { node cursor }`, `pageInfo` and `totalCount`, plus an `aggregate`
  object with a count and sum/average/min/max for each numeric field.
- A node has `Id` as an `ID` and every described field as a value wrapper
  (`StringValue`, `DoubleValue`, `BooleanValue`, `DateValue`,
  `DateTimeValue`, `IdValue`, each with `value` and `displayValue`). A lookup
  or master-detail field is a relationship field named after the
  relationship, whose node is the target object. A child relationship is a
  connection of the child object.
- `where` inputs compare with `eq`, `ne`, `lt`, `lte`, `gt`, `gte`, `in`,
  `nin`, `like`, `includes` and `excludes`, combined with `AND` and `OR`.
  `orderBy` takes one entry per field with `order` (`ASC`, `DESC`) and
  `nulls` (`FIRST`, `LAST`). A type gets only the operators its fields can
  use.

Only objects the caller can read, and only fields their field-level security
allows, reach the schema: `records.Describe` is the same source as REST
describe, so a hidden object is absent, as it is on REST (D33-02).

### Records (D101-09 to D101-15)

A connection compiles to one `soql.Query` built as an AST, with `FieldRef`
paths, `SubQuery` children, `Compare`/`In`/`Includes` filters and `OrderItem`
ordering. Values never become query text, so a filter value cannot change the
statement.

- `first` defaults to 10 and is clamped to 2,000; the query takes
  `first + 1` rows so `hasNextPage` needs no count.
- `after` is an opaque cursor holding an offset. When a query pages by offset
  and gives no order, it orders by `Id` so pages are stable.
- A parent relationship selection becomes a path (`Account.Name`); a child
  relationship selection becomes a subquery with its own filter, order,
  limit and offset. A child of a parent relationship is not compiled (SOQL
  cannot nest it there).
- `totalCount` and `aggregate` run one extra aggregate statement over the
  same filter.
- Depth is limited to five relationship hops and 500 selected fields per
  request, and one request runs at most 20 record queries: each connection
  page, child subquery and aggregate counts (D101-20 in the record).

### Object info (D101-16)

`objectInfos` returns the caller's describe for the named objects, or every
readable object when the argument is absent: API name, labels, prefix,
capabilities, fields with their type and security flags, picklist entries and
child relationships. It runs without a database query.

### Errors and limits (D101-17 to D101-19)

- Invalid JSON or a missing `query` is HTTP 400 with the REST error envelope.
- A GraphQL syntax, validation or field error is HTTP 200 with `errors`
  (message, locations, path, and a `code` extension for platform errors), as
  GraphQL over HTTP does.
- One request is one API call for the daily allowance, like any REST request;
  the API Enabled and scope checks run before it, as for every
  `/services/data` route.

## Not in this plan

- Mutations, and any write through GraphQL.
- The UI API itself (Plan 99): object info here comes from the existing
  describe, so `uiapi` stands alone rather than sharing Plan 99's record
  types. When Plan 99 merges, the two should share their object-info shape.
- A cross-request schema cache was left out of the first pass. Review added a
  bounded one keyed by tenant, catalog revision, user and permission
  fingerprint (D101-21 in the record).
- Cursors bound to their query, `last`/`before`, and Salesforce's exact
  schema names beyond what public pages state. The record lists them.
