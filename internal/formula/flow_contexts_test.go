package formula

import "testing"

// Plan 64 functions and globals meet Plan 67 flow formulas: what a flow
// can't evaluate is refused when the flow is compiled, with a named context.
func TestFlowRefusesPlan64Reads(t *testing.T) {
	cases := map[string]string{
		"$User.Id":               "Flow reference $User.Id requires merge syntax",
		"$System.OriginDateTime": "Flow reference $System.OriginDateTime requires merge syntax",
		`REGEX({!a},"x")`:        "REGEX is not available in flows",
		`IMAGE({!a},"x")`:        "IMAGE is not available in flows",
		`CURRENCYRATE("EUR")`:    "CURRENCYRATE is not available in flows",
		`VLOOKUP($ObjectType.A__c.Fields.Name,$ObjectType.A__c.Fields.Name,{!a})`: "VLOOKUP is not available in flows",
	}
	for src, want := range cases {
		_, p := Compile(probeSnapshot(), "", src, Options{Context: ContextFlow, Params: map[string]Type{"a": TText}})
		if len(p) != 1 || p[0].Message != want {
			t.Errorf("%s: got %v, want %q", src, p, want)
		}
	}
}

func TestFlowAcceptsHyperlink(t *testing.T) {
	checkFlow(t, `HYPERLINK({!a},"x")`, TText, map[string]Type{"a": TText})
}
