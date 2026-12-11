package soql

import (
	"strings"
	"testing"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

func TestSourceForDeleted(t *testing.T) {
	item := cObj("Item__c", "a11", cField("Id", fieldtype.Id), cField("Name", fieldtype.Text))
	item.Table, item.Schema = "item", "public"
	if got := tableSourceFor(item, false); got != tableSource(item) {
		t.Fatalf("plain source changed: %s", got)
	}
	got := tableSourceFor(item, true)
	for _, want := range []string{"UNION ALL", metadata.BinTableSQL(item), "deleted_date > now() - interval '15 days'", `"col_Name"`, `"tenant_id"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	setup := item
	setup.Schema = metadata.SetupSchema
	if got := tableSourceFor(setup, true); got != tableSource(setup) {
		t.Fatalf("setup object read a bin: %s", got)
	}
}
