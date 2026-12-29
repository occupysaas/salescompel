package extsvc

import (
	"strings"
	"testing"

	"salescompel/internal/openapi"
)

// TestModelConvertedDepth builds a 2.0 document at the depth limit whose body
// parameter schema conversion moves one level deeper, under requestBody,
// content and a media type: Build must still read the converted document.
func TestModelConvertedDepth(t *testing.T) {
	t.Parallel()
	lim := openapi.DefaultLimits()
	// root, paths, /a, post, parameters, the parameter and its schema are
	// depths 1 to 7; each nested items map adds one.
	nested := lim.Depth - 7
	schema := `{"type":"string"}`
	for range nested {
		schema = `{"type":"array","items":` + schema + `}`
	}
	src := `{"swagger":"2.0","info":{"title":"t","version":"1"},"paths":{"/a":{"post":{` +
		`"operationId":"deep","consumes":["application/json"],` +
		`"parameters":[{"in":"body","name":"b","schema":` + schema + `}],` +
		`"responses":{"200":{"description":"ok"}}}}}}`
	res, err := openapi.Convert([]byte(src), openapi.Options{})
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if strings.Count(string(res.Document), "{") <= lim.Depth {
		t.Fatalf("the converted document is not deeper than the source")
	}
	m, _, err := Build(Registration{Name: "Deep", SourceVersion: res.SourceVersion}, res.Document)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(m.Operations) != 1 || m.Operations[0].Name != "deep" {
		t.Fatalf("operations: %+v", m.Operations)
	}
}
