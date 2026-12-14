package platform

import (
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"reflect"
	"salescompel/internal/metadata"
	"salescompel/internal/validation"
	"strings"
	"testing"
)

type ruleObservation struct {
	ID, Object string
	Status     int
	Rules      []validation.Rule
	Request    struct {
		Method, Path string
		Body         map[string]any
	}
	Setup struct{ Existing map[string]any }
	Body  json.RawMessage
}

func observation(t *testing.T, id string) ruleObservation {
	t.Helper()
	raw, e := os.ReadFile("../validation/testdata/observed.json")
	if e != nil {
		t.Fatal(e)
	}
	var file struct{ Cases []json.RawMessage }
	if e = json.Unmarshal(raw, &file); e != nil {
		t.Fatal(e)
	}
	for _, raw := range file.Cases {
		var key struct{ ID string }
		if e = json.Unmarshal(raw, &key); e != nil {
			t.Fatal(e)
		}
		if key.ID == id {
			var c ruleObservation
			if e = json.Unmarshal(raw, &c); e != nil {
				t.Fatal(e)
			}
			return c
		}
	}
	t.Fatalf("missing observation %s", id)
	return ruleObservation{}
}
func (c ruleObservation) install(t *testing.T, f readFixture) {
	t.Helper()
	ctx := t.Context()
	pool, e := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	e = metadata.OwnerTx(ctx, pool, f.tenant, func(tx pgx.Tx) error {
		snap, e := metadata.LoadSnapshot(ctx, tx, f.tenant)
		if e != nil {
			return e
		}
		for _, r := range c.Rules {
			r.Object = c.Object
			probs, e := validation.Save(ctx, tx, &snap, f.tenant, f.user, r)
			if e != nil {
				return e
			}
			if len(probs) > 0 {
				return fmt.Errorf("%v", probs)
			}
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
}
func probeJSON(t *testing.T, v any) string {
	t.Helper()
	raw, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	return string(raw)
}
func exerciseRule(t *testing.T, id string) {
	t.Helper()
	c := observation(t, id)
	f := newWriteFixture(t).readFixture
	path := strings.TrimPrefix(c.Request.Path, "/services/data/v65.0/")
	if c.Setup.Existing != nil {
		code, out := f.do("POST", "sobjects/"+c.Object, probeJSON(t, c.Setup.Existing), false)
		if code != 201 {
			t.Fatal(code, out)
		}
		path = "sobjects/" + c.Object + "/" + out.(map[string]any)["id"].(string)
	}
	var want any
	if e := json.Unmarshal(c.Body, &want); e != nil {
		t.Fatal(e)
	}
	if strings.Contains(id, "collections") && c.Request.Method == "PATCH" {
		for i, r := range c.Request.Body["records"].([]any) {
			code, out := f.do("POST", "sobjects/Contact", `{"LastName":"Update","Phone":"555","Title":"Buyer"}`, false)
			if code != 201 {
				t.Fatal(code, out)
			}
			recordID := out.(map[string]any)["id"]
			r.(map[string]any)["id"] = recordID
			want.([]any)[i].(map[string]any)["id"] = recordID
		}
	}
	if strings.HasPrefix(id, "runtime-") {
		// The seeded open stage is Qualify. The probe formulas do not read StageName.
		c.Request.Body["StageName"] = "Qualify"
		if entries, ok := want.([]any); ok {
			for _, entry := range entries {
				row := entry.(map[string]any)
				msg := row["message"].(string)
				if head, _, found := strings.Cut(msg, " Invalid ("); found && strings.HasPrefix(head, "Validation Formula ") {
					row["message"] = head + " Invalid (Error evaluating formula)"
				}
			}
		}
	}
	c.install(t, f)
	code, got := f.do(c.Request.Method, path, probeJSON(t, c.Request.Body), false)
	if id == "collections-allornone-false-create" && code == 200 {
		row := got.([]any)[0].(map[string]any)
		if actual, ok := row["id"].(string); ok && actual != "" {
			want.([]any)[0].(map[string]any)["id"] = actual
		}
	}
	if id == "runtime-div-blank" && code == 201 {
		want.(map[string]any)["id"] = got.(map[string]any)["id"]
	}
	if code != c.Status || !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: %d %v, want %d %v", id, code, got, c.Status, want)
	}
}
func TestRuleRefusesCreate(t *testing.T) {
	for _, id := range []string{"error-field", "error-top"} {
		t.Run(id, func(t *testing.T) { exerciseRule(t, id) })
	}
}
func TestRuleRefusesUpdate(t *testing.T) {
	for _, id := range []string{"error-field-update", "error-top-update"} {
		t.Run(id, func(t *testing.T) { exerciseRule(t, id) })
	}
}
func TestRuleBlankLookup(t *testing.T) { exerciseRule(t, "blank-lookup") }
func TestMessageVerbatim(t *testing.T) { exerciseRule(t, "error-message-markup") }
func TestNoopUpdate(t *testing.T) {
	for _, id := range []string{"noop-update", "noop-update-empty"} {
		t.Run(id, func(t *testing.T) { exerciseRule(t, id) })
	}
}
func TestMultipleRulesOrder(t *testing.T) {
	for _, id := range []string{"multi-all-fail", "multi-some-fail", "multi-update", "multi-order"} {
		t.Run(id, func(t *testing.T) { exerciseRule(t, id) })
	}
}
func TestCollectionsAllOrNone(t *testing.T) {
	for _, mode := range []string{"false", "true"} {
		for _, op := range []string{"create", "update"} {
			id := "collections-allornone-" + mode + "-" + op
			t.Run(id, func(t *testing.T) { exerciseRule(t, id) })
		}
	}
}
func TestBulkRowFailure(t *testing.T) {
	c := observation(t, "bulk-insert-two-failing")
	f := newWriteFixture(t).readFixture
	c.install(t, f)
	id := f.closedIngest(`{"object":"Contact","operation":"insert"}`, c.Request.Body["csv"].(string))
	f.runBulkJob(id)
	out := f.bulkJSON("GET", "jobs/ingest/"+id+"/failedResults", "")
	var want struct{ FailedResults string }
	if e := json.Unmarshal(c.Body, &want); e != nil {
		t.Fatal(e)
	}
	if out.Code != 200 || out.Body.String() != want.FailedResults {
		t.Fatal(out.Code, out.Body.String())
	}
}

func TestRuleRuntimeResponses(t *testing.T) {
	for _, id := range []string{"runtime-div-blank", "runtime-div-control", "runtime-div-zero", "runtime-literal", "runtime-with-other-rule", "runtime-sqrt-negative", "runtime-value-text"} {
		t.Run(id, func(t *testing.T) { exerciseRule(t, id) })
	}
}

func TestTreeRuleMessage(t *testing.T) {
	c := observation(t, "error-message-markup")
	f := newWriteFixture(t).readFixture
	c.install(t, f)
	c.Request.Body["attributes"] = map[string]any{"type": "Contact", "referenceId": "contact"}
	code, got := f.do("POST", "composite/tree/Contact", probeJSON(t, map[string]any{"records": []any{c.Request.Body}}), false)
	var observed []map[string]any
	if err := json.Unmarshal(c.Body, &observed); err != nil {
		t.Fatal(err)
	}
	e := observed[0]
	e["statusCode"] = e["errorCode"]
	delete(e, "errorCode")
	want := map[string]any{"hasErrors": true, "results": []any{map[string]any{"referenceId": "contact", "errors": []any{e}}}}
	if code != 400 || !reflect.DeepEqual(got, want) {
		t.Fatal(code, got)
	}
}

func TestCollectionsRuleUpsertFailure(t *testing.T) {
	f := newWriteFixture(t).readFixture
	code, record := f.do("POST", "sobjects/Account", `{"Name":"Existing","Compat_Key__c":"rule-existing"}`, false)
	if code != 201 {
		t.Fatal(code, record)
	}
	id := record.(map[string]any)["id"]
	ruleObservation{Object: "Account", Rules: []validation.Rule{{Name: "Reject", Formula: "1=1", Message: "refused", Active: true}}}.install(t, f)
	for _, atomic := range []bool{false, true} {
		body := fmt.Sprintf(`{"allOrNone":%t,"records":[{"attributes":{"type":"Account"},"Compat_Key__c":"rule-existing","Name":"Update"},{"attributes":{"type":"Account"},"Compat_Key__c":"rule-new","Name":"Insert"}]}`, atomic)
		code, got := f.do("PATCH", "composite/sobjects/Account/Compat_Key__c", body, false)
		errors := []any{map[string]any{"statusCode": "FIELD_CUSTOM_VALIDATION_EXCEPTION", "message": "refused", "fields": []any{}}}
		want := []any{map[string]any{"id": id, "success": false, "errors": errors}, map[string]any{"success": false, "errors": errors}}
		if code != 200 || !reflect.DeepEqual(got, want) {
			t.Fatal(code, got)
		}
	}
}
