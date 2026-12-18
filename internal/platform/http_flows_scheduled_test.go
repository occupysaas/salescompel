package platform

import (
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// addScheduledItem inserts one row of the scheduled work queue for a flow definition.
// The id is the 18 characters of "0Sc" and a counter.
func addScheduledItem(t *testing.T, f readFixture, definition string, n int, kind, state string, due time.Time, attempts int, lastError string) string {
	t.Helper()
	id := fmt.Sprintf("0Sc%015d", n)
	record := any("006000000000001AAA")
	path := "Later"
	if kind == "schedule" {
		record, path = nil, ""
	}
	err := metadata.OwnerTx(t.Context(), f.s.pool, f.tenant, func(tx pgx.Tx) error {
		_, e := tx.Exec(t.Context(), `INSERT INTO sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at,state,attempts,last_error)
 VALUES($1,$2,$3,$4,'v',$5,$6,$7,$8,$9,$10,nullif($11,''))`, f.tenant, id, kind, definition, path, record, f.user, due, state, attempts, lastError)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func scheduledItemCount(t *testing.T, f readFixture, id string) int {
	t.Helper()
	var n int
	err := f.s.pool.QueryRow(t.Context(), "SELECT count(*) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND id=$2", f.tenant, id).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFlowScheduledList(t *testing.T) {
	requireScheduledDB(t)
	f := newWriteFixture(t)
	x, _ := deployFlowVersions(t, f.readFixture, "X", "one")
	y, _ := deployFlowVersions(t, f.readFixture, "Y", "one")
	base := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	later := addScheduledItem(t, f.readFixture, x, 1, "path", "pending", base.Add(time.Hour), 0, "")
	failed := addScheduledItem(t, f.readFixture, x, 2, "async", "failed", base, 3, "Limit Exceeded")
	running := addScheduledItem(t, f.readFixture, x, 3, "schedule", "running", base.Add(-time.Hour), 1, "")
	other := addScheduledItem(t, f.readFixture, y, 4, "path", "pending", base, 0, "")
	out := flowRequest(t, f.readFixture, "GET", "/X/scheduled", 200).(map[string]any)
	items := out["items"].([]any)
	var ids []string
	for _, it := range items {
		ids = append(ids, it.(map[string]any)["id"].(string))
	}
	// Failed items come first, so the list limit never hides them; then newest due first.
	if len(ids) != 3 || ids[0] != failed || ids[1] != later || ids[2] != running {
		t.Fatalf("order %v, want %v (flow Y's %s excluded)", ids, []string{failed, later, running}, other)
	}
	first := items[1].(map[string]any)
	want := map[string]any{"id": later, "kind": "path", "path": "Later", "recordId": "006000000000001AAA", "dueAt": "2030-01-02T04:04:05Z",
		"state": "pending", "attempts": float64(0), "error": ""}
	if len(first) != len(want) {
		t.Fatalf("keys: %v", first)
	}
	for k, v := range want {
		if first[k] != v {
			t.Fatalf("%s: got %v, want %v in %v", k, first[k], v, first)
		}
	}
	if g := items[0].(map[string]any); g["state"] != "failed" || g["error"] != "Limit Exceeded" || g["attempts"] != float64(3) {
		t.Fatalf("failed item: %v", g)
	}
	if g := items[2].(map[string]any); g["state"] != "running" || g["kind"] != "schedule" || g["recordId"] != "" {
		t.Fatalf("running schedule item: %v", g)
	}
	// A flow with no work has an empty list, never null.
	z, _ := deployFlowVersions(t, f.readFixture, "Z", "one")
	_ = z
	if got := flowRequest(t, f.readFixture, "GET", "/Z/scheduled", 200).(map[string]any)["items"]; got == nil || len(got.([]any)) != 0 {
		t.Fatalf("empty: %v", got)
	}
	code, body := f.do("GET", flowsPath+"/Nope/scheduled", "", false)
	wantFailure(t, "unknown flow", code, body, 404, "NOT_FOUND")
	code, body = f.do("POST", flowsPath+"/X/scheduled", "", false)
	wantFailure(t, "POST list", code, body, 405, "METHOD_NOT_ALLOWED")
}

func TestFlowScheduledListLimit(t *testing.T) {
	requireScheduledDB(t)
	f := newWriteFixture(t)
	x, _ := deployFlowVersions(t, f.readFixture, "X", "one")
	base := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	err := metadata.OwnerTx(t.Context(), f.s.pool, f.tenant, func(tx pgx.Tx) error {
		_, e := tx.Exec(t.Context(), `INSERT INTO sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at)
 SELECT $1,'0Sc'||lpad(g::text,15,'0'),'path',$2,'v','Later','006'||lpad(g::text,15,'0'),$3,$4::timestamptz+g*interval '1 minute' FROM generate_series(1,205) g`, f.tenant, x, f.user, base)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	items := flowRequest(t, f.readFixture, "GET", "/X/scheduled", 200).(map[string]any)["items"].([]any)
	if len(items) != 200 || items[0].(map[string]any)["id"] != "0Sc000000000000205" || items[199].(map[string]any)["id"] != "0Sc000000000000006" {
		t.Fatalf("%d items, first %v", len(items), items[0])
	}
	// A failed item due before all 205 pending ones still makes the list, first.
	failed := addScheduledItem(t, f.readFixture, x, 999, "path", "failed", base.Add(-time.Hour), 5, "boom")
	items = flowRequest(t, f.readFixture, "GET", "/X/scheduled", 200).(map[string]any)["items"].([]any)
	if len(items) != 200 || items[0].(map[string]any)["id"] != failed || items[1].(map[string]any)["id"] != "0Sc000000000000205" {
		t.Fatalf("%d items, first %v", len(items), items[0])
	}
}

func TestFlowScheduledDelete(t *testing.T) {
	requireScheduledDB(t)
	f := newWriteFixture(t)
	x, _ := deployFlowVersions(t, f.readFixture, "X", "one")
	y, _ := deployFlowVersions(t, f.readFixture, "Y", "one")
	due := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	pending := addScheduledItem(t, f.readFixture, x, 1, "path", "pending", due, 0, "")
	failed := addScheduledItem(t, f.readFixture, x, 2, "path", "failed", due, 2, "boom")
	running := addScheduledItem(t, f.readFixture, x, 3, "path", "running", due, 1, "")
	other := addScheduledItem(t, f.readFixture, y, 4, "path", "pending", due, 0, "")
	schedule := addScheduledItem(t, f.readFixture, x, 5, "schedule", "pending", due, 0, "")
	for _, id := range []string{pending, failed} {
		if code, body := f.do("DELETE", flowsPath+"/X/scheduled/"+id, "", false); code != 204 || body != nil {
			t.Fatalf("delete %s: %d %v", id, code, body)
		}
		if scheduledItemCount(t, f.readFixture, id) != 0 {
			t.Fatalf("%s still stored", id)
		}
	}
	// A running item belongs to the worker: refused, and still stored.
	code, body := f.do("DELETE", flowsPath+"/X/scheduled/"+running, "", false)
	wantFailure(t, "running", code, body, 409, "CONFLICT")
	if scheduledItemCount(t, f.readFixture, running) != 1 {
		t.Fatal("running item was removed")
	}
	// A schedule row is the flow's schedule itself; the worker would recreate it.
	code, body = f.do("DELETE", flowsPath+"/X/scheduled/"+schedule, "", false)
	wantFailure(t, "schedule", code, body, 409, "CONFLICT")
	if scheduledItemCount(t, f.readFixture, schedule) != 1 {
		t.Fatal("schedule row was removed")
	}
	// Unknown ids, deleted ids, another flow's id and an unknown flow are all 404 and change nothing.
	for _, x := range [][2]string{{"X", "0Sc999999999999999"}, {"X", pending}, {"X", other}, {"Nope", other}, {"X", "bad%20id"}} {
		code, body := f.do("DELETE", flowsPath+"/"+x[0]+"/scheduled/"+x[1], "", false)
		wantFailure(t, "delete "+x[0]+" "+x[1], code, body, 404, "NOT_FOUND")
	}
	if scheduledItemCount(t, f.readFixture, other) != 1 {
		t.Fatal("another flow's item was removed")
	}
	code, body = f.do("GET", flowsPath+"/X/scheduled/"+running, "", false)
	wantFailure(t, "GET item", code, body, 405, "METHOD_NOT_ALLOWED")
}

func TestFlowScheduledNeedsModifyAllData(t *testing.T) {
	requireScheduledDB(t)
	f := newWriteFixture(t)
	x, _ := deployFlowVersions(t, f.readFixture, "X", "one")
	id := addScheduledItem(t, f.readFixture, x, 1, "path", "pending", time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC), 0, "")
	viewAll := flowViewUser(f, "flows-sched-view-all", "Flows_Sched_View_All", "PermissionsViewAllData")
	for _, c := range [][2]string{{"GET", "/X/scheduled"}, {"DELETE", "/X/scheduled/" + id}, {"GET", "/Nope/scheduled"}, {"POST", "/X/scheduled"}} {
		code, out := viewAll.do(c[0], flowsPath+c[1], "", false)
		wantFailure(t, c[0]+" "+c[1], code, out, 403, "INSUFFICIENT_ACCESS")
	}
	if scheduledItemCount(t, f.readFixture, id) != 1 {
		t.Fatal("a refused delete removed the item")
	}
}
