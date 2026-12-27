package platform

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// echoStartFlow is a screen flow that calls Echo.getEcho with its input
// recordId before its first screen, S2, which shows the answer.
const echoStartFlow = "<Flow><label>Echo first</label><processType>Flow</processType>" +
	"<start><connector><targetReference>Call1</targetReference></connector></start>" +
	"<variables><name>recordId</name><dataType>String</dataType><isInput>true</isInput></variables>" +
	"<variables><name>out</name><dataType>String</dataType></variables>" +
	"<actionCalls><name>Call1</name><actionName>Echo.getEcho</actionName><actionType>externalService</actionType>" +
	"<connector><targetReference>S2</targetReference></connector>" +
	"<inputParameters><name>id</name><value><elementReference>recordId</elementReference></value></inputParameters>" +
	"<outputParameters><name>200</name><assignToReference>out</assignToReference></outputParameters></actionCalls>" +
	"<screens><name>S2</name><label>Answer</label><allowBack>false</allowBack><allowFinish>true</allowFinish><allowPause>false</allowPause>" +
	"<fields><name>Shown</name><fieldText>&lt;p&gt;{!out}&lt;/p&gt;</fieldText><fieldType>DisplayText</fieldType></fields>" +
	"<showFooter>true</showFooter><showHeader>true</showHeader></screens></Flow>"

// interviewRows counts the rows of the fixture's runs whose request id is requestID.
func (c *flowCalloutFixture) interviewRows(t *testing.T, requestID string) int {
	t.Helper()
	return scopedCount(t, c.s.pool, c.tenant, "SELECT count(*) FROM sc_flow.interviews WHERE tenant_id=$1 AND request_id=$2", c.tenant, requestID)
}

// TestScreenFlowStartCallout: a start whose flow calls out before its first
// screen calls out once and answers that screen with the output; the mark
// is cleared when the start saves.
func TestScreenFlowStartCallout(t *testing.T) {
	c := newFlowCalloutFixture(t)
	seedAction(t, c.readFixture, "EchoFirst", echoStartFlow, true)
	r := lvRequest(t, c.readFixture, "POST", screenAPI+"/EchoFirst/runs",
		map[string]any{"requestId": "first", "inputs": map[string]any{"recordId": "first"}}, 201).(map[string]any)
	if r["status"] != "running" || screenName(r) != "S2" || !strings.Contains(stringJSON(r["screen"]), "pong first") {
		t.Fatal(r)
	}
	if n := c.requests(); n != 1 {
		t.Fatalf("the listener received %d requests, want 1", n)
	}
	if n := c.unmarked(t, r["id"].(string)); n != 1 {
		t.Fatal("the busy mark wasn't cleared")
	}
}

// TestScreenFlowStartRefused: a start of a callout graph whose input holds a
// NUL is refused with 400 INVALID_INPUT, leaves no row and sends nothing.
func TestScreenFlowStartRefused(t *testing.T) {
	c := newFlowCalloutFixture(t)
	seedAction(t, c.readFixture, "EchoFirst", echoStartFlow, true)
	out := lvRequest(t, c.readFixture, "POST", screenAPI+"/EchoFirst/runs",
		map[string]any{"requestId": "refused", "inputs": map[string]any{"recordId": "x\x00y"}}, 400)
	if code, _ := failure(out); code != "INVALID_INPUT" {
		t.Fatal(out)
	}
	if n := c.interviewRows(t, "refused"); n != 0 {
		t.Fatalf("%d rows left", n)
	}
	if n := c.requests(); n != 0 {
		t.Fatalf("the listener received %d requests", n)
	}
}

// TestScreenFlowCalloutMarkRenewed: before the callout the mark is renewed
// to the callout's deadline plus 60 s (D105-17): the timeout is
// min(120 s, budget left), and a fresh budget has 120 s left, so the mark
// ends no earlier than the moment before the step was sent plus 180 s. A
// slow machine can only make that pass (AGENTS.md, "Timing in tests").
func TestScreenFlowCalloutMarkRenewed(t *testing.T) {
	c := newFlowCalloutFixture(t)
	seedAction(t, c.readFixture, "EchoScreen", echoScreenFlow(""), true)
	r := c.startScreen(t, "EchoScreen", "renewed")
	id := r["id"].(string)
	sent := time.Now() // before the step is sent, so before its mark
	c.setHook(func(int) error {
		var until *time.Time
		err := scopedTx(c.s.pool, c.tenant, func(tx pgx.Tx) error {
			return tx.QueryRow(context.Background(), "SELECT busy_until FROM sc_flow.interviews WHERE tenant_id=$1 AND id=$2", c.tenant, id).Scan(&until)
		})
		switch {
		case err != nil:
			return err
		case until == nil:
			return errors.New("the run isn't marked during the callout")
		case until.Before(sent.Add(120*time.Second + 60*time.Second)):
			return fmt.Errorf("the mark ends at %v, before the step was sent + 180 s", until)
		}
		return nil
	})
	defer c.setHook(nil)
	out := lvRequest(t, c.readFixture, "POST", savedRuns+"/"+id+"/next", nextBody(r, "abc"), 200).(map[string]any)
	if err := c.hookErr(); err != nil {
		t.Fatal(err)
	}
	if out["status"] != "running" || screenName(out) != "S2" || c.requests() != 1 {
		t.Fatalf("%v, %d requests", out, c.requests())
	}
}

// TestScreenFlowCalloutAccessChanged: the user's profile changed during the
// callout fails the step with CALLOUT_CATALOG_CHANGED; the run answers as
// failed and its row is deleted.
func TestScreenFlowCalloutAccessChanged(t *testing.T) {
	c := newFlowCalloutFixture(t)
	seedAction(t, c.readFixture, "EchoScreen", echoScreenFlow(""), true)
	r := c.startScreen(t, "EchoScreen", "access")
	id := r["id"].(string)
	c.setHook(func(n int) error {
		if n != 1 {
			return nil
		}
		return c.moveProfile("Standard User")
	})
	defer c.setHook(nil)
	out := lvRequest(t, c.readFixture, "POST", savedRuns+"/"+id+"/next", nextBody(r, "abc"), 200).(map[string]any)
	if err := c.hookErr(); err != nil {
		t.Fatal(err)
	}
	if out["status"] != "failed" || out["screen"] != nil || c.requests() != 1 {
		t.Fatalf("%v, %d requests", out, c.requests())
	}
	if n := c.failures(t, "EchoScreen", "CALLOUT_CATALOG_CHANGED"); n != 1 {
		t.Fatalf("%d failures logged, want 1", n)
	}
	if n := c.interviewRows(t, "access"); n != 0 {
		t.Fatal("the failed run's row was kept")
	}
}
