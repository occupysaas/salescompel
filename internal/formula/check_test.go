package formula

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestBindFields(t *testing.T) {
	for _, src := range []string{"nUm__C + 1", "account__R.aCct_num__C"} {
		c, p := Compile(probeSnapshot(), "Probe__c", src, Options{Type: TNumber, Blanks: BlankAsBlank})
		if len(p) > 0 || c.Type != TNumber || len(c.Reads) != 1 || c.blanks != BlankAsBlank {
			t.Fatalf("%s: %+v %v", src, c, p)
		}
		if strings.Contains(src, ".") && (len(c.Spans) != 1 || c.Spans[0] != "Account__r" || c.Reads[0].Path[0].Name != "Account__c") {
			t.Fatal(c)
		}
	}
}
func TestUnknownAndObservedProblems(t *testing.T) {
	var cases []struct {
		ID, Source, Type, Field string
		Formulas                map[string]struct{ Source string }
		Want                    struct {
			Problem struct{ Code, Message string }
		}
	}
	b, err := os.ReadFile("testdata/corpus/problems.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	positions := map[string]Pos{"unknown-field": {1, 1}, "unknown-field-parent": {1, 12}, "unknown-relationship": {1, 1}, "unknown-field-line2": {2, 3}}
	types := map[string]Type{"Text": TText, "Number": TNumber, "Checkbox": TBool, "Date": TDate}
	byID := make(map[string]int)
	for i, c := range cases {
		byID[c.ID] = i
	}
	ids := strings.Fields(`unknown-field unknown-field-parent unknown-relationship unknown-field-line2
 wrong-arg-type-plus wrong-arg-type-if-branches wrong-arg-type-text-checkbox wrong-arg-type-eq wrong-arg-type-ispickval
 wrong-arg-type-len wrong-arg-type-date wrong-arg-count-len wrong-arg-count-if unknown-function picklist-eq picklist-concat isblank-pick return-type-number return-type-checkbox
 return-type-date return-type-text too-long too-long-expression span-parent-16 span-parent-25 span-owner-chain relationships-16
 cycle-self cycle-pair too-big-expr-5`)
	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			i, ok := byID["problems-"+id]
			if !ok {
				t.Fatal("missing corpus case")
			}
			tc := cases[i]
			snap := probeSnapshot()
			src := tc.Source
			opts := Options{Type: types[tc.Type]}
			expected := tc.Want.Problem.Message
			switch tc.Want.Problem.Code {
			case CodeCycle:
				snap.Objects[0].Name = "SC_Formula_Probe__c"
				opts.Formula = func(_, name string) (Definition, bool) {
					if name == tc.Field {
						return Definition{Source: tc.Source, Type: TNumber}, true
					}
					d, ok := tc.Formulas[name]
					return Definition{Source: d.Source, Type: TNumber}, ok
				}
				src = tc.Field
			case CodeTooBig:
				// Use an expansion with the count in the observed message: six
				// 3,538-character definitions, five operators and four spaces.
				src = "F+F+F+F+F+F    "
				opts.Formula = func(_, name string) (Definition, bool) {
					return Definition{Source: "1" + strings.Repeat(" ", 3537), Type: TNumber}, name == "F"
				}
			}
			p := Check(snap, snap.Objects[0].Name, src, opts)
			if len(p) != 1 || p[0].Code != tc.Want.Problem.Code || p[0].Message != expected {
				t.Fatalf("%v; want %v", p, tc.Want.Problem)
			}
			if pos, ok := positions[id]; ok && p[0].Pos != pos {
				t.Fatalf("%v want %v", p[0].Pos, pos)
			}
		})
	}
}
func TestPicklistRestricted(t *testing.T) {
	for _, src := range []string{"ISPICKVAL(Pick__c,'A')", "TEXT(Pick__c)", "CASE(Pick__c,'A',1,0)"} {
		if p := Check(probeSnapshot(), "Probe__c", src, Options{Type: TAny}); len(p) > 0 {
			t.Fatal(src, p)
		}
	}
}
func TestUnsupportedAndCurrency(t *testing.T) {
	s := probeSnapshot()
	s.MultiCurrency = true
	for src, code := range map[string]string{"Multi__c": "unsupported-field-type", "REGEX()": "unsupported-function", "VLOOKUP()": "unsupported-function", "1 + $Label.X": "unsupported-function", "Account__r.Cur_Parent__c": "currency-cross-object", "Cur__c": ""} {
		p := Check(s, "Probe__c", src, Options{Type: TAny})
		if code == "" && len(p) == 0 {
			continue
		}
		if len(p) != 1 || p[0].Code != code {
			t.Fatalf("%s %v", src, p)
		}
	}
}
func TestFormulaInliningAndLimits(t *testing.T) {
	defs := map[string]string{"F1__c": "F2__c + 1", "F2__c": "123"}
	opts := Options{Type: TNumber, Formula: func(_, f string) (Definition, bool) {
		src, ok := defs[f]
		return Definition{Source: src, Type: TNumber}, ok
	}}
	check := func(src, code string, size int) {
		t.Helper()
		c, p := Compile(probeSnapshot(), "Probe__c", src, opts)
		if code != "" {
			if len(p) != 1 || p[0].Code != code {
				t.Fatalf("want %s got %v", code, p)
			}
			return
		}
		if len(p) > 0 || c.Size != size {
			t.Fatalf("want size %d got %+v %v", size, c, p)
		}
	}
	check("F1__c", "", 7)
	defs["F2__c"] = "F1__c"
	check("F1__c", "cycle", 0)
	check("1"+strings.Repeat(" ", 3899), "", 3900)
	check("1"+strings.Repeat(" ", 3900), "too-long", 0)
	defs["F1__c"] = "1" + strings.Repeat(" ", 3748)
	src := "F1__c+F1__c+F1__c+F1__c "
	check(src, "", 15000)
	check(src+" ", "too-big", 0)
}

