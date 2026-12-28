package openapi

import (
	"strings"
	"testing"
)

func TestConvertResultSource(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, src, version, format string }{
		{"2.0 YAML", v2("paths: {}\n"), "2.0", "yaml"},
		{"2.0 JSON", `{"swagger":"2.0","info":{"title":"t","version":"1"},"paths":{}}`, "2.0", "json"},
		{"3.0.3 YAML", header30 + "paths: {}\n", "3.0.3", "yaml"},
		{"3.0.0 JSON", `{"openapi":"3.0.0","info":{"title":"t","version":"1"},"paths":{}}`, "3.0.0", "json"},
		{"3.2.0 YAML", header32 + "paths: {}\n", "3.2.0", "yaml"},
		{"3.2.1 JSON", `{"openapi":"3.2.1","info":{"title":"t","version":"1"},"paths":{}}`, "3.2.1", "json"},
		{"JSON after a byte order mark", bom + `{"openapi":"3.0.3","info":{"title":"t","version":"1"},"paths":{}}`, "3.0.3", "json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res, out := convertResult(t, tc.src, Options{})
			if res.SourceVersion != tc.version || res.SourceFormat != tc.format {
				t.Errorf("source %q %q, want %q %q", res.SourceVersion, res.SourceFormat, tc.version, tc.format)
			}
			if v := child(t, out, "openapi"); v.Text != "3.2.0" {
				t.Errorf("openapi %q, want 3.2.0", v.Text)
			}
			if len(res.Notes) > 0 && tc.version != "2.0" {
				t.Errorf("unexpected notes %+v", res.Notes)
			}
			wantBlockers(t, tc.name, res.Blockers, nil)
		})
	}
}

// TestConvertResultReadErrors checks that a refusal of Read comes back as it
// is, with no result.
func TestConvertResultReadErrors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, src string
		lim       Limits
		code      Code
		pointer   string
	}{
		{"invalid UTF-8", header30 + "paths: {}\nx-a: \"\xff\"\n", Limits{}, CodeEncoding, ""},
		{"version 3.1", "openapi: 3.1.0\ninfo: {title: t, version: \"1\"}\npaths: {}\n", Limits{}, CodeVersion, "/openapi"},
		{"no version", "info: {title: t, version: \"1\"}\npaths: {}\n", Limits{}, CodeVersion, ""},
		{"JSON syntax", `{"openapi":"3.0.3",`, Limits{}, CodeSyntax, ""},
		{"external reference", header30 + "paths: {}\ncomponents:\n  schemas:\n    X: {$ref: 'other.yaml#/X'}\n", Limits{}, CodeExternalRef,
			"/components/schemas/X/$ref"},
		{"size", `{"openapi":"3.0.3","info":{"title":"t","version":"1"},"paths":{}}`,
			loweredLimits(func(l *Limits) { l.JSONChars = 10 }), CodeSize, ""},
		{"nodes", header30 + "paths: {}\n", loweredLimits(func(l *Limits) { l.Nodes = 5 }), CodeNodes, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res, err := Convert([]byte(tc.src), Options{Limits: tc.lim})
			if res != nil {
				t.Error("Convert returned a result together with an error")
			}
			e := asError(t, err)
			if e.Code != tc.code {
				t.Errorf("got %q at %q, want %q", e.Code, e.Pointer, tc.code)
			}
			if tc.code != CodeNodes && e.Pointer != tc.pointer {
				t.Errorf("got %q at %q, want at %q", e.Code, e.Pointer, tc.pointer)
			}
		})
	}
}

// TestConvertDocumentSize checks that the canonical document is held to the
// JSON size limit too: escapes and conversion can make it larger than the
// characters Read counted. Forty U+0001 characters count 40 in the source
// and are written as 240 characters of \u0001 escapes.
func TestConvertDocumentSize(t *testing.T) {
	t.Parallel()
	src := header30 + "paths: {}\nx-a: \"" + strings.Repeat(`\u0001`, 40) + "\"\n"
	lim := loweredLimits(func(l *Limits) { l.JSONChars = 150 })
	if _, err := Read([]byte(src), lim); err != nil {
		t.Fatalf("Read: %v; the source must pass the limit", err)
	}
	res, err := Convert([]byte(src), Options{Limits: lim})
	if res != nil {
		t.Error("Convert returned a result together with an error")
	}
	if e := asError(t, err); e.Code != CodeSize || e.Pointer != "" {
		t.Errorf("got %q at %q, want %q at the root", e.Code, e.Pointer, CodeSize)
	}
	lim.JSONChars = 1000
	convertResult(t, src, Options{Limits: lim})
}

// TestConvertResultLimits checks that zero Options mean DefaultLimits, and
// that the node budget of Options holds for conversion as for Read.
func TestConvertResultLimits(t *testing.T) {
	t.Parallel()
	// The body schema is copied per media type, so the converted document
	// holds more nodes than the source.
	src := pathDoc("", "post", `{consumes: [application/json, application/xml, text/plain], parameters: [{name: b, in: body, `+
		`schema: {type: object, properties: {a: {type: string}, b: {type: integer}}}}], `+okResponses+`}`)
	res, err := Convert([]byte(src), Options{})
	if err != nil || res == nil {
		t.Fatalf("zero Options: %v", err)
	}
	if len(res.Document) == 0 {
		t.Error("zero Options: no Document")
	}
	read := countTree(readOK(t, src, DefaultLimits()).Root)
	if _, err := Read([]byte(src), loweredLimits(func(l *Limits) { l.Nodes = read })); err != nil {
		t.Fatalf("Read under its own size: %v", err)
	}
	res, err = Convert([]byte(src), Options{Limits: loweredLimits(func(l *Limits) { l.Nodes = read })})
	if res != nil {
		t.Error("Convert returned a result together with an error")
	}
	if e := asError(t, err); e.Code != CodeNodes {
		t.Errorf("budget of the source: code %q, want %q", e.Code, CodeNodes)
	}
}

