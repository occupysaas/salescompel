package openapi

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// stable2 is a clean 2.0 document that conversion changes in many ways.
const stable2 = `swagger: "2.0"
info: {title: t, version: "1"}
host: api.example.com
basePath: /v1
consumes: [application/json]
produces: [application/json]
paths:
  /pets:
    get:
      parameters:
        - {name: tags, in: query, type: array, items: {type: string}}
        - {name: limit, in: query, type: integer, maximum: 100, exclusiveMaximum: true}
      responses:
        "200": {description: ok, schema: {type: array, items: {$ref: '#/definitions/Pet'}}}
    post:
      parameters:
        - {name: pet, in: body, required: true, schema: {$ref: '#/definitions/Pet'}}
      responses:
        "201": {description: made}
definitions:
  Pet:
    type: object
    required: [name]
    properties:
      name: {type: string, x-nullable: true}
      age: {type: integer, format: int32}
`

// stableBody is the body of a clean 3.x document; typeNull is how its
// family writes a nullable string.
func stableBody(typeNull string) string {
	return `servers: [{url: 'https://api.example.com/v1'}]
paths:
  /pets:
    get:
      parameters:
        - {name: limit, in: query, schema: {type: integer, minimum: 1, maximum: 100}}
      responses:
        "200": {description: ok, content: {application/json: {schema: {type: array, items: {$ref: '#/components/schemas/Pet'}}}}}
components:
  schemas:
    Pet: {type: object, properties: {name: ` + typeNull + `, tag: {type: string, enum: [a, b]}}}
`
}

// stableDocs are clean documents of each family.
func stableDocs() []struct{ name, src string } {
	return []struct{ name, src string }{
		{"2.0", stable2},
		{"3.0", conv30.doc(stableBody("{type: string, nullable: true}"))},
		{"3.2", conv32.doc(stableBody(`{type: [string, "null"]}`))},
	}
}

// TestCanonicalStable checks that the same source gives the same bytes, in
// YAML and in JSON, and that the Document, itself a 3.2 document, converts
// to the same bytes again with nothing to report.
func TestCanonicalStable(t *testing.T) {
	t.Parallel()
	for _, tc := range stableDocs() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var docs [][]byte
			for _, f := range inFormats(t, tc.src) {
				first, _ := convertResult(t, f.src, Options{})
				wantBlockers(t, f.format, first.Blockers, nil)
				second, _ := convertResult(t, f.src, Options{})
				if !bytes.Equal(first.Document, second.Document) {
					t.Errorf("%s: two conversions differ:\n%s\n%s", f.format, first.Document, second.Document)
				}
				again, _ := convertResult(t, string(first.Document), Options{})
				if !bytes.Equal(again.Document, first.Document) {
					t.Errorf("%s: converting the Document changed it:\n got %s\nwant %s", f.format, again.Document, first.Document)
				}
				if len(again.Notes)+len(again.Warnings)+len(again.Blockers) > 0 {
					t.Errorf("%s: converting the Document reported %+v %+v %+v", f.format, again.Notes, again.Warnings, again.Blockers)
				}
				if again.SourceVersion != "3.2.0" || again.SourceFormat != "json" {
					t.Errorf("%s: the Document read as %q %q", f.format, again.SourceVersion, again.SourceFormat)
				}
				docs = append(docs, first.Document)
			}
			if len(docs) == 2 && !bytes.Equal(docs[0], docs[1]) {
				t.Errorf("YAML and JSON differ:\n%s\n%s", docs[0], docs[1])
			}
		})
	}
}

// TestCanonicalCompact checks that the Document holds no insignificant
// whitespace and starts with the version.
func TestCanonicalCompact(t *testing.T) {
	t.Parallel()
	for _, tc := range stableDocs() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res, out := convertResult(t, tc.src, Options{})
			var buf bytes.Buffer
			if err := json.Compact(&buf, res.Document); err != nil {
				t.Fatalf("Compact: %v", err)
			}
			if !bytes.Equal(buf.Bytes(), res.Document) {
				t.Errorf("Document is not compact:\n got %s\nwant %s", res.Document, buf.Bytes())
			}
			if v := child(t, out, "openapi"); v.Kind != KindString || v.Text != "3.2.0" {
				t.Errorf("openapi: %s %q, want string 3.2.0", v.Kind, v.Text)
			}
			if lookup(out, "swagger") != nil {
				t.Error("the Document keeps swagger")
			}
		})
	}
}

