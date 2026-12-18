package platform

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
)

const flowActionsPath = "actions/custom/flow"

func seedAction(t *testing.T, f readFixture, name, content string, active bool) {
	t.Helper()
	ctx := t.Context()
	err := metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
		n, _, err := flow.AddVersion(ctx, tx, name, []byte(content), f.user)
		if err == nil && active {
			_, err = tx.Exec(ctx, "UPDATE sc_catalog.flow_definitions SET active_version=$3 WHERE tenant_id=$1 AND api_name=$2", f.tenant, name, n)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func expectFlowResponse(t *testing.T, f readFixture, method, path, payload string, status int, want any) {
	t.Helper()
	code, got := f.do(method, path, payload, false)
	if code != status || !reflect.DeepEqual(got, want) {
		t.Fatalf("%s %s: got %d %#v, want %d %#v", method, path, code, got, status, want)
	}
}

const actionXML = "<Flow><label>Action</label><processType>AutoLaunchedFlow</processType><start/></Flow>"

func TestFlowActionsList(t *testing.T) {
	f := newReadFixture(t)
	seedAction(t, f, "Bravo", actionXML, true)
	seedAction(t, f, "Alpha", actionXML, true)
	seedAction(t, f, "Alpha", strings.Replace(actionXML, "Action", "Draft", 1), false)
	seedAction(t, f, "Inactive", actionXML, false)
	seedAction(t, f, "Screen", strings.Replace(actionXML, "AutoLaunchedFlow", "Flow", 1), true)
	expectFlowResponse(t, f, "GET", "actions", "", 200, map[string]any{"standard": apiBase + "actions/standard", "custom": apiBase + "actions/custom"})
	expectFlowResponse(t, f, "GET", "actions/custom", "", 200, map[string]any{"flow": apiBase + flowActionsPath})
	var actions []any
	for _, name := range []string{"Alpha", "Bravo"} {
		actions = append(actions, map[string]any{"label": "Action", "name": name, "type": "FLOW", "url": apiBase + flowActionsPath + "/" + name})
	}
	expectFlowResponse(t, f, "GET", flowActionsPath, "", 200, map[string]any{"actions": actions})
}

func TestFlowActionDescribe(t *testing.T) {
	f := newReadFixture(t)
	probe, err := os.ReadFile("../flow/testdata/run/probe-logic.flow")
	if err != nil {
		t.Fatal(err)
	}
	seedAction(t, f, "P67_Probe", string(probe), true)
	log, err := os.ReadFile("../../compat/fixtures/plan-67/observation-log.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := bytes.Cut(log, []byte("### describe\n"))
	_, response, _ := bytes.Cut(section, []byte("HTTP/1.1 200\n"))
	var want any
	if err = json.NewDecoder(bytes.NewReader(response)).Decode(&want); err != nil {
		t.Fatal(err)
	}
	expectFlowResponse(t, f, "GET", flowActionsPath+"/P67_Probe", "", 200, want)
}

func TestFlowActionInvokeStatuses(t *testing.T) {
	f := newReadFixture(t)
	clock := time.Date(2026, 1, 17, 3, 4, 5, 0, time.UTC)
	f.h = NewHandlerWithOptions(f.s, "", Options{Now: func() time.Time { return clock }})
	xml := strings.Replace(actionXML, "<start/>", "<start/><variables><name>day</name><dataType>Date</dataType><isOutput>true</isOutput><value><elementReference>$Flow.CurrentDate</elementReference></value></variables>", 1)
	seedAction(t, f, "Active", xml, true)
	post := func(name, body string, status int) []any {
		t.Helper()
		code, got := f.do("POST", flowActionsPath+"/"+name, body, false)
		rows, ok := got.([]any)
		if code != status || !ok {
			t.Fatalf("%s: %d %v", name, code, got)
		}
		return rows
	}
	failure := func(name, code, msg string, outputs any) any {
		return map[string]any{"actionName": name, "errors": []any{map[string]any{"statusCode": code, "message": msg, "fields": []any{}}}, "expectedError": false, "invocationId": nil, "isSuccess": false, "outcome": nil, "outputValues": outputs, "sortOrder": float64(-1), "version": float64(1)}
	}
	errOut := map[string]any{"Flow__InterviewStatus": "Error"}
	invalid := failure("Active", "INVALID_INPUT", `The flow doesn't have a variable with the name "bad", or the variable isn't available for input.`, nil)
	rows := post("Active", `{"inputs":[{"bad":true},{}]}`, 200)
	if len(rows) != 2 || !reflect.DeepEqual(rows[0], invalid) {
		t.Fatal(rows)
	}
	success := rows[1].(map[string]any)
	outputs := success["outputValues"].(map[string]any)
	guid, _ := outputs["Flow__InterviewGuid"].(string)
	if !regexp.MustCompile(`^[0-9a-f]{39}-[0-9a-f]{4}$`).MatchString(guid) || success["isSuccess"] != true || success["errors"] != nil || outputs["day"] != "2026-01-17" || outputs["Flow__InterviewStatus"] != "Finished" {
		t.Fatal(success)
	}
	if got := post("Active", `{"inputs":[{"bad":true}]}`, 400); !reflect.DeepEqual(got, []any{invalid}) {
		t.Fatal(got)
	}
	if got := post("Active", `{"inputs":[]}`, 200); !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got)
	}
	seedAction(t, f, "Inactive", actionXML, false)
	seedAction(t, f, "Trigger", strings.Replace(actionXML, "<start/>", "<start><triggerType>RecordBeforeSave</triggerType></start>", 1), true)
	seedAction(t, f, "Screen", strings.Replace(actionXML, "AutoLaunchedFlow", "Flow", 1), true)
	for _, name := range []string{"Unknown", "Inactive", "Trigger", "Screen"} {
		expectFlowResponse(t, f, "GET", flowActionsPath+"/"+name, "", 400, []any{map[string]any{"errorCode": "MISSING_RECORD", "message": "Action name not found: " + name}})
		got := post(name, `{"inputs":[{},{}]}`, 400)
		if !reflect.DeepEqual(got, []any{failure(name, "MISSING_RECORD", "Action name not found: "+name, nil)}) {
			t.Fatal(got)
		}
	}
	seedAction(t, f, "Broken", strings.Replace(actionXML, "<start/>", "<start/><assignments><name>A</name><first/><last/></assignments>", 1), true)
	const compileMessage = "The flow can't run: first isn't supported in flows yet; last isn't supported in flows yet"
	expectFlowResponse(t, f, "GET", flowActionsPath+"/Broken", "", 400, []any{map[string]any{"errorCode": "UNKNOWN_EXCEPTION", "message": compileMessage}})
	expectFlowResponse(t, f, "POST", flowActionsPath+"/Broken", `{"inputs":[]}`, 200, []any{})
	broken := failure("Broken", "UNKNOWN_EXCEPTION", compileMessage, errOut)
	if got := post("Broken", `{"inputs":[{},{}]}`, 400); !reflect.DeepEqual(got, []any{broken, broken}) {
		t.Fatal(got)
	}
	accepted := post("Active", `{"inputs":[`+strings.Repeat("{},", 1999)+`{}]}`, 200)
	if len(accepted) != 2000 {
		t.Fatal(len(accepted))
	}
	for i, row := range accepted {
		if row.(map[string]any)["isSuccess"] != true {
			t.Fatal(i, row)
		}
	}
	got := post("Active", `{"inputs":[`+strings.Repeat("{},", 2000)+`{}]}`, 400)
	if len(got) != 2001 {
		t.Fatal(len(got))
	}
	want := failure("Active", "UNKNOWN_EXCEPTION", "Cannot specify more than 2000 requests", errOut)
	for i, r := range got {
		if !reflect.DeepEqual(r, want) {
			t.Fatal(i, r)
		}
	}
}

func TestFlowActionBadBody(t *testing.T) {
	f := newReadFixture(t)
	for _, body := range []string{"", "{", `{}`, `{"inputs":null}`, `{"inputs":{}}`, `{"inputs":[null]}`, `{"inputs":[3]}`} {
		expectFlowResponse(t, f, "POST", flowActionsPath+"/Active", body, 400, []any{map[string]any{"errorCode": "BAD_REQUEST", "message": "Invalid Request Body"}})
	}
}

func TestFlowActionDescribeResourceTypes(t *testing.T) {
	f := newReadFixture(t)
	var variables strings.Builder
	for _, v := range []struct{ name, kind, options string }{
		{"amount", "Currency", ""}, {"day", "Date", ""}, {"moment", "DateTime", ""},
		{"accounts", "SObject", "<objectType>Account</objectType><isCollection>true</isCollection>"},
	} {
		variables.WriteString("<variables><name>" + v.name + "</name><dataType>" + v.kind + "</dataType>" + v.options + "<isInput>true</isInput><isOutput>true</isOutput></variables>")
	}
	seedAction(t, f, "Types", strings.Replace(actionXML, "</Flow>", variables.String()+"</Flow>", 1), true)
	code, body := f.do("GET", flowActionsPath+"/Types", "", false)
	if code != 200 {
		t.Fatal(code, body)
	}
	describe := body.(map[string]any)
	for _, side := range []string{"inputs", "outputs"} {
		params := describe[side].([]any)
		for i, want := range []string{"SOBJECT", "DOUBLE", "DATE", "DATETIME"} {
			param := params[i].(map[string]any)
			if param["type"] != want {
				t.Fatal(side, param)
			}
		}
		objKey := "sObjectType"
		if side == "outputs" {
			objKey = "sobjectType"
		}
		accounts := params[0].(map[string]any)
		if accounts[objKey] != "Account" || accounts["maxOccurs"] != float64(-1) {
			t.Fatal(side, accounts)
		}
	}
	for _, path := range []string{"actions/custom", flowActionsPath, flowActionsPath + "/Types"} {
		if code, body := f.do("DELETE", path, "", false); code != 405 {
			t.Fatal(path, code, body)
		}
	}
}

func TestFlowActionTenantIsolation(t *testing.T) {
	a, b := newReadFixture(t), newReadFixture(t)
	seedAction(t, a, "Shared_Name", actionXML, true)
	seedAction(t, b, "Own", actionXML, true)
	if code, got := a.do("GET", flowActionsPath+"/Shared_Name", "", false); code != 200 {
		t.Fatal(code, got)
	}
	expectFlowResponse(t, b, "GET", flowActionsPath+"/Shared_Name", "", 400, []any{map[string]any{"errorCode": "MISSING_RECORD", "message": "Action name not found: Shared_Name"}})
	code, got := b.do("POST", flowActionsPath+"/Shared_Name", `{"inputs":[{}]}`, false)
	rows, _ := got.([]any)
	if code != 400 || len(rows) != 1 || rows[0].(map[string]any)["errors"].([]any)[0].(map[string]any)["statusCode"] != "MISSING_RECORD" {
		t.Fatal(code, got)
	}
	expectFlowResponse(t, b, "GET", flowActionsPath, "", 200, map[string]any{"actions": []any{map[string]any{"label": "Action", "name": "Own", "type": "FLOW", "url": apiBase + flowActionsPath + "/Own"}}})
}
