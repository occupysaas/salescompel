package platform

import (
	"context"
	"encoding/json"
	"net/http"

	gql "salescompel/internal/graphql"
)

// gqlRequest is the GraphQL over HTTP request body.
type gqlRequest struct {
	Query         string         `json:"query"`
	OperationName string         `json:"operationName"`
	Variables     map[string]any `json:"variables"`
}

// serveGraphQL handles /services/data/v65.0/graphql: one POST carrying a
// query, an optional operation name and variables.
func serveGraphQL(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "POST") {
		return
	}
	dec := json.NewDecoder(r.Body)
	var req gqlRequest
	if err := dec.Decode(&req); err != nil {
		writeError(w, invalid("JSON_PARSER_ERROR", "Expected a JSON object"))
		return
	}
	var trailing any
	if dec.Decode(&trailing) == nil {
		writeError(w, invalid("JSON_PARSER_ERROR", "Unexpected trailing JSON"))
		return
	}
	if req.Query == "" {
		writeError(w, invalid("BAD_REQUEST", "A query is required"))
		return
	}
	doc, err := gql.Parse(req.Query)
	if err != nil {
		writeJSON(w, 200, map[string]any{"errors": []*gql.Error{{Message: err.Error()}}})
		return
	}
	schema := newGraphQLSchema(s, p)
	writeJSON(w, 200, gql.Execute(ctx, schema, doc, req.OperationName, req.Variables))
}
