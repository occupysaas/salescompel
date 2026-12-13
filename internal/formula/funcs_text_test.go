package formula

import (
	"salescompel/internal/recordid"
	"testing"
)

func TestTextNonASCII(t *testing.T) {
	testFunctionCorpus(t, "text", "text-len-field-uni text-left-field-uni text-mid-field-uni")
}
func TestTextOfTypes(t *testing.T) {
	testFunctionCorpus(t, "text", "text-text-num-uni text-text-date text-text-datetime-typ")
	testFunctionCorpus(t, "logic", "logic-text-pick-typ")
}
func TestCaseSafeID(t *testing.T) {
	id := "aBCdE012ZxXYz19"
	checkDBValues(t, []emitCase{{"CASESAFEID('" + id + "')", TText, BlankAsBlank, id + recordid.Checksum(id), false}})
}
func TestTextCorpus(t *testing.T) {
	testFunctionCorpus(t, "text", "*")
	testFunctionCorpus(t, "null", `null-text-num-zero-null null-text-num-blank-null null-blankvalue-date-null null-blankvalue-date-typ
null-len-null-null null-upper-null-null null-datevalue-null-null`)
	testFunctionCorpus(t, "errors", `errors-date-invalid errors-date-month-13 errors-datevalue-bad errors-datevalue-feb30
errors-datetimevalue-bad errors-value-bad errors-value-bad-field errors-text-error
errors-error-in-date errors-text-exp-huge errors-error-in-text-concat errors-mid-neg-start
errors-left-neg`)
	testFunctionCorpus(t, "math", `math-text-div-third math-text-div-twothirds math-text-div-quarter math-text-div-seventh-x7
math-text-div-num-typ math-text-div-num-uni math-value-dec math-value-spaces
math-value-field-big math-date-diff math-text-pow-20 math-value-exp
math-value-neg math-value-leading-plus math-text-pct-times-typ math-text-pct-times-uni`)
	testFunctionCorpus(t, "logic", `logic-text-pick-typ logic-text-pick-null logic-le-date-typ logic-le-date-zero
logic-le-date-neg logic-len-source-3900`)
}
