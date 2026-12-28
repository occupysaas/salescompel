package value

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

var (
	orderType   = Type{Kind: KApex, Object: "Order"}
	addressType = Type{Kind: KApex, Object: "Address"}
	linesType   = Type{Kind: KApex, Object: "Line", Collection: true}
)

var apexTestClasses = map[string]*ApexClass{
	"Order": {Name: "Order", Fields: []ApexField{
		{Name: "id", Wire: "id", Type: Type{Kind: KString}},
		{Name: "total", Wire: "total", Type: Type{Kind: KNumber, Scale: 2}},
		{Name: "paid", Wire: "paid", Type: Type{Kind: KBoolean}},
		{Name: "placedOn", Wire: "placed_on", Type: Type{Kind: KDate}},
		{Name: "shipTo", Wire: "ship-to", Type: addressType},
		{Name: "lines", Wire: "lines", Type: linesType},
		{Name: "tags", Wire: "tags", Type: Type{Kind: KString, Collection: true}},
		{Name: "properties", Map: true},
	}},
	"Address": {Name: "Address", Fields: []ApexField{{Name: "city", Wire: "city", Type: Type{Kind: KString}}}},
	"Line": {Name: "Line", Fields: []ApexField{
		{Name: "sku", Wire: "sku", Type: Type{Kind: KString}},
		{Name: "qty", Wire: "qty", Type: Type{Kind: KNumber}},
	}},
}

func apexLookup(name string) (*ApexClass, bool) {
	c, ok := apexTestClasses[name]
	return c, ok
}

// orderDoc holds unknown properties: "zip" in a class without a map field is
// dropped, "note" and "other" fill the Order's map field as they came.
const orderDoc = `{"id":"A-1","total":12.50,"paid":true,"placed_on":"2026-12-26",` +
	`"ship-to":{"city":"Paris","zip":"75001"},"lines":[{"sku":"x","qty":2},null],"tags":["a","b"],` +
	`"note": {"b": 1, "a":[1,2.50]}, "other" :"<&>"}`

const orderExtra = `{"note":{"b": 1, "a":[1,2.50]},"other":"<&>"}`

