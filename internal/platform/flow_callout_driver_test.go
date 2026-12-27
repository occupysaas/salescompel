package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/callout"
	"salescompel/internal/records"
)

// TestFlowCalloutREST: a REST call of a callout graph runs each input as one
// interview in a segment driver, with no records connection or catalog lock
// held during the callout, one callout budget for the whole request, and
// never inside a bound transaction (Plan 105 Task 26).
func TestFlowCalloutREST(t *testing.T) {
	c := newFlowCalloutFixture(t)
	ctx := context.Background()
	seedAction(t, c.readFixture, "Echo1", echoFlow(1, ""), true)

	t.Run("one call", func(t *testing.T) {
		c.setHook(func(int) error {
			if n := c.rt.pool.Stat().AcquiredConns(); n != 0 {
				return fmt.Errorf("%d records connections held during the callout", n)
			}
			// A metadata change takes the catalog lock exclusively; it
			// completes while the callout waits. The timeout is reached
			// only by a hang.
			return pgx.BeginFunc(ctx, c.s.pool, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '20s'"); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", records.CatalogLock)
				return err
			})
		})
		defer c.setHook(nil)
		code, rows := c.post(t, "Echo1", `{"inputs":[{"id":"ok"}]}`)
		if code != 200 || len(rows) != 1 || rows[0]["isSuccess"] != true || rowOutput(rows[0], "out") != "pong ok" {
			t.Fatalf("%d %v", code, rows)
		}
		if n := c.requests(); n != 1 {
			t.Fatalf("the listener received %d requests, want 1", n)
		}
		if err := c.hookErr(); err != nil {
			t.Fatalf("during the callout: %v", err)
		}
		if n := c.rt.pool.Stat().AcquiredConns(); n != 0 {
			t.Fatalf("%d records connections held after the call", n)
		}
	})

	t.Run("describe as a flow without callouts", func(t *testing.T) {
		seedAction(t, c.readFixture, "EchoPlain", echoFlow(0, ""), true)
		code, got := c.do("GET", flowActionsPath+"/Echo1", "", false)
		plainCode, plain := c.do("GET", flowActionsPath+"/EchoPlain", "", false)
		g, _ := got.(map[string]any)
		want, _ := plain.(map[string]any)
		if code != 200 || plainCode != 200 || g == nil || want == nil || g["name"] != "Echo1" {
			t.Fatal(code, got, plainCode, plain)
		}
		want["name"] = "Echo1"
		if !reflect.DeepEqual(g, want) {
			t.Fatalf("describe of a callout graph:\n%v\nwant\n%v", g, want)
		}
	})

	t.Run("three inputs share one budget", func(t *testing.T) {
		before := c.requests()
		code, rows := c.post(t, "Echo1", `{"inputs":[{"id":"a"},{"id":"b"},{"id":"c"}]}`)
		if code != 200 || len(rows) != 3 || c.requests()-before != 3 {
			t.Fatalf("%d %v, %d requests", code, rows, c.requests()-before)
		}
		for i, id := range []string{"a", "b", "c"} {
			if rows[i]["isSuccess"] != true || rowOutput(rows[i], "out") != "pong "+id {
				t.Fatalf("input %d: %v", i, rows[i])
			}
		}
		cf, p := c.lookup(t, "Echo1")
		budget := callout.NewBudget()
		in := map[string]json.RawMessage{"id": json.RawMessage(`"ok"`)}
		results, err := c.rt.runCalloutFlow(ctx, p, cf, []map[string]json.RawMessage{in, in, in}, budget, time.Now())
		if err != nil || len(results) != 3 {
			t.Fatal(err, results)
		}
		for i, res := range results {
			if !res.OK {
				t.Fatalf("input %d: %+v", i, res)
			}
		}
		if n := budget.Count(); n != 3 {
			t.Fatalf("the request's budget counted %d callouts, want 3", n)
		}
	})

	t.Run("too many requests", func(t *testing.T) {
		before := c.requests()
		code, rows := c.post(t, "Echo1", `{"inputs":[`+strings.Repeat(`{"id":"x"},`, 2000)+`{"id":"x"}]}`)
		if code != 400 || len(rows) != 2001 || c.requests() != before {
			t.Fatalf("%d, %d rows, %d requests", code, len(rows), c.requests()-before)
		}
		for i, row := range rows {
			if rowCode(row) != "UNKNOWN_EXCEPTION" || rowOutput(row, "Flow__InterviewStatus") != "Error" {
				t.Fatal(i, row)
			}
		}
	})

	t.Run("a bound transaction is refused", func(t *testing.T) {
		cf, p := c.lookup(t, "Echo1")
		tx, err := c.rt.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		bound := *c.rt
		bound.tx = tx
		before := c.requests()
		in := map[string]json.RawMessage{"id": json.RawMessage(`"ok"`)}
		results, err := bound.runCalloutFlow(ctx, p, cf, []map[string]json.RawMessage{in}, callout.NewBudget(), time.Now())
		if !errors.Is(err, errCalloutInTx) || results != nil || c.requests() != before {
			t.Fatalf("%v %v, %d requests", err, results, c.requests()-before)
		}
	})
}

