package openapi

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

// bom is the UTF-8 byte order mark.
const bom = "\xEF\xBB\xBF"

// asError returns err as *Error, failing the test when it is nil or of another
// type.
func asError(t *testing.T, err error) *Error {
	t.Helper()
	if err == nil {
		t.Fatal("accepted, want an error")
	}
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("error of type %T, want *Error", err)
	}
	return e
}

// readOK reads src and fails the test on any error.
func readOK(t *testing.T, src string, lim Limits) *Doc {
	t.Helper()
	doc, err := Read([]byte(src), lim)
	if err != nil {
		t.Fatalf("Read: unexpected error %v", err)
	}
	if doc == nil || doc.Root == nil {
		t.Fatal("Read: no document and no error")
	}
	return doc
}

// readRefused reads src, expects a refusal and returns it as *Error.
func readRefused(t *testing.T, src string, lim Limits) *Error {
	t.Helper()
	doc, err := Read([]byte(src), lim)
	if doc != nil && err != nil {
		t.Error("Read: returned a document together with an error")
	}
	return asError(t, err)
}

// wantReadError checks that Read refuses src with exactly code at pointer.
func wantReadError(t *testing.T, src string, lim Limits, code Code, pointer string) {
	t.Helper()
	e := readRefused(t, src, lim)
	if e.Code != code || e.Pointer != pointer {
		t.Errorf("got %q at %q, want %q at %q", e.Code, e.Pointer, code, pointer)
	}
}

// charLimits is DefaultLimits with the given JSON and YAML size limits.
func charLimits(jsonChars, yamlChars int) Limits {
	lim := DefaultLimits()
	lim.JSONChars, lim.YAMLChars = jsonChars, yamlChars
	return lim
}

func TestReadVersion(t *testing.T) {
	t.Parallel()
	accepted := []struct{ name, src, format, version, family string }{
		{"2.0 JSON", `{"swagger":"2.0","info":{"title":"t","version":"1"},"paths":{}}`, "json", "2.0", "2.0"},
		// The rule is on the node: a number whose text is 2.0 is accepted in
		// either format.
		{"2.0 JSON number", `{"swagger":2.0,"paths":{}}`, "json", "2.0", "2.0"},
		{"2.0 YAML quoted", "swagger: \"2.0\"\npaths: {}\n", "yaml", "2.0", "2.0"},
		{"2.0 YAML plain number", "swagger: 2.0\npaths: {}\n", "yaml", "2.0", "2.0"},
		{"3.0.0 YAML", "openapi: 3.0.0\npaths: {}\n", "yaml", "3.0.0", "3.0"},
		{"3.0.3 YAML", "openapi: 3.0.3\npaths: {}\n", "yaml", "3.0.3", "3.0"},
		{"3.0.3 JSON", `{"openapi":"3.0.3","paths":{}}`, "json", "3.0.3", "3.0"},
		{"3.0.10 YAML", "openapi: '3.0.10'\n", "yaml", "3.0.10", "3.0"},
		{"3.2.0 YAML", "openapi: 3.2.0\npaths: {}\n", "yaml", "3.2.0", "3.2"},
		{"3.2.0 JSON", `{"openapi":"3.2.0"}`, "json", "3.2.0", "3.2"},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := readOK(t, tc.src, DefaultLimits())
			if doc.Format != tc.format || doc.Version != tc.version || doc.Family != tc.family {
				t.Errorf("got format %q version %q family %q, want %q %q %q",
					doc.Format, doc.Version, doc.Family, tc.format, tc.version, tc.family)
			}
			if doc.Root.Kind != KindMap || doc.Root.Pointer() != "" {
				t.Errorf("root: %s at %q, want the root map", doc.Root.Kind, doc.Root.Pointer())
			}
		})
	}

	refused := []struct{ name, src, pointer string }{
		{"3.1.0 YAML", "openapi: 3.1.0\n", "/openapi"},
		{"3.1.0 JSON", `{"openapi":"3.1.0"}`, "/openapi"},
		{"3.0 string", `{"openapi":"3.0"}`, "/openapi"},
		{"3.0 number", "openapi: 3.0\n", "/openapi"},
		{"3 string", "openapi: \"3\"\n", "/openapi"},
		{"4.0.0", "openapi: 4.0.0\n", "/openapi"},
		{"2.0 under openapi", "openapi: \"2.0\"\n", "/openapi"},
		{"number for openapi", `{"openapi":3}`, "/openapi"},
		{"no patch digits", "openapi: '3.0.'\n", "/openapi"},
		{"suffix", "openapi: 3.0.3-rc1\n", "/openapi"},
		{"leading space", "openapi: ' 3.0.3'\n", "/openapi"},
		{"null openapi", "openapi: ~\n", "/openapi"},
		{"map openapi", "openapi: {v: 3.0.3}\n", "/openapi"},
		{"swagger 3.0.3", "swagger: 3.0.3\n", "/swagger"},
		{"swagger integer", "swagger: 2\n", "/swagger"},
		{"swagger 2.00", "swagger: 2.00\n", "/swagger"},
		{"swagger bool", `{"swagger":true}`, "/swagger"},
		{"both keys", "swagger: \"2.0\"\nopenapi: 3.0.3\n", ""},
		{"neither key", "info: {title: t}\n", ""},
		{"neither key JSON", `{"info":{}}`, ""},
		{"key in another case", "OpenAPI: 3.0.3\n", ""},
		{"only a nested key", "info: {openapi: 3.0.3}\n", ""},
		{"root array", "- openapi: 3.0.3\n", ""},
		// Not "{" first, so YAML: a flow sequence.
		{"root array JSON-like", `["openapi", "3.0.3"]`, ""},
		{"root scalar", "openapi\n", ""},
		{"root quoted scalar", `"openapi"`, ""},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			wantReadError(t, tc.src, DefaultLimits(), CodeVersion, tc.pointer)
		})
	}
}

