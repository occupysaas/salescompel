package platform

import (
	"encoding/base64"
	"reflect"
	"testing"
	"time"
)

const outboundSetupDeliveries = "candidate/outboundDeliveries"

func TestOutboundDeliveryCursor(t *testing.T) {
	t.Parallel()
	id, at := outboundSetupDeliveryID(1), time.Date(2030, 1, 2, 3, 4, 5, 123456000, time.UTC)
	cursor := outboundDeliveryCursor(at, id)
	if got, gotID, ok := parseOutboundDeliveryCursor(cursor); !ok || !got.Equal(at) || gotID != id {
		t.Errorf("%v %s %v", got, gotID, ok)
	}
	bad := []string{"", "nope", id, cursor + "\n", cursor + "="}
	for _, raw := range []string{"", "1", "1_", "_" + id, "1_nope", "1_" + id + "x", "x_" + id, "-1_" + id, "+1_" + id, "01_" + id,
		"253402300800000000_" + id, "99999999999999999999_" + id} {
		bad = append(bad, base64.RawURLEncoding.EncodeToString([]byte(raw)))
	}
	for _, s := range bad {
		if _, _, ok := parseOutboundDeliveryCursor(s); ok {
			t.Errorf("%q is accepted", s)
		}
	}
}

func TestOutboundDeliveriesSetup(t *testing.T) {
	f := outboundSetupFixture(t)
	a, other := f.readFixture, outboundSetupOther(t, f)
	viewer := flowViewUser(f, "deliveries-view-all", "Deliveries_View_All", "PermissionsViewAllData")
	message := outboundSetupMessage(a, 1, "Account", "Sent", outboundSetupSource)
	id := outboundSetupDeliveryID
	base := time.Date(2030, 1, 2, 3, 4, 5, 123456000, time.UTC)
	foreignMessage := outboundSetupMessage(other, 2, "Account", "Sent", outboundSetupSource)
	foreign := outboundSetupDelivery(other, 90, foreignMessage, "pending", base, base)

	stamp := func(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) }
	// view is an answer's item for a delivery of outboundSetupDelivery.
	view := func(n int, state string, due, expires, created, updated time.Time) map[string]any {
		return map[string]any{"id": id(n), "messageId": message, "object": "Account", "message": "Sent", "recordId": "001000000000001AAA", "state": state,
			"attempts": 3.0, "dueAt": stamp(due), "expiresAt": stamp(expires), "createdAt": stamp(created), "updatedAt": stamp(updated), "lastError": "status", "lastStatus": 503.0}
	}
	empty := func() { f.sqlAs("DELETE FROM sc_flow.outbound_deliveries WHERE tenant_id=$1", f.tenant) }
	list := func(t *testing.T, query string) (items []any, next string) {
		t.Helper()
		page := lvRequest(t, a, "GET", outboundSetupDeliveries+query, nil, 200).(map[string]any)
		if len(page) != 2 {
			t.Fatal(page)
		}
		return page["items"].([]any), page["next"].(string)
	}
	left := func() (text string) {
		f.sqlScan(&text, "SELECT coalesce(string_agg(to_jsonb(d)::text,' ' ORDER BY id),'') FROM sc_flow.outbound_deliveries d WHERE tenant_id=$1", f.tenant)
		return text
	}

	t.Run("paging", func(t *testing.T) {
		size := outboundDeliveryPage
		outboundDeliveryPage = 2
		t.Cleanup(func() { outboundDeliveryPage = size })
		// A cursor that lost the microseconds would skip or repeat rows. The other
		// time of each row runs the other way, so the lists can't sort by it.
		at := func(n int) time.Time { return base.Add(time.Duration(n) * time.Microsecond) }
		for _, x := range []struct {
			n     int
			state string
			tick  int
		}{{5, "pending", 2}, {3, "sending", 1}, {1, "pending", 0}, {4, "pending", 1}, {2, "pending", 1}} {
			outboundSetupDelivery(a, x.n, message, x.state, at(x.tick), at(10-x.n))
		}
		for n, tick := range map[int]int{6: 0, 7: 1, 8: 1, 9: 2} {
			outboundSetupDelivery(a, n, message, "failed", at(10-n), at(tick))
		}
		f.sqlAs("UPDATE sc_flow.outbound_deliveries SET last_error=NULL,last_status=NULL WHERE tenant_id=$1 AND id=$2", f.tenant, id(5))
		day := 24 * time.Hour
		check := func(query string, wantNext bool, want ...any) string {
			t.Helper()
			items, next := list(t, query)
			if !reflect.DeepEqual(items, want) || (next != "") != wantNext {
				t.Errorf("%s: %q %v\nwant %v", query, next, items, want)
			}
			return next
		}
		// The oldest waiting first, also without a state.
		next := check("", true, view(1, "pending", at(0), at(0).Add(day), at(0), at(9)), view(2, "pending", at(1), at(1).Add(day), at(1), at(8)))
		// The last row of the page is delivered before the next page is read.
		f.sqlAs("DELETE FROM sc_flow.outbound_deliveries WHERE tenant_id=$1 AND id=$2", f.tenant, id(2))
		next = check("?state=waiting&before="+next, true, view(3, "sending", at(1), at(1).Add(day), at(1), at(7)), view(4, "pending", at(1), at(1).Add(day), at(1), at(6)))
		untried := view(5, "pending", at(2), at(2).Add(day), at(2), at(5))
		untried["lastError"], untried["lastStatus"] = "", 0.0
		check("?state=waiting&before="+next, false, untried)
		// The latest failure first. The last page is full, and it is the last.
		next = check("?state=failed", true, view(9, "failed", at(1), at(1).Add(day), at(1), at(2)), view(8, "failed", at(2), at(2).Add(day), at(2), at(1)))
		check("?state=failed&before="+next, false, view(7, "failed", at(3), at(3).Add(day), at(3), at(1)), view(6, "failed", at(4), at(4).Add(day), at(4), at(0)))
		for _, query := range []string{"?state=pending", "?state=%00", "?before=nope", "?state=failed&before=" + id(9)} {
			code, body := a.do("GET", outboundSetupDeliveries+query, "", false)
			wantFailure(t, query, code, body, 400, "INVALID_INPUT")
		}
	})
	t.Run("retry", func(t *testing.T) {
		empty()
		// The message is off: a retry is allowed, and the delivery waits.
		f.sqlAs("UPDATE sc_flow.outbound_messages SET sending=false WHERE tenant_id=$1", f.tenant)
		old := base.AddDate(-10, 0, 0)
		var answers []any
		for i, state := range []string{"failed", "pending"} {
			outboundSetupDelivery(a, i+1, message, state, old, old)
			before := time.Now().Truncate(time.Microsecond) // As the database stores it.
			got := lvRequest(t, a, "POST", outboundSetupDeliveries+"/"+id(i+1)+"/retry", nil, 200).(map[string]any)
			after := time.Now()
			due, err := time.Parse(time.RFC3339Nano, got["dueAt"].(string))
			if err != nil || due.Before(before) || due.After(after) {
				t.Errorf("%s: due %v, want from %v to %v: %v", state, due, before, after, err)
			}
			expires := due.Add(24 * time.Hour)
			if state == "pending" {
				expires = old.Add(24 * time.Hour)
			}
			// The attempts and the last error stay.
			if want := view(i+1, "pending", due, expires, old, due); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %v\nwant %v", state, got, want)
			}
			answers = append(answers, got)
		}
		if items, _ := list(t, ""); !reflect.DeepEqual(items, answers) {
			t.Errorf("stored %v\nwant %v", items, answers)
		}
	})
	t.Run("being sent", func(t *testing.T) {
		empty()
		sending := outboundSetupDelivery(a, 3, message, "sending", base, base)
		before := left()
		for _, x := range [][2]string{{"POST", "/retry"}, {"DELETE", ""}} {
			code, body := a.do(x[0], outboundSetupDeliveries+"/"+sending+x[1], "", false)
			wantFailure(t, x[0], code, body, 409, "CONFLICT")
		}
		if left() != before {
			t.Errorf("left %s, want %s", left(), before)
		}
	})
	t.Run("delete", func(t *testing.T) {
		empty()
		kept := outboundSetupDelivery(a, 3, message, "pending", base, base)
		before := left()
		for i, state := range []string{"failed", "pending"} {
			gone := outboundSetupDelivery(a, i+1, message, state, base, base)
			lvRequest(t, a, "DELETE", outboundSetupDeliveries+"/"+gone, nil, 204)
		}
		if left() != before {
			t.Errorf("left %s, want only %s", left(), kept)
		}
	})
	t.Run("not found", func(t *testing.T) {
		for _, x := range []string{id(1), "nope", foreign} {
			for _, y := range [][2]string{{"POST", "/retry"}, {"DELETE", ""}} {
				code, body := a.do(y[0], outboundSetupDeliveries+"/"+x+y[1], "", false)
				wantFailure(t, y[0]+" "+x, code, body, 404, "NOT_FOUND")
			}
		}
		// The other tenant still has its delivery, and sees no other.
		items := lvRequest(t, other, "GET", outboundSetupDeliveries, nil, 200).(map[string]any)["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["id"] != foreign || items[0].(map[string]any)["dueAt"] != stamp(base) {
			t.Errorf("another tenant: %v", items)
		}
	})
	t.Run("routes", func(t *testing.T) {
		for _, x := range []struct {
			verb, path string
			status     int
		}{{"POST", "", 405}, {"GET", "/" + id(3), 405}, {"GET", "/" + id(3) + "/retry", 405}, {"POST", "/" + id(3) + "/other", 404}, {"POST", "/" + id(3) + "/retry/x", 404}} {
			lvRequest(t, a, x.verb, outboundSetupDeliveries+x.path, nil, x.status)
		}
	})
	t.Run("access", func(t *testing.T) {
		before := left()
		// Also for a query, a path and a verb that would be refused otherwise.
		for _, x := range [][2]string{{"GET", ""}, {"GET", "?state=nope"}, {"POST", ""}, {"DELETE", "/" + id(3)}, {"POST", "/" + id(3) + "/retry"}, {"GET", "/" + id(3)}, {"GET", "/a/b/c"}} {
			code, body := viewer.do(x[0], outboundSetupDeliveries+x[1], "", false)
			wantFailure(t, x[0]+" "+x[1], code, body, 403, "INSUFFICIENT_ACCESS")
		}
		if left() != before {
			t.Error("a refused request changed a delivery")
		}
	})
	// blocked waits until n requests wait for a lock of the session pid.
	blocked := func(t *testing.T, pid, n int) {
		t.Helper()
		for deadline, waiting := time.Now().Add(time.Minute), 0; waiting != n; time.Sleep(10 * time.Millisecond) {
			if err := f.s.pool.QueryRow(t.Context(), "SELECT count(*) FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid))", pid).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d of %d requests wait for the lock", waiting, n)
			}
		}
	}
	// A worker's claim that commits while a retry and a delete wait for their
	// rows wins: neither may change a delivery that is being sent.
	t.Run("claimed meanwhile", func(t *testing.T) {
		ctx := t.Context()
		empty()
		for n := 1; n <= 2; n++ {
			outboundSetupDelivery(a, n, message, "pending", base, base)
		}
		tx, err := f.s.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		var pid int
		if err = tx.QueryRow(ctx, `WITH claimed AS (UPDATE sc_flow.outbound_deliveries SET state='sending',lease_owner='token',lease_until=now()+interval '1 hour' WHERE tenant_id=$1 RETURNING id)
 SELECT pg_backend_pid() FROM claimed LIMIT 1`, f.tenant).Scan(&pid); err != nil {
			t.Fatal(err)
		}
		codes := make(chan int, 2)
		for _, x := range [][2]string{{"POST", "/" + id(1) + "/retry"}, {"DELETE", "/" + id(2)}} {
			go func() {
				code, _ := a.do(x[0], outboundSetupDeliveries+x[1], "", false)
				codes <- code
			}()
		}
		blocked(t, pid, 2)
		if err = tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if one, two := <-codes, <-codes; one != 409 || two != 409 {
			t.Errorf("%d and %d, want 409 twice", one, two)
		}
		var sending int
		f.sqlScan(&sending, "SELECT count(*) FROM sc_flow.outbound_deliveries WHERE tenant_id=$1 AND state='sending' AND lease_owner='token' AND updated_at=$2", f.tenant, base)
		if sending != 2 {
			t.Errorf("%d of 2 deliveries are still being sent: %s", sending, left())
		}
	})
	// A retry waits for the deletion of its message before it locks the
	// delivery. The other order would deadlock with the deletion.
	t.Run("deleted message", func(t *testing.T) {
		ctx := t.Context()
		empty()
		outboundSetupDelivery(a, 1, message, "pending", base, base)
		tx, err := f.s.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		var pid int
		if err = tx.QueryRow(ctx, "SELECT pg_backend_pid() FROM sc_flow.outbound_messages WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.tenant, message).Scan(&pid); err != nil {
			t.Fatal(err)
		}
		codes := make(chan int, 1)
		go func() {
			code, _ := a.do("POST", outboundSetupDeliveries+"/"+id(1)+"/retry", "", false)
			codes <- code
		}()
		blocked(t, pid, 1)
		for _, sql := range []string{"DELETE FROM sc_flow.outbound_deliveries WHERE tenant_id=$1", "DELETE FROM sc_flow.outbound_messages WHERE tenant_id=$1"} {
			if _, err = tx.Exec(ctx, sql, f.tenant); err != nil {
				t.Fatal(err)
			}
		}
		if err = tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if code := <-codes; code != 404 {
			t.Errorf("a retry of a delivery that is gone: %d", code)
		}
	})
}
