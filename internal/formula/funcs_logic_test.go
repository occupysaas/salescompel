package formula

import (
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

type functionCase struct {
	ID, Source, Type, Blanks, TZ string
	Scale                        int
	Inputs, Parent               map[string]any
	Formulas                     map[string]struct{ Source string }
	Want                         struct {
		Value any
		Error bool
	}
}

type functionResolver struct {
	rootResolver
	c functionCase
}

func (r *functionResolver) Zone() string {
	if r.c.TZ == "" {
		return r.rootResolver.Zone()
	}
	return r.Arg(r.c.TZ) + "::text"
}
func (r *functionResolver) Now() string { return r.Arg("2026-03-08T09:30:00Z") + "::timestamptz" }

func (r *functionResolver) Column(path []metadata.Field, f metadata.Field) (string, error) {
	inputs := r.c.Inputs
	if len(path) > 0 {
		inputs = r.c.Parent
	}
	return r.Arg(inputs[f.Name]) + "::" + scalarTypes[fieldTypes[f.Kind()]], nil
}

func testFunctionCorpus(t *testing.T, group, ids string) {
	t.Run(group, func(t *testing.T) {
		tx, _, snap := newProbeTenant(t)
		data, err := os.ReadFile("testdata/corpus/" + group + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var cases []functionCase
		if err = json.Unmarshal(data, &cases); err != nil {
			t.Fatal(err)
		}
		byID := map[string]functionCase{}
		for _, c := range cases {
			byID[c.ID] = c
		}
		selected := strings.Fields(ids)
		if ids == "*" {
			selected = nil
			for _, c := range cases {
				selected = append(selected, c.ID)
			}
		}
		for _, id := range selected {
			c, ok := byID[id]
			if !ok {
				t.Fatalf("missing corpus case %s", id)
			}
			t.Run(c.ID, func(t *testing.T) {
				switch c.ID {
				case "text-len-emoji", "text-left-emoji", "text-mid-emoji", "text-right-emoji-literal", "text-find-in-literal-emoji", "text-len-emoji-upper":
					t.Skip("G60-07")
				case "math-text-div-third", "math-text-div-twothirds", "math-text-div-num-typ":
					t.Skip("G60-08")
				}
				typ := map[string]Type{"Number": TNumber, "Text": TText, "Checkbox": TBool, "Date": TDate, "DateTime": TDateTime, "Currency": TNumber, "Percent": TNumber}[c.Type]
				blanks := BlankAsZero
				if c.Blanks == "BlankAsBlank" {
					blanks = BlankAsBlank
				}
				checked, p := Compile(snap, probeObject, c.Source, Options{Type: typ, Blanks: blanks, Formula: func(object, field string) (Definition, bool) {
					d, ok := c.Formulas[field]
					return Definition{Source: d.Source, Type: TNumber, Blanks: BlankAsZero}, ok
				}})
				if len(p) > 0 {
					t.Fatal(p)
				}
				r := &functionResolver{c: c}
				sql, err := checked.SQL(r)
				if err != nil {
					t.Fatal(err)
				}
				value := "(x).v"
				if typ == TDateTime {
					value = `to_char((x).v AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"')`
				}
				if typ == TNumber {
					if c.Type == "Percent" {
						value += "*100"
					}
					value = fmt.Sprintf("round(%s,%d)", value, c.Scale)
				}
				var got *string
				var failed bool
				if err = tx.QueryRow(t.Context(), "SELECT "+value+"::text,(x).e FROM (SELECT "+sql+" AS x OFFSET 0) q", r.args...).Scan(&got, &failed); err != nil {
					t.Fatal(err)
				}
				if got != nil && typ == TNumber && c.Want.Value != nil {
					actual, ok := new(big.Rat).SetString(*got)
					want, valid := new(big.Rat).SetString(fmt.Sprint(c.Want.Value))
					if !ok || !valid || actual.Cmp(want) != 0 {
						t.Fatalf("got %s, want %s", *got, c.Want.Value)
					}
				} else if got != nil && *got != fmt.Sprint(c.Want.Value) {
					t.Fatalf("got %q, want %v", *got, c.Want.Value)
				}
				if failed != c.Want.Error || (got == nil) != (c.Want.Value == nil) {
					t.Fatalf("value %v, error %v; want %+v", got, failed, c.Want)
				}
			})
		}
	})
}
func TestFuncsLogic(t *testing.T) {
	testFunctionCorpus(t, "logic", `
logic-if-check-typ logic-if-check-zero logic-if-num-gt-typ logic-if-num-gt-neg
logic-if-num-gt-null logic-and-fn-typ logic-and-fn-neg logic-or-fn-zero logic-or-fn-big
logic-not-fn-typ logic-not-fn-zero logic-and-op-typ logic-and-op-neg logic-or-op-zero
logic-or-op-mixed logic-not-op-zero logic-case-num-typ logic-case-num-zero logic-case-num-neg
logic-case-pick-typ logic-case-pick-zero logic-case-pick-null logic-ispickval-typ
logic-ispickval-neg logic-ispickval-null logic-eq-text-case logic-eq-text-exact logic-eqeq-op
logic-ne-op-typ logic-ne-op-neg logic-ltgt-op-zero logic-ltgt-op-neg logic-eq-int-dec
logic-lt-text logic-lt-text-case logic-ge-op-typ logic-ge-op-mixed logic-if-nested-typ
logic-if-nested-zero logic-if-nested-neg logic-if-num-result-typ logic-if-num-result-zero
logic-prec-unary-pow logic-prec-pow-assoc logic-prec-mul-add logic-prec-sub-assoc
logic-prec-div-assoc logic-prec-mul-pow logic-prec-concat-eq logic-prec-and-or
logic-prec-not-and logic-comment logic-case-default-typ logic-case-default-null
logic-true-literal logic-eq-bool-typ logic-eq-bool-zero logic-ispickval-null-null
logic-ispickval-null-typ logic-if-blank-else-typ logic-if-blank-else-neg
logic-case-text-field-typ logic-case-text-field-mixed logic-and-3 logic-or-3 logic-ne-text-typ
logic-ne-text-null logic-lt-text-field-typ logic-lt-text-field-mixed logic-field-name-case
logic-inline-ref logic-prec-pow-mul logic-prec-mul-pow-left logic-prec-pow-add
logic-prec-add-pow logic-prec-div-pow logic-prec-pow-div logic-prec-neg-pow-mul
logic-prec-pow-neg-mul logic-prec-sub-pow logic-prec-neg-mul
`)
	testFunctionCorpus(t, "null", `
null-num-plus-1-zero-null null-num-plus-1-zero-zero null-num-times-2-zero-null
null-isblank-num-zero-null null-isblank-num-zero-zero null-isnull-num-zero-null
null-num-eq-0-zero-null null-if-isblank-zero-null null-if-isblank-zero-zero
null-parent-num-zero-typ null-parent-num-zero-null null-parent-num-zero-zero
null-max-null-zero-null null-num-sub-cur-zero-null null-num-plus-1-blank-null
null-num-plus-1-blank-zero null-num-times-2-blank-null null-isblank-num-blank-null
null-isblank-num-blank-zero null-isnull-num-blank-null null-num-eq-0-blank-null
null-if-isblank-blank-null null-if-isblank-blank-zero null-parent-num-blank-typ
null-parent-num-blank-null null-parent-num-blank-zero null-max-null-blank-null
null-num-sub-cur-blank-null null-isblank-text-null null-isblank-text-zero null-isblank-text-typ
null-isnull-text-null null-isnull-text-zero null-isblank-date-null null-isblank-date-typ
null-nullvalue-num-null null-nullvalue-num-zero null-blankvalue-text-null
null-blankvalue-text-zero null-blankvalue-text-typ null-concat-null-null
null-date-plus-null-null null-parent-name-typ null-parent-name-null null-isblank-parent-null
null-isblank-parent-zero null-isblank-parent-typ null-ne-null-text-null null-gt-null-blank-null
null-gt-null-zero-null null-parent-text-concat-null null-parent-text-concat-typ
null-blankvalue-num-zero-null null-blankvalue-num-zero-zero null-nullvalue-num-zero-null
null-nullvalue-num-zero-zero null-pct-blank-null 

`)
	testFunctionCorpus(t, "errors", `
errors-div-zero-const errors-div-zero-field errors-div-by-field-zero-zero
errors-div-by-field-zero-null errors-div-by-field-zero-typ errors-div-by-field-blank-null
errors-div-by-field-blank-zero errors-sqrt-neg errors-ln-zero errors-ln-neg errors-log-zero
errors-mod-zero errors-pow-zero-neg errors-if-lazy-true-typ errors-if-lazy-true-zero
errors-if-const-lazy errors-and-short errors-or-short errors-isblank-error
errors-error-in-checkbox errors-overflow-number errors-blankvalue-error
errors-case-error-unused errors-nullvalue-error errors-if-cond-error errors-parent-div-typ
errors-parent-div-zero errors-parent-div-null
`)
}
func TestFuncsLogicBranches(t *testing.T) {
	checkDBValues(t, []emitCase{
		{"false && 1/0 > 0", TBool, BlankAsBlank, "false", false},
		{"true || 1/0 > 0", TBool, BlankAsBlank, "true", false},
		{"1/0 > 0 && false", TBool, BlankAsBlank, "NULL", true},
		{"CASE(2,1,1/0)", TNumber, BlankAsBlank, "NULL", false},
		{"CASE(NULL,NULL,1,2)", TNumber, BlankAsBlank, "2", false},
		{"CASE(Num__c,NULL,1,0)", TNumber, BlankAsBlank, "0", false},
		{"CASE(NULL,1,3,2,4,5)", TNumber, BlankAsBlank, "5", false},
		{"CASE(1,1,2,1/0,3)", TNumber, BlankAsBlank, "2", false},
		{"ISNULL(NULL)", TBool, BlankAsBlank, "true", false},
		{"ISNULL('')", TBool, BlankAsBlank, "false", false},
	})
}

func TestFuncsLogicInputs(t *testing.T) {
	for _, name := range strings.Fields("AND OR NOT IF CASE ISBLANK ISNULL NULLVALUE BLANKVALUE ISNUMBER ISPICKVAL") {
		p := Check(probeSnapshot(), "Probe__c", name+"()", Options{Type: TBool})
		if len(p) != 1 || p[0].Code != CodeWrongArgCount {
			t.Errorf("%s: %v", name, p)
		}
	}
	for _, src := range []string{"AND(1)", "OR(1)", "NOT(1)", "IF(1,1,2)", "CASE(1,'x',1)", "ISNUMBER(1)", "NULLVALUE(1,'x')", "BLANKVALUE(1,'x')", "ISPICKVAL(1,'x')"} {
		p := Check(probeSnapshot(), "Probe__c", src, Options{Type: TBool})
		if len(p) != 1 || p[0].Code != CodeWrongArgType {
			t.Errorf("%s: %v", src, p)
		}
	}
	checkDBValues(t, []emitCase{
		{"AND(true,NULL)", TBool, BlankAsBlank, "NULL", false},
		{"OR(false,NULL)", TBool, BlankAsBlank, "NULL", false},
		{"NOT(NULL)", TBool, BlankAsBlank, "NULL", false},
		{"ISNUMBER('')", TBool, BlankAsBlank, "false", false},
		{"CASE('a','a',NULL,'b','found')", TText, BlankAsBlank, "NULL", false},
	})
}
