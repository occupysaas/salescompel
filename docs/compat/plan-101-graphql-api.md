# Plan 101 — GraphQL API: compatibility record

Status: 2026-12-21. Design in the
[spec](../superpowers/specs/2026-12-21-plan-101-graphql-api-design.md), tasks
in the [plan](../superpowers/plans/2026-12-21-plan-101-graphql-api.md).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). No Salesforce org was used: the
reference trial org has no GraphQL observation, and the public documentation
pages could not be fetched in this session (they answered 403), so the shape
follows public documentation as remembered and everything exact is listed as
a gap below. The engine is SalesCompel's own: it implements the GraphQL
specification's executable-document semantics, not any Salesforce code.

- `documented`: a public Salesforce page states it.
- `assumed`: a candidate choice. A gap says what would settle it.
- `design`: SalesCompel's own choice where the pages leave room.

## Reference review

| Source | What it states |
|---|---|
| S1, GraphQL API Developer Guide, interface and query pages | One endpoint under `/services/data/vXX.0/graphql`, a JSON body with `query`, `operationName` and `variables`, and a `uiapi` root field. Queries select object fields with arguments and receive `edges { node }` connections. |
| S2, GraphQL API Developer Guide, field value and paging pages | Field values are objects with `value` and `displayValue`; connections carry `pageInfo` and accept `first` and `after`. |
| S3, GraphQL specification (October 2021), section 7 | How `@skip` and `@include` work, how fragments apply by type condition, how a non-null field failure bubbles to its parent, and the `__schema`/`__type` introspection shape. |
| S4, GraphQL over HTTP | A JSON request and response; field errors are returned with the data. |

The pages were not re-read in this session (G101-02).

## Decisions

| ID | Question | Decision | Basis |
|---|---|---|---|
| D101-01 | Which GraphQL library | None: `internal/graphql` is SalesCompel's own read-side engine, with no new module dependency. | design |
| D101-02 | What the engine accepts | Executable documents only: operations, fragments, selections, arguments, variables, `@skip` and `@include`. No schema definition language, subscriptions or mutations. | design |
| D101-03 | Introspection | `__schema` and `__type` are resolved from the same type model the executor uses, so they list exactly what the request can use. | design |
| D101-04 | Where the schema comes from | Built from the caller's catalog and describe, and cached (D101-21). Only readable objects and allowed fields are added. | design; hiding follows D33-02 |
| D101-05 | Root shape | `Query.uiapi` with `api`, `query` and `objectInfos`. `query` has one connection field per readable object, named after it. | assumed (S1) |
| D101-06 | Node fields | `Id` is an `ID`. Every other described field is a wrapper (`StringValue`, `DoubleValue`, `BooleanValue`, `DateValue`, `DateTimeValue`, `IdValue`) with `value` and `displayValue`. A reference field is a relationship object named after the relationship; a child relationship is a child connection. | assumed (S2) |
| D101-07 | Filter input | Per-field comparison inputs with `eq`, `ne`, `lt`, `lte`, `gt`, `gte`, `in`, `nin`, `like`, `includes` and `excludes` where the field can use them, combined by `AND` and `OR`. A reference field is also filterable by its relationship name. | design |
| D101-08 | Order input | One entry per sortable field with `order` (`ASC`/`DESC`) and `nulls` (`FIRST`/`LAST`). | design |
| D101-09 | How a query translates | A connection compiles to one `soql.Query` AST (paths, subqueries, typed comparisons) and runs through `RunAST`. No SOQL text is built from GraphQL input. | design |
| D101-10 | Page size | `first` defaults to 10 and clamps to 2,000. The statement takes `first + 1` rows and trims them, so `hasNextPage` needs no count. | design (S2 for the arguments) |
| D101-11 | Cursor | `after` is base64url of `o:<offset>`, opaque to clients. Offset paging without an order adds `ORDER BY Id`. | design |
| D101-12 | Parent relationships | A selected relationship becomes a SOQL path (`Account.Name`) up to five hops. | design |
| D101-13 | Child relationships | A selected child becomes a SOQL subquery with its own filter, order, limit and offset. A child of a parent relationship is refused (SOQL cannot nest it there). | design |
| D101-14 | Aggregates | `totalCount` and `aggregate` run one extra aggregate statement (`COUNT` plus `SUM`/`AVG`/`MIN`/`MAX` per selected numeric field) over the same filter. | design |
| D101-15 | Limits | Five relationship hops and 500 selected fields per request; the SOQL engine's own limits still apply. | design |
| D101-16 | Object info | `objectInfos` returns the caller's describe: identity, capabilities, fields with security flags and picklist entries, and child relationships. It needs no database query. | design |
| D101-17 | Errors | Invalid JSON or a missing query is 400 with the REST error envelope. GraphQL syntax, validation and field errors are 200 with `errors`; a platform error carries its code in `extensions.code`. | assumed (S4) |
| D101-18 | Access | The route runs under the API Enabled gate, the OAuth scope check and the daily request charge like every `/services/data` route; each record query is bound as the caller. | documented by the existing REST behavior |
| D101-19 | Mutations | None. A mutation operation is answered with an error. | design; the brief allows it |
| D101-20 | How many SOQL statements one request may run | 20 record queries per request. A top-level connection page, a child subquery and an aggregate each count; past the cap the field answers `QUERY_TOO_COMPLEX`. | assumed: no reachable Salesforce page states a number (G101-14) |
| D101-21 | Is the uiapi schema rebuilt every request | No. It is cached per tenant, catalog revision, user and permission fingerprint, in a bounded 8-entry cache. A metadata deploy changes the revision, a profile or permission set change changes the fingerprint, and the caller, their sharing and the query budget come from each request, never from the cached schema. | design; the review asked for it (G101-05) |

