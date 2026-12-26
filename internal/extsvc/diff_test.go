package extsvc

import (
	"reflect"
	"sort"
	"strings"
	"testing"
)

// updSince is the required query parameter since of getOrder; its example
// is a marker no refusal may quote.
const updSince = `{name: since, in: query, required: true, schema: {type: string, example: MARKER-since}}`

// The pieces of the update tests' old document. getOrder, addOrder and
// putOrder are active, listNotes inactive. Order is an active object (the
// output of getOrder, the body of putOrder), Line one through Order's lines,
// NewOrder the optional body of addOrder; Note is used only by listNotes and
// Spare by nothing.
const (
	updGetOrder = `  /orders/{id}:
    get:
      operationId: getOrder
      description: Reads one order.
      parameters:
        - {name: id, in: path, required: true, schema: {type: string}}
        - ` + updSince + `
        - {name: verbose, in: query, schema: {type: boolean}}
      responses:
        "200": {description: ok, content: {application/json: {schema: {$ref: "#/components/schemas/Order"}}}}
        "404": {description: gone, content: {text/plain: {schema: {type: string}}}}
`
	updPost = `  /orders:
    post:
      operationId: addOrder
      requestBody: {content: {application/json: {schema: {$ref: "#/components/schemas/NewOrder"}}}}
      responses: {"201": {description: made, content: {text/plain: {schema: {type: string}}}}}
`
	updPut = `    put:
      operationId: putOrder
      requestBody: {required: true, content: {application/json: {schema: {$ref: "#/components/schemas/Order"}}}}
      responses: {"204": {description: done}}
`
	updNotesParams = `      parameters:
        - {name: q, in: query, required: true, schema: {type: string}}
`
	updNotes = `  /notes:
    get:
      operationId: listNotes
` + updNotesParams + `      responses: {"200": {description: ok, content: {application/json: {schema: {$ref: "#/components/schemas/Note"}}}}}
`
	updOrder = `    Order:
      type: object
      required: [id]
      properties:
        id: {type: string}
        total: {type: number, example: 1.5}
        lines: {type: array, items: {$ref: "#/components/schemas/Line"}}
        extra: {type: object, properties: {tag: {type: string}}}
`
	updLine = `    Line:
      type: object
      required: [sku]
      properties:
        sku: {type: string}
        qty: {type: integer}
`
	updNewOrder = `    NewOrder:
      type: object
      properties:
        ref: {type: string}
`
	updNote = `    Note:
      type: object
      required: [text]
      properties:
        text: {type: string}
`
	updSpare = `    Spare:
      type: object
      required: [code]
      properties:
        code: {type: string}
`
	updBase = head + "paths:\n" + updGetOrder + updPost + updPut + updNotes +
		"components:\n  schemas:\n" + updOrder + updLine + updNewOrder + updNote + updSpare
)

// updOldActive are the active operations of the old document.
var updOldActive = []string{"getOrder", "addOrder", "putOrder"}

// The lines the rows replace or delete.
const (
	updVerbose = "        - {name: verbose, in: query, schema: {type: boolean}}\n"
	updID      = "        id: {type: string}\n"
	updSku     = "        sku: {type: string}\n"
	upd404     = "        \"404\": {description: gone, content: {text/plain: {schema: {type: string}}}}\n"
	updNewRef  = `{$ref: "#/components/schemas/NewOrder"}`
	updPutBody = `{required: true, content: {application/json: {schema: {$ref: "#/components/schemas/Order"}}}}`
)

// updRow is one update: edits are pairs of a text of the old document, which
// must occur once, and its replacement; active names the active operations
// of the new document (nil: those of the old); cred is the new Named
// Credential ("" keeps the old one).
type updRow struct {
	name   string
	edits  []string
	active []string
	cred   string
	want   []Refusal
}

