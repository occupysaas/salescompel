package openapi

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"testing"
)

// header2 starts every 2.0 test document: the version and an info object.
const header2 = "swagger: \"2.0\"\ninfo: {title: t, version: \"1\"}\n"

// v2 returns a 2.0 test document: header2 followed by body.
func v2(body string) string { return header2 + body }

// pathDoc returns a 2.0 test document holding the top-level YAML extra and
// then one path, /a, whose only operation is method, written as the YAML flow
// map spec.
func pathDoc(extra, method, spec string) string {
	return v2(extra + "paths:\n  /a:\n    " + method + ": " + spec + "\n")
}

// okResponses is a responses entry for a flow map of an operation.
const okResponses = `responses: {"200": {description: ok}}`

// convert2Src reads src with DefaultLimits and converts it under lim.
func convert2Src(t *testing.T, src string, lim Limits) (*Doc, *Node, []Note, []Blocker, error) {
	t.Helper()
	doc := readOK(t, src, DefaultLimits())
	if doc.Family != "2.0" {
		t.Fatalf("test document of family %q, want 2.0", doc.Family)
	}
	out, notes, blockers, err := convert2(doc, lim)
	return doc, out, notes, blockers, err
}

// convertOK converts src under DefaultLimits, fails the test on an error or a
// blocker, and checks every output node's pointer.
func convertOK(t *testing.T, src string) (*Node, []Note) {
	t.Helper()
	_, out, notes, blockers, err := convert2Src(t, src, DefaultLimits())
	if err != nil {
		t.Fatalf("convert2: unexpected error %v", err)
	}
	if len(blockers) > 0 {
		t.Fatalf("convert2: unexpected blockers %v", blockers)
	}
	if out == nil {
		t.Fatal("convert2: no output and no error")
	}
	checkTree(t, out, "")
	return out, notes
}

// convertBlocked converts src under DefaultLimits, fails the test on an
// error, and returns the blockers sorted by sortBlockers. Conversion goes on
// past a blocker, so an output is expected too.
func convertBlocked(t *testing.T, src string) []Blocker {
	t.Helper()
	_, out, _, blockers, err := convert2Src(t, src, DefaultLimits())
	if err != nil {
		t.Fatalf("convert2: unexpected error %v", err)
	}
	if out == nil {
		t.Error("convert2: no output beside the blockers")
	} else {
		checkTree(t, out, "")
	}
	sortBlockers(blockers)
	return blockers
}

// sortBlockers orders blockers by pointer, then code: the tests do not depend
// on the order conversion visits a document in.
func sortBlockers(b []Blocker) {
	sort.Slice(b, func(i, j int) bool {
		if b[i].Pointer != b[j].Pointer {
			return b[i].Pointer < b[j].Pointer
		}
		return b[i].Code < b[j].Code
	})
}

// nodeAt walks from n along the JSON pointer pointer.
func nodeAt(t *testing.T, n *Node, pointer string) *Node {
	t.Helper()
	if pointer == "" {
		return n
	}
	if !strings.HasPrefix(pointer, "/") {
		t.Fatalf("bad test pointer %q", pointer)
	}
	var path []string
	for _, tok := range strings.Split(pointer[1:], "/") {
		path = append(path, pointerUnescaper.Replace(tok))
	}
	return child(t, n, path...)
}

// toJSON writes n as compact JSON, map keys in the tree's order. It is the
// tests' view of a tree; the canonical document is Task 7's.
func toJSON(n *Node) string {
	var b strings.Builder
	writeTestJSON(&b, n)
	return b.String()
}

func writeTestJSON(b *strings.Builder, n *Node) {
	if n == nil {
		b.WriteString("<nil>")
		return
	}
	switch n.Kind {
	case KindNull:
		b.WriteString("null")
	case KindBool, KindNumber:
		b.WriteString(n.Text)
	case KindString:
		writeTestString(b, n.Text)
	case KindArray:
		b.WriteByte('[')
		for i, item := range n.Items {
			if i > 0 {
				b.WriteByte(',')
			}
			writeTestJSON(b, item)
		}
		b.WriteByte(']')
	case KindMap:
		b.WriteByte('{')
		for i, k := range n.Keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeTestString(b, k)
			b.WriteByte(':')
			if i < len(n.Values) {
				writeTestJSON(b, n.Values[i])
			}
		}
		b.WriteByte('}')
	default:
		b.WriteString("<" + n.Kind.String() + ">")
	}
}

func writeTestString(b *strings.Builder, s string) {
	enc, err := json.Marshal(s)
	if err != nil {
		b.WriteString("<bad string>")
		return
	}
	b.Write(enc)
}

// fragmentCase is a document and the JSON of its converted tree at pointer.
type fragmentCase struct {
	name, src, pointer, want string
}

func runFragments(t *testing.T, cases []fragmentCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out, _ := convertOK(t, tc.src)
			if got := toJSON(nodeAt(t, out, tc.pointer)); got != tc.want {
				t.Errorf("at %q:\n got %s\nwant %s", tc.pointer, got, tc.want)
			}
		})
	}
}

// blockerCase is a document and every blocker its conversion reports.
type blockerCase struct {
	name, src string
	want      []Blocker
}

func runBlockers(t *testing.T, cases []blockerCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := convertBlocked(t, tc.src)
			want := slices.Clone(tc.want)
			sortBlockers(want)
			if !slices.Equal(got, want) {
				t.Errorf("blockers:\n got %v\nwant %v", got, want)
			}
		})
	}
}

// hasNote reports whether notes hold a note with code at pointer.
func hasNote(notes []Note, code, pointer string) bool {
	for _, n := range notes {
		if n.Code == code && n.Pointer == pointer {
			return true
		}
	}
	return false
}
