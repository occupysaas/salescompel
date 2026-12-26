package openapi

import (
	"bytes"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"testing"
)

// The pointers the common pass tests use most: the schema X of a test
// document, and the GET and POST operations on /a.
const (
	bx    = "/components/schemas/X"
	bget  = "/paths/~1a/get"
	bpost = "/paths/~1a/post"
)

// formatSrc is a test document in one format, "yaml" or "json".
type formatSrc struct{ format, src string }

// jsonOf returns the YAML test document src written as JSON: the tree Read
// makes of it, keys in document order and numbers as Read wrote them.
func jsonOf(t *testing.T, src string) string {
	t.Helper()
	return toJSON(readOK(t, src, DefaultLimits()).Root)
}

// inFormats returns the YAML test document src as it is and as JSON derived
// from the same tree.
func inFormats(t *testing.T, src string) []formatSrc {
	t.Helper()
	return []formatSrc{{"yaml", src}, {"json", jsonOf(t, src)}}
}

// convertResult converts src with opt and fails the test on an error. It
// checks that the Document is valid JSON whose tree has right pointers, that
// every note and warning has a code and a text, and every blocker a code, and
// returns the result with its Document decoded (without the reference check,
// as a left-out place may leave a reference dangling).
func convertResult(t *testing.T, src string, opt Options) (*Result, *Node) {
	t.Helper()
	res, err := Convert([]byte(src), opt)
	if err != nil {
		t.Fatalf("Convert: unexpected error %v", err)
	}
	if res == nil {
		t.Fatal("Convert: no result and no error")
	}
	if !json.Valid(res.Document) {
		t.Fatalf("Convert: Document is not valid JSON: %s", res.Document)
	}
	out, err := decodeJSON(res.Document, DefaultLimits())
	if err != nil {
		t.Fatalf("Convert: Document does not decode: %v", err)
	}
	checkTree(t, out, "")
	for _, list := range [][]Note{res.Notes, res.Warnings} {
		for _, n := range list {
			if n.Code == "" || n.Text == "" {
				t.Errorf("note without code or text: %+v", n)
			}
		}
	}
	for _, b := range res.Blockers {
		if b.Code == "" {
			t.Errorf("blocker without code: %+v", b)
		}
	}
	return res, out
}

// sortAll returns a sorted copy of b, ordered by Document, pointer and code:
// the tests do not depend on the order of the passes.
func sortAll(b []Blocker) []Blocker {
	out := slices.Clone(b)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Document != out[j].Document {
			return !out[i].Document
		}
		if out[i].Pointer != out[j].Pointer {
			return out[i].Pointer < out[j].Pointer
		}
		return out[i].Code < out[j].Code
	})
	return out
}

// wantBlockers checks that got holds exactly want, in any order.
func wantBlockers(t *testing.T, label string, got, want []Blocker) {
	t.Helper()
	if g, w := sortAll(got), sortAll(want); !slices.Equal(g, w) {
		t.Errorf("%s: blockers\n got %+v\nwant %+v", label, g, w)
	}
}

// blockDoc is one document of the blocker table and the one blocker the
// common pass must report for it, at its pointer in the converted document;
// code "" means none.
type blockDoc struct {
	name, src string
	code      Code
	pointer   string
	binding   map[string]string
}

// in3x returns the document body makes for 3.0 and for native 3.2, each
// with the same expected blocker.
func in3x(name string, code Code, pointer string, body func(c converter) string) []blockDoc {
	return in3xBound(name, code, pointer, nil, body)
}

// in3xBound is in3x with a service binding.
func in3xBound(name string, code Code, pointer string, binding map[string]string, body func(c converter) string) []blockDoc {
	var out []blockDoc
	for _, c := range []converter{conv30, conv32} {
		out = append(out, blockDoc{c.family + " " + name, body(c), code, pointer, binding})
	}
	return out
}