// orderSrc is a 3.0 document whose keys are deliberately not in alphabetical
// order, with strings that HTML escaping would change and numbers in several
// forms.
const orderSrc = `openapi: 3.0.3
paths:
  /z:
    get:
      responses:
        "200": {description: ok}
  /a:
    get:
      parameters:
        - {name: q, in: query, schema: {type: string}}
      responses:
        "201": {description: made}
        "200": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/Price'}}}}
info:
  version: "1"
  title: "Prices <EUR> & tax"
  x-zeta: 1
  x-alpha: {b: 2, a: 1}
components:
  schemas:
    Price:
      type: object
      required: [zeta]
      properties:
        zeta: {type: number, default: 1.50, maximum: 1e3}
        alpha: {type: integer, minimum: 0x1F, example: 1.50E+02}
        mid: {type: string, description: "a \"q\" </b> é"}
`

// TestCanonicalKeyOrder checks that a document with nothing to change comes
// out as its source tree, with only the version changed: keys in input order,
// strings not HTML escaped, numbers as Read wrote them.
func TestCanonicalKeyOrder(t *testing.T) {
	t.Parallel()
	native := strings.Replace(orderSrc, "openapi: 3.0.3", "openapi: 3.2.0", 1)
	for _, src := range []string{orderSrc, native} {
		for _, f := range inFormats(t, src) {
			res, out := convertResult(t, f.src, Options{})
			wantBlockers(t, f.format, res.Blockers, nil)
			want := canonical(readOK(t, f.src, DefaultLimits()).Root, true)
			if string(res.Document) != want {
				t.Errorf("%s:\n got %s\nwant %s", f.format, res.Document, want)
			}
			if got := out.Keys; !slices.Equal(got, []string{"openapi", "paths", "info", "components"}) {
				t.Errorf("%s: top-level keys %q", f.format, got)
			}
			if got := nodeAt(t, out, "/components/schemas/Price/properties").Keys; !slices.Equal(got, []string{"zeta", "alpha", "mid"}) {
				t.Errorf("%s: property order %q", f.format, got)
			}
		}
	}
}

// TestCanonicalNoHTMLEscape checks that <, > and & appear as they are.
func TestCanonicalNoHTMLEscape(t *testing.T) {
	t.Parallel()
	for _, f := range inFormats(t, orderSrc) {
		res, _ := convertResult(t, f.src, Options{})
		doc := string(res.Document)
		for _, want := range []string{`"title":"Prices <EUR> & tax"`, `</b>`} {
			if !strings.Contains(doc, want) {
				t.Errorf("%s: Document lacks %s: %s", f.format, want, doc)
			}
		}
		for _, escaped := range []string{`\u003c`, `\u003e`, `\u0026`} {
			if strings.Contains(doc, escaped) {
				t.Errorf("%s: Document holds %s: %s", f.format, escaped, doc)
			}
		}
	}
}

// TestCanonicalNumbers checks that JSON numbers are written as the source
// writes them: a compact JSON document with nothing to change comes out
// byte for byte, but for the version.
func TestCanonicalNumbers(t *testing.T) {
	t.Parallel()
	const src = `{"openapi":"3.0.3","info":{"title":"a <b> & c","version":"1"},"paths":{},"components":{"schemas":` +
		`{"N":{"type":"number","default":1.50,"maximum":1e3,"multipleOf":2E-2,"example":-0.0},"M":{"type":"integer","enum":[1,10.0,1E+2]}}}}`
	res, _ := convertResult(t, src, Options{})
	want := strings.Replace(src, `"3.0.3"`, `"3.2.0"`, 1)
	if string(res.Document) != want {
		t.Errorf("Document:\n got %s\nwant %s", res.Document, want)
	}
	if res.SourceFormat != "json" || res.SourceVersion != "3.0.3" {
		t.Errorf("source %q %q", res.SourceFormat, res.SourceVersion)
	}
}

// TestCanonicalInfo checks that info comes out exactly as the source writes
// it, from 2.0 and from 3.0.
func TestCanonicalInfo(t *testing.T) {
	t.Parallel()
	const info = "info:\n  title: \"Shop <v1> & more\"\n  version: \"2.1\"\n  description: d\n  x-logo: {url: /l.png, alt: [a, 1, true, null]}\n" +
		"  contact: {name: n, email: n@example.com}\n  license: {name: MIT}\n"
	for _, src := range []string{
		"swagger: \"2.0\"\n" + info + "paths: {}\n",
		"openapi: 3.0.3\n" + info + "paths: {}\n",
	} {
		for _, f := range inFormats(t, src) {
			res, out := convertResult(t, f.src, Options{})
			srcInfo := child(t, readOK(t, f.src, DefaultLimits()).Root, "info")
			if want := `"info":` + canonical(srcInfo, false); !strings.Contains(string(res.Document), want) {
				t.Errorf("%s: Document lacks %s: %s", f.format, want, res.Document)
			}
			if got, want := toJSON(child(t, out, "info")), toJSON(srcInfo); got != want {
				t.Errorf("%s: info\n got %s\nwant %s", f.format, got, want)
			}
		}
	}
}