// updModels builds the old model and the model of the row's new document.
func updModels(t *testing.T, row updRow) (*Model, *Model) {
	t.Helper()
	activeOf := func(names []string) map[string]bool {
		set := make(map[string]bool)
		for _, n := range names {
			set[n] = true
		}
		return set
	}
	oldReg := Registration{Name: regName, NamedCredential: "Orders_NC", Active: activeOf(updOldActive)}
	newReg := oldReg
	if row.active != nil {
		newReg.Active = activeOf(row.active)
	}
	if row.cred != "" {
		newReg.NamedCredential = row.cred
	}
	if len(row.edits)%2 != 0 {
		t.Fatalf("edits %q: want pairs", row.edits)
	}
	doc := updBase
	for i := 0; i < len(row.edits); i += 2 {
		if n := strings.Count(doc, row.edits[i]); n != 1 {
			t.Fatalf("edit %q found %d times, want once", row.edits[i], n)
		}
		doc = strings.Replace(doc, row.edits[i], row.edits[i+1], 1)
	}
	return buildDoc(t, oldReg, updBase), buildDoc(t, newReg, doc)
}

// checkRefusals compares refusals with want and checks that none quotes the
// marker of the document.
func checkRefusals(t *testing.T, got, want []Refusal) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("refusals:\n got %+v\nwant %+v", got, want)
	}
	for _, r := range got {
		if strings.Contains(r.Error(), "MARKER") {
			t.Errorf("refusal %q quotes a value of the document", r.Error())
		}
	}
}

func TestUpdateRefused(t *testing.T) {
	t.Parallel()
	rows := []updRow{
		{name: "delete an active operation", edits: []string{updPut, ""},
			want: []Refusal{{Code: RefuseOperationRemoved, Operation: "putOrder"}}},
		{name: "rename an active operation",
			edits:  []string{"operationId: addOrder", "operationId: createOrder"},
			active: []string{"getOrder", "createOrder", "putOrder"},
			want:   []Refusal{{Code: RefuseOperationRemoved, Operation: "addOrder"}}},
		{name: "deactivate an active operation", active: []string{"getOrder", "addOrder"},
			want: []Refusal{{Code: RefuseOperationDeactivated, Operation: "putOrder"}}},
		{name: "delete a required parameter of an active operation",
			edits: []string{"        - " + updSince + "\n", ""},
			want:  []Refusal{{Code: RefuseParameterRemoved, Operation: "getOrder", Property: "since"}}},
		{name: "rename a required parameter of an active operation",
			edits: []string{"{name: since,", "{name: start,"},
			want:  []Refusal{{Code: RefuseParameterRemoved, Operation: "getOrder", Property: "since"}}},
		{name: "delete a required property of an active object",
			edits: []string{"      required: [id]\n", "", updID, ""},
			want:  []Refusal{{Code: RefusePropertyRemoved, Object: prefix + "Order", Property: "id"}}},
		{name: "rename a required property of an active object",
			edits: []string{"required: [id]", "required: [key]", updID, "        key: {type: string}\n"},
			want:  []Refusal{{Code: RefusePropertyRemoved, Object: prefix + "Order", Property: "id"}}},
		{name: "delete a required property of an object an active object uses",
			edits: []string{"      required: [sku]\n", "", updSku, ""},
			want:  []Refusal{{Code: RefusePropertyRemoved, Object: prefix + "Line", Property: "sku"}}},
		{name: "delete an object an active operation references",
			edits: []string{updNewRef, "{type: string}", updNewOrder, ""},
			want:  []Refusal{{Code: RefuseObjectRemoved, Operation: "addOrder", Object: prefix + "NewOrder"}}},
		{name: "change the type of a required parameter",
			edits: []string{updSince, "{name: since, in: query, required: true, schema: {type: integer}}"},
			want:  []Refusal{{Code: RefuseTypeChanged, Operation: "getOrder", Property: "since"}}},
		{name: "change the type of a required body",
			edits: []string{updPutBody, `{required: true, content: {application/json: {schema: {$ref: "#/components/schemas/Line"}}}}`},
			want:  []Refusal{{Code: RefuseTypeChanged, Operation: "putOrder", Property: "body"}}},
		{name: "change the type of a required property of an active object",
			edits: []string{updID, "        id: {type: integer}\n"},
			want:  []Refusal{{Code: RefuseTypeChanged, Object: prefix + "Order", Property: "id"}}},
		{name: "change the type of a required property of an object an active object uses",
			edits: []string{updSku, "        sku: {type: boolean}\n"},
			want:  []Refusal{{Code: RefuseTypeChanged, Object: prefix + "Line", Property: "sku"}}},
		{name: "change the type of an output of an active operation",
			edits: []string{upd404, `        "404": {description: gone, content: {text/plain: {schema: {type: integer}}}}` + "\n"},
			want:  []Refusal{{Code: RefuseTypeChanged, Operation: "getOrder", Property: "404"}}},
		{name: "delete an output of an active operation (assumed)", edits: []string{upd404, ""},
			want: []Refusal{{Code: RefuseOutputRemoved, Operation: "getOrder", Property: "404"}}},
		{name: "make an optional parameter required and change its type (assumed)",
			edits: []string{updVerbose, "        - {name: verbose, in: query, required: true, schema: {type: string}}\n"},
			want:  []Refusal{{Code: RefuseTypeChanged, Operation: "getOrder", Property: "verbose"}}},
		{name: "several rules at once, sorted",
			edits: []string{
				updPut, "",
				"      required: [sku]\n", "", updSku, "",
				updSince, "{name: since, in: query, required: true, schema: {type: integer}}",
			},
			want: []Refusal{
				{Code: RefusePropertyRemoved, Object: prefix + "Line", Property: "sku"},
				{Code: RefuseTypeChanged, Operation: "getOrder", Property: "since"},
				{Code: RefuseOperationRemoved, Operation: "putOrder"},
			}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			old, updated := updModels(t, row)
			checkRefusals(t, CheckUpdate(old, updated), row.want)
		})
	}
}

