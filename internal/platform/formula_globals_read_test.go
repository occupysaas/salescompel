package platform

import "testing"

// A formula field that reads $Organization is calculated on read from the
// reader's own tenant. A $User field reads null while the query binds no
// user (Plan 64 Task 5 binds it); the arguments it bound are dropped, so the
// fields and literals bound after it in the same statement still line up.
func TestFormulaFieldGlobalsRead(t *testing.T) {
	f := newReadFixture(t)
	f.formulaField("Account", map[string]any{"name": "Who__c", "label": "Who", "formula": `"by " & $User.Alias`, "returnType": "Text"})
	f.formulaField("Account", map[string]any{"name": "Org__c", "label": "Org", "formula": "$Organization.Name", "returnType": "Text"})
	rows := f.rows("SELECT Who__c, Org__c FROM Account WHERE Name = 'Read fixture'")
	if len(rows) != 1 {
		t.Fatalf("rows %v", rows)
	}
	row := rows[0].(map[string]any)
	if row["Org__c"] != f.tenant || row["Who__c"] != nil {
		t.Fatalf("row %v, tenant %s", row, f.tenant)
	}
}
