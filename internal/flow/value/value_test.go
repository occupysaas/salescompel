package value

import (
	"encoding/json"
	"testing"
	"time"
)

var str = Type{Kind: KString}
var number = Type{Kind: KNumber, Scale: 2}

func checkCompare(t *testing.T, op string, l, r Value, want bool) {
	t.Helper()
	got, err := Compare(op, l, r)
	if err != nil || got != want {
		t.Fatalf("%s = %v, %v; want %v", op, got, err, want)
	}
}

func TestNullDistinctFromEmpty(t *testing.T) {
	checkCompare(t, "IsNull", Text(""), Bool(true), false)
	checkCompare(t, "EqualTo", Text(""), Text(""), true)
	checkCompare(t, "IsNull", Null(str), Bool(true), true)
	if Null(str).Text(str) != "" {
		t.Fatal("null text")
	}
}

func TestAddOnNull(t *testing.T) {
	for _, tc := range []struct {
		typ     Type
		operand Value
	}{{number, Num("1")}, {str, Text("x")}} {
		got, err := Assign("Add", Null(tc.typ), tc.operand)
		if err != nil {
			t.Fatal(err)
		}
		checkCompare(t, "EqualTo", got, tc.operand, true)
	}
}

// P67_Probe loops while an unset counter is LessThan loops (observations 5, 7 and 13).
func TestNullNumberOrdersAsZero(t *testing.T) {
	checkCompare(t, "LessThan", Null(number), Num("60"), true)
	checkCompare(t, "GreaterThan", Num("1"), Null(number), true)
	checkCompare(t, "GreaterThanOrEqualTo", Null(number), Num("0"), true)
	checkCompare(t, "LessThan", Null(str), Text("a"), false)
}

func TestScaleOnWireAndText(t *testing.T) {
	v := Num("1.234")
	if v.Wire(number) != json.Number("1.23") || v.Text(number) != "1.23" {
		t.Fatal(v.Wire(number), v.Text(number))
	}
	sum, err := Assign("Add", v, Num("2.5"))
	if err != nil || sum.Wire(number) != json.Number("3.73") {
		t.Fatal(sum, err)
	}
	checkCompare(t, "EqualTo", sum, Num("3.734"), true)
	checkCompare(t, "EqualTo", v, Num("1.234"), true)
	if Num("-9007199254740993.005").Text(number) != "-9007199254740993.01" {
		t.Fatal("negative half tie")
	}
}

