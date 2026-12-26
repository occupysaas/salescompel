package openapi

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

// header30 and header32 start every 3.0 and native 3.2 test document: the
// version and an info object.
const (
	header30 = "openapi: 3.0.3\ninfo: {title: t, version: \"1\"}\n"
	header32 = "openapi: 3.2.0\ninfo: {title: t, version: \"1\"}\n"
)

// converter is one of the two 3.x entry points under test: the family it
// takes and the header of its test documents.
type converter struct {
	name, family, header string
	fn                   func(*Doc, Limits) (*Node, []Note, []Note, []Blocker, error)
}

var (
	conv30 = converter{"convert3", "3.0", header30, convert3}
	conv32 = converter{"native", "3.2", header32, native}
)

// doc returns a test document of the converter's family: its header, then
// body.
func (c converter) doc(body string) string { return c.header + body }

// schemaDoc returns a test document with no paths and two schemas: X, the
// YAML flow map schema, and Y, a string that X may refer to.
func (c converter) schemaDoc(schema string) string {
	return c.doc("paths: {}\ncomponents:\n  schemas:\n    X: " + schema + "\n    Y: {type: string}\n")
}

// opDoc returns a test document holding the top-level YAML extra and then one
// path, /a, whose only operation is method, written as the YAML flow map spec.
func (c converter) opDoc(extra, method, spec string) string {
	return c.doc(extra + "paths:\n  /a:\n    " + method + ": " + spec + "\n")
}

// result3 is what one run of a converter returned, its blockers sorted.
type result3 struct {
	doc             *Doc
	out             *Node
	notes, warnings []Note
	blockers        []Blocker
	err             error
}

// run reads src with DefaultLimits and converts it under lim.
func (c converter) run(t *testing.T, src string, lim Limits) result3 {
	t.Helper()
	doc := readOK(t, src, DefaultLimits())
	if doc.Family != c.family {
		t.Fatalf("test document of family %q, want %s", doc.Family, c.family)
	}
	r := result3{doc: doc}
	r.out, r.notes, r.warnings, r.blockers, r.err = c.fn(doc, lim)
	sortBlockers(r.blockers)
	return r
}

// ok converts src under DefaultLimits, fails the test on an error or a
// blocker, and checks every output node's pointer and every note's fields.
func (c converter) ok(t *testing.T, src string) result3 {
	t.Helper()
	r := c.run(t, src, DefaultLimits())
	if r.err != nil {
		t.Fatalf("%s: unexpected error %v", c.name, r.err)
	}
	if len(r.blockers) > 0 {
		t.Fatalf("%s: unexpected blockers %v", c.name, r.blockers)
	}
	if r.out == nil {
		t.Fatalf("%s: no output and no error", c.name)
	}
	checkTree(t, r.out, "")
	checkNoteFields(t, r)
	return r
}

// blocked converts src under DefaultLimits and fails the test on an error.
// Conversion goes on past a blocker, so an output is expected too, and the
// place each blocker refuses is left out of it.
func (c converter) blocked(t *testing.T, src string) result3 {
	t.Helper()
	r := c.run(t, src, DefaultLimits())
	if r.err != nil {
		t.Fatalf("%s: unexpected error %v", c.name, r.err)
	}
	if r.out == nil {
		t.Fatalf("%s: no output beside the blockers", c.name)
	}
	checkTree(t, r.out, "")
	checkNoteFields(t, r)
	for _, b := range r.blockers {
		if findAt(r.out, b.Pointer) != nil {
			t.Errorf("%s: the blocked place %q is still in the output", c.name, b.Pointer)
		}
	}
	return r
}

// checkNoteFields checks that every note and warning has a code and a text.
func checkNoteFields(t *testing.T, r result3) {
	t.Helper()
	for _, list := range [][]Note{r.notes, r.warnings} {
		for _, n := range list {
			if n.Code == "" || n.Text == "" {
				t.Errorf("note without code or text: %+v", n)
			}
		}
	}
}

// findAt returns the node of n at the JSON pointer, or nil when there is none.
func findAt(n *Node, pointer string) *Node {
	if pointer == "" {
		return n
	}
	if !strings.HasPrefix(pointer, "/") {
		return nil
	}
	for _, tok := range strings.Split(pointer[1:], "/") {
		tok = pointerUnescaper.Replace(tok)
		switch n.Kind {
		case KindMap:
			n = lookup(n, tok)
		case KindArray:
			i, err := strconv.Atoi(tok)
			if err != nil || i < 0 || i >= len(n.Items) {
				return nil
			}
			n = n.Items[i]
		default:
			return nil
		}
		if n == nil {
			return nil
		}
	}
	return n
}

