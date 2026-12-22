package graphql

import (
	"strings"
	"testing"
)

func parseOK(t *testing.T, src string) *Document {
	t.Helper()
	doc, err := Parse(src)
	if err != nil {
		t.Fatalf("parse %q: %v", src, err)
	}
	return doc
}

func TestParseDocument(t *testing.T) {
	doc := parseOK(t, `
	  # a comment
	  query GetAccount($id: ID!, $first: Int = 10) @cache {
	    account: Account(id: $id, first: $first) {
	      Id
	      Name { value }
	      ...fields
	      ... on Account { Industry { value } }
	    }
	  }
	  fragment fields on Account { Owner { Name { value } } }`)
	if len(doc.Operations) != 1 || len(doc.Fragments) != 1 {
		t.Fatalf("document: %+v", doc)
	}
	op := doc.Operations[0]
	if op.Name != "GetAccount" || op.Type != Query || len(op.Variables) != 2 {
		t.Fatalf("operation: %+v", op)
	}
	if op.Variables[0].Name != "id" || op.Variables[0].Type.Name != "ID" || !op.Variables[0].Type.NonNull {
		t.Fatalf("variable: %+v", op.Variables[0])
	}
	if op.Variables[1].Default == nil {
		t.Fatal("default missing")
	}
	field := op.Selections[0].(*Field)
	if field.Alias != "account" || field.Name != "Account" || len(field.Arguments) != 2 {
		t.Fatalf("field: %+v", field)
	}
	if len(field.Selections) != 4 {
		t.Fatalf("selections: %+v", field.Selections)
	}
	if _, ok := field.Selections[2].(*FragmentSpread); !ok {
		t.Fatalf("spread: %T", field.Selections[2])
	}
	if _, ok := field.Selections[3].(*InlineFragment); !ok {
		t.Fatalf("inline: %T", field.Selections[3])
	}
}

func TestParseShorthand(t *testing.T) {
	doc := parseOK(t, `{ hello }`)
	if doc.Operations[0].Type != Query || doc.Operations[0].Name != "" {
		t.Fatalf("operation: %+v", doc.Operations[0])
	}
}

func TestParseValues(t *testing.T) {
	doc := parseOK(t, `{ f(a: 1, b: -2.5e3, c: "x\ny", d: true, e: null, g: ENUM, h: [1, 2], i: {k: $v}) }`)
	f := doc.Operations[0].Selections[0].(*Field)
	kinds := map[string]string{}
	for _, a := range f.Arguments {
		switch a.Value.(type) {
		case *IntValue:
			kinds[a.Name] = "int"
		case *FloatValue:
			kinds[a.Name] = "float"
		case *StringValue:
			kinds[a.Name] = "string"
		case *BooleanValue:
			kinds[a.Name] = "bool"
		case *NullValue:
			kinds[a.Name] = "null"
		case *EnumValue:
			kinds[a.Name] = "enum"
		case *ListValue:
			kinds[a.Name] = "list"
		case *ObjectValue:
			kinds[a.Name] = "object"
		}
	}
	for name, want := range map[string]string{"a": "int", "b": "float", "c": "string", "d": "bool", "e": "null", "g": "enum", "h": "list", "i": "object"} {
		if kinds[name] != want {
			t.Errorf("%s = %s, want %s", name, kinds[name], want)
		}
	}
	if s := f.Arguments[2].Value.(*StringValue).Text; s != "x\ny" {
		t.Fatalf("string: %q", s)
	}
}

func TestParseBlockString(t *testing.T) {
	doc := parseOK(t, "{ f(s: \"\"\"\n    one\n      two\n    \"\"\") }")
	f := doc.Operations[0].Selections[0].(*Field)
	if got := f.Arguments[0].Value.(*StringValue).Text; got != "one\n  two" {
		t.Fatalf("block string: %q", got)
	}
}

func TestParseUnicodeEscapes(t *testing.T) {
	doc := parseOK(t, `{ f(s: "\u00e9 \ud83d\ude00") }`)
	f := doc.Operations[0].Selections[0].(*Field)
	if got := f.Arguments[0].Value.(*StringValue).Text; got != "é 😀" {
		t.Fatalf("unicode: %q", got)
	}
}

func TestGraphQLParseErrors(t *testing.T) {
	for _, src := range []string{
		``,
		`{`,
		`{ f( }`,
		`{ f(a: ) }`,
		`{ f(a: "unterminated) }`,
		`query { }`,
		`fragment on on X { a }`,
		`fragment F on X { a } fragment F on X { b }`,
		`{ f(a: 01) }`,
		`{ f(a: 1.) }`,
		`{ ... }`,
		`query Q($v: ) { f }`,
	} {
		if _, err := Parse(src); err == nil {
			t.Errorf("parse %q: expected an error", src)
		} else if !strings.Contains(err.Error(), "syntax error") && !strings.Contains(err.Error(), "expected") && !strings.Contains(err.Error(), "must") && !strings.Contains(err.Error(), "duplicate") && !strings.Contains(err.Error(), "no operation") {
			t.Errorf("parse %q: unhelpful error %v", src, err)
		}
	}
}

func TestParseNestingLimit(t *testing.T) {
	t.Parallel()
	parseOK(t, strings.Repeat("{ f ", 10)+strings.Repeat("}", 10))
	for _, src := range []string{
		strings.Repeat("{ f ", maxNesting+1) + strings.Repeat("}", maxNesting+1),
		"{ f(a: " + strings.Repeat("[", maxNesting+1),
		"query Q($v: " + strings.Repeat("[", maxNesting+1) + " { f }",
	} {
		if _, err := Parse(src); err == nil || !strings.Contains(err.Error(), "nests") {
			t.Errorf("expected a nesting error, got %v", err)
		}
	}
	parseOK(t, "{ f(a: "+strings.Repeat("[", 10)+strings.Repeat("]", 10)+") }")
}

func TestParsePositions(t *testing.T) {
	_, err := Parse("{\n  nope\n")
	if err == nil {
		t.Fatal("expected an error")
	}
	syn := err.(*SyntaxError)
	if syn.Pos.Line != 3 {
		t.Fatalf("position: %+v", syn.Pos)
	}
}
