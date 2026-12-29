package extsvc

import (
	"slices"
	"strings"
	"testing"

	"salescompel/internal/openapi"
)

// TestNameEncoding checks S8's flow names: a character that is not valid in
// an identifier, "_" and a leading digit become "x" and the hex code of the
// character, and an Apex reserved word, in any case, or "type" gets the
// prefix "z0".
func TestNameEncoding(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ in, want string }{
		{"name", "name"},
		{"camelCase9", "camelCase9"},
		// S8's example, verbatim.
		{"5getOpen-bankingV2.2Atms", "x35getOpenx2dbankingV2x2e2Atms"},
		{"X-Language", "Xx2dLanguage"},
		{"first_name", "firstx5fname"},
		{"_links", "x5flinks"},
		{"24x24", "x324x24"},
		{"Get Order", "Getx20Order"},
		{"a.b/c", "ax2ebx2fc"},
		{"{id}", "x7bidx7d"},
		{"@type", "x40type"},
		// S8 and S15: type is prefixed although Apex does not reserve it.
		{"type", "z0type"},
		{"Type", "z0Type"},
		// Words of the Apex reserved list, matched ignoring case.
		{"class", "z0class"},
		{"select", "z0select"},
		{"Delete", "z0Delete"},
		{"sobject", "z0sobject"},
		{"INTEGER", "z0INTEGER"},
		{"webservice", "z0webservice"},
		// Special words that Apex does not reserve stay as they are.
		{"count", "count"},
		{"order", "order"},
		{"sharing", "sharing"},
		// A reserved word inside a longer name is no reserved word.
		{"classic", "classic"},
		{"selectAll", "selectAll"},
	} {
		if got := encodeName(c.in); got != c.want {
			t.Errorf("encodeName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestNameOperations checks operation names: operationId as it is when it
// is a valid name, encoded when not, and else the method in lower case
// followed by each path segment, encoded.
func TestNameOperations(t *testing.T) {
	t.Parallel()
	src := head + "paths:\n" +
		"  \"/pets/{id}\":\n    get: {parameters: [{name: id, in: path, required: true, schema: {type: string}}], responses: " + okText + "}\n" +
		"  /pets:\n    post: {responses: " + okText + "}\n    get: {operationId: listPets, responses: " + okText + "}\n" +
		"  /:\n    get: {responses: " + okText + "}\n" +
		"  /v1.0/items:\n    delete: {responses: " + okText + "}\n" +
		"  /a:\n" +
		"    get: {operationId: get-pet, responses: " + okText + "}\n" +
		"    put: {operationId: delete, responses: " + okText + "}\n" +
		"    post: {operationId: 2fa, responses: " + okText + "}\n" +
		"    patch: {operationId: my_op, responses: " + okText + "}\n"
	m := buildDoc(t, reg(), src)
	want := []string{
		"getpetsx7bidx7d", "postpets", "listPets", "get", "deletev1x2e0items",
		"getx2dpet", "z0delete", "x32fa", "myx5fop",
	}
	if got := opNames(m); !slices.Equal(got, want) {
		t.Fatalf("operations %q, want %q", got, want)
	}
	if o := op(t, m, "getpetsx7bidx7d"); o.Method != "GET" || o.Path != "/pets/{id}" {
		t.Errorf("derived operation: %s %s, want GET /pets/{id}", o.Method, o.Path)
	}
	if o := op(t, m, "deletev1x2e0items"); o.Method != "DELETE" || o.Path != "/v1.0/items" {
		t.Errorf("derived operation: %s %s, want DELETE /v1.0/items", o.Method, o.Path)
	}
}

// TestNameOperationClash checks that two operation names equal ignoring case
// block the second operation with operation-name.
func TestNameOperationClash(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, paths, pointer string
	}{
		{"case", "  /a:\n    get: {operationId: getPets, responses: " + okText + "}\n" +
			"  /b:\n    get: {operationId: GETPETS, responses: " + okText + "}\n", "/paths/~1b/get"},
		{"same", "  /a:\n    get: {operationId: x, responses: " + okText + "}\n" +
			"    post: {operationId: x, responses: " + okText + "}\n", "/paths/~1a/post"},
		{"derived", "  /a:\n    get: {operationId: getpets, responses: " + okText + "}\n" +
			"  /pets:\n    get: {responses: " + okText + "}\n", "/paths/~1pets/get"},
		{"encoded", "  /a:\n    get: {operationId: a-b, responses: " + okText + "}\n" +
			"    put: {operationId: Ax2dB, responses: " + okText + "}\n", "/paths/~1a/put"},
		{"none", "  /a:\n    get: {operationId: getPet, responses: " + okText + "}\n" +
			"    put: {operationId: getPets, responses: " + okText + "}\n", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, blockers := buildBlocked(t, reg(), head+"paths:\n"+c.paths)
			var want []openapi.Blocker
			if c.pointer != "" {
				want = []openapi.Blocker{{Code: openapi.CodeOperationName, Pointer: c.pointer, Document: true}}
			}
			if !slices.Equal(blockers, want) {
				t.Errorf("blockers %+v, want %+v", blockers, want)
			}
		})
	}
}

// TestNameProperties checks that fields and inputs keep their wire names and
// get encoded flow names.
func TestNameProperties(t *testing.T) {
	t.Parallel()
	src := head + "paths:\n  /x:\n    get:\n      operationId: op\n" +
		"      parameters: [{name: type, in: query, schema: {type: string}}, {name: page_size, in: query, schema: {type: string}}]\n" +
		"      responses: {\"200\": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/T'}}}}}\n" +
		"components: {schemas: {T: {type: object, required: [type], properties: {type: {type: string}, first_name: {type: string}, " +
		"24x24: {type: string}, class: {type: string}, count: {type: string}, name: {type: string}}}}}\n"
	m := buildDoc(t, reg(), src)
	o := op(t, m, "op")
	if got := input(t, o, "type", "query").FlowName; got != "z0type" {
		t.Errorf("input type: flow name %q", got)
	}
	if got := input(t, o, "page_size", "query").FlowName; got != "pagex5fsize" {
		t.Errorf("input page_size: flow name %q", got)
	}
	want := []Field{
		{Name: "type", FlowName: "z0type", Type: tString, Required: true},
		{Name: "first_name", FlowName: "firstx5fname", Type: tString},
		{Name: "24x24", FlowName: "x324x24", Type: tString},
		{Name: "class", FlowName: "z0class", Type: tString},
		{Name: "count", FlowName: "count", Type: tString},
		{Name: "name", FlowName: "name", Type: tString},
	}
	got := typ(t, m, prefix+"T").Fields
	if len(got) != len(want) {
		t.Fatalf("fields %+v, want %+v", got, want)
	}
	for i, w := range want {
		g := got[i]
		if g.Name != w.Name || g.FlowName != w.FlowName || g.Required != w.Required {
			t.Errorf("field %d: %q flow %q required %t, want %q %q %t", i, g.Name, g.FlowName, g.Required, w.Name, w.FlowName, w.Required)
		}
		sameType(t, "field "+w.Name, g.Type, w.Type)
	}
}

// TestTypeNames checks the type names of S3: a named schema, inline objects
// of requests and responses under their operation, direction and status or
// body, followed by the property names that lead to them; an array adds no
// part.
func TestTypeNames(t *testing.T) {
	t.Parallel()
	src := head + "paths:\n  /users:\n    get:\n      operationId: getUsers\n      responses:\n" +
		"        \"200\": {description: ok, content: {application/json: {schema: {type: object, properties: {" +
		"phones: {type: array, items: {type: object, properties: {number: {type: string}}}}, home: {$ref: '#/components/schemas/Phone'}}}}}}\n" +
		"        2XX: {description: ok, content: {application/json: {schema: {type: object, properties: {n: {type: integer, format: int32}}}}}}\n" +
		"        default: {description: e, content: {application/json: {schema: {type: object, properties: {m: {type: string}}}}}}\n" +
		"    post:\n      operationId: addUser\n" +
		"      requestBody: {content: {application/json: {schema: {type: object, properties: {" +
		"home-address: {type: object, properties: {city: {type: string}}}}}}}}\n" +
		"      responses: {\"201\": {description: ok, content: {application/json: {schema: {type: array, items: {type: object, properties: {id: {type: string}}}}}}}}\n" +
		"components: {schemas: {Phone: {type: object, properties: {kind: {type: string}, extra: {type: object, properties: {note: {type: string}}}}}}}\n"
	m := buildDoc(t, Registration{Name: "Bank"}, src)
	const bank = "ExternalService__Bank_"
	want := []string{
		bank + "Phone", bank + "Phone_extra",
		bank + "addUser_IN_body", bank + "addUser_IN_body_homex2daddress", bank + "addUser_OUT_201",
		bank + "getUsers_OUT_200", bank + "getUsers_OUT_200_phones", bank + "getUsers_OUT_2XX", bank + "getUsers_OUT_default",
	}
	slices.Sort(want)
	if got := typeNames(m); !slices.Equal(got, want) {
		t.Fatalf("types\n got %q\nwant %q", got, want)
	}
	for _, name := range want {
		typ(t, m, name)
	}
	g200 := typ(t, m, bank+"getUsers_OUT_200")
	sameType(t, "phones", field(t, g200, "phones").Type, tList(tObject(bank+"getUsers_OUT_200_phones")))
	sameType(t, "home", field(t, g200, "home").Type, tObject(bank+"Phone"))
	add := op(t, m, "addUser")
	sameType(t, "body", input(t, add, "body", "body").Type, tObject(bank+"addUser_IN_body"))
	sameType(t, "output 201", output(t, add, "201").Type, tList(tObject(bank+"addUser_OUT_201")))
}

// TestTypeNameLength checks that a type name over 255 characters blocks the
// schema it comes from with type-name-length.
func TestTypeNameLength(t *testing.T) {
	t.Parallel()
	// "ExternalService__" + "R" + "_" + operation + "_IN_body" is 27
	// characters plus the operation's; a named schema's is 19 plus the
	// schema's.
	inline := func(n int) string {
		return head + "paths:\n  /x:\n    post:\n      operationId: " + strings.Repeat("o", n) + "\n" +
			"      requestBody: {content: {application/json: {schema: {type: object, properties: {a: {type: string}}}}}}\n" +
			"      responses: " + okText + "\n"
	}
	named := func(n int) string {
		return head + "paths:\n  /x:\n    get:\n      operationId: op\n" +
			"      responses: {\"200\": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/" + strings.Repeat("N", n) + "'}}}}}\n" +
			"components: {schemas: {" + strings.Repeat("N", n) + ": {type: object, properties: {a: {type: string}}}}}\n"
	}
	r := Registration{Name: "R"}
	for _, c := range []struct {
		name, src, pointer string
	}{
		{"inline 255", inline(228), ""},
		{"inline 256", inline(229), "/paths/~1x/post/requestBody/content/application~1json/schema"},
		{"named 255", named(236), ""},
		{"named 256", named(237), "/components/schemas/" + strings.Repeat("N", 237)},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, blockers := buildBlocked(t, r, c.src)
			var want []openapi.Blocker
			if c.pointer != "" {
				want = []openapi.Blocker{{Code: openapi.CodeTypeNameLength, Pointer: c.pointer, Document: true}}
			}
			if !slices.Equal(blockers, want) {
				t.Errorf("blockers %+v, want %+v", blockers, want)
			}
		})
	}
}

