package soql

import (
	"strings"
	"testing"
)

// LIKE must not depend on the database default collation: under a libc "C"
// database ILIKE folds ASCII only, so the column is pinned to pg_c_utf8 like
// the equality operators.
func TestLikePinsCollation(t *testing.T) {
	f := newBindFixture()
	_, p := compiled(t, f, "select Id from Item__c where Txt__c LIKE 'é%'")
	if !strings.Contains(p.Stmt.SQL, "COLLATE pg_c_utf8) ILIKE") {
		t.Fatal(p.Stmt.SQL)
	}
}