func TestSizeLimit(t *testing.T) {
	t.Parallel()
	wide := strings.Repeat("é", 10)
	jsonDoc := `{"openapi":"3.0.3","x":"` + wide + `"}`
	yamlDoc := "openapi: 3.0.3\nx: " + wide + "\n"
	jsonChars := utf8.RuneCountInString(jsonDoc)
	yamlChars := utf8.RuneCountInString(yamlDoc)
	if len(jsonDoc) == jsonChars || len(yamlDoc) == yamlChars {
		t.Fatal("the test documents must hold multi-byte characters")
	}
	const huge = 1 << 30
	cases := []struct {
		name, src string
		lim       Limits
		code      Code
		format    string
	}{
		// A YAML limit that would refuse the document shows that JSON
		// counts against the JSON limit only, and the other way round.
		{"JSON at the limit", jsonDoc, charLimits(jsonChars, 1), "", "json"},
		{"JSON one character over", jsonDoc, charLimits(jsonChars-1, huge), CodeSize, ""},
		{"JSON byte order mark not counted", bom + jsonDoc, charLimits(jsonChars, 1), "", "json"},
		// The JSON limit stays at its default for YAML: it also bounds the
		// characters a YAML document produces.
		{"YAML at the limit", yamlDoc, charLimits(DefaultLimits().JSONChars, yamlChars), "", "yaml"},
		{"YAML one character over", yamlDoc, charLimits(huge, yamlChars-1), CodeSize, ""},
		{"YAML byte order mark not counted", bom + yamlDoc, charLimits(DefaultLimits().JSONChars, yamlChars), "", "yaml"},
		// Encoding comes first: each of these is also over the size limit.
		{"invalid byte in a JSON string", `{"openapi":"3.0.3","x":"a` + "\xff" + `b"}`, charLimits(1, 1), CodeEncoding, ""},
		{"lone continuation byte in YAML", "openapi: 3.0.3\nx: \x80\n", charLimits(1, 1), CodeEncoding, ""},
		{"truncated sequence at the end", jsonDoc + "\xc3", charLimits(1, 1), CodeEncoding, ""},
		{"overlong encoding", "openapi: 3.0.3\nx: \xc0\xaf\n", charLimits(1, 1), CodeEncoding, ""},
		{"surrogate written in UTF-8", "openapi: 3.0.3\nx: \xed\xa0\x80\n", charLimits(1, 1), CodeEncoding, ""},
		{"invalid key after a byte order mark", bom + "openapi: 3.0.3\n\xfe: 1\n", charLimits(1, 1), CodeEncoding, ""},
		// Encoding comes before syntax too.
		{"invalid byte in broken JSON", `{"x":"` + "\xff", DefaultLimits(), CodeEncoding, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.code != "" {
				wantReadError(t, tc.src, tc.lim, tc.code, "")
				return
			}
			doc := readOK(t, tc.src, tc.lim)
			if doc.Format != tc.format {
				t.Errorf("format %q, want %q", doc.Format, tc.format)
			}
			wantScalar(t, child(t, doc.Root, "x"), KindString, wide, 0)
		})
	}
}