func TestUpdateAllowed(t *testing.T) {
	t.Parallel()
	const ping = "  /ping:\n    get:\n      operationId: ping\n      responses: {\"200\": {description: ok}}\n"
	rows := []updRow{
		{name: "no change"},
		{name: "change the case of names", edits: []string{
			"operationId: getOrder", "operationId: GETORDER",
			"{name: since,", "{name: Since,",
			"required: [id]", "required: [ID]", updID, "        ID: {type: string}\n",
			`schemas/Line"`, `schemas/LINE"`, "    Line:\n", "    LINE:\n",
		}},
		{name: "change descriptions and examples", edits: []string{
			"description: Reads one order.", "description: Reads an order by its id.",
			"example: 1.5", "example: 2.5",
			"example: MARKER-since", "example: MARKER-other",
		}},
		{name: "change the Named Credential", cred: "Billing_NC"},
		{name: "add an active operation", edits: []string{"paths:\n", "paths:\n" + ping},
			active: append([]string{"ping"}, updOldActive...)},
		{name: "add a required parameter to an active operation (S13)", edits: []string{
			updVerbose, "        - {name: region, in: query, required: true, schema: {type: string}}\n" + updVerbose,
		}},
		{name: "add an optional parameter to an active operation", edits: []string{
			updVerbose, "        - {name: region, in: query, schema: {type: string}}\n" + updVerbose,
		}},
		{name: "add a required property to an active object (S13)", edits: []string{
			"required: [id]", "required: [id, region]", updID, updID + "        region: {type: string}\n",
		}},
		{name: "add an optional property to an active object", edits: []string{
			updID, updID + "        region: {type: string}\n",
		}},
		{name: "add an object", edits: []string{
			"components:\n  schemas:\n",
			"components:\n  schemas:\n    Extra:\n      type: object\n      properties:\n        a: {type: string}\n",
		}},
		{name: "delete an optional parameter of an active operation", edits: []string{updVerbose, ""}},
		{name: "delete an optional property of an active object", edits: []string{
			"        total: {type: number, example: 1.5}\n", "",
		}},
		{name: "change the type of an optional parameter", edits: []string{
			updVerbose, "        - {name: verbose, in: query, schema: {type: string}}\n",
		}},
		{name: "change the type of an optional property", edits: []string{
			"qty: {type: integer}", "qty: {type: number}",
		}},
		{name: "change the type of the optional body", edits: []string{
			updNewRef, `{$ref: "#/components/schemas/Line"}`,
		}},
		{name: "change an optional inline object property to a string", edits: []string{
			"extra: {type: object, properties: {tag: {type: string}}}", "extra: {type: string}",
		}},
		{name: "delete an inactive operation and its object", edits: []string{updNotes, "", updNote, ""}},
		{name: "delete a required parameter of an inactive operation", edits: []string{updNotesParams, ""}},
		{name: "change the type of a required parameter of an inactive operation", edits: []string{
			"{name: q, in: query, required: true, schema: {type: string}}",
			"{name: q, in: query, required: true, schema: {type: integer}}",
		}},
		{name: "delete a required property of an object only an inactive operation uses", edits: []string{
			"      required: [text]\n", "", "        text: {type: string}\n", "",
		}},
		{name: "change the type of a required property of an inactive object", edits: []string{
			"text: {type: string}", "text: {type: integer}",
		}},
		{name: "delete an object no operation uses", edits: []string{updSpare, ""}},
		{name: "activate an inactive operation", active: append([]string{"listNotes"}, updOldActive...)},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			old, updated := updModels(t, row)
			checkRefusals(t, CheckUpdate(old, updated), nil)
		})
	}
}

