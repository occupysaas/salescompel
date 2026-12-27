package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// echoScreenFlow is a screen flow: the screen S1 asks for Key, the action
// Call1 calls Echo.getEcho with it, and the screen S2 shows the answer. With
// account set, an Account so named is created between S1 and the call.
func echoScreenFlow(account string) string {
	var b strings.Builder
	after := "Call1"
	if account != "" {
		after = "Make"
	}
	b.WriteString("<Flow><label>Echo screens</label><processType>Flow</processType>")
	b.WriteString("<start><connector><targetReference>S1</targetReference></connector></start>")
	b.WriteString("<variables><name>out</name><dataType>String</dataType></variables>")
	b.WriteString("<screens><name>S1</name><label>Ask</label><allowBack>false</allowBack><allowFinish>true</allowFinish><allowPause>false</allowPause>" +
		"<connector><targetReference>" + after + "</targetReference></connector>" +
		"<fields><name>Key</name><dataType>String</dataType><fieldText>Key</fieldText><fieldType>InputField</fieldType><isRequired>true</isRequired></fields>" +
		"<showFooter>true</showFooter><showHeader>true</showHeader></screens>")
	if account != "" {
		b.WriteString("<recordCreates><name>Make</name><connector><targetReference>Call1</targetReference></connector><inputAssignments><field>Name</field>" +
			"<value><stringValue>" + account + "</stringValue></value></inputAssignments><object>Account</object></recordCreates>")
	}
	b.WriteString("<actionCalls><name>Call1</name><actionName>Echo.getEcho</actionName><actionType>externalService</actionType>" +
		"<connector><targetReference>S2</targetReference></connector>" +
		"<inputParameters><name>id</name><value><elementReference>Key</elementReference></value></inputParameters>" +
		"<outputParameters><name>200</name><assignToReference>out</assignToReference></outputParameters></actionCalls>")
	b.WriteString("<screens><name>S2</name><label>Answer</label><allowBack>false</allowBack><allowFinish>true</allowFinish><allowPause>false</allowPause>" +
		"<fields><name>Shown</name><fieldText>&lt;p&gt;{!out}&lt;/p&gt;</fieldText><fieldType>DisplayText</fieldType></fields>" +
		"<showFooter>true</showFooter><showHeader>true</showHeader></screens>")
	b.WriteString("</Flow>")
	return b.String()
}

// startScreen starts the screen flow name and returns the run at S1.
func (c *flowCalloutFixture) startScreen(t *testing.T, name, requestID string) map[string]any {
	t.Helper()
	r := lvRequest(t, c.readFixture, "POST", screenAPI+"/"+name+"/runs", map[string]any{"requestId": requestID}, 201).(map[string]any)
	if r["status"] != "running" || screenName(r) != "S1" {
		t.Fatal(r)
	}
	return r
}

// screenName returns the name of the run's screen, or "".
func screenName(r map[string]any) string {
	s, _ := r["screen"].(map[string]any)
	name, _ := s["name"].(string)
	return name
}

// nextBody is the next step of the run r with the answer key.
func nextBody(r map[string]any, key string) map[string]any {
	return map[string]any{"revision": r["revision"], "answers": map[string]any{"Key": key}}
}

// submit is readFixture.do for the listener, where a test can't stop: it
// returns the status and the decoded body.
func (c *flowCalloutFixture) submit(method, path string, body any) (int, any, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return 0, nil, err
	}
	r := httptest.NewRequest(method, apiBase+path, bytes.NewReader(data))
	r.Header.Set("Authorization", "Bearer "+c.token)
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	var out any
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			return w.Code, nil, err
		}
	}
	return w.Code, out, nil
}