func TestReadFormat(t *testing.T) {
	t.Parallel()
	const jsonDoc = `{"openapi":"3.0.3","info":{"title":"t","version":"1"},"paths":{}}`
	accepted := []struct {
		name, src, format string
		line              int
	}{
		{"JSON", jsonDoc, "json", 1},
		// The "\r\n" and the "\n" before the "{" put the root on line 3.
		{"byte order mark and whitespace before JSON", bom + " \t\r\n\n" + jsonDoc, "json", 3},
		{"YAML block map", "openapi: 3.0.3\ninfo:\n  title: t\n  version: '1'\npaths: {}\n", "yaml", 1},
		{"YAML after a byte order mark", bom + "openapi: 3.0.3\npaths: {}\n", "yaml", 1},
		{"YAML flow map after a comment", "# c\n{openapi: 3.0.3, info: {title: t, version: '1'}, paths: {}}\n", "yaml", 2},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := []byte(tc.src)
			before := bytes.Clone(src)
			doc, err := Read(src, DefaultLimits())
			if err != nil {
				t.Fatalf("Read: unexpected error %v", err)
			}
			if !bytes.Equal(src, before) {
				t.Error("Read changed the source bytes")
			}
			if doc.Format != tc.format || doc.Version != "3.0.3" || doc.Family != "3.0" {
				t.Errorf("got format %q version %q family %q, want %q 3.0.3 3.0", doc.Format, doc.Version, doc.Family, tc.format)
			}
			if doc.Root.Line != tc.line {
				t.Errorf("root Line %d, want %d", doc.Root.Line, tc.line)
			}
			checkTree(t, doc.Root, "")
		})
	}

	// A trailing comma is a JSON syntax error, but YAML reads this text as a
	// flow mapping of a valid 3.0.3 document: a fallback to YAML would accept
	// it.
	const trailingComma = `{"openapi": "3.0.3", "info": {"title": "t", "version": "1"}, "paths": {}, }`
	t.Run("YAML would read the trailing comma document", func(t *testing.T) {
		t.Parallel()
		root := decodeOK(t, trailingComma, DefaultLimits())
		wantScalar(t, child(t, root, "openapi"), KindString, "3.0.3", 1)
	})
	refused := []struct{ name, src string }{
		{"trailing comma", trailingComma},
		{"trailing comma after whitespace", " \n" + trailingComma},
		// A YAML flow map that starts with "{" is read as JSON.
		{"YAML flow map starting with a brace", "{openapi: 3.0.3, paths: {}}\n"},
		{"comment after JSON", jsonDoc + " # c\n"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			wantReadError(t, tc.src, DefaultLimits(), CodeSyntax, "")
		})
	}
}

// loweredLimits is DefaultLimits changed by set.
func loweredLimits(set func(*Limits)) Limits {
	lim := DefaultLimits()
	set(&lim)
	return lim
}

func TestErrorsHoldNoValue(t *testing.T) {
	t.Parallel()
	// The marker is only ever a value: keys may appear in pointers.
	const m = "SECRETMARKER"
	def := DefaultLimits()
	cases := []struct {
		name, src string
		lim       Limits
		code      Code
		pointer   string
	}{
		{"encoding", `{"openapi":"3.0.3","x":"` + m + "\xff" + `"}`, def, CodeEncoding, ""},
		{"size", `{"openapi":"3.0.3","x":"` + m + `"}`, loweredLimits(func(l *Limits) { l.JSONChars = 10 }), CodeSize, ""},
		{"JSON syntax", `{"openapi":"3.0.3","x":"` + m + `",}`, def, CodeSyntax, ""},
		{"JSON syntax bare word", `{"openapi":"3.0.3","x":` + m + `}`, def, CodeSyntax, ""},
		{"YAML syntax", "openapi: 3.0.3\nx: [" + m + "\n", def, CodeSyntax, ""},
		// The root is at depth 1, /x at 2 and /x/y at 3.
		{"depth", `{"openapi":"3.0.3","x":{"y":["` + m + `"]}}`, loweredLimits(func(l *Limits) { l.Depth = 2 }), CodeDepth, "/x/y"},
		// The root 1, key openapi 2, its value 3, key x 4, /x 5, key y 6:
		// /y is the 7th.
		{"nodes", `{"openapi":"3.0.3","x":"` + m + `","y":"` + m + `"}`, loweredLimits(func(l *Limits) { l.Nodes = 6 }), CodeNodes, "/y"},
		{"duplicate key", `{"openapi":"3.0.3","x":"` + m + `","x":"` + m + `"}`, def, CodeDuplicateKey, "/x"},
		{"YAML tag", "openapi: 3.0.3\nx: !!binary " + m + "\n", def, CodeYAMLTag, "/x"},
		{"version", `{"openapi":"` + m + `"}`, def, CodeVersion, "/openapi"},
		{"external ref", `{"openapi":"3.0.3","x":{"$ref":"` + m + `.yaml#/a"}}`, def, CodeExternalRef, "/x/$ref"},
		{"missing ref", `{"openapi":"3.0.3","x":{"$ref":"#/` + m + `"}}`, def, CodeRefMissing, "/x/$ref"},
		{"ref cycle", `{"openapi":"3.0.3","x":{"$ref":"#/x","description":"` + m + `"}}`, def, CodeRefCycle, "/x/$ref"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := Read([]byte(tc.src), tc.lim)
			if err != nil && strings.Contains(err.Error(), m) {
				t.Errorf("error quotes the document: %q", err.Error())
			}
			wantReadError(t, tc.src, tc.lim, tc.code, tc.pointer)
		})
	}
}
