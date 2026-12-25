package platform

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestGraphQLHTTPSharingAndFieldAccess sends queries as a Standard User: a
// record hidden by sharing is absent from edges and totalCount, and a field
// the caller cannot read fails as a selection and in where and orderBy.
func TestGraphQLHTTPSharingAndFieldAccess(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Account", "None")
	reader := f.newUser("gql-reader", "Standard User")
	visible := reader.created("Account", `{"Name":"Visible"}`)
	hidden := f.account
	send := func(q string) map[string]any {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{"query": q})
		code, out := reader.do("POST", "graphql", string(payload), false)
		if code != 200 {
			t.Fatalf("%s: %d", q, code)
		}
		body, _ := out.(map[string]any)
		return body
	}
	connection := func(q string) (edges []any, total any, errs []any) {
		t.Helper()
		out := send(q)
		if errs, _ = out["errors"].([]any); errs != nil {
			return nil, nil, errs
		}
		c := out["data"].(map[string]any)["uiapi"].(map[string]any)["query"].(map[string]any)["Account"].(map[string]any)
		edges, _ = c["edges"].([]any)
		return edges, c["totalCount"], nil
	}

	edges, total, errs := connection(`{ uiapi { query { Account(first: 10) { edges { node { Id } } totalCount } } } }`)
	if errs != nil || len(edges) != 1 || total != float64(1) {
		t.Fatalf("a record hidden by sharing: edges %v total %v errors %v", edges, total, errs)
	}
	if id := edges[0].(map[string]any)["node"].(map[string]any)["Id"]; id != visible {
		t.Fatalf("visible record: %v", id)
	}
	edges, total, errs = connection(`{ uiapi { query { Account(first: 10, where: {Id: {eq: "` + hidden + `"}}) { edges { node { Id } } totalCount } } } }`)
	if errs != nil || len(edges) != 0 || total != float64(0) {
		t.Fatalf("filtering a hidden record: edges %v total %v errors %v", edges, total, errs)
	}
	for _, q := range []string{
		`{ uiapi { query { Account { edges { node { Compat_Text__c { value } } } } } } }`,
		`{ uiapi { query { Account(where: {Compat_Text__c: {eq: "secret"}}) { edges { node { Id } } } } } }`,
		`{ uiapi { query { Account(orderBy: [{Compat_Text__c: {order: ASC}}]) { edges { node { Id } } } } } }`,
	} {
		if errs := send(q)["errors"]; errs == nil {
			t.Fatalf("an unreadable field was accepted: %s", q)
		}
	}
}