## Gaps

| ID | Gap | Status |
|---|---|---|
| G101-01 | Nothing was observed on a Salesforce org. | open |
| G101-02 | The exact `uiapi` schema names and the shape of field value objects, object info and aggregate fields were not re-verified: the public pages answered 403 in this session. | open |
| G101-03 | Mutations are not implemented. | open (by design) |
| G101-04 | Plan 99 (UI API) is not merged, so `uiapi` is built directly on the existing describe. When it lands, `objectInfos` should move onto Plan 99's object info and the types should be shared or renamed. | open |
| G101-05 | The schema was rebuilt per request. Closed by D101-21: it is cached per tenant, catalog revision, user and permission fingerprint. | closed |
| G101-06 | A cursor holds an offset and is not bound to its query: changing filter or order between pages can repeat or skip rows. `last` and `before` are not accepted. The SOQL engine refuses an OFFSET above 2,000, so a connection cannot page past roughly 2,000 records; keyset paging would remove both limits. | open |
| G101-07 | A child connection's `totalCount` is null once its page overflows the subquery limit, because the subquery total is capped. | open |
| G101-08 | Compound address fields are not exposed, and no child subquery is compiled under a parent relationship path. | open |
| G101-09 | A polymorphic reference exposes only its first target object. | open |
| G101-10 | Aggregates cover count and numeric sum/average/min/max; there is no grouping and no date aggregate. | open |
| G101-11 | The exact Salesforce error codes, messages and HTTP statuses for GraphQL were not observed. | open |
| G101-12 | No interfaces, unions, subscriptions, `@defer` or `@stream`. | open |
| G101-13 | The HTTP integration test needs a database, which the author's machine did not have. The maintainer ran it. | closed |
| G101-14 | The per-request record query cap of 20 (D101-20) is SalesCompel's choice: the Salesforce GraphQL limits page answered 403, so no documented number was read. | open |

## Operator guide

- Send a query to `POST /services/data/v65.0/graphql` with a bearer token, as
  for REST:

  ```bash
  curl -s "$INSTANCE/services/data/v65.0/graphql" \
    -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
    -d '{"query":"{ uiapi { query { Account(first: 2) { edges { node { Id Name { value } } } } } } }"}'
  ```

- Introspect the schema with `{ __schema { queryType { name } types { name } } }`.
- Only reads exist. Use REST (or Composite) for writes.
- Each connection is one SOQL query, so a broad query with many child
  connections costs several database statements in one API call. One request
  may run 20 of them (D101-20).
- Paging with `after` is offset-based (G101-06): keep the same filter and
  order across pages, or rows can shift. It stops at the SOQL OFFSET limit of
  2,000 rows.

## Evidence

- Go: `internal/graphql/parser_test.go` (documents, values, block strings,
  Unicode escapes, errors, positions and the nesting limit),
  `internal/graphql/execute_test.go` (fields, aliases, variables, fragments,
  directives, `__typename`, null handling, non-null bubbling, error paths, a
  full introspection query, and the memoized fragment chain and node
  ceilings), `internal/platform/graphql_schema_test.go` (schema hiding,
  object info, SOQL compilation of fields, relationships, child subqueries,
  filters, ordering, cursors, page bounds, filter errors, the record query cap
  and the schema cache).
- Integration: `internal/platform/graphql_http_test.go` (records, variables,
  parent and child relationships, object info, introspection, tenant
  isolation, request errors, and a cached schema serving the current caller)
  runs with `TEST_DATABASE_URL`.
- Contract: `go test ./api` checks the embedded OpenAPI document matches its
  source, and the compat lab's candidate OpenAPI validation
  (`compat/clients/node/src/candidate-openapi-graphql.ts` with the YAML
  operation) checks its shape and inventory.

## Sources

| ID | Page |
|---|---|
| S1 | `developer.salesforce.com/docs/platform/graphql/guide/` (the GraphQL API Developer Guide) |
| S2 | the same guide's query, paging and field value pages |
| S3 | `spec.graphql.org/October2021/` (the GraphQL specification) |
| S4 | `graphql.github.io/graphql-over-http/` (GraphQL over HTTP) |

S1 and S2 answered 403 when fetched on 2026-12-21.
