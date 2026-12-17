package value

import (
	"encoding/json"
	"testing"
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
		})
	}
	if _, err := Assign("Equals", Text("a"), Text("b")); err == nil {
		t.Fatal("unsupported operator")
	}
}
