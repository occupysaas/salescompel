package flow

import (
	"errors"
	"fmt"
	"maps"
	"testing"

	"github.com/jackc/pgx/v5"
)

// saveRun inserts a screen flow run of version n of a flow.
func saveRun(t *testing.T, tx pgx.Tx, name string, n int, id, status string) {
	t.Helper()
	tag, err := tx.Exec(t.Context(), `INSERT INTO sc_flow.interviews(tenant_id,id,definition_id,version_id,user_id,status,request_id,created_at,updated_at)
 SELECT v.tenant_id,$3::text,v.definition_id,v.id,'005000000000001AAA',$4,$3::text,now(),now()
 FROM sc_catalog.flow_versions v JOIN sc_catalog.flow_definitions d ON (d.tenant_id,d.id)=(v.tenant_id,v.definition_id)
 WHERE v.tenant_id=`+tenant+` AND d.api_name=$1 AND v.version_number=$2`, name, n, id, status)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal(tag, err)
	}
}

// Plan 66, G12: a version stays while runs that haven't finished use it.
func TestStoreKeepsVersionsWithSavedRuns(t *testing.T) {
	tx, ctx := ownerTx(t), t.Context()
	for _, name := range []string{"Screens", "Other"} {
		for n := 1; n <= 3; n++ {
			if err := PutVersion(ctx, tx, name, n, flowXML(fmt.Sprint(n)), "005u1"); err != nil {
				t.Fatal(err)
			}
		}
	}
	saveRun(t, tx, "Screens", 1, "run1", "running")
	saveRun(t, tx, "Screens", 2, "run2", "paused")
	saveRun(t, tx, "Screens", 2, "run3", "running")
	saveRun(t, tx, "Screens", 3, "run4", "finished")
	saveRun(t, tx, "Screens", 3, "run5", "failed")
	saveRun(t, tx, "Other", 3, "run6", "paused")
	if got, err := SavedRunVersions(ctx, tx, "SCREENS"); err != nil || !maps.Equal(got, map[int]int{1: 1, 2: 2}) {
		t.Error(got, err)
	}
	for name, change := range map[string]func() error{
		"delete running":  func() error { return DeleteVersion(ctx, tx, "screens", 1) },
		"delete paused":   func() error { return DeleteVersion(ctx, tx, "screens", 2) },
		"delete flow":     func() error { return DeleteFlow(ctx, tx, "screens") },
		"replace version": func() error { return PutVersion(ctx, tx, "screens", 2, flowXML("new"), "005u2") },
	} {
		if err := change(); !errors.Is(err, ErrSavedRuns) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := PutVersion(ctx, tx, "Screens", 2, flowXML("2"), "005u2"); err != nil {
		t.Error("the same bytes:", err)
	}
	if err := DeleteVersion(ctx, tx, "Screens", 3); err != nil {
		t.Error("finished and failed runs:", err)
	}
	if _, vs := mustGet(t, tx, "Screens"); len(vs) != 2 || vs[1].Label != "2" {
		t.Errorf("versions %+v", vs)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM sc_flow.interviews WHERE id IN ('run1','run2','run3')"); err != nil {
		t.Fatal(err)
	}
	if err := DeleteFlow(ctx, tx, "Screens"); err != nil {
		t.Error("without runs:", err)
	}
}
