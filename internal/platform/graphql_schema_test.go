package platform

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	gql "salescompel/internal/graphql"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	soqleng "salescompel/internal/soql"
)

// gqlTestPrincipal builds an in-memory caller over the standard catalog. full
// grants every object and field; otherwise only Account is readable.
func gqlTestPrincipal(t *testing.T, full bool) Principal {
	t.Helper()
	snap := metadata.Snapshot{Tenant: "t1", Objects: metadata.StandardObjects()}
	perms := policy.Union(policy.PermissionSet{System: policy.SystemPerms{APIEnabled: true}})
	if full {
		perms = perms.WithRecordPermissions()
	} else {
		perms = policy.Union(policy.PermissionSet{
			System:  policy.SystemPerms{APIEnabled: true},
			Objects: map[string]policy.ObjectAccess{"Account": {Read: true}},
		})
	}
	return Principal{Tenant: "t1", User: "u1", Catalog: &snap, Perms: perms}
}

func gqlMustParse(t *testing.T, src string) *gql.Document {
	t.Helper()
	doc, err := gql.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// gqlPlanOf compiles the first Account connection in src.
func gqlPlanOf(t *testing.T, b *gqlBuilder, src string) *gqlPage {
	t.Helper()
	page, err := gqlPlanErr(t, b, src)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

// gqlPlanErr compiles the first Account connection in src and returns its error.
func gqlPlanErr(t *testing.T, b *gqlBuilder, src string) (*gqlPage, error) {
	t.Helper()
	return gqlPlanIn(withGQLRequest(context.Background(), b.account), t, b, src)
}

// gqlPlanIn is gqlPlanErr within one request's state.
func gqlPlanIn(request context.Context, t *testing.T, b *gqlBuilder, src string) (*gqlPage, error) {
	t.Helper()
	doc := gqlMustParse(t, src)
	f := gqlFindField(t, doc.Operations[0].Selections, "uiapi")
	f = gqlFindField(t, f.Selections, "query")
	f = gqlFindField(t, f.Selections, "Account")
	account, err := b.account.Catalog.Object("Account")
	if err != nil {
		t.Fatal(err)
	}
	args, err := gql.CoerceArguments(b.connectionArgs(account), f.Arguments, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := &gql.Context{Context: request, Schema: b.schema, Variables: map[string]any{}}
	return b.planPage(ctx, account, args, f.Selections)
}

// gqlFindField returns the first field with the given name.
func gqlFindField(t *testing.T, sels []gql.Selection, name string) *gql.Field {
	t.Helper()
	for _, sel := range sels {
		if f, ok := sel.(*gql.Field); ok && f.Name == name {
			return f
		}
	}
	t.Fatalf("field %s not found", name)
	return nil
}

func TestGraphQLSchemaHidesUnreadableObjects(t *testing.T) {
	full := newGraphQLSchema(nil, gqlTestPrincipal(t, true))
	if full.Type("Account") == nil || full.Type("Contact") == nil {
		t.Fatal("full access must expose standard objects")
	}
	limited := newGraphQLSchema(nil, gqlTestPrincipal(t, false))
	if limited.Type("Account") == nil {
		t.Fatal("Account is readable")
	}
	if limited.Type("Contact") != nil {
		t.Fatal("Contact must be hidden without read access")
	}
}

func TestGraphQLObjectInfos(t *testing.T) {
	schema := newGraphQLSchema(nil, gqlTestPrincipal(t, true))
	doc := gqlMustParse(t, `{ uiapi { api { version versions } objectInfos(objects: ["Account"]) { ApiName Label Fields { ApiName DataType } ChildRelationships { ChildSObject RelationshipName } } } }`)
	resp := gql.Execute(context.Background(), schema, doc, "", nil)
	if len(resp.Errors) > 0 {
		t.Fatalf("errors: %v", resp.Errors[0])
	}
	ui := resp.Data.(map[string]any)["uiapi"].(map[string]any)
	if api := ui["api"].(map[string]any); api["version"] != gqlAPIVersion {
		t.Fatalf("api: %v", api)
	}
	infos := ui["objectInfos"].([]any)
	if len(infos) != 1 {
		t.Fatalf("infos: %v", infos)
	}
	info := infos[0].(map[string]any)
	if info["ApiName"] != "Account" {
		t.Fatalf("info: %v", info)
	}
	if len(info["Fields"].([]any)) == 0 {
		t.Fatal("no fields")
	}
	if len(info["ChildRelationships"].([]any)) == 0 {
		t.Fatal("no child relationships")
	}
}

func TestGraphQLObjectInfosUnknownObject(t *testing.T) {
	schema := newGraphQLSchema(nil, gqlTestPrincipal(t, true))
	doc := gqlMustParse(t, `{ uiapi { objectInfos(objects: ["Nope"]) { ApiName } } }`)
	resp := gql.Execute(context.Background(), schema, doc, "", nil)
	if len(resp.Errors) == 0 {
		t.Fatal("expected an error")
	}
}

// TestGraphQLPlanPage pins how a connection compiles: fields, relationships,
// child subqueries, filters, ordering, paging and aggregate selection.
func TestGraphQLPlanPage(t *testing.T) {
	b := newGraphQLBuilder(nil, gqlTestPrincipal(t, true))
	b.build()
	page := gqlPlanOf(t, b, `{ uiapi { query { Account(first: 25,
		where: {Name: {eq: "Acme"}, NumberOfEmployees: {gt: 10}},
		orderBy: [{Name: {order: DESC}}]) {
		edges { node {
			Id
			Name { value }
			Owner { Name { value } }
			Contacts(first: 3) { edges { node { Id LastName { value } } } totalCount }
		} }
		totalCount
		aggregate { count { value } }
	} } } }`)
	if page.first != 25 || page.offset != 0 {
		t.Fatalf("page: %d %d", page.first, page.offset)
	}
	if page.query.Limit == nil || *page.query.Limit != 26 {
		t.Fatalf("limit: %v", page.query.Limit)
	}
	if page.query.From != soqleng.Name("Account") {
		t.Fatalf("from: %v", page.query.From)
	}
	paths := map[string]bool{}
	var child *soqleng.SubQuery
	for _, item := range page.query.Select {
		switch x := item.(type) {
		case *soqleng.FieldRef:
			paths[joinPath(x.Path)] = true
		case *soqleng.SubQuery:
			child = x
		}
	}
	for _, want := range []string{"Id", "Name", "Owner.Name"} {
		if !paths[want] {
			t.Fatalf("missing select path %s in %v", want, paths)
		}
	}
	if child == nil || child.Query.From != soqleng.Name("Contacts") {
		t.Fatalf("child: %+v", child)
	}
	if child.Query.Limit == nil || *child.Query.Limit != 4 {
		t.Fatalf("child limit: %v", child.Query.Limit)
	}
	childPaths := map[string]bool{}
	for _, item := range child.Query.Select {
		childPaths[joinPath(item.(*soqleng.FieldRef).Path)] = true
	}
	if !childPaths["Id"] || !childPaths["LastName"] {
		t.Fatalf("child paths: %v", childPaths)
	}
	and, ok := page.query.Where.(*soqleng.And)
	if !ok || len(and.Items) != 2 {
		t.Fatalf("where: %#v", page.query.Where)
	}
	if len(page.query.OrderBy) != 1 || !page.query.OrderBy[0].Desc {
		t.Fatalf("order: %+v", page.query.OrderBy)
	}
	if !page.wantsTotal || !page.wantsAggregate || len(page.aggregateFields["count"]) == 0 {
		t.Fatalf("aggregate flags: %+v %+v", page.wantsTotal, page.aggregateFields)
	}
}

func joinPath(path []string) string {
	out := ""
	for i, part := range path {
		if i > 0 {
			out += "."
		}
		out += part
	}
	return out
}

func TestGraphQLCursorPaging(t *testing.T) {
	b := newGraphQLBuilder(nil, gqlTestPrincipal(t, true))
	b.build()
	after := gqlCursor(40)
	page := gqlPlanOf(t, b, `{ uiapi { query { Account(first: 5, after: "`+after+`") { edges { node { Id } } } } } }`)
	if page.offset != 40 || page.query.Offset == nil || *page.query.Offset != 40 {
		t.Fatalf("offset: %d %v", page.offset, page.query.Offset)
	}
	if len(page.query.OrderBy) != 1 {
		t.Fatalf("offset paging needs a stable order: %+v", page.query.OrderBy)
	}
	n, err := gqlDecodeCursor(after)
	if err != nil || n != 40 {
		t.Fatalf("decode: %d %v", n, err)
	}
	if _, err := gqlDecodeCursor("not-a-cursor"); err == nil {
		t.Fatal("bad cursor accepted")
	}
}

func TestGraphQLPageSizeBounds(t *testing.T) {
	b := newGraphQLBuilder(nil, gqlTestPrincipal(t, true))
	b.build()
	if page := gqlPlanOf(t, b, `{ uiapi { query { Account(first: 5000) { edges { node { Id } } } } } }`); page.first != gqlMaxPageSize {
		t.Fatalf("first: %d", page.first)
	}
	if page := gqlPlanOf(t, b, `{ uiapi { query { Account { edges { node { Id } } } } } }`); page.first != gqlDefaultPageSize {
		t.Fatalf("default: %d", page.first)
	}
}

// TestGraphQLSchemaCache pins the cache key: the same caller reuses the
// schema; a permission, catalog or user change builds a new one.
func TestGraphQLSchemaCache(t *testing.T) {
	t.Parallel()
	s := &Store{gqlSchemas: newGQLSchemaCache()}
	a := gqlTestPrincipal(t, true)
	first := s.gqlSchemaFor(a)
	if again := s.gqlSchemaFor(a); again != first {
		t.Fatal("the same caller must reuse the cached schema")
	}
	changed := a
	changed.Perms = gqlTestPrincipal(t, false).Perms
	if s.gqlSchemaFor(changed) == first {
		t.Fatal("a permission change must not reuse the schema")
	}
	other := a
	other.User = "u2"
	if s.gqlSchemaFor(other) == first {
		t.Fatal("another user must not reuse the schema")
	}
	moved := a
	moved.Catalog = &metadata.Snapshot{Tenant: "t1", Revision: 3, Objects: metadata.StandardObjects()}
	if s.gqlSchemaFor(moved) == first {
		t.Fatal("a catalog revision must not reuse the schema")
	}
}

// TestGraphQLSharedSchemaIntrospection runs introspection on one cached
// schema from several goroutines: the schema registers its introspection
// types once, so the race detector sees no concurrent map write.
func TestGraphQLSharedSchemaIntrospection(t *testing.T) {
	t.Parallel()
	s := &Store{gqlSchemas: newGQLSchemaCache()}
	schema := s.gqlSchemaFor(gqlTestPrincipal(t, true))
	doc := gqlMustParse(t, `{ __schema { types { name } } }`)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if resp := gql.Execute(context.Background(), schema, doc, "", nil); len(resp.Errors) > 0 {
				t.Errorf("introspection: %v", resp.Errors[0])
			}
		}()
	}
	wg.Wait()
}

// TestGraphQLRecordQueryCap pins the per-request statement budget: a
// connection past the cap answers QUERY_TOO_COMPLEX instead of running.
func TestGraphQLRecordQueryCap(t *testing.T) {
	t.Parallel()
	b := newGraphQLBuilder(nil, gqlTestPrincipal(t, true))
	b.build()
	request := withGQLRequest(context.Background(), b.account)
	one := `{ uiapi { query { Account { edges { node { Id } } } } } }`
	for i := 0; i < gqlMaxRecordQueries; i++ {
		if _, err := gqlPlanIn(request, t, b, one); err != nil {
			t.Fatalf("page %d: %v", i, err)
		}
	}
	_, err := gqlPlanIn(request, t, b, one)
	var coded gql.Coded
	if !errors.As(err, &coded) || coded.Extensions()["code"] != "QUERY_TOO_COMPLEX" {
		t.Fatalf("cap error: %v", err)
	}
	if _, err := gqlPlanErr(t, b, one); err != nil {
		t.Fatalf("the next request must have its own budget: %v", err)
	}
}

// A child connection is a subquery in the parent statement, and it counts
// against the same budget.
func TestGraphQLRecordQueryCapCountsChildren(t *testing.T) {
	t.Parallel()
	b := newGraphQLBuilder(nil, gqlTestPrincipal(t, true))
	b.build()
	var children strings.Builder
	for i := 0; i < gqlMaxRecordQueries; i++ {
		fmt.Fprintf(&children, " c%d: Contacts(first: 1) { edges { node { Id } } }", i)
	}
	_, err := gqlPlanErr(t, b, `{ uiapi { query { Account { edges { node { Id `+children.String()+` } } } } } }`)
	var coded gql.Coded
	if !errors.As(err, &coded) || coded.Extensions()["code"] != "QUERY_TOO_COMPLEX" {
		t.Fatalf("child cap error: %v", err)
	}
}

func TestGraphQLFilterErrors(t *testing.T) {
	b := newGraphQLBuilder(nil, gqlTestPrincipal(t, true))
	b.build()
	doc := gqlMustParse(t, `{ uiapi { query { Account(where: {Nope: {eq: "x"}}) { edges { node { Id } } } } } }`)
	f := gqlFindField(t, doc.Operations[0].Selections, "uiapi")
	f = gqlFindField(t, f.Selections, "query")
	f = gqlFindField(t, f.Selections, "Account")
	account, _ := b.account.Catalog.Object("Account")
	args, err := gql.CoerceArguments(b.connectionArgs(account), f.Arguments, nil)
	if err == nil {
		ctx := &gql.Context{Context: context.Background(), Schema: b.schema, Variables: map[string]any{}}
		_, err = b.planPage(ctx, account, args, f.Selections)
	}
	if err == nil {
		t.Fatal("unknown filter field accepted")
	}
}