func mustWire(t *testing.T, typ Type, doc string) Value {
	t.Helper()
	v, err := FromWire(typ, apexLookup, json.RawMessage(doc))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func mapExtra(v Value) json.RawMessage {
	a, _ := v.data.(*apexValue)
	if a == nil {
		return nil
	}
	for _, f := range a.fields {
		if f.isMap {
			return f.extra
		}
	}
	return nil
}

func wireJSON(t *testing.T, v Value) string {
	t.Helper()
	raw, err := json.Marshal(v.Wire(v.Type()))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// decodeNumbers decodes JSON as a callout response is decoded, numbers as json.Number.
func decodeNumbers(t *testing.T, doc string) any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(doc))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func mustEncode(t *testing.T, v Value) []byte {
	t.Helper()
	raw, err := v.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestApexEncodeRoundTrip(t *testing.T) {
	t.Parallel()
	order := mustWire(t, orderType, orderDoc)
	empty, err := NewApex(apexTestClasses["Order"])
	if err != nil {
		t.Fatal(err)
	}
	built, err := empty.WithMember("shipTo", mustWire(t, addressType, `{"city":"Lyon"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		v     Value
		extra string
	}{
		{"full order with map field", order, orderExtra},
		{"all fields null", empty, ""},
		{"nested value set", built, ""},
		{"collection with a null item", List(orderType, []Value{order, Null(orderType), empty}), ""},
		{"collection of nested classes", mustWire(t, linesType, `[{"sku":"x","qty":1.5},{}]`), ""},
		{"null value", Null(orderType), ""},
		{"null collection", Null(linesType), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			raw := mustEncode(t, tc.v)
			got, err := Decode(raw)
			if err != nil {
				t.Fatalf("decode %s: %v", raw, err)
			}
			if got.Type() != tc.v.Type() || got.IsNull() != tc.v.IsNull() || got.Size() != tc.v.Size() {
				t.Fatalf("got %v null=%v size=%d, want %v null=%v size=%d",
					got.Type(), got.IsNull(), got.Size(), tc.v.Type(), tc.v.IsNull(), tc.v.Size())
			}
			if again := mustEncode(t, got); !bytes.Equal(again, raw) {
				t.Fatalf("re-encoded %s, want %s", again, raw)
			}
			if w, g := wireJSON(t, tc.v), wireJSON(t, got); w != g {
				t.Fatalf("wire %s, want %s", g, w)
			}
			if tc.extra != "" && string(mapExtra(got)) != tc.extra {
				t.Fatalf("map field %s, want %s", mapExtra(got), tc.extra)
			}
		})
	}
	if string(mapExtra(order)) != orderExtra {
		t.Fatalf("map field %s, want %s", mapExtra(order), orderExtra)
	}
}

func TestApexDecodeRefusesDamage(t *testing.T) {
	t.Parallel()
	stored := func(object, fields string) string {
		return fmt.Sprintf(`{"Type":{"Kind":%d,"Collection":false,"Object":%q,"Scale":0},"Data":[%s]}`, KApex, object, fields)
	}
	id := `{"Name":"id","Wire":"id","Value":{"Type":{"Kind":0,"Collection":false,"Object":"","Scale":0},"Data":"x"}}`
	extra := func(s string) string {
		return `{"Name":"properties","Map":true,"Extra":"` + base64.StdEncoding.EncodeToString([]byte(s)) + `"}`
	}
	if _, err := Decode([]byte(stored("Order", id+","+extra(`{"a":1}`)))); err != nil {
		t.Fatalf("valid stored value refused: %v", err)
	}
	for _, tc := range []struct{ name, raw string }{
		{"no class name", stored("", id)},
		{"declared field without value", stored("Order", `{"Name":"id","Wire":"id"}`)},
		{"empty field name", stored("Order", `{"Name":"","Map":true}`)},
		{"map field not an object", stored("Order", extra(`[1]`))},
		{"map field not JSON", stored("Order", extra(`{"a":`))},
		{"two map fields", stored("Order", extra(`{}`)+","+extra(`{}`))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := Decode([]byte(tc.raw)); err == nil {
				t.Fatalf("accepted %s", tc.raw)
			}
		})
	}
}

func TestApexWireRoundTrip(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		typ      Type
		doc, out string
	}{
		{"order", orderType, orderDoc, `{"id":"A-1","total":12.5,"paid":true,"placed_on":"2026-12-26",` +
			`"ship-to":{"city":"Paris"},"lines":[{"sku":"x","qty":2},null],"tags":["a","b"],` +
			`"note":{"b":1,"a":[1,2.50]},"other":"\u003c\u0026\u003e"}`},
		{"nulls and no map members", orderType, `{"id":null,"ship-to":null}`,
			`{"id":null,"total":null,"paid":null,"placed_on":null,"ship-to":null,"lines":null,"tags":null}`},
		{"unknown properties ignored", addressType, `{"zip":"1","city":"Rome","country":{"code":"IT"}}`, `{"city":"Rome"}`},
		{"collection", linesType, `[{"qty":3,"sku":"y","extra":true},null]`, `[{"sku":"y","qty":3},null]`},
		{"null", orderType, `null`, `null`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			first := wireJSON(t, mustWire(t, tc.typ, tc.doc))
			if first != tc.out {
				t.Fatalf("wire %s, want %s", first, tc.out)
			}
			if again := wireJSON(t, mustWire(t, tc.typ, first)); again != first {
				t.Fatalf("second round %s, want %s", again, first)
			}
			v, err := FromWire(tc.typ, apexLookup, decodeNumbers(t, first))
			if err != nil {
				t.Fatal(err)
			}
			// Decoded JSON has no member order, so compare decoded documents.
			if got, want := decodeNumbers(t, wireJSON(t, v)), decodeNumbers(t, first); !reflect.DeepEqual(got, want) {
				t.Fatalf("from decoded JSON %v, want %v", got, want)
			}
		})
	}
}

func TestApexSize(t *testing.T) {
	t.Parallel()
	bare := mustWire(t, orderType, `{"id":"A-1"}`)
	withLines := mustWire(t, orderType, `{"id":"A-1","lines":[{"sku":"x","qty":2},{"sku":"y","qty":3}]}`)
	lines := mustWire(t, linesType, `[{"sku":"x","qty":2},{"sku":"y","qty":3}]`)
	withMap := mustWire(t, orderType, `{"id":"A-1","note":"0123456789"}`)
	empty, err := NewApex(apexTestClasses["Order"])
	if err != nil {
		t.Fatal(err)
	}
	built, err := empty.WithMember("id", Text("A-1"))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Decode(mustEncode(t, withMap))
	if err != nil {
		t.Fatal(err)
	}
	if withLines.Size() <= bare.Size()+2*valueSlotSize {
		t.Fatalf("a nested collection of two values adds %d bytes", withLines.Size()-bare.Size())
	}
	for _, tc := range []struct {
		name      string
		got, want int
	}{
		{"nested collection counted", withLines.Size() - bare.Size(), lines.Size() - Null(linesType).Size()},
		{"map field by its bytes", withMap.Size() - bare.Size(), len(`{"note":"0123456789"}`)},
		{"set field counted", built.Size(), bare.Size()},
		{"decoded keeps size", decoded.Size(), withMap.Size()},
		{"collection of values", List(orderType, []Value{bare, withMap}).Size(), valueSlotSize + bare.Size() + withMap.Size()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.got != tc.want {
				t.Fatalf("got %d, want %d", tc.got, tc.want)
			}
		})
	}
}

func TestApexWireMismatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, doc, path, kind string
		typ                   Type
	}{
		{"scalar field", `{"id":12345}`, "id", "Number", orderType},
		{"boolean field", `{"paid":"MARKER"}`, "paid", "String", orderType},
		{"date field", `{"placed_on":"MARKER-day"}`, "placed_on", "String", orderType},
		{"nested field", `{"ship-to":{"city":["MARKER"]}}`, "ship-to.city", "Array", orderType},
		{"collection item field", `{"lines":[{"sku":"a"},{"sku":"b"},{"qty":"MARKER-7"}]}`, "lines[2].qty", "String", orderType},
		{"object for a collection", `{"lines":{"sku":"MARKER"}}`, "lines", "Object", orderType},
		{"item of a text collection", `{"tags":["a",{"MARKER":1}]}`, "tags[1]", "Object", orderType},
		{"top-level item", `[{"sku":"MARKER"},"MARKER"]`, "[1]", "String", linesType},
		{"the value itself", `"MARKER"`, "", "String", orderType},
		{"not JSON", `{"id":"MARKER"`, "", "", orderType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inputs := []any{json.RawMessage(tc.doc)}
			if json.Valid([]byte(tc.doc)) {
				inputs = append(inputs, decodeNumbers(t, tc.doc))
			}
			for _, in := range inputs {
				v, err := FromWire(tc.typ, apexLookup, in)
				var we *WireError
				if !errors.As(err, &we) || we.Path != tc.path || we.Kind != tc.kind {
					t.Fatalf("%T: got %v (%#v), want path %q kind %q", in, err, we, tc.path, tc.kind)
				}
				if strings.Contains(err.Error(), "MARKER") || strings.Contains(err.Error(), "12345") {
					t.Fatalf("error quotes the value: %v", err)
				}
				if tc.path != "" && !strings.Contains(err.Error(), tc.path) {
					t.Fatalf("error doesn't name the field: %v", err)
				}
				if !v.IsNull() {
					t.Fatal("refused value isn't null")
				}
			}
		})
	}
	if _, err := FromWire(Type{Kind: KApex, Object: "Missing"}, apexLookup, json.RawMessage(`{}`)); err == nil {
		t.Fatal("unknown class accepted")
	}
}

func TestApexMembers(t *testing.T) {
	t.Parallel()
	order := mustWire(t, orderType, orderDoc)
	before := mustEncode(t, order)
	if id, ok := order.Member("ID"); !ok || id.Text(id.Type()) != "A-1" {
		t.Fatalf("Member ignoring case: %v %v", id, ok)
	}
	for _, name := range []string{"properties", "zip", "note", "ship-to"} {
		if _, ok := order.Member(name); ok {
			t.Fatalf("Member(%q) found", name)
		}
	}
	if _, ok := Null(orderType).Member("id"); ok {
		t.Fatal("Member of a null value found")
	}
	moved, err := order.WithMember("shipTo", mustWire(t, addressType, `{"city":"Lyon"}`))
	if err != nil {
		t.Fatal(err)
	}
	ship, _ := moved.Member("shipTo")
	if city, ok := ship.Member("city"); !ok || city.Text(city.Type()) != "Lyon" {
		t.Fatalf("nested member %v %v", city, ok)
	}
	if string(mapExtra(moved)) != orderExtra {
		t.Fatalf("map field lost: %s", mapExtra(moved))
	}
	tags := words("a", "b")
	tagged, err := order.WithMember("tags", tags)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AssignOwned("RemovePosition", tags, Num("1")); err != nil {
		t.Fatal(err)
	}
	if got, _ := tagged.Member("tags"); got.Len() != 2 || got.Item(0).Text(str) != "a" {
		t.Fatal("stored collection shares the operand's storage")
	}
	line := mustWire(t, linesType, `[{"sku":"x"}]`).Item(0)
	for name, tc := range map[string]struct {
		field string
		x     Value
	}{
		"wrong class":  {"shipTo", line},
		"wrong kind":   {"total", Bool(true)},
		"map field":    {"properties", Text("x")},
		"unknown":      {"zip", Text("x")},
		"single, list": {"shipTo", List(addressType, nil)},
	} {
		if _, err := order.WithMember(tc.field, tc.x); err == nil {
			t.Fatalf("%s: WithMember accepted", name)
		}
	}
	if _, err := Null(orderType).WithMember("id", Text("x")); err == nil {
		t.Fatal("WithMember on a null value")
	}
	if !bytes.Equal(mustEncode(t, order), before) {
		t.Fatal("WithMember changed the original")
	}
	if _, err := Assign("Assign", Null(orderType), line); err == nil {
		t.Fatal("assigned a value of another class")
	}
	if !(Type{Kind: KApex, Object: "order"}).Accepts(orderType) || addressType.Accepts(orderType) ||
		orderType.Accepts(Type{Kind: KRecord, Object: "Order"}) {
		t.Fatal("Accepts on Apex-defined types")
	}
	if text := order.Text(orderType); !strings.HasPrefix(text, `{"id":"A-1",`) || order.Param() != nil {
		t.Fatalf("Text %s, Param %v", text, order.Param())
	}
}

func TestNewApexRefusesClass(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]*ApexClass{
		"two map fields": {Name: "C", Fields: []ApexField{{Name: "a", Map: true}, {Name: "b", Map: true}}},
		"repeated name":  {Name: "C", Fields: []ApexField{{Name: "a", Type: str}, {Name: "A", Type: str}}},
		"repeated wire":  {Name: "C", Fields: []ApexField{{Name: "a", Wire: "x", Type: str}, {Name: "b", Wire: "x", Type: str}}},
		"empty name":     {Name: "C", Fields: []ApexField{{Wire: "x", Type: str}}},
		"nested no name": {Name: "C", Fields: []ApexField{{Name: "a", Type: Type{Kind: KApex}}}},
		"no class name":  {Fields: []ApexField{{Name: "a", Type: str}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := NewApex(c); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}
