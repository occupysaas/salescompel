package platform

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"

	gql "salescompel/internal/graphql"
)

// gqlSchemaCacheSize bounds the built schemas kept between requests. One
// entry is a whole uiapi schema, so the cache stays small on big catalogs.
const gqlSchemaCacheSize = 8

// gqlRequest is the GraphQL over HTTP request body.
type gqlRequest struct {
	Query         string         `json:"query"`
	OperationName string         `json:"operationName"`
	Variables     map[string]any `json:"variables"`
}

// gqlSchemaKey identifies one built uiapi schema. The catalog revision changes
// on a metadata deploy, the user and permission fingerprint change on a
// profile or permission set change, so a stale schema is never served.
type gqlSchemaKey struct {
	tenant         string
	user           string
	revision       int64
	personAccounts bool
	permissions    string
}

// gqlSchemaCache keeps built uiapi schemas between requests. It is bounded and
// evicts in insertion order; the zero value is not ready, use newGQLSchemaCache.
type gqlSchemaCache struct {
	mu      sync.Mutex
	entries map[gqlSchemaKey]*gql.Schema
	order   []gqlSchemaKey
}

func newGQLSchemaCache() *gqlSchemaCache {
	return &gqlSchemaCache{entries: map[gqlSchemaKey]*gql.Schema{}}
}

func (c *gqlSchemaCache) get(key gqlSchemaKey) *gql.Schema {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.entries[key]
}

func (c *gqlSchemaCache) put(key gqlSchemaKey, schema *gql.Schema) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.entries[key]; ok {
		return
	}
	if len(c.order) >= gqlSchemaCacheSize {
		delete(c.entries, c.order[0])
		c.order = c.order[1:]
	}
	c.entries[key] = schema
	c.order = append(c.order, key)
}

// gqlKeyFor derives the cache key of one caller.
func gqlKeyFor(p Principal) gqlSchemaKey {
	key := gqlSchemaKey{tenant: p.Tenant, user: p.User, permissions: p.Perms.Fingerprint()}
	if p.Catalog != nil {
		key.revision = p.Catalog.Revision
		key.personAccounts = p.Catalog.PersonAccounts
	}
	return key
}

// gqlSchemaFor returns the uiapi schema of one caller, from the cache when the
// store has one. The schema shape depends only on the catalog and the caller's
// permissions; every record query takes the caller from its own request.
func (s *Store) gqlSchemaFor(p Principal) *gql.Schema {
	if s.gqlSchemas == nil {
		return newGraphQLSchema(s, p)
	}
	key := gqlKeyFor(p)
	if schema := s.gqlSchemas.get(key); schema != nil {
		return schema
	}
	schema := newGraphQLSchema(s, p)
	s.gqlSchemas.put(key, schema)
	return schema
}

// routeGraphQL serves the graphql resource under /services/data and reports
// whether it handled the path.
func routeGraphQL(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) bool {
	if parts[0] != "graphql" || len(parts) != 1 {
		return false
	}
	serveGraphQL(s, ctx, p, w, r)
	return true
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
	writeJSON(w, 200, gql.Execute(withGQLRequest(ctx, p), s.gqlSchemaFor(p), doc, req.OperationName, req.Variables))
}