func TestUpdateRefusalText(t *testing.T) {
	t.Parallel()
	rows := []struct {
		r    Refusal
		want string
	}{
		{Refusal{Code: RefuseTypeChanged, Operation: "getOrder", Property: "since"},
			`extsvc: update refused (type-changed): operation "getOrder", property "since"`},
		{Refusal{Code: RefusePropertyRemoved, Object: prefix + "Order", Property: "id"},
			`extsvc: update refused (property-removed): object "ExternalService__Reg_Order", property "id"`},
		{Refusal{Code: RefuseObjectRemoved, Operation: "addOrder", Object: prefix + "NewOrder"},
			`extsvc: update refused (object-removed): operation "addOrder", object "ExternalService__Reg_NewOrder"`},
		{Refusal{Code: RefuseOperationRemoved, Operation: "a\nb"},
			`extsvc: update refused (operation-removed): operation "a\nb"`},
	}
	for _, row := range rows {
		if got := row.r.Error(); got != row.want {
			t.Errorf("Error() = %s, want %s", got, row.want)
		}
		if got := row.r.String(); got != row.want {
			t.Errorf("String() = %s, want %s", got, row.want)
		}
	}
}

func TestUpdateOrder(t *testing.T) {
	t.Parallel()
	old, _ := updModels(t, updRow{})
	less := func(rs []Refusal) func(i, j int) bool {
		return func(i, j int) bool { return refusalLess(rs[i], rs[j]) }
	}
	// Every active operation is gone, and the objects they reference.
	want := []Refusal{
		{Code: RefuseOperationRemoved, Operation: "addOrder"},
		{Code: RefuseObjectRemoved, Operation: "addOrder", Object: prefix + "NewOrder"},
		{Code: RefuseOperationRemoved, Operation: "getOrder"},
		{Code: RefuseObjectRemoved, Operation: "getOrder", Object: prefix + "Order"},
		{Code: RefuseOperationRemoved, Operation: "putOrder"},
		{Code: RefuseObjectRemoved, Operation: "putOrder", Object: prefix + "Order"},
	}
	for range 3 {
		got := CheckUpdate(old, nil)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("CheckUpdate(old, nil):\n got %+v\nwant %+v", got, want)
		}
		if !sort.SliceIsSorted(got, less(got)) {
			t.Fatalf("not sorted: %+v", got)
		}
	}
	if got := CheckUpdate(nil, old); got != nil {
		t.Errorf("CheckUpdate(nil, m) = %+v, want none", got)
	}
	repeated := sortRefusals([]Refusal{
		{Code: RefuseTypeChanged, Operation: "b"}, {Code: RefuseTypeChanged, Operation: "a"},
		{Code: RefuseTypeChanged, Operation: "b"},
	})
	if len(repeated) != 2 || repeated[0].Operation != "a" || repeated[1].Operation != "b" {
		t.Errorf("sortRefusals = %+v, want a and b once each", repeated)
	}
}