// marked reports whether the run id has an unexpired busy mark.
func (c *flowCalloutFixture) marked(id string) (bool, error) {
	var n int
	err := scopedTx(c.s.pool, c.tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM sc_flow.interviews WHERE tenant_id=$1 AND id=$2
 AND busy_token IS NOT NULL AND busy_until>now()`, c.tenant, id).Scan(&n)
	})
	return n == 1, err
}

// unmarked counts the rows of the run id without a busy mark.
func (c *flowCalloutFixture) unmarked(t *testing.T, id string) int {
	t.Helper()
	return scopedCount(t, c.s.pool, c.tenant, `SELECT count(*) FROM sc_flow.interviews WHERE tenant_id=$1 AND id=$2
 AND busy_token IS NULL AND busy_until IS NULL`, c.tenant, id)
}

// TestScreenFlowCallout: a screen step of a callout graph calls out once,
// with no records connection held and the run marked busy during the
// callout, and its next screen shows the answer; the mark is cleared when
// the step saves (Plan 105 Task 27).
func TestScreenFlowCallout(t *testing.T) {
	c := newFlowCalloutFixture(t)
	seedAction(t, c.readFixture, "EchoScreen", echoScreenFlow(""), true)
	r := c.startScreen(t, "EchoScreen", "one")
	id := r["id"].(string)
	if n := c.requests(); n != 0 {
		t.Fatalf("the start sent %d requests", n)
	}
	c.setHook(func(int) error {
		if n := c.rt.pool.Stat().AcquiredConns(); n != 0 {
			return fmt.Errorf("%d records connections held during the callout", n)
		}
		ok, err := c.marked(id)
		if err == nil && !ok {
			err = errors.New("the run isn't marked busy during the callout")
		}
		return err
	})
	defer c.setHook(nil)
	out := lvRequest(t, c.readFixture, "POST", savedRuns+"/"+id+"/next", nextBody(r, "abc"), 200).(map[string]any)
	if err := c.hookErr(); err != nil {
		t.Fatalf("during the callout: %v", err)
	}
	revision := r["revision"].(float64) + 1
	if out["status"] != "running" || screenName(out) != "S2" || out["revision"] != revision ||
		!strings.Contains(stringJSON(out["screen"]), "pong abc") {
		t.Fatal(out)
	}
	if n := c.requests(); n != 1 {
		t.Fatalf("the listener received %d requests, want 1", n)
	}
	if n := c.unmarked(t, id); n != 1 {
		t.Fatal("the busy mark wasn't cleared")
	}
	if n := c.rt.pool.Stat().AcquiredConns(); n != 0 {
		t.Fatalf("%d records connections held after the step", n)
	}
	// One more step, from the last screen, finishes the run and deletes it.
	done := lvRequest(t, c.readFixture, "POST", savedRuns+"/"+id+"/next", map[string]any{"revision": out["revision"]}, 200).(map[string]any)
	if done["status"] != "finished" || done["screen"] != nil || c.requests() != 1 {
		t.Fatalf("%v, %d requests", done, c.requests())
	}
	if n := scopedCount(t, c.s.pool, c.tenant, "SELECT count(*) FROM sc_flow.interviews WHERE tenant_id=$1 AND id=$2", c.tenant, id); n != 0 {
		t.Fatal("the finished run's row was kept")
	}
}

// TestScreenFlowStepBusy: the same step submitted again while the first
// submit calls out is refused with 409 STEP_IN_PROGRESS and sends nothing;
// the first submit goes on (Review Focus 7).
func TestScreenFlowStepBusy(t *testing.T) {
	c := newFlowCalloutFixture(t)
	seedAction(t, c.readFixture, "EchoScreen", echoScreenFlow(""), true)
	r := c.startScreen(t, "EchoScreen", "busy")
	path := savedRuns + "/" + r["id"].(string) + "/next"
	c.setHook(func(int) error {
		code, body, err := c.submit("POST", path, nextBody(r, "again"))
		if err != nil {
			return err
		}
		if got, _ := failure(body); code != 409 || got != "STEP_IN_PROGRESS" {
			return fmt.Errorf("the second submit: %d %v", code, body)
		}
		return nil
	})
	defer c.setHook(nil)
	out := lvRequest(t, c.readFixture, "POST", path, nextBody(r, "abc"), 200).(map[string]any)
	if err := c.hookErr(); err != nil {
		t.Fatal(err)
	}
	if n := c.requests(); n != 1 {
		t.Fatalf("the listener received %d requests, want 1", n)
	}
	if out["status"] != "running" || screenName(out) != "S2" || !strings.Contains(stringJSON(out["screen"]), "pong abc") {
		t.Fatal(out)
	}
}

// TestScreenFlowCalloutAfterWrite (screen part of TestCalloutAfterWriteFaults):
// a step that creates a record and then calls out faults
// CALLOUT_UNCOMMITTED_WORK; nothing is sent, the record is rolled back, the
// failure is logged and the run answers as failed (Review Focus 8).
func TestScreenFlowCalloutAfterWrite(t *testing.T) {
	c := newFlowCalloutFixture(t)
	name := fmt.Sprintf("screen-after-write-%d", time.Now().UnixNano())
	seedAction(t, c.readFixture, "EchoWrite", echoScreenFlow(name), true)
	r := c.startScreen(t, "EchoWrite", "write")
	id := r["id"].(string)
	out := lvRequest(t, c.readFixture, "POST", savedRuns+"/"+id+"/next", nextBody(r, "abc"), 200).(map[string]any)
	if out["status"] != "failed" || out["screen"] != nil || c.requests() != 0 {
		t.Fatalf("%v, %d requests", out, c.requests())
	}
	code, body := c.query("SELECT Id FROM Account WHERE Name = '" + name + "'")
	if res, _ := body.(map[string]any); code != 200 || res["totalSize"] != float64(0) {
		t.Fatalf("the write was kept: %d %v", code, body)
	}
	if n := c.failures(t, "EchoWrite", "CALLOUT_UNCOMMITTED_WORK"); n != 1 {
		t.Fatalf("%d failures logged, want 1", n)
	}
	lvRequest(t, c.readFixture, "GET", savedRuns+"/"+id, nil, 404)
}

// TestScreenFlowCalloutCatalogChanged: a registration changed during the
// callout of a screen step faults CALLOUT_CATALOG_CHANGED; the run answers
// as failed and its row is deleted.
func TestScreenFlowCalloutCatalogChanged(t *testing.T) {
	c := newFlowCalloutFixture(t)
	seedAction(t, c.readFixture, "EchoScreen", echoScreenFlow(""), true)
	r := c.startScreen(t, "EchoScreen", "changed")
	id := r["id"].(string)
	c.setHook(func(int) error {
		return c.ownerChange("UPDATE sc_setup.external_service_registrations SET revision=revision+1 WHERE tenant_id=$1 AND name='Echo'")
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
	if n := scopedCount(t, c.s.pool, c.tenant, "SELECT count(*) FROM sc_flow.interviews WHERE tenant_id=$1 AND id=$2", c.tenant, id); n != 0 {
		t.Fatal("the failed run's row was kept")
	}
}