func TestFromJSONTypes(t *testing.T) {
	for raw, kind := range map[string]string{`"abc"`: "String", `"4.5"`: "String", "true": "Boolean", "{}": "Object", "[]": "Array"} {
		_, err := FromJSON(number, "inN", json.RawMessage(raw))
		if err == nil || err.Message != `The input parameter "inN" can't accept values of type `+kind+"." {
			t.Fatal(raw, err)
		}
	}
	for raw, want := range map[string]Value{"null": Null(number), "1.5": Num("1.5")} {
		got, err := FromJSON(number, "inN", json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		checkCompare(t, "EqualTo", got, want, true)
	}
}
func words(v ...string) Value {
	items := make([]Value, len(v))
	for i, s := range v {
		items[i] = Text(s)
	}
	return List(str, items)
}

func TestCompareOperators(t *testing.T) {
	for _, tc := range []struct {
		op   string
		l, r Value
		want bool
	}{
		{"EqualTo", Num("1.0"), Num("1"), true}, {"NotEqualTo", Text("a"), Text("b"), true},
		{"GreaterThan", Num("10"), Num("2"), true}, {"LessThan", Num("2"), Num("10"), true},
		{"GreaterThanOrEqualTo", Num("2"), Num("2"), true}, {"LessThanOrEqualTo", Num("2"), Num("2"), true},
		{"StartsWith", Text("abcd"), Text("ab"), true}, {"EndsWith", Text("abcd"), Text("bc"), false},
		{"Contains", Text("abcd"), Text("bc"), true}, {"IsNull", Bool(false), Bool(false), true},
		{"In", Text("b"), words("a", "b"), true}, {"NotIn", Text("b"), words("a"), true},
		{"IsBlank", Text(""), Bool(true), true}, {"IsEmpty", words(), Bool(true), true},
	} {
		t.Run(tc.op, func(t *testing.T) { checkCompare(t, tc.op, tc.l, tc.r, tc.want) })
	}
	if _, err := Compare("IsChanged", Text("a"), Text("b")); err == nil {
		t.Fatal("unsupported operator")
	}
}
func TestAssignOperators(t *testing.T) {
	base := words("a", "b", "b", "c")
	for _, tc := range []struct {
		op         string
		l, r, want Value
	}{
		{"Assign", Text("a"), Text("b"), Text("b")}, {"Add", Num("2"), Num("3"), Num("5")}, {"Subtract", Num("2"), Num("3"), Num("-1")},
		{"AddItem", base, Text("d"), words("a", "b", "b", "c", "d")}, {"AddAtStart", base, Text("d"), words("d", "a", "b", "b", "c")},
		{"RemoveFirst", base, Text("b"), words("a", "b", "c")}, {"RemoveAll", base, Text("b"), words("a", "c")},
		{"RemoveAfterFirst", base, Text("b"), words("a", "b")}, {"RemoveBeforeFirst", base, Text("b"), words("b", "b", "c")},
		{"RemovePosition", base, Num("1"), words("b", "b", "c")}, {"RemoveUncommon", base, words("c", "b"), words("b", "b", "c")},
		{"AssignCount", Null(number), base, Num("4")},
	} {
		t.Run(tc.op, func(t *testing.T) {
			got, err := Assign(tc.op, tc.l, tc.r)
			if err != nil {
				t.Fatal(err)
			}
			checkCompare(t, "EqualTo", got, tc.want, true)
			if got.Size() != tc.want.Size() {
				t.Fatalf("size = %d, want %d", got.Size(), tc.want.Size())
			}
		})
	}
	if _, err := Assign("Equals", Text("a"), Text("b")); err == nil {
		t.Fatal("unsupported operator")
	}
}

func TestOwnedCollectionGrowth(t *testing.T) {
	const n = 4096
	item := Rec("Account", map[string]any{"Name": "example"})
	for _, op := range []string{"AddItem", "AddAtStart"} {
		list := List(item.Type(), nil)
		baseSize := list.Size()
		copied := 0
		for i := 0; i < n; i++ {
			before := list
			var err error
			list, err = AssignOwned(op, list, item)
			if err != nil {
				t.Fatal(err)
			}
			if i > 0 {
				pos := 0
				if op == "AddAtStart" {
					pos = 1
				}
				if &before.items()[0] != &list.items()[pos] {
					copied += i
				}
			}
			if list.Size() != baseSize+(i+1)*item.Size() {
				t.Fatalf("%s: incorrect size after %d items", op, i+1)
			}
		}
		if copied > 8*n {
			t.Fatalf("%s copied %d existing items growing to %d", op, copied, n)
		}
		snapshot, err := AssignOwned("Assign", Null(list.Type()), list)
		if err != nil {
			t.Fatal(err)
		}
		_, err = AssignOwned("RemovePosition", list, Num("1"))
		if err != nil || snapshot.Item(0).IsNull() {
			t.Fatal("assignment shared collection storage", err)
		}
	}
}

func TestCollectionMembershipFilter(t *testing.T) {
	instant := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ match, equivalent, other Value }{
		{Text("Σ"), Text("σ"), Text("")},
		{Num("1.0"), Num("1"), Num("1.01")},
		{Bool(false), Bool(false), Bool(true)},
		{Value{Type{Kind: KPicklist}, "Open"}, Text("OPEN"), Text("Closed")},
		{Value{Type{Kind: KCurrency}, Num("1.00").data}, Num("1"), Num("1.01")},
		{DateTime(instant), DateTime(instant.In(time.FixedZone("offset", 3600))), DateTime(instant.Add(time.Nanosecond))},
		{Rec("Account", map[string]any{"Name": "x"}), Rec("Account", map[string]any{"Name": "x"}), Rec("Account", map[string]any{"Name": "y"})},
		{Date("2026-12-16"), Date("2026-12-16"), Date("2026-12-17")},
	} {
		typ := tc.match.Type()
		null := Null(typ)
		target := List(typ, []Value{tc.match, tc.other, null, tc.match})
		operand := List(typ, []Value{null, tc.equivalent})
		for op, want := range map[string][]Value{
			"RemoveUncommon": {tc.match, null, tc.match},
			"RemoveAll":      {tc.other},
		} {
			got, err := Assign(op, target, operand)
			if err != nil {
				t.Fatal(err)
			}
			checkCompare(t, "EqualTo", got, List(typ, want), true)
		}
	}
}
