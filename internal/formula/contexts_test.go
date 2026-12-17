package formula

import "testing"

func TestFunctionContexts(t *testing.T) {
	for _, tc := range []struct {
		src  string
		ctx  Context
		code string
		want string
	}{
		{"REGEX('a', 'b')", ContextField, CodeFunctionContext, "REGEX is not available in formula fields"},
		{"REGEX('a', 'b')", ContextValidation, "", ""},
		{"REGEX('a', 'b')", ContextDefault, "", ""},
		{"IMAGE('a', 'b')", ContextField, "", ""},
		{"IMAGE('a', 'b')", ContextValidation, CodeFunctionContext, "IMAGE is not available in validation rules"},
		{"IMAGE('a', 'b')", ContextDefault, CodeFunctionContext, "IMAGE is not available in default values"},
		{"VLOOKUP()", ContextField, CodeFunctionContext, "VLOOKUP is not available in formula fields"},
		{"VLOOKUP()", ContextDefault, CodeFunctionContext, "VLOOKUP is not available in default values"},
		{"1 + regex('a', 'b')", ContextField, CodeFunctionContext, "REGEX is not available in formula fields"},
		{"GEOLOCATION(1, 2)", ContextField, CodeUnsupportedFunction, "Function GEOLOCATION is not supported yet"},
		{"GEOLOCATION(1, 2)", ContextValidation, CodeUnsupportedFunction, "Function GEOLOCATION is not supported yet"},
		{"GEOLOCATION(1, 2)", ContextDefault, CodeUnsupportedFunction, "Function GEOLOCATION is not supported yet"},
	} {
		p := Check(probeSnapshot(), "Probe__c", tc.src, Options{Type: TAny, Context: tc.ctx})
		if tc.want == "" {
			// Allowed in the context: the call compiles.
			if len(p) > 0 {
				t.Errorf("%s in %d: %v", tc.src, tc.ctx, p)
			}
			continue
		}
		if len(p) != 1 || p[0].Code != tc.code || p[0].Message != tc.want {
			t.Errorf("%s in %d: %v", tc.src, tc.ctx, p)
		}
	}
	// A function outside the table is available in every context.
	for _, ctx := range []Context{ContextField, ContextValidation, ContextDefault} {
		if p := Check(probeSnapshot(), "Probe__c", "ABS(-1)", Options{Type: TAny, Context: ctx}); len(p) > 0 {
			t.Errorf("ABS in %d: %v", ctx, p)
		}
	}
	// In validation rules VLOOKUP is available: the call reaches its own checks.
	if p := Check(probeSnapshot(), "Probe__c", "VLOOKUP()", Options{Type: TAny, Context: ContextValidation}); len(p) != 1 || p[0].Code != CodeWrongArgCount || p[0].Message != "Incorrect number of parameters for function 'VLOOKUP()'. Expected 3, received 0" {
		t.Errorf("VLOOKUP in validation rules: %v", p)
	}
	// The refusal names the call's position.
	p := Check(probeSnapshot(), "Probe__c", "1 + VLOOKUP()", Options{Type: TAny})
	if len(p) != 1 || p[0].Pos != (Pos{1, 5}) {
		t.Fatal(p)
	}
}

// A context refusal is final: the documentation refuses these contexts for
// good, so the save is refused instead of stored and not applied.
func TestContextRefusalNotDeferred(t *testing.T) {
	for _, tc := range []struct {
		src string
		ctx Context
	}{
		{`REGEX(Text__c, "a")`, ContextField},
		{`VLOOKUP()`, ContextField},
		{`IMAGE("a", "b")`, ContextDefault},
		{`VLOOKUP()`, ContextDefault},
		{`IMAGE("a", "b")`, ContextValidation},
	} {
		c, p := Compile(probeSnapshot(), "Probe__c", tc.src, Options{Type: TAny, Context: tc.ctx})
		if c != nil || len(p) != 1 || p[0].Code != CodeFunctionContext || DeferredField(p[0].Code) {
			t.Errorf("%s in %d: %v", tc.src, tc.ctx, p)
		}
	}
}

// A formula field read by another formula is checked in the context it was
// saved in, a formula field, whatever the outer context.
func TestInlinedFieldUsesFieldContext(t *testing.T) {
	inner := map[string]string{"Logo__c": `IMAGE("a", "b")`, "Zip__c": `VLOOKUP()`}
	opts := Options{Type: TBool, Context: ContextValidation, Formula: func(object, field string) (Definition, bool) {
		src, ok := inner[field]
		return Definition{Source: src, Type: TText}, ok && object == "Probe__c"
	}}
	if c, p := Compile(probeSnapshot(), "Probe__c", "ISBLANK(Logo__c)", opts); c == nil || len(p) > 0 {
		t.Errorf("validation rule reading an IMAGE formula field: %v", p)
	}
	// The rule's own call stays in the validation-rule context.
	if _, p := Compile(probeSnapshot(), "Probe__c", `ISBLANK(IMAGE("a", "b"))`, opts); len(p) != 1 || p[0].Code != CodeFunctionContext || p[0].Message != "IMAGE is not available in validation rules" {
		t.Errorf("IMAGE in a validation rule: %v", p)
	}
	// VLOOKUP, available in validation rules, is not in the inlined field.
	if _, p := Compile(probeSnapshot(), "Probe__c", "ISBLANK(Zip__c)", opts); len(p) != 1 || p[0].Code != CodeFunctionContext || p[0].Message != "VLOOKUP is not available in formula fields" {
		t.Errorf("validation rule reading a VLOOKUP formula field: %v", p)
	}
}
