package flow

import (
	"errors"
	"fmt"
	"maps"
	"testing"

	"github.com/jackc/pgx/v5"
)

// queueItem inserts an item of version n of a flow, with no due time.
func queueItem(t *testing.T, tx pgx.Tx, name string, n int, id, state string) {
	t.Helper()
	tag, err := tx.Exec(t.Context(), `INSERT INTO sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,state,pending_slot)
 SELECT v.tenant_id,$3::text,'process',v.definition_id,v.id,'Later.One','001000000000001AAA','005000000000001AAA',$4,$3::text
 FROM sc_catalog.flow_versions v JOIN sc_catalog.flow_definitions d ON (d.tenant_id,d.id)=(v.tenant_id,v.definition_id)
 WHERE v.tenant_id=`+tenant+` AND d.api_name=$1 AND v.version_number=$2`, name, n, id, state)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal(tag, err)
	}
}

func TestStoreKeepsWaitingVersions(t *testing.T) {
	tx, ctx := ownerTx(t), t.Context()
	for _, name := range []string{"Proc", "Other"} {
		for n := 1; n <= 3; n++ {
			if err := PutVersion(ctx, tx, name, n, flowXML(fmt.Sprint(n)), "005u1"); err != nil {
				t.Fatal(err)
			}
		}
	}
	queueItem(t, tx, "Proc", 1, "0SI1", "pending")
	queueItem(t, tx, "Proc", 1, "0SI2", "running")
	queueItem(t, tx, "Proc", 1, "0SI3", "failed")
	queueItem(t, tx, "Proc", 2, "0SI4", "pending")
	queueItem(t, tx, "Proc", 3, "0SI5", "failed")
	queueItem(t, tx, "Other", 3, "0SI6", "failed")
	for n, want := range map[int]int{0: 3, 1: 2, 2: 1, 3: 0, 4: 0} {
		if got, err := Waiting(ctx, tx, "PROC", n); err != nil || got != want {
			t.Errorf("Waiting %d: %d, %v, want %d", n, got, err, want)
		}
	}
	if got, err := WaitingVersions(ctx, tx, "Proc"); err != nil || !maps.Equal(got, map[int]int{1: 2, 2: 1}) {
		t.Error(got, err)
	}
	for name, change := range map[string]func() error{
		"delete version":  func() error { return DeleteVersion(ctx, tx, "proc", 2) },
		"delete flow":     func() error { return DeleteFlow(ctx, tx, "proc") },
		"replace version": func() error { return PutVersion(ctx, tx, "proc", 2, flowXML("new"), "005u2") },
	} {
		if err := change(); !errors.Is(err, ErrWaiting) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := PutVersion(ctx, tx, "Proc", 2, flowXML("2"), "005u2"); err != nil {
		t.Error("the same bytes:", err)
	}
	if _, vs := mustGet(t, tx, "Proc"); len(vs) != 3 || vs[1].Label != "2" || vs[1].DeployedBy != "005u1" {
		t.Errorf("versions %+v", vs)
	}
	items := func(want int, where string) {
		t.Helper()
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM sc_flow.scheduled_items WHERE "+where).Scan(&n); err != nil || n != want {
			t.Errorf("%d items with %s, want %d (%v)", n, where, want, err)
		}
	}
	// A failed item doesn't keep its version and goes with it, alone or with the flow.
	if err := DeleteVersion(ctx, tx, "Proc", 3); err != nil {
		t.Fatal(err)
	}
	items(0, "id='0SI5'")
	items(5, "true")
	if _, err := tx.Exec(ctx, "DELETE FROM sc_flow.scheduled_items WHERE state<>'failed'"); err != nil {
		t.Fatal(err)
	}
	if err := PutVersion(ctx, tx, "Proc", 2, flowXML("new"), "005u2"); err != nil {
		t.Fatal(err)
	}
	if err := DeleteFlow(ctx, tx, "Proc"); err != nil {
		t.Fatal(err)
	}
	items(1, "true")
	items(1, "id='0SI6'")
}
