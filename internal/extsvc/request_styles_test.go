package extsvc

import (
	"encoding/json"
	"math/big"
	"strings"
	"testing"
)

// The schemas of the style tests: a list of strings and an object of two
// scalar properties.
const (
	styleList   = "{type: array, items: {type: string}}"
	styleObject = "{type: object, properties: {x: {type: integer}, y: {type: string}}}"
)

func TestRequestPathStyles(t *testing.T) {
	t.Parallel()
	param := func(name, rest, schema string) string {
		return "        - {name: " + name + ", in: path, required: true" + rest + ", schema: " + schema + "}\n"
	}
	src := head + "paths:\n  \"/s/{la}/{lx}/{ma}/{mx}/{mo}/{lo}/{ms}\":\n    get:\n      operationId: getS\n      parameters:\n" +
		param("la", ", style: label", styleList) +
		param("lx", ", style: label, explode: true", styleList) +
		param("ma", ", style: matrix", styleList) +
		param("mx", ", style: matrix, explode: true", styleList) +
		param("mo", ", style: matrix, explode: true", styleObject) +
		param("lo", ", style: label", styleObject) +
		param("ms", ", style: matrix", "{type: string}") +
		"      responses: " + okText + "\n"
	m := buildDoc(t, reg(), src)
	o := op(t, m, "getS")
	obj := map[string]any{"y": "r", "x": json.Number("1")}
	in := func(change map[string]any) map[string]any {
		out := map[string]any{"la": []any{"x", "y"}, "lx": []any{"x", "y"}, "ma": []any{"x", "y"}, "mx": []any{"x", "y"},
			"mo": obj, "lo": obj, "ms": "v w"}
		for k, v := range change {
			out[k] = v
		}
		return out
	}
	want := "/s/.x,y/.x.y/;ma=x,y/;mx=x;mx=y/;x=1;y=r/.x,1,y,r/;ms=v%20w"
	if got := build(t, m, o, in(nil)).Path; got != want {
		t.Errorf("path\n got %q\nwant %q", got, want)
	}
	// An empty value is refused in every style, matrix included.
	for _, c := range []struct {
		name  string
		value any
	}{
		{"ms", ""}, {"ma", []any{}}, {"mx", []any{}}, {"mo", map[string]any{}}, {"la", []any{}}, {"lo", map[string]any{}},
		{"ma", []any{""}},
	} {
		_, err := BuildRequest(m, &o, in(map[string]any{c.name: c.value}))
		paramErr(t, "empty "+c.name, err, c.name)
	}
}

func TestRequestHeaderObjects(t *testing.T) {
	t.Parallel()
	src := head + "paths:\n  /hh:\n    get:\n      operationId: getHH\n      parameters:\n" +
		"        - {name: X-Obj, in: header, schema: " + styleObject + "}\n" +
		"        - {name: X-Objx, in: header, explode: true, schema: " + styleObject + "}\n" +
		"      responses: " + okText + "\n"
	m := buildDoc(t, reg(), src)
	o := op(t, m, "getHH")
	obj := map[string]any{"y": "r s", "x": json.Number("1")}
	req := build(t, m, o, map[string]any{
		input(t, o, "X-Obj", "header").FlowName: obj, input(t, o, "X-Objx", "header").FlowName: obj,
	})
	if req.Header.Get("X-Obj") != "x,1,y,r s" || req.Header.Get("X-Objx") != "x=1,y=r s" {
		t.Errorf("headers %q", req.Header)
	}
	flow := input(t, o, "X-Obj", "header").FlowName
	_, err := BuildRequest(m, &o, map[string]any{flow: map[string]any{"y": "a\r\n" + reqMarker}})
	paramErr(t, "object with CRLF", err, flow, reqMarker)
}