// runBlockDocs converts each document as YAML and as JSON and checks that
// the result holds exactly the expected blocker, marked as a place of the
// converted document, and that the Document leaves that place out.
func runBlockDocs(t *testing.T, docs []blockDoc) {
	t.Helper()
	for _, d := range docs {
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			for _, f := range inFormats(t, d.src) {
				res, out := convertResult(t, f.src, Options{ServiceBinding: d.binding})
				if res.SourceFormat != f.format {
					t.Errorf("%s: SourceFormat %q", f.format, res.SourceFormat)
				}
				var want []Blocker
				if d.code != "" {
					want = []Blocker{{Code: d.code, Pointer: d.pointer, Document: true}}
				}
				wantBlockers(t, f.format, res.Blockers, want)
				if d.code != "" && findAt(out, d.pointer) != nil {
					t.Errorf("%s: the blocked place %q is still in the Document", f.format, d.pointer)
				}
			}
		})
	}
}

// defs2 returns a 2.0 document with no paths and two definitions: X, the
// YAML flow map schema, and Y, a string that X may refer to.
func defs2(schema string) string {
	return v2("definitions:\n  X: " + schema + "\n  Y: {type: string}\npaths: {}\n")
}

// reqBody is an operation's request body with one media type.
func reqBody(media, schema string) string {
	return `requestBody: {content: {` + media + `: {schema: ` + schema + `}}}`
}

// respBody is an operation's responses with one 200 response of one media
// type.
func respBody(media, schema string) string {
	return `responses: {"200": {description: ok, content: {` + media + `: {schema: ` + schema + `}}}}`
}

// paramNamesIn returns, sorted, the name of every map in n that has a
// string "name" and a string "in": the parameters left in a document.
func paramNamesIn(n *Node) []string {
	var names []string
	var walk func(*Node)
	walk = func(n *Node) {
		_, hasIn := stringAt(n, "in")
		if name, ok := stringAt(n, "name"); ok && hasIn {
			names = append(names, name)
		}
		for _, v := range n.Values {
			walk(v)
		}
		for _, item := range n.Items {
			walk(item)
		}
	}
	walk(n)
	sort.Strings(names)
	return names
}

// warningPointers returns, sorted, the pointers of the warnings of code, and
// fails the test for one that is not marked as a place of the converted
// document.
func warningPointers(t *testing.T, warnings []Note, code string) []string {
	t.Helper()
	var out []string
	for _, w := range warnings {
		if w.Code != code {
			continue
		}
		if !w.Document {
			t.Errorf("warning %q at %q is not marked Document", w.Code, w.Pointer)
		}
		out = append(out, w.Pointer)
	}
	sort.Strings(out)
	return out
}

// canonical writes n as the canonical document must: compact JSON, keys in
// the tree's order, numbers and bools as their Text, strings with no HTML
// escaping. With top set, the value of the root's "openapi" is written as
// "3.2.0".
func canonical(n *Node, top bool) string {
	var b strings.Builder
	writeCanonical(&b, n, top)
	return b.String()
}

func writeCanonical(b *strings.Builder, n *Node, top bool) {
	switch n.Kind {
	case KindNull:
		b.WriteString("null")
	case KindBool, KindNumber:
		b.WriteString(n.Text)
	case KindString:
		writeRawString(b, n.Text)
	case KindArray:
		b.WriteByte('[')
		for i, item := range n.Items {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCanonical(b, item, false)
		}
		b.WriteByte(']')
	case KindMap:
		b.WriteByte('{')
		for i, k := range n.Keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeRawString(b, k)
			b.WriteByte(':')
			if top && k == "openapi" {
				b.WriteString(`"3.2.0"`)
			} else {
				writeCanonical(b, n.Values[i], false)
			}
		}
		b.WriteByte('}')
	}
}

// writeRawString writes s as a JSON string without HTML escaping.
func writeRawString(b *strings.Builder, s string) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		b.WriteString("<bad string>")
		return
	}
	b.Write(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
}