// as32JSON writes the root map of a source document as toJSON does, with the
// value of "openapi" written as "3.2.0" in its place: what a converter makes
// of a document it has nothing to change in.
func as32JSON(root *Node) string {
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range root.Keys {
		if i > 0 {
			b.WriteByte(',')
		}
		writeTestString(&b, k)
		b.WriteByte(':')
		if k == "openapi" {
			b.WriteString(`"3.2.0"`)
		} else {
			writeTestJSON(&b, root.Values[i])
		}
	}
	b.WriteByte('}')
	return b.String()
}

// frag3 is a document, the JSON of its output at pointer, and the notes
// (code and pointer only) its conversion must make.
type frag3 struct {
	name, src, pointer, want string
	notes                    []Note
}

func runFragments3(t *testing.T, c converter, cases []frag3) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := c.ok(t, tc.src)
			if got := toJSON(nodeAt(t, r.out, tc.pointer)); got != tc.want {
				t.Errorf("at %q:\n got %s\nwant %s", tc.pointer, got, tc.want)
			}
			for _, n := range tc.notes {
				if !hasNote(r.notes, n.Code, n.Pointer) {
					t.Errorf("no note %q at %q in %+v", n.Code, n.Pointer, r.notes)
				}
			}
		})
	}
}

func runBlockers3(t *testing.T, c converter, cases []blockerCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := c.blocked(t, tc.src)
			want := slices.Clone(tc.want)
			sortBlockers(want)
			if !slices.Equal(r.blockers, want) {
				t.Errorf("blockers:\n got %v\nwant %v", r.blockers, want)
			}
		})
	}
}

// srcCase is a document the converter must leave as it is, but for the
// version.
type srcCase struct{ name, src string }

func runUnchanged(t *testing.T, c converter, cases []srcCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := c.ok(t, tc.src)
			if got, want := toJSON(r.out), as32JSON(r.doc.Root); got != want {
				t.Errorf("output changed:\n got %s\nwant %s", got, want)
			}
			if len(r.warnings) > 0 {
				t.Errorf("unexpected warnings %+v", r.warnings)
			}
		})
	}
}

// wantOneWarning checks that warnings hold exactly one warning of code, at
// pointer.
func wantOneWarning(t *testing.T, warnings []Note, code, pointer string) {
	t.Helper()
	count := 0
	for _, w := range warnings {
		if w.Code != code {
			continue
		}
		count++
		if w.Pointer != pointer {
			t.Errorf("warning %q at %q, want at %q", code, w.Pointer, pointer)
		}
	}
	if count != 1 {
		t.Errorf("%d warnings %q, want 1 (%+v)", count, code, warnings)
	}
}

// paramContent is the content of a parameter given by media type.
const paramContent = `content: {application/json: {schema: {type: object}}}`

// serverRuleCases are the server and parameter refusals that 3.0 and native
// 3.2 share.
func serverRuleCases(c converter) []blockerCase {
	variable := []Blocker{{Code: CodeServerVariable, Pointer: "/servers/0/url"}}
	return []blockerCase{
		{"server variable", c.doc("servers: [{url: 'https://api.example.com/{v}', variables: {v: {default: v1}}}]\npaths: {}\n"), variable},
		{"server variable in a relative url", c.doc("servers: [{url: '/v{n}', variables: {n: {default: \"1\"}}}]\npaths: {}\n"), variable},
		{"servers on a path item", c.doc("paths:\n  /a:\n    servers: [{url: /x}]\n    get: {" + okResponses + "}\n"),
			[]Blocker{{Code: CodeOperationServers, Pointer: "/paths/~1a/servers"}}},
		{"servers on an operation", c.opDoc("", "get", `{servers: [{url: /x}], `+okResponses+`}`),
			[]Blocker{{Code: CodeOperationServers, Pointer: "/paths/~1a/get/servers"}}},
		{"parameter content in an operation", c.opDoc("", "get", `{parameters: [{name: q, in: query, `+paramContent+`}], `+okResponses+`}`),
			[]Blocker{{Code: CodeParameterContent, Pointer: "/paths/~1a/get/parameters/0/content"}}},
		{"parameter content on a path item",
			c.doc("paths:\n  /a:\n    parameters: [{name: q, in: query, " + paramContent + "}]\n    get: {" + okResponses + "}\n"),
			[]Blocker{{Code: CodeParameterContent, Pointer: "/paths/~1a/parameters/0/content"}}},
		{"parameter content in components", c.doc("paths: {}\ncomponents:\n  parameters:\n    P: {name: q, in: header, " + paramContent + "}\n"),
			[]Blocker{{Code: CodeParameterContent, Pointer: "/components/parameters/P/content"}}},
		{"two blockers", c.doc("servers: [{url: '/{v}', variables: {v: {default: a}}}]\npaths:\n  /a:\n    get: {parameters: [{name: q, in: query, " +
			paramContent + "}], " + okResponses + "}\n"),
			[]Blocker{{Code: CodeServerVariable, Pointer: "/servers/0/url"}, {Code: CodeParameterContent, Pointer: "/paths/~1a/get/parameters/0/content"}}},
	}
}

