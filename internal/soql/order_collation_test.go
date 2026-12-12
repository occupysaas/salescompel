package soql

import (
	"strings"
	"testing"
)

// Text ORDER BY must not follow the database default collation (#64): it
// folds ASCII case and compares bytes, both pinned to "C".
func TestOrderByPinsCollation(t *testing.T) {
	f := newBindFixture()
	_, p := compiled(t, f, "select Id from Item__c order by Txt__c desc")
	if !strings.Contains(p.Stmt.SQL, `COLLATE "C") COLLATE "C" DESC`) {
		t.Fatal(p.Stmt.SQL)
	}
	_, p = compiled(t, f, "select Id from Item__c order by Num__c, Day__c")
	if strings.Contains(p.Stmt.SQL, "COLLATE") {
		t.Fatalf("non-text key collated: %s", p.Stmt.SQL)
	}
}