func TestSpanLimit(t *testing.T) {
	path := "Account__r." + strings.Repeat("Parent.", 14) + "Name"
	c, p := Compile(probeSnapshot(), "Probe__c", path+" & "+strings.ToLower(path), Options{Type: TText})
	if len(p) > 0 || len(c.Spans) != 15 || len(c.Reads) != 2 {
		t.Fatalf("expected 15 shared paths: %v, %v", c, p)
	}
}

func balancedSum(leaves int) string {
	if leaves == 1 {
		return "1"
	}
	return "(" + balancedSum(leaves/2) + "+" + balancedSum(leaves-leaves/2) + ")"
}

func TestLimitsComplexity(t *testing.T) {
	// Each expanded reference has one reference node and 997 arithmetic nodes.
	body := balancedSum(499)
	opts := Options{Type: TNumber, Formula: func(_, name string) (Definition, bool) { return Definition{Source: body, Type: TNumber}, name == "F" }}
	for _, src := range []string{"-----F+F+F+F", strings.Repeat("-", 64) + "1"} {
		c := checker{snap: probeSnapshot(), opts: opts}
		c.source("Probe__c", nil, Definition{Source: src, Type: TNumber}, 0)
		if c.problem != nil {
			t.Fatalf("at limit: %v", c.problem)
		}
		c = checker{snap: probeSnapshot(), opts: opts}
		c.source("Probe__c", nil, Definition{Source: "-" + src, Type: TNumber}, 0)
		if c.problem == nil || c.problem.Code != CodeTooComplex {
			t.Fatalf("over limit: %v", c.problem)
		}
	}
}

func TestFormulaInliningParentContext(t *testing.T) {
	s := probeSnapshot()
	opts := Options{Type: TNumber, Formula: func(object, field string) (Definition, bool) {
		return Definition{Source: "Cur_Parent__c", Type: TNumber, Scale: 2, Blanks: BlankAsBlank}, object == "Account" && field == "F__c"
	}}
	src := "Account__r /*é*/ . F__c + 1"
	c, p := Compile(s, "Probe__c", src, opts)
	if len(p) > 0 || c.Size != len("Cur_Parent__c + 1") || len(c.Reads) != 2 || len(c.Reads[1].Path) != 1 || c.Reads[1].Field.Name != "Cur_Parent__c" {
		t.Fatalf("%+v %v", c, p)
	}
	inline := c.root.children[0]
	if inline.definition.Scale != 2 || inline.definition.Blanks != BlankAsBlank {
		t.Fatal(inline.definition)
	}
	s.MultiCurrency = true
	if p := Check(s, "Probe__c", src, opts); len(p) != 1 || p[0].Code != CodeCurrencyCrossObject {
		t.Fatal(p)
	}
}

func TestLimitsUnicode(t *testing.T) {
	src := "'" + strings.Repeat("é", 3898) + "'"
	c, p := Compile(probeSnapshot(), "Probe__c", src, Options{Type: TText})
	if len(p) > 0 || c.Size != 3900 {
		t.Fatalf("%+v %v", c, p)
	}
}

func TestVolatileFunctions(t *testing.T) {
	for name, typ := range map[string]Type{"TODAY": TDate, "NOW": TDateTime} {
		opts := Options{Type: typ, Formula: func(_, field string) (Definition, bool) {
			return Definition{Source: name + "()", Type: typ}, field == "F"
		}}
		for _, src := range []string{name + "()", "F"} {
			c, p := Compile(probeSnapshot(), "Probe__c", src, opts)
			if len(p) > 0 || c.Type != typ || !c.Volatile {
				t.Fatalf("%s: %+v %v", src, c, p)
			}
		}
		p := Check(probeSnapshot(), "Probe__c", name+"(1)", opts)
		if len(p) != 1 || p[0].Code != CodeWrongArgCount {
			t.Fatalf("%s: %v", name, p)
		}
	}
}

func TestProblemSource(t *testing.T) {
	for _, tc := range []struct {
		src, code string
		pos       Pos
	}{
		{"1 + ) + $User.X", CodeSyntax, Pos{1, 5}},
		{"1 +\n $Label.X", CodeUnsupportedFunction, Pos{2, 2}},
		{"1 +\n Missing", CodeUnknownField, Pos{2, 2}},
	} {
		defs := map[string]string{"F": "G", "G": tc.src}
		opts := Options{Type: TAny, Formula: func(_, field string) (Definition, bool) {
			src, ok := defs[field]
			return Definition{Source: src, Type: TAny}, ok
		}}
		for src, formula := range map[string]string{tc.src: "", "F": "Probe__c.G"} {
			p := Check(probeSnapshot(), "Probe__c", src, opts)
			if len(p) != 1 || p[0].Code != tc.code || p[0].Pos != tc.pos || p[0].Formula != formula {
				t.Fatalf("%s (%s): %+v", src, tc.src, p)
			}
		}
	}
}

func TestNullPlusText(t *testing.T) {
	c, p := Compile(probeSnapshot(), "Probe__c", "NULL + 'text'", Options{Type: TAny})
	if len(p) > 0 || c.Type != TText || c.Volatile {
		t.Fatalf("%+v %v", c, p)
	}
}