// TestGraphQLHTTP exercises /services/data/v65.0/graphql end to end against
// the store: records, filters, variables, object info, introspection and
// tenant isolation.
func TestGraphQLHTTP(t *testing.T) {
	s := testStore(t)
	a, b := principals(t, s)
	h := NewHandler(s, "")
	ctx := context.Background()
	accountID, err := s.Create(ctx, a, "Account", map[string]any{"Name": "GraphQL Acme"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Create(ctx, a, "Contact", map[string]any{"LastName": "Graph", "AccountId": accountID}); err != nil {
		t.Fatal(err)
	}
	request := func(payload, token string) (int, map[string]any) {
		t.Helper()
		r := httptest.NewRequest("POST", apiBase+"graphql", strings.NewReader(payload))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		if w.Code == 200 { // a REST error envelope is an array
			if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
				t.Fatalf("non-json response: %s", w.Body.String())
			}
		}
		return w.Code, out
	}
	query := func(q string, vars map[string]any) (int, map[string]any) {
		payload, _ := json.Marshal(map[string]any{"query": q, "variables": vars})
		return request(string(payload), "token-"+a.Tenant)
	}
	recordsOf := func(out map[string]any) []any {
		data := out["data"].(map[string]any)
		ui := data["uiapi"].(map[string]any)
		conn := ui["query"].(map[string]any)["Account"].(map[string]any)
		return conn["edges"].([]any)
	}

	code, out := query(`{ uiapi { query { Account(first: 5, where: {Name: {eq: "GraphQL Acme"}}) { edges { node { Id Name { value } } } totalCount } } } }`, nil)
	if code != 200 || out["errors"] != nil {
		t.Fatalf("query: %d %v", code, out)
	}
	edges := recordsOf(out)
	if len(edges) != 1 {
		t.Fatalf("edges: %v", edges)
	}
	node := edges[0].(map[string]any)["node"].(map[string]any)
	if node["Id"] != accountID || node["Name"].(map[string]any)["value"] != "GraphQL Acme" {
		t.Fatalf("node: %v", node)
	}
	conn := out["data"].(map[string]any)["uiapi"].(map[string]any)["query"].(map[string]any)["Account"].(map[string]any)
	if conn["totalCount"].(float64) != 1 {
		t.Fatalf("totalCount: %v", conn["totalCount"])
	}

	// Variables, parent relationships and child connections.
	code, out = query(`query one($name: String!) {
		uiapi { query { Contact(first: 5, where: {LastName: {eq: $name}}) {
			edges { node { Id LastName { value } Account { Id Name { value } } } }
		} } }
	}`, map[string]any{"name": "Graph"})
	if code != 200 || out["errors"] != nil {
		t.Fatalf("contact query: %d %v", code, out)
	}
	contactEdges := out["data"].(map[string]any)["uiapi"].(map[string]any)["query"].(map[string]any)["Contact"].(map[string]any)["edges"].([]any)
	if len(contactEdges) != 1 {
		t.Fatalf("contact edges: %v", contactEdges)
	}
	contact := contactEdges[0].(map[string]any)["node"].(map[string]any)
	if contact["Account"].(map[string]any)["Name"].(map[string]any)["value"] != "GraphQL Acme" {
		t.Fatalf("parent relationship: %v", contact)
	}

	code, out = query(`{ uiapi { query { Account(first: 5, where: {Name: {eq: "GraphQL Acme"}}) { edges { node { Id Contacts(first: 5) { edges { node { LastName { value } } } totalCount } } } } } } }`, nil)
	if code != 200 || out["errors"] != nil {
		t.Fatalf("child query: %d %v", code, out)
	}
	childEdges := recordsOf(out)[0].(map[string]any)["node"].(map[string]any)["Contacts"].(map[string]any)["edges"].([]any)
	if len(childEdges) != 1 || childEdges[0].(map[string]any)["node"].(map[string]any)["LastName"].(map[string]any)["value"] != "Graph" {
		t.Fatalf("child edges: %v", childEdges)
	}

	// Object info and introspection need no records.
	code, out = query(`{ uiapi { objectInfos(objects: ["Account"]) { ApiName Fields { ApiName } } } }`, nil)
	if code != 200 || out["errors"] != nil {
		t.Fatalf("objectInfos: %d %v", code, out)
	}
	info := out["data"].(map[string]any)["uiapi"].(map[string]any)["objectInfos"].([]any)[0].(map[string]any)
	if info["ApiName"] != "Account" {
		t.Fatalf("objectInfo: %v", info)
	}
	code, out = query(`{ __schema { queryType { name } types { name } } }`, nil)
	if code != 200 || out["errors"] != nil {
		t.Fatalf("introspection: %d %v", code, out)
	}
	if out["data"].(map[string]any)["__schema"].(map[string]any)["queryType"].(map[string]any)["name"] != "Query" {
		t.Fatalf("introspection: %v", out)
	}

	// Tenant isolation: the other tenant sees no rows.
	payload, _ := json.Marshal(map[string]any{"query": `{ uiapi { query { Account(first: 5) { edges { node { Id } } } } } }`})
	code, out = request(string(payload), "token-"+b.Tenant)
	if code != 200 || out["errors"] != nil {
		t.Fatalf("tenant b: %d %v", code, out)
	}
	if edges := recordsOf(out); len(edges) != 0 {
		t.Fatalf("tenant leak: %v", edges)
	}

	// Request errors: bad JSON and a missing query are 400; a parse error is
	// a GraphQL error in a 200.
	if code, _ = request(`{`, "token-"+a.Tenant); code != 400 {
		t.Fatalf("bad json: %d", code)
	}
	if code, _ = request(`{}`, "token-"+a.Tenant); code != 400 {
		t.Fatalf("missing query: %d", code)
	}
	code, out = query(`{ nope }`, nil)
	if code != 200 || out["errors"] == nil {
		t.Fatalf("parse error: %d %v", code, out)
	}
}

// TestGraphQLHTTPCachedSchemaUsesCurrentCaller sends more requests than one
// request's query budget through the same cached schema, then changes the
// org-wide default: every request has its own budget and its own sharing.
func TestGraphQLHTTPCachedSchemaUsesCurrentCaller(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Account", "Read")
	reader := f.newUser("gql-cached", "Standard User")
	edges := func() []any {
		t.Helper()
		code, out := reader.do("POST", "graphql", `{"query":"{ uiapi { query { Account(first: 10) { edges { node { Id } } } } } }"}`, false)
		body, _ := out.(map[string]any)
		if code != 200 || body["errors"] != nil {
			t.Fatalf("query: %d %v", code, body)
		}
		list, _ := body["data"].(map[string]any)["uiapi"].(map[string]any)["query"].(map[string]any)["Account"].(map[string]any)["edges"].([]any)
		return list
	}
	for i := 0; i <= gqlMaxRecordQueries; i++ {
		if len(edges()) == 0 {
			t.Fatalf("request %d: the shared account is missing", i)
		}
	}
	setOWD(t, f, "Account", "None")
	if left := edges(); len(left) != 0 {
		t.Fatalf("a cached schema kept the old sharing: %v", left)
	}
}