// TestCatalogChangedDuringCallout: a change committed during the callout that
// touches what the graph uses faults CALLOUT_CATALOG_CHANGED; one that
// doesn't lets the interview go on (Review Focus 6, REST).
func TestCatalogChangedDuringCallout(t *testing.T) {
	c := newFlowCalloutFixture(t)
	seedAction(t, c.readFixture, "Echo1", echoFlow(1, ""), true)

	t.Run("unrelated change continues", func(t *testing.T) {
		c.setHook(func(int) error {
			return c.ownerChange("UPDATE sc_catalog.objects SET label=label||' x' WHERE tenant_id=$1 AND api_name='Lead'")
		})
		defer c.setHook(nil)
		code, rows := c.post(t, "Echo1", `{"inputs":[{"id":"ok"}]}`)
		if err := c.hookErr(); err != nil {
			t.Fatal(err)
		}
		if code != 200 || len(rows) != 1 || rows[0]["isSuccess"] != true || rowOutput(rows[0], "out") != "pong ok" {
			t.Fatalf("%d %v", code, rows)
		}
	})

	t.Run("a changed registration faults", func(t *testing.T) {
		c.setHook(func(int) error {
			return c.ownerChange("UPDATE sc_setup.external_service_registrations SET revision=revision+1 WHERE tenant_id=$1 AND name='Echo'")
		})
		defer c.setHook(nil)
		code, rows := c.post(t, "Echo1", `{"inputs":[{"id":"ok"}]}`)
		if err := c.hookErr(); err != nil {
			t.Fatal(err)
		}
		if code != 400 || len(rows) != 1 || rowCode(rows[0]) != "CALLOUT_CATALOG_CHANGED" || rowOutput(rows[0], "out") != nil {
			t.Fatalf("%d %v", code, rows)
		}
		if n := c.failures(t, "Echo1", "CALLOUT_CATALOG_CHANGED"); n != 1 {
			t.Fatalf("%d failures logged, want 1", n)
		}
	})

	t.Run("a registration the graph doesn't use faults", func(t *testing.T) {
		// A subflow compiles against the first segment's catalog and its
		// registrations aren't in the parent's fingerprint: any changed
		// registration fails the callout.
		c.seedService(t, "Other")
		c.setHook(func(int) error {
			return c.ownerChange("UPDATE sc_setup.external_service_registrations SET revision=revision+1 WHERE tenant_id=$1 AND name='Other'")
		})
		defer c.setHook(nil)
		before := c.requests()
		code, rows := c.post(t, "Echo1", `{"inputs":[{"id":"ok"}]}`)
		if err := c.hookErr(); err != nil {
			t.Fatal(err)
		}
		if code != 400 || len(rows) != 1 || rowCode(rows[0]) != "CALLOUT_CATALOG_CHANGED" || c.requests()-before != 1 {
			t.Fatalf("%d %v, %d requests", code, rows, c.requests()-before)
		}
	})

	t.Run("a change before the interview starts", func(t *testing.T) {
		const message = "The setup this flow uses changed before the interview started, so it didn't run."
		cf, p := c.lookup(t, "Echo1")
		if err := c.ownerChange("UPDATE sc_setup.external_service_registrations SET revision=revision+1 WHERE tenant_id=$1 AND name='Echo'"); err != nil {
			t.Fatal(err)
		}
		before := c.requests()
		in := map[string]json.RawMessage{"id": json.RawMessage(`"ok"`)}
		results, err := c.rt.runCalloutFlow(context.Background(), p, cf, []map[string]json.RawMessage{in}, callout.NewBudget(), time.Now())
		if err != nil || len(results) != 1 || c.requests() != before {
			t.Fatalf("%v %+v, %d requests", err, results, c.requests()-before)
		}
		if res := results[0]; res.OK || len(res.Errors) != 1 || res.Errors[0].StatusCode != "CALLOUT_CATALOG_CHANGED" || res.Errors[0].Message != message {
			t.Fatalf("%+v", res)
		}
		n := scopedCount(t, c.s.pool, c.tenant, "SELECT count(*) FROM sc_flow.interview_failures WHERE tenant_id=$1 AND flow_name=$2 AND code=$3 AND message=$4",
			c.tenant, "Echo1", "CALLOUT_CATALOG_CHANGED", message)
		if n != 1 {
			t.Fatalf("%d failures logged, want 1", n)
		}
	})
}