// TestConvertResultNotes checks that the notes and warnings of conversion
// reach the result marked as places of the source, beside the warnings of
// the common pass, marked as places of the converted document.
func TestConvertResultNotes(t *testing.T) {
	t.Parallel()
	src := conv30.doc("servers: [{url: /v1}, {url: /v2}]\npaths:\n  /a:\n    get: {parameters: [{name: Accept, in: header, schema: {type: string}}], " +
		okResponses + "}\ncomponents:\n  schemas:\n    X: {type: string, nullable: true}\n")
	res, _ := convertResult(t, src, Options{})
	want := []Note{
		{Code: "nullable-keyword", Pointer: bx + "/nullable"},
		{Code: "servers-extra", Pointer: "/servers/1"},
		{Code: "reserved-header", Pointer: bget + "/parameters/0", Document: true},
	}
	for _, w := range want {
		found := false
		for _, list := range [][]Note{res.Notes, res.Warnings} {
			for _, n := range list {
				if n.Code == w.Code && n.Pointer == w.Pointer && n.Document == w.Document {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("no %q at %q (Document %v) in notes %+v and warnings %+v", w.Code, w.Pointer, w.Document, res.Notes, res.Warnings)
		}
	}
	for _, n := range res.Notes {
		if n.Code == "reserved-header" || n.Code == "servers-extra" {
			t.Errorf("warning %q among the notes", n.Code)
		}
	}
	res, _ = convertResult(t, v2("basePath: /v1\npaths: {}\n"), Options{})
	if !hasNote(res.Notes, "servers", "/basePath") {
		t.Errorf("no servers note at /basePath: %+v", res.Notes)
	}
	for _, n := range res.Notes {
		if n.Document {
			t.Errorf("conversion note marked Document: %+v", n)
		}
	}
}

// TestConvertResultNoValues checks that no note, warning, blocker or error
// quotes a value of the document or of the service binding.
func TestConvertResultNoValues(t *testing.T) {
	t.Parallel()
	// The marker is only ever a value, never a key.
	const m = "SECRETMARKER"
	src := `openapi: 3.0.3
info: {title: ` + m + `, version: ` + m + `, description: ` + m + `}
servers: [{url: /` + m + `}, {url: /` + m + `2}]
paths:
  /a:
    get:
      description: ` + m + `
      parameters:
        - {name: Accept, in: header, description: ` + m + `, schema: {type: string, default: ` + m + `}}
        - {name: ` + m + `, in: cookie, schema: {type: string, enum: [` + m + `]}}
      requestBody: {description: ` + m + `, content: {application/json: {schema: {type: object, example: ` + m + `}}}}
      responses:
        "200": {description: ` + m + `, content: {application/xml: {schema: {description: ` + m + `}}}}
        "201": {description: ` + m + `, content: {application/pdf: {schema: {type: string, example: ` + m + `}}}}
    post:
      callbacks: {cb: {"{$request.body#/url}": {post: {responses: {"200": {description: ` + m + `}}}}}}
      requestBody: {content: {application/octet-stream: {schema: {type: string, format: binary, description: ` + m + `}}}}
      responses: {"200": {description: ` + m + `}}
components:
  schemas:
    S: {description: ` + m + `, example: ` + m + `}
    T: {type: object, discriminator: {propertyName: ` + m + `}, properties: {k: {type: string, example: ` + m + `}}}
    U: {allOf: [{type: string, description: ` + m + `}]}
    V: {type: string, not: {type: string, enum: [` + m + `]}}
    W: {type: string, nullable: true, default: ` + m + `}
`
	binding := map[string]string{"application/pdf": "text/" + m}
	for _, f := range inFormats(t, src) {
		res, _ := convertResult(t, f.src, Options{ServiceBinding: binding})
		if len(res.Notes) == 0 || len(res.Warnings) == 0 || len(res.Blockers) == 0 {
			t.Errorf("%s: want notes, warnings and blockers: %+v %+v %+v", f.format, res.Notes, res.Warnings, res.Blockers)
		}
		for _, list := range [][]Note{res.Notes, res.Warnings} {
			for _, n := range list {
				if strings.Contains(n.Code+n.Pointer+n.Text, m) {
					t.Errorf("%s: note quotes the document: %+v", f.format, n)
				}
			}
		}
		for _, b := range res.Blockers {
			if strings.Contains(string(b.Code)+b.Pointer, m) {
				t.Errorf("%s: blocker quotes the document: %+v", f.format, b)
			}
		}
	}
	for _, src := range []string{
		"openapi: " + m + "\ninfo: {title: t, version: \"1\"}\npaths: {}\n",
		header30 + "paths: {}\ncomponents:\n  schemas:\n    X: {$ref: '" + m + ".yaml#/X'}\n",
		`{"openapi":"3.0.3","info":{"title":"` + m + `"`,
		header30 + "paths: {}\nx-a: \"" + m + "\xff\"\n",
	} {
		res, err := Convert([]byte(src), Options{ServiceBinding: binding})
		if res != nil || err == nil {
			t.Errorf("want an error alone, got %v %v", res, err)
			continue
		}
		if strings.Contains(err.Error(), m) {
			t.Errorf("error quotes the document: %v", err)
		}
	}
}
