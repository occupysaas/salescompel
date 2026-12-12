package soql

import (
	"encoding/json"
	"errors"
	"salescompel/internal/contract"
	"strings"
	"testing"
)

func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"SELECT Id FROM Account",
		"SELECT COUNT() FROM Item__c",
		"SELECT Name, (SELECT LastName FROM Contacts LIMIT 2) FROM Account",
		"SELECT Id FROM Item__c WHERE Name LIKE 'a\\%' AND Num__c IN (1,2)",
		"SELECT TYPEOF What WHEN Account THEN Phone ELSE Name END FROM Event",
		"SELECT Id FROM Item__c WHERE Day__c = LAST_N_DAYS:30",
		"SELECT Id FROM Account WHERE Name = 'x' OR Name = 'y'",
		"SELECT Id FROM Account;",
		"'\\u00e9'",
		"SELECT",
		// Nested past the parser's limit.
		"SELECT Id FROM Account WHERE " + strings.Repeat("(", 5000) + "Name = 'x'" + strings.Repeat(")", 5000),
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		q, err := Parse(s)
		if err != nil {
			// Only a long or deeply nested text may be too complicated; the
			// counts are at least the nesting the parser sees.
			nesting := strings.Count(s, "(") + strings.Count(strings.ToLower(s), "not")
			var ae *contract.APIError
			tooComplicated := errors.As(err, &ae) && ae.Code == "QUERY_TOO_COMPLICATED" && (len(s) > maxQueryChars || nesting > maxNesting)
			if !malformedCode(err) && !tooComplicated {
				t.Fatalf("Parse error %v for %d bytes nested at most %d deep", err, len(s), nesting)
			}
			return
		}
		if q == nil {
			t.Fatal("nil query without error")
		}
		if _, err := json.Marshal(q); err != nil {
			t.Fatalf("marshal AST: %v", err)
		}
	})
}
