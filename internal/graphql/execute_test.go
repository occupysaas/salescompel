package graphql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// testSchema is a small executable schema used by the engine tests.
func testSchema() *Schema {
	s := NewSchema()
	user := &Object{Named: "User"}
	user.Fields = []*FieldDef{
		{Name: "id", Type: NonNull(Named(IDScalar))},
		{Name: "name", Type: Named(StringScalar)},
		{Name: "age", Type: Named(IntScalar)},
	}
	query := &Object{Named: "Query"}
	query.Fields = []*FieldDef{
		{Name: "hello", Type: NonNull(Named(StringScalar)), Resolve: func(*Context, any, map[string]any, []Selection) (any, error) {
			return "world", nil
		}},
		{Name: "user", Type: Named(user), Args: []*InputValueDef{argDef("id", NonNull(Named(IDScalar)))},
			Resolve: func(_ *Context, _ any, args map[string]any, _ []Selection) (any, error) {
				return map[string]any{"id": args["id"], "name": "Ada", "age": 36}, nil
			}},
		{Name: "numbers", Type: ListOf(NonNull(Named(IntScalar))), Resolve: func(*Context, any, map[string]any, []Selection) (any, error) {
			return []any{1, 2, 3}, nil
		}},
		{Name: "maybe", Type: Named(StringScalar), Resolve: func(*Context, any, map[string]any, []Selection) (any, error) {
			return nil, nil
		}},
		{Name: "fail", Type: Named(StringScalar), Resolve: func(*Context, any, map[string]any, []Selection) (any, error) {
			return nil, context.DeadlineExceeded
		}},
	}
	s.SetQuery(query)
	s.AddType(user)
	return s
}

