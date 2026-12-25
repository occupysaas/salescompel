# Plan 101 — GraphQL API: plan

Design: [2026-12-21-plan-101-graphql-api-design.md](../specs/2026-12-21-plan-101-graphql-api-design.md).
Record: [docs/compat/plan-101-graphql-api.md](../../compat/plan-101-graphql-api.md).

| # | Task | Files | Check |
|---|---|---|---|
| 1 | Observation from public documentation; record | `docs/compat/plan-101-graphql-api.md` | reviewed |
| 2 | GraphQL AST, lexer and parser | `internal/graphql/ast.go`, `lexer.go`, `parser.go`, `errors.go` | `go test ./internal/graphql` |
| 3 | Schema model, values and argument coercion | `internal/graphql/schema.go`, `value.go` | `go test ./internal/graphql` |
| 4 | Executor: variables, fragments, directives, completion, errors | `internal/graphql/execute.go` | `go test ./internal/graphql` |
| 5 | Introspection from the type model | `internal/graphql/introspection.go` | `go test ./internal/graphql` |
| 6 | uiapi schema, node and connection types from the catalog | `internal/platform/graphql_schema.go`, `graphql_types.go`, `graphql_inputs.go` | `go test ./internal/platform -run TestGraphQL` |
| 7 | Record connections: SOQL AST, filters, order, paging, aggregates | `internal/platform/graphql_query.go`, `graphql_resolve.go` | `go test ./internal/platform -run TestGraphQL` |
| 8 | objectInfos | `internal/platform/graphql_objectinfo.go` | `go test ./internal/platform -run TestGraphQL` |
| 9 | The HTTP route and its errors | `internal/platform/http_graphql.go`, `http.go` | platform tests with a database |
| 10 | OpenAPI contract and its operation inventory | `api/candidate-openapi.yaml`, `compat/clients/node/src/candidate-openapi-graphql.ts`, `candidate-openapi-operations.ts`, `candidate-openapi-shell.ts` | `go test ./api`, candidate OpenAPI validation |
| 11 | Records, compatibility page, final review | `docs/` | file size, DCO |
| 12 | Review follow-up: fragment and nesting caps, request record cap, schema cache, contract inventory | `internal/graphql/`, `internal/platform/`, `compat/clients/node/`, `docs/compat/` | `go test ./internal/graphql ./internal/platform -run TestGraphQL`, `npm --prefix compat/clients/node run check` |
