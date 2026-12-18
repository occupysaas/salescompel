package platform

import (
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
)

func TestScheduledItemsPartialSuccessNoDuplicates(t *testing.T) {
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Fatal("TEST_DATABASE_URL is required")
	}
	f := newReadFixture(t)
	ctx := t.Context()
	err := metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
		xml := "<Flow><label>Queue</label><processType>AutoLaunchedFlow</processType><triggerOrder>1</triggerOrder><start><object>Opportunity</object><triggerType>RecordAfterSave</triggerType><recordTriggerType>Create</recordTriggerType><scheduledPaths><pathType>AsyncAfterCommit</pathType><connector><targetReference>Step</targetReference></connector></scheduledPaths></start>" + relatedTask("") + "</Flow>"
		n, _, err := flow.AddVersion(ctx, tx, "Queue", []byte(xml), f.user)
		if err != nil {
			return err
		}
		rep, err := flow.Activate(ctx, tx, "Queue", n)
		if err == nil && !rep.Supported {
			return fmt.Errorf("activation: %v", rep.Reasons)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	installAfterSaveFlow(t, f, "Opportunity", "<recordCreates><name>Step</name><object>Contact</object><inputAssignments><field>LastName</field><value><elementReference>$Record.Description</elementReference></value></inputAssignments></recordCreates>")
	var rows []map[string]any
	for _, desc := range []string{"first", "", "third"} {
		row := f.oppRow("queued " + desc)
		if desc != "" {
			row["Description"] = desc
		}
		rows = append(rows, row)
	}
	results := collectionRows(t, f, "POST", rows)
	if len(results) != 3 {
		t.Fatal(results)
	}
	var ids []string
	for i, result := range results {
		row := result.(map[string]any)
		if row["success"] != (i != 1) {
			t.Fatal(results)
		}
		if i != 1 {
			ids = append(ids, row["id"].(string))
		}
	}
	var total, first, third int
	err = f.s.pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE record_id=$2),count(*) FILTER(WHERE record_id=$3) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND state='pending'`, f.tenant, ids[0], ids[1]).Scan(&total, &first, &third)
	if err != nil || total != 2 || first != 1 || third != 1 {
		t.Fatal(total, first, third, err)
	}
}