// run executes one query and renders the response as JSON for comparison.
func run(t *testing.T, s *Schema, query string, vars map[string]any) map[string]any {
	t.Helper()
	doc, err := Parse(query)
	if err != nil {
		t.Fatal(err)
	}
	resp := Execute(context.Background(), s, doc, "", vars)
	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestExecuteBasics(t *testing.T) {
	out := run(t, testSchema(), `{ hello alias: hello numbers maybe fail }`, nil)
	data := out["data"].(map[string]any)
	if data["hello"] != "world" || data["alias"] != "world" {
		t.Fatalf("hello: %v", data)
	}
	if _, ok := data["maybe"]; !ok || data["maybe"] != nil {
		t.Fatalf("maybe must be present and null: %v", data)
	}
	if data["fail"] != nil {
		t.Fatalf("fail must be null: %v", data)
	}
	errs := out["errors"].([]any)
	if len(errs) != 1 || !strings.Contains(errs[0].(map[string]any)["message"].(string), "deadline") {
		t.Fatalf("errors: %v", errs)
	}
	nums := data["numbers"].([]any)
	if len(nums) != 3 || nums[2].(float64) != 3 {
		t.Fatalf("numbers: %v", nums)
	}
}

func TestExecuteVariablesAndArguments(t *testing.T) {
	q := `query one($id: ID!) { user(id: $id) { id name age } }`
	out := run(t, testSchema(), q, map[string]any{"id": "005000000000001"})
	if out["errors"] != nil {
		t.Fatalf("errors: %v", out["errors"])
	}
	user := out["data"].(map[string]any)["user"].(map[string]any)
	if user["id"] != "005000000000001" || user["name"] != "Ada" || user["age"].(float64) != 36 {
		t.Fatalf("user: %v", user)
	}
}

func TestExecuteMissingVariable(t *testing.T) {
	out := run(t, testSchema(), `query one($id: ID!) { user(id: $id) { id } }`, nil)
	errs := out["errors"].([]any)
	if !strings.Contains(errs[0].(map[string]any)["message"].(string), "required") {
		t.Fatalf("errors: %v", errs)
	}
}

func TestExecuteFragmentsAndDirectives(t *testing.T) {
	q := `
	  query {
	    user(id: "1") {
	      ...parts
	      name @include(if: false)
	    }
	  }
	  fragment parts on User { id ... on User { age } }`
	out := run(t, testSchema(), q, nil)
	if out["errors"] != nil {
		t.Fatalf("errors: %v", out["errors"])
	}
	user := out["data"].(map[string]any)["user"].(map[string]any)
	if user["id"] != "1" || user["age"].(float64) != 36 {
		t.Fatalf("user: %v", user)
	}
	if _, ok := user["name"]; ok {
		t.Fatalf("name must be skipped: %v", user)
	}
}

// fragmentChain is a document whose fragment F0 spreads F1 twice, F1 spreads
// F2 twice, and so on: exponential to expand without memoization.
func fragmentChain(levels int) string {
	var q strings.Builder
	q.WriteString(`{ user(id: "1") { ...F0 } }`)
	for i := 0; i < levels; i++ {
		fmt.Fprintf(&q, " fragment F%d on User { id ...F%d ...F%d }", i, i+1, i+1)
	}
	fmt.Fprintf(&q, " fragment F%d on User { name }", levels)
	return q.String()
}

func TestExecuteFragmentChain(t *testing.T) {
	t.Parallel()
	out := run(t, testSchema(), fragmentChain(20), nil)
	if out["errors"] != nil {
		t.Fatalf("errors: %v", out["errors"])
	}
	user := out["data"].(map[string]any)["user"].(map[string]any)
	if user["id"] != "1" || user["name"] != "Ada" {
		t.Fatalf("user: %v", user)
	}
}

// A lowered ceiling proves the walk is memoized: without it, the chain's
// expansion passes 100 nodes at the first few levels.
func TestValidationMemoizesFragments(t *testing.T) {
	t.Parallel()
	schema := testSchema()
	doc, err := Parse(fragmentChain(20))
	if err != nil {
		t.Fatal(err)
	}
	v := &validator{schema: schema, doc: doc, seen: map[string]bool{}, done: map[string]bool{}, limit: 100}
	if e := v.selections(schema.Query, doc.Operations[0].Selections); e != nil {
		t.Fatalf("a repeated fragment must be validated once per type: %v", e)
	}
	v = &validator{schema: schema, doc: doc, seen: map[string]bool{}, done: map[string]bool{}, limit: 3}
	e := v.selections(schema.Query, doc.Operations[0].Selections)
	if e == nil || e.Extensions["code"] != "QUERY_TOO_COMPLEX" {
		t.Fatalf("budget error: %v", e)
	}
}

func TestCollectFieldsMemoizesFragments(t *testing.T) {
	t.Parallel()
	schema := testSchema()
	doc, err := Parse(fragmentChain(20))
	if err != nil {
		t.Fatal(err)
	}
	user := schema.Type("User").(*Object)
	ex := newExecutor(&Context{Context: context.Background(), Schema: schema, Fragments: doc.Fragments}, doc.Fragments)
	ex.limit = 1000
	fields, err := ex.collectFields(user, doc.Operations[0].Selections[0].(*Field).Selections)
	if err != nil {
		t.Fatalf("a repeated fragment must be flattened once per type: %v", err)
	}
	if len(fields) != 2 || fields[0].Key != "id" || fields[1].Key != "name" {
		t.Fatalf("fields: %+v", fields)
	}
	small := newExecutor(ex.ctx, doc.Fragments)
	small.limit = 3
	_, err = small.collectFields(user, doc.Operations[0].Selections[0].(*Field).Selections)
	var coded Coded
	if !errors.As(err, &coded) || coded.Extensions()["code"] != "QUERY_TOO_COMPLEX" {
		t.Fatalf("budget error: %v", err)
	}
}

func TestExecuteTypename(t *testing.T) {
	out := run(t, testSchema(), `{ __typename user(id: "1") { __typename } }`, nil)
	data := out["data"].(map[string]any)
	if data["__typename"] != "Query" || data["user"].(map[string]any)["__typename"] != "User" {
		t.Fatalf("data: %v", data)
	}
}

func TestExecuteRejectsUnknownField(t *testing.T) {
	out := run(t, testSchema(), `{ nope }`, nil)
	errs := out["errors"].([]any)
	if !strings.Contains(errs[0].(map[string]any)["message"].(string), "nope") {
		t.Fatalf("errors: %v", errs)
	}
	if out["data"] != nil {
		t.Fatalf("data: %v", out["data"])
	}
}

func TestExecuteRejectsMutation(t *testing.T) {
	out := run(t, testSchema(), `mutation { hello }`, nil)
	errs := out["errors"].([]any)
	if !strings.Contains(errs[0].(map[string]any)["message"].(string), "not supported") {
		t.Fatalf("errors: %v", errs)
	}
}

func TestExecuteNonNullBubbles(t *testing.T) {
	s := testSchema()
	s.Query.AddField(&FieldDef{Name: "bad", Type: NonNull(Named(StringScalar)),
		Resolve: func(*Context, any, map[string]any, []Selection) (any, error) { return nil, context.Canceled }})
	out := run(t, s, `{ hello bad }`, nil)
	if out["data"] != nil {
		t.Fatalf("data must be null after a root non-null failure: %v", out["data"])
	}
	errs := out["errors"].([]any)
	if len(errs) != 1 {
		t.Fatalf("errors: %v", errs)
	}
}

func TestIntrospectionQuery(t *testing.T) {
	q := `
	  query IntrospectionQuery {
	    __schema {
	      queryType { name }
	      mutationType { name }
	      types { ...FullType }
	      directives { name locations args { ...InputValue } }
	    }
	  }
	  fragment FullType on __Type {
	    kind name description
	    fields(includeDeprecated: true) {
	      name description
	      args { ...InputValue }
	      type { ...TypeRef }
	      isDeprecated deprecationReason
	    }
	    inputFields { ...InputValue }
	    interfaces { ...TypeRef }
	    enumValues(includeDeprecated: true) { name description isDeprecated deprecationReason }
	    possibleTypes { ...TypeRef }
	  }
	  fragment InputValue on __InputValue { name description type { ...TypeRef } defaultValue }
	  fragment TypeRef on __Type {
	    kind name
	    ofType { kind name ofType { kind name ofType { kind name } } }
	  }`
	out := run(t, testSchema(), q, nil)
	if out["errors"] != nil {
		t.Fatalf("errors: %v", out["errors"])
	}
	schema := out["data"].(map[string]any)["__schema"].(map[string]any)
	if schema["queryType"].(map[string]any)["name"] != "Query" {
		t.Fatalf("queryType: %v", schema["queryType"])
	}
	if schema["mutationType"] != nil {
		t.Fatalf("mutationType: %v", schema["mutationType"])
	}
	types := schema["types"].([]any)
	names := map[string]bool{}
	for _, tv := range types {
		names[tv.(map[string]any)["name"].(string)] = true
	}
	for _, want := range []string{"Query", "User", "String", "Int", "ID", "__Schema", "__Type"} {
		if !names[want] {
			t.Fatalf("missing type %s in %v", want, names)
		}
	}
	directives := schema["directives"].([]any)
	if len(directives) == 0 {
		t.Fatal("no directives")
	}
}

func TestIntrospectionTypeLookup(t *testing.T) {
	out := run(t, testSchema(), `{ __type(name: "User") { kind name fields { name type { kind name } } } }`, nil)
	typ := out["data"].(map[string]any)["__type"].(map[string]any)
	if typ["kind"] != "OBJECT" || typ["name"] != "User" {
		t.Fatalf("type: %v", typ)
	}
	fields := typ["fields"].([]any)
	if len(fields) != 3 {
		t.Fatalf("fields: %v", fields)
	}
	id := fields[0].(map[string]any)
	if id["name"] != "id" || id["type"].(map[string]any)["kind"] != "NON_NULL" {
		t.Fatalf("id field: %v", id)
	}
	missing := run(t, testSchema(), `{ __type(name: "Nope") { name } }`, nil)
	if missing["data"].(map[string]any)["__type"] != nil {
		t.Fatalf("missing type: %v", missing)
	}
}
