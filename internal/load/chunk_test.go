package load

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/validation"
)

func TestLoadNoSlotsNoMasterSave(t *testing.T) {
	tt := newTestTenant(t)
	master, detail := tt.customObject("Master__c"), tt.customObject("Detail__c")
	for _, o := range []metadata.Object{master, detail} {
		t.Cleanup(func() { tt.exec("DROP TABLE IF EXISTS " + o.TableSQL() + " CASCADE") })
	}
	for _, field := range []metadata.FieldInput{
		{Object: detail.Name, Name: "Parent__c", Label: "Parent", Type: "MasterDetail", ReferenceTo: master.Name},
		{Object: master.Name, Name: "Lines__c", Label: "Lines", Type: "RollupSummary", Summary: &metadata.Summary{Detail: detail.Name, ForeignKey: "Parent__c", Operation: "count"}},
	} {
		if _, err := metadata.CreateField(tt.ctx, tt.pool, tt.tenant, field); err != nil {
			t.Fatal(err)
		}
	}
	tt.inTx(func(tx pgx.Tx) {
		snap, err := metadata.LoadSnapshot(tt.ctx, tx, tt.tenant)
		if err != nil {
			t.Fatal(err)
		}
		probs, err := validation.Save(tt.ctx, tx, &snap, tt.tenant, tt.admin, validation.Rule{Object: master.Name, Name: "NoDetails", Active: true, Formula: "Lines__c > 0", Message: "details forbidden"})
		if err != nil || len(probs) > 0 {
			t.Fatal(probs, err)
		}
	})
	t.Cleanup(records.ObserveStagesForTest(nil))
	calls := 0
	for _, object := range []string{master.Name, detail.Name} {
		records.RegisterSlot(records.StageAfterSaveFlows, object, func(context.Context, *records.Automation, records.SlotRow) error { calls++; return nil })
	}
	parent := sfID(master.Prefix + "000000000001")
	in, _ := writeCSVs(t, map[string]string{
		"Master__c.csv": "Id,Name\n" + parent + ",master\n",
		"Detail__c.csv": "Id,Name,Parent__c\n" + sfID(detail.Prefix+"000000000001") + ",detail," + parent + "\n",
	})
	l := tt.loader(in, "h", Options{ValidationRules: true})
	tt.loadAll(l)
	masters := tt.query("SELECT Lines__c FROM Master__c")
	if len(masters) != 1 || fmt.Sprint(masters[0]["Lines__c"]) != "1" {
		t.Fatalf("master after derived phase: %v", masters)
	}
	rows := tt.query("SELECT Parent__c FROM Detail__c")
	if calls != 0 || len(rows) != 1 || rows[0]["Parent__c"] != parent {
		t.Fatal(calls, rows)
	}
}

func TestLoadChunkSize(t *testing.T) {
	for _, tc := range []struct{ requested, want int }{{0, 200}, {1, 1}, {200, 200}, {500, 500}} {
		l := Loader{opts: Options{Chunk: tc.requested}}
		if got := l.chunkSize(); got != tc.want {
			t.Errorf("requested %d: got %d rows per transaction, want %d", tc.requested, got, tc.want)
		}
	}
}