// checkServers checks the use of servers[0] only, which 3.0 and native 3.2
// share.
func checkServers(t *testing.T, c converter) {
	t.Helper()
	t.Run("literal url kept", func(t *testing.T) {
		t.Parallel()
		r := c.ok(t, c.doc("servers: [{url: 'https://api.example.com/v1', description: d}]\npaths: {}\n"))
		const want = `[{"url":"https://api.example.com/v1","description":"d"}]`
		if got := toJSON(nodeAt(t, r.out, "/servers")); got != want {
			t.Errorf("servers:\n got %s\nwant %s", got, want)
		}
		if len(r.warnings) > 0 {
			t.Errorf("unexpected warnings %+v", r.warnings)
		}
	})
	t.Run("extra servers dropped", func(t *testing.T) {
		t.Parallel()
		// The variable of the third server is no blocker: it is dropped.
		r := c.ok(t, c.doc("servers: [{url: /v1}, {url: /v2}, {url: '/{x}', variables: {x: {default: a}}}]\npaths: {}\n"))
		if got := toJSON(nodeAt(t, r.out, "/servers")); got != `[{"url":"/v1"}]` {
			t.Errorf("servers: got %s", got)
		}
		wantOneWarning(t, r.warnings, "servers-extra", "/servers/1")
	})
	t.Run("extra servers beside a variable", func(t *testing.T) {
		t.Parallel()
		r := c.blocked(t, c.doc("servers: [{url: '/{x}', variables: {x: {default: a}}}, {url: /v2}]\npaths: {}\n"))
		if want := []Blocker{{Code: CodeServerVariable, Pointer: "/servers/0/url"}}; !slices.Equal(r.blockers, want) {
			t.Errorf("blockers:\n got %v\nwant %v", r.blockers, want)
		}
		wantOneWarning(t, r.warnings, "servers-extra", "/servers/1")
	})
	t.Run("no servers", func(t *testing.T) {
		t.Parallel()
		r := c.ok(t, c.doc("paths: {}\n"))
		if findAt(r.out, "/servers") != nil {
			t.Errorf("servers added: %s", toJSON(r.out))
		}
		if len(r.warnings) > 0 {
			t.Errorf("unexpected warnings %+v", r.warnings)
		}
	})
}

// checkFamily checks that the converter refuses each of others, and a nil
// document, with CodeVersion at the root and nothing beside it.
func checkFamily(t *testing.T, c converter, others ...string) {
	t.Helper()
	check := func(label string, doc *Doc) {
		out, notes, warnings, blockers, err := c.fn(doc, DefaultLimits())
		if e := asError(t, err); e.Code != CodeVersion || e.Pointer != "" {
			t.Errorf("%s: got %q at %q, want %q at the root", label, e.Code, e.Pointer, CodeVersion)
		}
		if out != nil || notes != nil || warnings != nil || blockers != nil {
			t.Errorf("%s: output, notes, warnings or blockers beside the error", label)
		}
	}
	for _, src := range others {
		doc := readOK(t, src, DefaultLimits())
		check(doc.Version, doc)
	}
	check("nil document", nil)
}

