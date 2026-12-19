package platform

import "testing"

// A formula field that reads $Organization is calculated on read from the
// reader's own tenant, and one that reads $User from the reader's own user
// row (Plan 64 Task 5 binds it); the fields and literals bound after them in
// the same statement still line up.
func TestFormulaFieldGlobalsRead(t *testing.T) {
	f := newReadFixture(t)
	f.formulaField("Account", map[string]any{"name": "Who__c", "label": "Who", "formula": `"by " & $User.Id`, "returnType": "Text"})
	f.formulaField("Account", map[string]any{"name": "Org__c", "label": "Org", "formula": "$Organization.Name", "returnType": "Text"})
	rows := f.rows("SELECT Who__c, Org__c FROM Account WHERE Name = 'Read fixture'")
	if len(rows) != 1 {
		t.Fatalf("rows %v", rows)
	}
	row := rows[0].(map[string]any)
	if row["Org__c"] != f.tenant || row["Who__c"] != "by "+f.user {
		t.Fatalf("row %v, tenant %s, user %s", row, f.tenant, f.user)
	}
}
