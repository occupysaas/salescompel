package extsvc

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// A flow matches names ignoring case, so names of one object or one operation
// that are equal ignoring case are refused when the registration is stored,
// not by a flow that has already called out.
func TestModelNameClashes(t *testing.T) {
	t.Parallel()
	object := func(props string) string {
		return head + "paths: {}\ncomponents: {schemas: {Pet: {type: object, properties: {" + props + "}}}}\n"
	}
	operation := func(params, body string) string {
		return head + "paths:\n  /x/{id}:\n    post:\n      operationId: send\n      parameters: [" + params + "]\n" + body +
			"      responses: " + okText + "\n"
	}
	const (
		str    = "schema: {type: string}"
		pathID = "{name: id, in: path, required: true, " + str + "}"
		text   = "      requestBody: {content: {text/plain: {" + str + "}}}\n"
	)
	form := func(props string) string {
		return "      requestBody: {content: {application/x-www-form-urlencoded: {schema: {type: object, properties: {" + props + "}}}}}\n"
	}
	for _, tc := range []struct{ name, src, want string }{
		{"properties by case", object("id: {type: string}, ID: {type: string}"), "property-name /components/schemas/Pet/properties/ID"},
		{"distinct properties", object("id: {type: string}, id2: {type: string}"), ""},
		{"path and query", operation(pathID+", {name: id, in: query, "+str+"}", ""), "input-name /paths/~1x~1{id}/post/parameters/1"},
		{"query by case", operation(pathID+", {name: q, in: query, "+str+"}, {name: Q, in: query, "+str+"}", ""), "input-name /paths/~1x~1{id}/post/parameters/2"},
		{"query and body", operation(pathID+", {name: body, in: query, "+str+"}", text), "input-name /paths/~1x~1{id}/post/requestBody"},
		{"path and form", operation(pathID, form("ID: {type: string}")),
			"input-name /paths/~1x~1{id}/post/requestBody/content/application~1x-www-form-urlencoded/schema/properties/ID"},
		{"distinct inputs", operation(pathID+", {name: q, in: query, "+str+"}", text), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, blockers, err := Build(reg(), convertResult(t, tc.src, nil).Document)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, b := range blockers {
				got = append(got, string(b.Code)+" "+b.Pointer)
			}
			if strings.Join(got, "; ") != tc.want {
				t.Errorf("blockers %q, want %q", got, tc.want)
			}
		})
	}
}

// An object's default and a form's encoding hold as many keys as its
// properties: each is looked up, not scanned, so a document at the size limit
// doesn't take time that grows with the square of its properties.
func TestModelManyProperties(t *testing.T) {
	t.Parallel()
	n, timed := 500, os.Getenv("TIMING_TESTS") == "1"
	if timed {
		n = 80_000
	}
	var props, defaults, encoding strings.Builder
	for i := range n {
		sep := ","
		if i == 0 {
			sep = ""
		}
		fmt.Fprintf(&props, `%s"p%d":{"type":"string"}`, sep, i)
		fmt.Fprintf(&defaults, `%s"p%d":"d%d"`, sep, i, i)
		fmt.Fprintf(&encoding, `%s"p%d":{"style":"pipeDelimited"}`, sep, i)
	}
	doc := `{"openapi":"3.2.0","paths":{"/x":{"post":{"operationId":"send","requestBody":{"content":{"application/x-www-form-urlencoded":{"schema":{"$ref":"#/components/schemas/Big"},"encoding":{` +
		encoding.String() + `}}}}}}},"components":{"schemas":{"Big":{"type":"object","properties":{` + props.String() + `},"default":{` + defaults.String() + `}}}}}`
	start := time.Now()
	m, blockers, err := Build(reg(), []byte(doc))
	if took := time.Since(start); timed && took > 5*time.Second {
		t.Errorf("%d properties took %v", n, took)
	}
	if err != nil || len(blockers) > 0 || len(m.Operations[0].Inputs) != n || len(typ(t, m, prefix+"Big").Fields) != n {
		t.Fatalf("%v, %d blockers", err, len(blockers))
	}
	last := n - 1
	if in := m.Operations[0].Inputs[last]; in.Style != "pipeDelimited" {
		t.Errorf("the last input's style is %q", in.Style)
	}
	if f := m.Types[prefix+"Big"].Fields[last]; f.Default != fmt.Sprintf("d%d", last) {
		t.Errorf("the last field's default is %v", f.Default)
	}
}