// checkBudget converts src under the node budget its output needs, then under
// one less; when grows is set, the output is larger than the source, and the
// source's size is refused too.
func checkBudget(t *testing.T, c converter, src string, grows bool) {
	t.Helper()
	r := c.ok(t, src)
	need := countTree(r.out)
	if grows && need <= countTree(r.doc.Root) {
		t.Fatalf("output of %d nodes, want more than the source's %d", need, countTree(r.doc.Root))
	}
	budget := func(n int) Limits { return loweredLimits(func(l *Limits) { l.Nodes = n }) }
	out, _, _, blockers, err := c.fn(r.doc, budget(need))
	if err != nil || len(blockers) > 0 || out == nil {
		t.Fatalf("budget %d: %v, blockers %v", need, err, blockers)
	}
	if toJSON(out) != toJSON(r.out) {
		t.Errorf("budget %d: output differs", need)
	}
	tight := []int{need - 1}
	if grows {
		tight = append(tight, countTree(r.doc.Root))
	}
	for _, n := range tight {
		out, notes, warnings, blockers, err := c.fn(r.doc, budget(n))
		if e := asError(t, err); e.Code != CodeNodes {
			t.Errorf("budget %d: code %q, want %q", n, e.Code, CodeNodes)
		}
		if out != nil || notes != nil || warnings != nil || blockers != nil {
			t.Errorf("budget %d: output, notes, warnings or blockers beside the error", n)
		}
	}
}

// freshDoc is written in block style, so its nodes have distinct lines.
func freshDoc(version string) string {
	return "openapi: " + version + `
info:
  title: t
  version: "1"
paths:
  /a:
    get:
      parameters:
        - name: q
          in: query
          schema:
            type: string
      responses:
        "200":
          description: ok
`
}

// checkFresh checks that the converter leaves the source alone and makes a
// new tree with right pointers and the source's lines.
func checkFresh(t *testing.T, c converter, version string) {
	t.Helper()
	doc := readOK(t, freshDoc(version), DefaultLimits())
	before := toJSON(doc.Root)
	out, _, _, _, err := c.fn(doc, DefaultLimits())
	if err != nil || out == nil {
		t.Fatalf("%s: %v", c.name, err)
	}
	if toJSON(doc.Root) != before {
		t.Errorf("%s changed the source tree", c.name)
	}
	checkTree(t, out, "")
	if v := child(t, out, "openapi"); v.Kind != KindString || v.Text != "3.2.0" {
		t.Errorf("openapi: %s %q, want string 3.2.0", v.Kind, v.Text)
	}
	if out.Keys[0] != "openapi" {
		t.Errorf("first key %q, want openapi", out.Keys[0])
	}
	if got, want := child(t, out, "info").Line, child(t, doc.Root, "info").Line; got != want || got == 0 {
		t.Errorf("info: Line %d, want %d", got, want)
	}
	const deep = "/paths/~1a/get/parameters/0/schema/type"
	kept, source := nodeAt(t, out, deep), nodeAt(t, doc.Root, deep)
	if kept.Line != source.Line || kept.Line == 0 {
		t.Errorf("%s: Line %d, want %d", deep, kept.Line, source.Line)
	}
	if out == doc.Root || kept == source || child(t, out, "info") == child(t, doc.Root, "info") {
		t.Error("the output shares a node with the source")
	}
}

// checkNoValues converts src, which holds the marker m only as values, and
// checks that no note, warning or blocker quotes it. The want flags say
// which of the three lists may not be empty.
func checkNoValues(t *testing.T, c converter, src, m string, wantNotes, wantWarnings, wantBlockers bool) {
	t.Helper()
	r := c.run(t, src, DefaultLimits())
	if r.err != nil || r.out == nil {
		t.Fatalf("%s: %v", c.name, r.err)
	}
	if wantNotes && len(r.notes) == 0 {
		t.Error("no notes")
	}
	if wantWarnings && len(r.warnings) == 0 {
		t.Error("no warnings")
	}
	if wantBlockers && len(r.blockers) == 0 {
		t.Error("no blockers")
	}
	for _, list := range [][]Note{r.notes, r.warnings} {
		for _, n := range list {
			if strings.Contains(n.Code+n.Pointer+n.Text, m) {
				t.Errorf("note quotes the document: %+v", n)
			}
		}
	}
	for _, b := range r.blockers {
		if strings.Contains(string(b.Code)+b.Pointer, m) {
			t.Errorf("blocker quotes the document: %+v", b)
		}
	}
}