// TestTypeNameClash checks that two schemas whose type names are equal
// ignoring case, as Apex class names are, block the second with type-name,
// while one schema reached from several places stays one type.
func TestTypeNameClash(t *testing.T) {
	t.Parallel()
	paths := "paths:\n  /x:\n    get:\n      operationId: op\n" +
		"      responses: {\"200\": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/H'}}}}}\n"
	for _, c := range []struct{ name, first, second, pointer string }{
		{"case", "Pet", "pet", "/components/schemas/pet"},
		{"encoded", "a-b", "ax2db", "/components/schemas/ax2db"},
		{"same schema", "Pet", "Pet", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			schemas := c.first + ": {type: object, properties: {a: {type: string}}}"
			if c.second != c.first {
				schemas += ", " + c.second + ": {type: object, properties: {b: {type: string}}}"
			}
			src := head + paths + "components: {schemas: {H: {type: object, properties: {p: {$ref: '#/components/schemas/" + c.first +
				"'}, q: {$ref: '#/components/schemas/" + c.second + "'}}}, " + schemas + "}}\n"
			m, blockers := buildBlocked(t, reg(), src)
			var want []openapi.Blocker
			if c.pointer != "" {
				want = []openapi.Blocker{{Code: openapi.CodeTypeName, Pointer: c.pointer, Document: true}}
			}
			if !slices.Equal(blockers, want) {
				t.Errorf("blockers %+v, want %+v", blockers, want)
			}
			if c.pointer == "" {
				if got, want := typeNames(m), []string{prefix + "H", prefix + "Pet"}; !slices.Equal(got, want) {
					t.Errorf("types %q, want %q", got, want)
				}
			}
		})
	}
}

// TestTypeNestedArray checks that a nested anonymous array at an output is
// kept and marked, and blocks nothing (D105-04).
func TestTypeNestedArray(t *testing.T) {
	t.Parallel()
	src := head + "paths:\n  /x:\n    get:\n      operationId: op\n" +
		"      responses: {\"200\": {description: ok, content: {application/json: {schema: {type: array, items: {type: array, items: {type: string}}}}}}}\n"
	m := buildDoc(t, reg(), src)
	got := output(t, op(t, m, "op"), "200").Type
	sameType(t, "output 200", got, tList(tList(tString)))
	if !got.NestedArray {
		t.Error("output 200 is not marked NestedArray")
	}
}