// TestCalloutAccessChangedDuringCallout: the caller's access changed during
// the first callout (another profile, the permission revision bumped) fails
// the interview CALLOUT_CATALOG_CHANGED before the second callout: the
// records transaction would otherwise go on with the old access.
func TestCalloutAccessChangedDuringCallout(t *testing.T) {
	c := newFlowCalloutFixture(t)
	seedAction(t, c.readFixture, "Echo2", echoFlow(2, ""), true)
	c.setHook(func(n int) error {
		if n != 1 {
			return nil
		}
		return c.moveProfile("Standard User")
	})
	defer c.setHook(nil)
	code, rows := c.post(t, "Echo2", `{"inputs":[{"id":"ok"}]}`)
	if err := c.hookErr(); err != nil {
		t.Fatal(err)
	}
	if code != 400 || len(rows) != 1 || rowCode(rows[0]) != "CALLOUT_CATALOG_CHANGED" || c.requests() != 1 {
		t.Fatalf("%d %v, %d requests", code, rows, c.requests())
	}
	if n := c.failures(t, "Echo2", "CALLOUT_CATALOG_CHANGED"); n != 1 {
		t.Fatalf("%d failures logged, want 1", n)
	}
}

// TestCalloutAccessLostDuringCallout: a user deactivated during a callout
// resolves no access when the next segment begins, and nothing more is
// sent. Since a request went out, the call doesn't fail as a whole: the
// interviews before keep their results, the failed one gets the "after it
// called out" text and the rest the "didn't run" text. A first interview
// that fails before any callout fails the call as a whole (500 over HTTP).
func TestCalloutAccessLostDuringCallout(t *testing.T) {
	c := newFlowCalloutFixture(t)
	seedAction(t, c.readFixture, "Echo1", echoFlow(1, ""), true)
	t.Run("first interview before any callout", func(t *testing.T) {
		cf, p := c.lookup(t, "Echo1")
		if err := c.setActive(false); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := c.setActive(true); err != nil {
				t.Error(err)
			}
		})
		before := c.requests()
		in := map[string]json.RawMessage{"id": json.RawMessage(`"ok"`)}
		results, err := c.rt.runCalloutFlow(context.Background(), p, cf, []map[string]json.RawMessage{in, in}, callout.NewBudget(), time.Now())
		if !errors.Is(err, errInactiveUser) || results != nil || c.requests() != before {
			t.Fatalf("%v %+v, %d requests", err, results, c.requests()-before)
		}
		if err := c.setActive(true); err != nil {
			t.Fatal(err)
		}
	})
	seedAction(t, c.readFixture, "Echo2", echoFlow(2, ""), true)
	t.Cleanup(func() {
		if err := c.setActive(true); err != nil {
			t.Error(err)
		}
	})
	deactivateAt := func(hit int) {
		c.setHook(func(n int) error {
			if n != hit {
				return nil
			}
			return c.setActive(false)
		})
	}
	defer c.setHook(nil)

	const (
		afterCallout = "The interview failed after it called out; its changes were rolled back."
		notRun       = "The interview didn't run because the request failed."
	)
	failedWith := func(row map[string]any, message string) bool {
		return rowCode(row) == "UNKNOWN_EXCEPTION" && rowMessage(row) == message && rowOutput(row, "Flow__InterviewStatus") == "Error"
	}

	t.Run("first interview", func(t *testing.T) {
		before := c.requests()
		deactivateAt(before + 1)
		code, rows := c.post(t, "Echo2", `{"inputs":[{"id":"a"},{"id":"b"}]}`)
		if err := c.hookErr(); err != nil {
			t.Fatal(err)
		}
		if code != 400 || len(rows) != 2 || c.requests()-before != 1 {
			t.Fatalf("%d %v, %d requests", code, rows, c.requests()-before)
		}
		if !failedWith(rows[0], afterCallout) || !failedWith(rows[1], notRun) {
			t.Fatalf("%v", rows)
		}
		if err := c.setActive(true); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("later interview", func(t *testing.T) {
		before := c.requests()
		deactivateAt(before + 2) // the second interview's callout
		code, rows := c.post(t, "Echo1", `{"inputs":[{"id":"a"},{"id":"b"},{"id":"c"}]}`)
		if err := c.hookErr(); err != nil {
			t.Fatal(err)
		}
		if code != 200 || len(rows) != 3 || c.requests()-before != 2 {
			t.Fatalf("%d %v, %d requests", code, rows, c.requests()-before)
		}
		if rows[0]["isSuccess"] != true || rowOutput(rows[0], "out") != "pong a" {
			t.Fatalf("the first interview: %v", rows[0])
		}
		if !failedWith(rows[1], afterCallout) || !failedWith(rows[2], notRun) {
			t.Fatalf("%v", rows[1:])
		}
	})
}

// TestCalloutPrincipalAccess (REST): access to the External Credential
// principal lost during the first callout refuses the second callout of the
// same interview, and a user without access sends nothing (Review Focus 11).
func TestCalloutPrincipalAccess(t *testing.T) {
	c := newFlowCalloutFixture(t)
	seedAction(t, c.readFixture, "Echo2", echoFlow(2, ""), true)
	c.setHook(func(n int) error {
		if n != 1 {
			return nil
		}
		return scopedExec(c.s.pool, c.tenant, "DELETE FROM sc_setup.external_credential_principal_access WHERE tenant_id=$1", c.tenant)
	})
	defer c.setHook(nil)
	// The refusal names the credential, the method and the External
	// Credential, and no value of the call.
	const marker = "access-marker-26"
	want := (&callout.Error{Credential: "Svc", Method: http.MethodGet, Kind: callout.KindAccess, External: "EchoExt"}).Error()
	refused := func(row map[string]any) bool {
		msg := rowMessage(row)
		return rowCode(row) == "CALLOUT_FAILED" && msg == want && !strings.Contains(msg, marker) && !strings.Contains(msg, "pong")
	}
	code, rows := c.post(t, "Echo2", `{"inputs":[{"id":"`+marker+`"}]}`)
	if err := c.hookErr(); err != nil {
		t.Fatal(err)
	}
	if code != 400 || len(rows) != 1 || !refused(rows[0]) || c.requests() != 1 {
		t.Fatalf("%d %v, %d requests; want the message %q", code, rows, c.requests(), want)
	}
	code, rows = c.post(t, "Echo2", `{"inputs":[{"id":"`+marker+`"}]}`)
	if code != 400 || len(rows) != 1 || !refused(rows[0]) || c.requests() != 1 {
		t.Fatalf("without access: %d %v, %d requests", code, rows, c.requests())
	}
}

// TestFlowCalloutAfterWriteFaults (REST): a write then a callout faults
// CALLOUT_UNCOMMITTED_WORK; nothing is sent, the write is rolled back and
// the failure is logged (Review Focus 8).
func TestFlowCalloutAfterWriteFaults(t *testing.T) {
	c := newFlowCalloutFixture(t)
	name := fmt.Sprintf("after-write-%d", time.Now().UnixNano())
	seedAction(t, c.readFixture, "EchoWrite", echoFlow(1, name), true)
	code, rows := c.post(t, "EchoWrite", `{"inputs":[{"id":"ok"}]}`)
	if code != 400 || len(rows) != 1 || rowCode(rows[0]) != "CALLOUT_UNCOMMITTED_WORK" || c.requests() != 0 {
		t.Fatalf("%d %v, %d requests", code, rows, c.requests())
	}
	code, body := c.query("SELECT Id FROM Account WHERE Name = '" + name + "'")
	if res, _ := body.(map[string]any); code != 200 || res["totalSize"] != float64(0) {
		t.Fatalf("the write was kept: %d %v", code, body)
	}
	n := scopedCount(t, c.s.pool, c.tenant, "SELECT count(*) FROM sc_flow.interview_failures WHERE tenant_id=$1 AND flow_name=$2 AND code=$3 AND element=$4",
		c.tenant, "EchoWrite", "CALLOUT_UNCOMMITTED_WORK", "Call1")
	if n != 1 {
		t.Fatalf("%d failures logged, want 1", n)
	}
}
