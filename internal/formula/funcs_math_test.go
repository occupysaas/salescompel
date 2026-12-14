package formula

import (
	"strings"
	"testing"
)

func TestFuncsMath(t *testing.T) {
	testFunctionCorpus(t, "math", `
math-div-third-s2 math-div-twothirds-s0 math-round-half-up math-round-half-neg math-round-1005
math-round-neg-digits math-round-field-typ math-round-field-neg math-round-field-mixed
math-ceiling-pos math-ceiling-neg math-floor-pos math-floor-neg math-trunc-digits-typ
math-trunc-digits-neg math-trunc-digits-big math-mod-pos math-mod-neg-dividend
math-mod-neg-divisor math-mod-decimal math-abs-field-neg math-abs-field-typ math-max-3
math-min-fields-typ math-min-fields-neg math-sqrt-16 math-sqrt-2 math-exp-1 math-ln-10
math-log-1000 math-mceiling-pos math-mceiling-neg math-mfloor-neg math-pow-10 math-pow-neg
math-pow-zero-zero math-pct-times-2-typ math-pct-times-2-neg math-pct-as-pct-typ
math-pct-as-pct-uni math-pct-literal math-num-plus-cur-typ math-num-plus-cur-neg
math-num-plus-cur-uni math-num-times-3-uni math-scale0-half math-scale0-neg-half
math-scale2-third-digit math-scale2-neg-third-digit math-big-mul-big math-cur-div
math-isnumber-dec math-isnumber-exp math-isnumber-space math-isnumber-neg math-isnumber-comma
math-isnumber-field-typ math-isnumber-field-big math-isnumber-field-null
math-round-half-even-check math-round-field-1-neg math-round-field-1-uni math-pow-neg-base
math-pow-decimal-base math-neg-paren math-unary-minus-field math-inline-ref-expr-3-typ
math-inline-ref-expr-3-neg
`)
}
func TestFuncsMathGuards(t *testing.T) {
	checkDBValues(t, []emitCase{
		{"EXP(10^100)", TNumber, BlankAsBlank, "NULL", true},
		{"ROUND(1,10^100)", TNumber, BlankAsBlank, "NULL", true},
		{"TRUNC(1,-10^100)", TNumber, BlankAsBlank, "NULL", true},
		{"SQRT(0)", TNumber, BlankAsBlank, "0", false},
		{"EXP(-2302.6)", TNumber, BlankAsBlank, "0", false},
		{"EXP(-2302.5)>0", TBool, BlankAsBlank, "true", false},
		{"EXP(1000)", TNumber, BlankAsBlank, "197007111401704699388887935224332312531693798532384578995280299138506385078244119347497807656302688993096381798752022693598298173054461289923262783660152825232320535169584566756192271567602788071422466826314006855168508653497941660316045367817938092905299728580132869945856470286534375900456564355589156220422320260518826112288638358372248724725214506150418881937494100871264232248436315760560377439930623959705844189509050047074217568", false},
		{"ROUND(SQRT(2),39)", TNumber, BlankAsBlank, "1.414213562373095048801688724209698078570", false},
		{"ROUND(LN(2),39)", TNumber, BlankAsBlank, "0.693147180559945309417232121458176568076", false},
		{"ROUND(LOG(2),39)", TNumber, BlankAsBlank, "0.301029995663981195213738894724493026768", false},
		{"ROUND(EXP(0.5),39)", TNumber, BlankAsBlank, "1.648721270700128146848650787814163571654", false},
		{"MIN(1,NULL)", TNumber, BlankAsBlank, "NULL", false},
	})
}
func TestFuncsMathArity(t *testing.T) {
	p := Check(probeSnapshot(), "Probe__c", "TRUNC(-2.7)", Options{Type: TNumber})
	if len(p) != 1 || p[0].Message != "Incorrect number of parameters for function 'TRUNC()'. Expected 2, received 1" {
		t.Fatal(p)
	}
}

func TestFuncsMathInputs(t *testing.T) {
	var cases []emitCase
	for _, name := range strings.Fields("ABS CEILING FLOOR MCEILING MFLOOR SQRT EXP LN LOG TRUNC ROUND MOD MAX MIN") {
		args := "Num__c"
		switch name {
		case "TRUNC", "ROUND", "MOD", "MAX", "MIN":
			args += ",1"
		}
		cases = append(cases, emitCase{name + "(" + args + ")", TNumber, BlankAsBlank, "NULL", false})
		bad := strings.Replace(args, "Num__c", "'x'", 1)
		for _, tc := range []struct{ args, code string }{{"", CodeWrongArgCount}, {bad, CodeWrongArgType}} {
			p := Check(probeSnapshot(), "Probe__c", name+"("+tc.args+")", Options{Type: TNumber})
			if len(p) != 1 || p[0].Code != tc.code {
				t.Errorf("%s(%s): %v", name, tc.args, p)
			}
		}
	}
	checkDBValues(t, cases)
}

func TestVariadicArityReportsMinimum(t *testing.T) {
	check := sameArgs("TEST", atLeast(3), TNumber, TNumber)
	_, err := check([]Type{TNumber, TNumber})
	if err == nil || err.Error() != "Incorrect number of parameters for function 'TEST()'. Expected at least 3, received 2" {
		t.Fatal(err)
	}
}
