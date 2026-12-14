package soql

import (
	"strings"
	"testing"
)

func TestParseSearch(t *testing.T) {
	q, e := ParseSearch("FIND {acme*} IN NAME FIELDS RETURNING Account(Id, Name WHERE Industry = 'Energy' ORDER BY Name DESC NULLS LAST LIMIT 5 OFFSET 2), Contact LIMIT 20")
	if e != nil {
		t.Fatal(e)
	}
	a := q.Returning[0]
	if q.Terms != "acme*" || q.In != "NAME" || len(q.Returning) != 2 || *q.Limit != 20 || string(a.From) != "Account" || len(a.Select) != 2 || a.Where == nil || *a.Limit != 5 || *a.Offset != 2 || !a.OrderBy[0].Desc || a.OrderBy[0].Nulls != NullLast {
		t.Fatalf("%+v %+v", q, a)
	}
	for _, text := range []string{`FIND {acme}`, `find {acme\}corp} in all fields`, `FIND {acme} WITH SNIPPET WITH HIGHLIGHT`, `FIND {acme} RETURNING Account(Name ORDER BY Name NULLS FIRST) WITH SNIPPET LIMIT 10`, `FIND {acme} RETURNING Opportunity(Name, convertCurrency(Amount) Converted, convertCurrency(Amount))`} {
		if _, e := ParseSearch(text); e != nil {
			t.Errorf("%s: %v", text, e)
		}
	}
	for _, clause := range []string{"WITH DIVISION", "WITH DATA CATEGORY", "WITH NETWORK", "WITH PricebookId", "WITH METADATA", "WITH SPELL_CORRECTION", "USING ListView", "UPDATE TRACKING", "UPDATE VIEWSTAT", "IN SIDEBAR FIELDS", "toLabel(", "FORMAT("} {
		_, e := ParseSearch("FIND {privatephrase} RETURNING Account(Name) " + clause)
		name := strings.TrimSuffix(clause, "(")
		if e == nil || !strings.Contains(e.Error(), "MALFORMED_SEARCH") || !strings.Contains(e.Error(), name) || strings.Contains(e.Error(), "privatephrase") {
			t.Errorf("%s: %v", clause, e)
		}
	}
	for _, text := range []string{`FIND 'privatephrase'`, `FIND {privatephrase`, `FIND {privatephrase} garbage`, `FIND {privatephrase} RETURNING`, `FIND {privatephrase} RETURNING Account(COUNT())`, `FIND {privatephrase} RETURNING Account(Name GROUP BY Name)`, `FIND {privatephrase} LIMIT -1`} {
		if _, e := ParseSearch(text); e == nil || !strings.Contains(e.Error(), "MALFORMED_SEARCH") || strings.Contains(e.Error(), "privatephrase") {
			t.Errorf("%s: %v", text, e)
		}
	}
	// Clause words inside literals are data.
	if _, e := ParseSearch(`FIND {WITH DIVISION} RETURNING Account(Name WHERE Name='WITH DIVISION')`); e != nil {
		t.Fatal(e)
	}
}

func TestParseSearchDuplicateObjects(t *testing.T) {
	for _, objects := range []string{"Account, Account", "Account(Id), account(Name)"} {
		_, e := ParseSearch("FIND {privatephrase} RETURNING " + objects)
		if e == nil || e.Error() != "MALFORMED_SEARCH: Malformed search" {
			t.Errorf("%s: %v", objects, e)
		}
	}
}