func TestRequestFormStyles(t *testing.T) {
	t.Parallel()
	src := head + "paths:\n  /f:\n    post:\n      operationId: postF\n      requestBody:\n        content:\n" +
		"          application/x-www-form-urlencoded:\n" +
		"            schema: {type: object, properties: {sp: " + styleList + ", dp: " + styleObject + ", fo: " + styleObject + "}}\n" +
		"            encoding: {sp: {style: spaceDelimited, explode: false}, dp: {style: deepObject, explode: true}}\n" +
		"      responses: " + okText + "\n"
	m := buildDoc(t, reg(), src)
	o := op(t, m, "postF")
	req := build(t, m, o, map[string]any{
		"sp": []any{"a", "b"}, "dp": map[string]any{"y": "r s", "x": json.Number("1")},
		"fo": map[string]any{"y": "q", "x": json.Number("2")},
	})
	if string(req.Body) != "sp=a+b&dp[x]=1&dp[y]=r+s&x=2&y=q" {
		t.Errorf("form body %s", req.Body)
	}
	if got := req.Header.Get("Content-Type"); got != "application/x-www-form-urlencoded" {
		t.Errorf("form Content-Type %q", got)
	}
	if req := build(t, m, o, map[string]any{}); req.Body != nil || req.Header.Get("Content-Type") != "" {
		t.Errorf("empty form: %q %q", req.Body, req.Header)
	}
}

func TestRequestRatNumbers(t *testing.T) {
	t.Parallel()
	tiny := new(big.Rat).SetFrac(big.NewInt(1), new(big.Int).Mul(big.NewInt(3), new(big.Int).Exp(big.NewInt(10), big.NewInt(19), nil)))
	for _, c := range []struct {
		label string
		r     *big.Rat
		want  string
	}{
		{"5 - tiny", new(big.Rat).Sub(big.NewRat(5, 1), tiny), "5"},
		{"-tiny", new(big.Rat).Neg(tiny), "0"},
		{"tiny", tiny, "0"},
		{"one third", big.NewRat(1, 3), "0.333333333333333333"},
		{"minus two thirds", big.NewRat(-2, 3), "-0.666666666666666667"},
		{"exact", big.NewRat(-5, 8), "-0.625"},
		{"integer", big.NewRat(12, 1), "12"},
	} {
		got, ok := numberText(c.r)
		if !ok || got != c.want || !jsonNumber.MatchString(got) {
			t.Errorf("%s: %q %t, want %q", c.label, got, ok, c.want)
		}
	}
}

// nestedList returns n nested lists, the innermost empty.
func nestedList(n int) any {
	var v any = []any{}
	for i := 1; i < n; i++ {
		v = []any{v}
	}
	return v
}

// TestRequestBodyDepth checks that a request body may nest 64 levels, the
// body itself level 1, and is refused at 65, as MapResponse counts.
func TestRequestBodyDepth(t *testing.T) {
	t.Parallel()
	m := buildDoc(t, reg(), bodyDoc)
	order := op(t, m, "postOrder")
	// The order is level 1; its map field member x adds n levels.
	body := func(n int) map[string]any {
		return map[string]any{"id": json.Number("1"), "memo": reqMarker, "x": nestedList(n)}
	}
	req := build(t, m, order, map[string]any{"body": body(63)})
	if want := strings.Repeat("[", 63) + strings.Repeat("]", 63); !strings.Contains(string(req.Body), want) {
		t.Errorf("64 levels: body %.80s", req.Body)
	}
	_, err := BuildRequest(m, &order, map[string]any{"body": body(64)})
	paramErr(t, "65 levels", err, "body", reqMarker)

	// The same levels through an object that marshals itself.
	raw := func(n int) json.RawMessage {
		return json.RawMessage(`{"id":1,"memo":"` + reqMarker + `","x":` + strings.Repeat("[", n) + strings.Repeat("]", n) + `}`)
	}
	build(t, m, order, map[string]any{"body": raw(63)})
	_, err = BuildRequest(m, &order, map[string]any{"body": raw(64)})
	paramErr(t, "65 levels marshaled", err, "body", reqMarker)
}
