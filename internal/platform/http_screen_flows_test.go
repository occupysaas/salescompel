package platform

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"salescompel/internal/mdapi"
)

const screenAPI = "candidate/screenFlows"
const probeRuns = screenAPI + "/Probe/runs"
const savedRuns = screenAPI + "/-/runs"

func screenProbeFile(t *testing.T, version string) string {
	t.Helper()
	data, err := os.ReadFile("../flow/testdata/screens/" + version + "/P72_Probe.flow-meta.xml")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func startHTTPProbe(t *testing.T, f readFixture, inputs map[string]any) map[string]any {
	t.Helper()
	return lvRequest(t, f, "POST", probeRuns, map[string]any{"requestId": "begin", "inputs": inputs}, 201).(map[string]any)
}

func TestScreenFlowHTTPJourney(t *testing.T) {
	fixture := newWriteFixture(t)
	f := fixture.readFixture
	f.h = NewHandlerWithOptions(f.s, "", Options{Now: func() time.Time { return fixture.now }})
	seedAction(t, f, "Probe", screenProbeFile(t, "v1"), true)
	f.profile("Standard User")
	r := startHTTPProbe(t, f, map[string]any{"recordId": f.account})
	path := savedRuns + "/" + r["id"].(string)
	step := func(action, screen string, answers map[string]any) {
		t.Helper()
		body := map[string]any{"revision": r["revision"]}
		if answers != nil {
			body["answers"] = answers
		}
		if action == "pause" {
			body["reason"] = "draft"
		}
		r = lvRequest(t, f, "POST", path+"/"+action, body, 200).(map[string]any)
		if screen != "" && (r["status"] != "running" || r["screen"].(map[string]any)["name"] != screen) {
			t.Fatal(action, r)
		}
	}
	if r["screen"].(map[string]any)["name"] != "S1" || r["recordId"] != f.account || r["changed"] != false || r["resumed"] != false {
		t.Fatal(r)
	}
	bad := lvRequest(t, f, "POST", path+"/next", map[string]any{"revision": r["revision"], "answers": map[string]any{"Num": 12, "Check": false}}, 400).(map[string]any)
	fields := bad["fields"].([]any)
	if bad["errorCode"] != "INVALID_ANSWERS" || len(fields) != 2 {
		t.Fatal(bad)
	}
	wantFields := []any{map[string]any{"field": "Txt", "code": "REQUIRED", "message": ""}, map[string]any{"field": "Num", "code": "RULE", "message": "P72 number must be under 10"}}
	if !reflect.DeepEqual(fields, wantFields) {
		t.Fatal(fields)
	}
	a := map[string]any{"Txt": "New account", "Check": false}
	step("next", "S2", a)
	step("previous", "S1", nil)
	step("next", "S2", a)
	step("pause", "", nil)
	if r["status"] != "paused" || r["resumed"] != false || r["screen"] != nil || !strings.Contains(stringJSON(r["pausedText"]), "P72 paused text") {
		t.Fatal(r)
	}
	expectFlowResponse(t, f, "GET", path, "", 200, r)
	list := lvRequest(t, f, "GET", savedRuns+"?status=paused", nil, 200).(map[string]any)["runs"].([]any)
	if len(list) != 1 {
		t.Fatal(list)
	}
	row := list[0].(map[string]any)
	if len(row) != 8 || row["id"] != r["id"] || row["revision"] != r["revision"] || row["flowName"] != "Probe" || row["flowLabel"] != r["flowLabel"] || row["reason"] != "draft" || row["recordId"] != f.account || row["updatedAt"] != fixture.now.Format(time.RFC3339) || row["expiresAt"] != fixture.now.AddDate(0, 0, 90).Format(time.RFC3339) {
		t.Fatal(row)
	}
	step("resume", "S2", nil)
	if r["resumed"] != true {
		t.Fatal(r)
	}
	expectFlowResponse(t, f, "GET", path, "", 200, r)
	row["revision"] = r["revision"]
	expectFlowResponse(t, f, "GET", savedRuns+"?status=paused", "", 200, map[string]any{"runs": list})
	step("next", "S3", nil)
	step("next", "", nil)
	if r["status"] != "finished" || r["resumed"] != false || r["screen"] != nil {
		t.Fatal(r)
	}
	lvRequest(t, f, "GET", path, nil, 404)
}

func TestScreenFlowHTTPStale(t *testing.T) {
	f := newReadFixture(t)
	seedAction(t, f, "Probe", screenProbeFile(t, "v1"), true)
	r := startHTTPProbe(t, f, nil)
	path := savedRuns + "/" + r["id"].(string)
	body := map[string]any{"revision": r["revision"], "answers": map[string]any{"Txt": "Account", "Check": false}}
	moved := lvRequest(t, f, "POST", path+"/next", body, 200)
	bad := lvRequest(t, f, "POST", path+"/next", body, 409).(map[string]any)
	if bad["errorCode"] != "STALE_REVISION" || !reflect.DeepEqual(bad["run"], moved) {
		t.Fatal(bad)
	}
	lvRequest(t, f, "DELETE", path, nil, 204)
	lvRequest(t, f, "GET", path, nil, 404)
}

func TestScreenFlowHTTPFailure(t *testing.T) {
	f := newReadFixture(t)
	xml := screenProbeFile(t, "v1")
	const read = "<recordLookups><name>ReadPrivate</name><object>Account</object><getFirstRecordOnly>true</getFirstRecordOnly><queriedFields>Name</queriedFields><storeOutputAutomatically>true</storeOutputAutomatically><connector><targetReference>S1</targetReference></connector></recordLookups>"
	xml = strings.Replace(xml, "<targetReference>S1</targetReference></connector></start>", "<targetReference>ReadPrivate</targetReference></connector></start>"+read, 1)
	xml = strings.Replace(xml, "<elementReference>Txt</elementReference>", "<stringValue></stringValue>", 1)
	seedAction(t, f, "Probe", xml, true)
	r := startHTTPProbe(t, f, nil)
	path := savedRuns + "/" + r["id"].(string)
	out := lvRequest(t, f, "POST", path+"/next", map[string]any{"revision": r["revision"], "answers": map[string]any{"Txt": "private answer", "Check": false}}, 200).(map[string]any)
	if out["status"] != "failed" || out["resumed"] != false || out["screen"] != nil || out["pausedText"] != nil {
		t.Fatal(out)
	}
	for _, key := range strings.Fields("id revision status flowLabel recordId changed resumed screen pausedText") {
		if _, ok := out[key]; !ok {
			t.Fatal("missing", key, out)
		}
	}
	if len(out) != 9 {
		t.Fatal(out)
	}
	items := lvRequest(t, f, "GET", flowFailuresPath, nil, 200).(map[string]any)["items"].([]any)
	if len(items) != 1 {
		t.Fatal(items)
	}
	log := items[0].(map[string]any)
	if log["source"] != "screen" || log["element"] != "Make" || log["message"] == "" {
		t.Fatal(log)
	}
	for _, secret := range []string{"Read fixture", f.account, "ReadPrivate", "private answer", log["element"].(string), log["message"].(string)} {
		if strings.Contains(stringJSON(out), secret) || strings.Contains(stringJSON(r), secret) {
			t.Fatalf("response contains %q", secret)
		}
	}
	lvRequest(t, f, "GET", path, nil, 404)
}

func TestScreenFlowHTTPMenu(t *testing.T) {
	f := newReadFixture(t)
	const plain = "<Flow><label>Visit</label><description>Describe visit</description><processType>Flow</processType><start/>"
	const input = "<variables><name>recordId</name><dataType>String</dataType><isInput>true</isInput></variables>"
	for name, variable := range map[string]string{"Probe": input, "Number": strings.Replace(input, "String", "Number", 1), "Collection": strings.Replace(input, "<isInput>", "<isCollection>true</isCollection><isInput>", 1), "Output": strings.ReplaceAll(input, "isInput", "isOutput"), "None": ""} {
		seedAction(t, f, name, plain+variable+"</Flow>", true)
	}
	seedAction(t, f, "Inactive", plain+input+"</Flow>", false)
	seedAction(t, f, "Action", strings.Replace(plain, "<processType>Flow", "<processType>AutoLaunchedFlow", 1)+input+"</Flow>", true)
	f.profile("Standard User")
	expectFlowResponse(t, f, "GET", screenAPI+"?recordId="+f.account, "", 200, map[string]any{"flows": []any{map[string]any{"name": "Probe", "label": "Visit", "description": "Describe visit"}}})
}

func TestScreenFlowHTTPInputs(t *testing.T) {
	f := newReadFixture(t)
	xml := screenProbeFile(t, "v1")
	var vars strings.Builder
	for _, v := range [][2]string{{"Count", "Number"}, {"When", "Date"}, {"Enabled", "Boolean"}, {"Output", "String"}} {
		fmt.Fprintf(&vars, "<variables><name>%s</name><dataType>%s</dataType><isInput>%t</isInput><isOutput>true</isOutput></variables>", v[0], v[1], v[0] != "Output")
	}
	vars.WriteString("<variables><name>Items</name><dataType>String</dataType><isInput>true</isInput><isCollection>true</isCollection></variables><variables><name>Acct</name><dataType>SObject</dataType><objectType>Account</objectType><isInput>true</isInput></variables>")
	xml = strings.NewReplacer("</Flow>", vars.String()+"</Flow>", "Record: {!recordId}", "{!Count} {!When} {!Enabled}").Replace(xml)
	seedAction(t, f, "Probe", xml, true)
	r := startHTTPProbe(t, f, map[string]any{"Count": "12", "When": "2026-12-19", "Enabled": "true"})
	intro := r["screen"].(map[string]any)["fields"].([]any)[0].(map[string]any)
	if !strings.Contains(stringJSON(intro["content"]), "12 December 19, 2026 true") {
		t.Fatal(intro)
	}
	for _, name := range strings.Fields("Output Unknown Items Acct Count Enabled When recordId") {
		arg := "bad"
		if name == "recordId" {
			arg = "x\x00y"
		}
		out := lvRequest(t, f, "POST", probeRuns, map[string]any{"requestId": "refused", "inputs": map[string]any{name: arg}}, 400)
		if code, _ := failure(out); code != "INVALID_INPUT" {
			t.Fatal(out)
		}
	}
	for _, body := range []string{`{}`, `{"requestId":"` + strings.Repeat("x", 1<<20) + `"}`} {
		code, out := f.do("POST", probeRuns, body, false)
		wantFailure(t, "bad start", code, out, 400, "INVALID_INPUT")
	}
	for _, rev := range []any{"1", nil, 1.5} {
		out := lvRequest(t, f, "POST", savedRuns+"/"+r["id"].(string)+"/next", map[string]any{"revision": rev}, 400)
		if code, _ := failure(out); code != "INVALID_INPUT" {
			t.Fatal(out)
		}
	}
}

func TestScreenFlowHTTPLookup(t *testing.T) {
	f := newWriteFixture(t)
	owner := f.newUser("screen-owner", "Standard User")
	setOWD(t, f, "Account", "None")
	v2 := screenProbeFile(t, "v2")
	start := strings.Index(v2, "<fields><name>Look</name>")
	lookup, _, _ := strings.Cut(v2[start:], "</fields>")
	xml := strings.Replace(screenProbeFile(t, "v1"), "<fields><name>Intro", lookup+"</fields><fields><name>Intro", 1)
	xml = strings.Replace(xml, "<processType>", "<runInMode>SystemModeWithoutSharing</runInMode><processType>", 1)
	seedAction(t, f.readFixture, "Probe", xml, true)
	for _, name := range []string{"Z_100%", "A_100%", "A0100x"} {
		lvRequest(t, owner, "POST", "sobjects/Account", map[string]string{"Name": name}, 201)
	}
	lvRequest(t, f.readFixture, "POST", "sobjects/Account", map[string]string{"Name": "Hidden_100%"}, 201)
	r := startHTTPProbe(t, owner, nil)
	path := savedRuns + "/" + r["id"].(string) + "/lookup"
	search := func(q string) []any {
		t.Helper()
		return lvRequest(t, owner, "GET", path+"?field=Look&q="+url.QueryEscape(q), nil, 200).(map[string]any)["records"].([]any)
	}
	for _, q := range []string{"_", "%"} {
		rows := search(q)
		if len(rows) != 2 {
			t.Fatal(q, rows)
		}
		for i, name := range []string{"A_100%", "Z_100%"} {
			row := rows[i].(map[string]any)
			if len(row) != 2 || row["name"] != name || row["id"] == "" {
				t.Fatal(row)
			}
		}
	}
	lvRequest(t, owner, "GET", path+"?field=Txt", nil, 400)
	lvRequest(t, f.readFixture, "GET", path+"?field=Look", nil, 404)
	var batch []map[string]any
	for i := range 21 {
		batch = append(batch, map[string]any{"attributes": map[string]string{"type": "Account"}, "Name": fmt.Sprintf("Batch %02d", 20-i)})
	}
	lvRequest(t, owner, "POST", "composite/sobjects", map[string]any{"records": batch, "allOrNone": true}, 200)
	rows := search("Batch")
	if len(rows) != 20 || rows[0].(map[string]any)["name"] != "Batch 00" || rows[19].(map[string]any)["name"] != "Batch 19" {
		t.Fatal(rows)
	}
	f.sqlAs(`UPDATE sc_setup.field_permissions SET permissions_read=false, permissions_edit=false WHERE tenant_id=$1 AND field='Contact.AccountId'`, f.tenant)
	f.sqlAs("UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1", f.tenant)
	if rows := search(""); len(rows) != 0 {
		t.Fatal(rows)
	}
	path = strings.TrimSuffix(path, "/lookup")
	lvRequest(t, owner, "POST", path+"/pause", map[string]any{"revision": r["revision"]}, 200)
	lvRequest(t, owner, "GET", path+"/lookup?field=Look", nil, 404)
	f.sqlAs("UPDATE sc_catalog.flow_definitions SET active_version=NULL WHERE tenant_id=$1", f.tenant)
	out := lvRequest(t, owner, "GET", path, nil, 409)
	if code, _ := failure(out); code != "FLOW_UNAVAILABLE" {
		t.Fatal(out)
	}
	lvRequest(t, owner, "GET", path+"/lookup?field=Look", nil, 404)
	lvRequest(t, owner, "DELETE", path, nil, 204)
}

func TestScreenFlowHTTPUnselectedLookup(t *testing.T) {
	f := newReadFixture(t)
	v2 := screenProbeFile(t, "v2")
	lookup, _, _ := strings.Cut(v2[strings.Index(v2, "<fields><name>Look</name>"):], "</fields>")
	lookup = strings.Replace(lookup, "<isRequired>true", "<isRequired>false", 1)
	xml := strings.Replace(screenProbeFile(t, "v1"), "<fields><name>Second", lookup+"</fields><fields><name>Second", 1)
	seedAction(t, f, "Probe", xml, true)
	r := startHTTPProbe(t, f, nil)
	path := savedRuns + "/" + r["id"].(string)
	step := func(action string, answers map[string]any, status int) map[string]any {
		t.Helper()
		reply := lvRequest(t, f, "POST", path+"/"+action, map[string]any{"revision": r["revision"], "answers": answers}, status).(map[string]any)
		if status == 200 {
			r = reply
		}
		return reply
	}
	lookupField := func() map[string]any {
		t.Helper()
		for _, field := range r["screen"].(map[string]any)["fields"].([]any) {
			if v := field.(map[string]any); v["name"] == "Look" {
				return v
			}
		}
		t.Fatal("missing lookup", r)
		return nil
	}
	first := map[string]any{"Txt": "Account", "Check": false}
	typed := map[string]any{"Look": "unselected text"}
	step("next", first, 200)
	for _, action := range []string{"pause", "previous"} {
		step("pause", map[string]any{"Look": f.account}, 200)
		step("resume", nil, 200)
		if look := lookupField(); look["value"] != f.account || look["valueLabel"] == "" {
			t.Fatal("missing selected record", look)
		}
		bad := step("next", typed, 400)
		want := []any{map[string]any{"code": "NO_RECORD", "field": "Look", "message": ""}}
		if bad["errorCode"] != "INVALID_ANSWERS" || !reflect.DeepEqual(bad["fields"], want) {
			t.Fatal(bad)
		}
		step(action, typed, 200)
		if action == "pause" {
			step("resume", nil, 200)
		} else {
			step("next", first, 200)
		}
		if look := lookupField(); look["value"] != nil || look["valueLabel"] != "" {
			t.Fatal(action, look)
		}
	}
}

func TestScreenFlowNotAnAction(t *testing.T) {
	f := newReadFixture(t)
	seedAction(t, f, "Probe", screenProbeFile(t, "v1"), true)
	expectFlowResponse(t, f, "GET", flowActionsPath, "", 200, map[string]any{"actions": []any{}})
	code, out := f.do("GET", flowActionsPath+"/Probe", "", false)
	wantFailure(t, "screen action", code, out, 400, "MISSING_RECORD")
}

func TestDeployScreenFlowActivates(t *testing.T) {
	f := newReadFixture(t)
	manifest := mdapi.Package{Version: "65.0", Types: []mdapi.PackageType{{Name: "Flow", Members: []string{"Probe"}}}}
	for _, v := range []string{"v1", "v2"} {
		xml := strings.Replace(screenProbeFile(t, v), "<status>Draft</status>", "<status>Active</status>", 1)
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for name, data := range map[string][]byte{"package.xml": manifest.Marshal(), "flows/Probe.flow": []byte(xml)} {
			w, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = w.Write(data); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.deployMetadata(t.Context(), f.tenant, f.user, b.Bytes(), false); err != nil {
			t.Fatal(err)
		}
		d := flowDetailOf(t, f, "Probe")
		if d["activeVersion"] != float64(1) {
			t.Fatal(v, d)
		}
		if v == "v2" {
			second := d["versions"].([]any)[1].(map[string]any)
			reasons := second["report"].(map[string]any)["reasons"].([]any)
			if second["status"] != "Inactive" || len(reasons) != 2 || !strings.Contains(stringJSON(reasons), "PasswordField") || !strings.Contains(stringJSON(reasons), "flowruntime:name") {
				t.Fatal(second)
			}
		}
	}
}

func TestScreenFlowHTTPStateLimit(t *testing.T) {
	f := newReadFixture(t)
	seedAction(t, f, "Probe", screenProbeFile(t, "v1"), true)
	r := startHTTPProbe(t, f, map[string]any{"recordId": "space-holder"})
	path := savedRuns + "/" + r["id"].(string)
	r = lvRequest(t, f, "POST", path+"/next", map[string]any{
		"revision": r["revision"], "answers": map[string]any{"Txt": "Account", "Check": false},
	}, 200).(map[string]any)
	// Simulate values accumulated over earlier steps. The existing state
	// fits, but saving the answer to Second would take it over 10 MiB.
	f.sqlAs(`UPDATE sc_flow.interviews SET state=replace(state,'space-holder',
		repeat('x', 10485760-octet_length(state))) WHERE tenant_id=$1 AND user_id=$2 AND id=$3`, f.tenant, f.user, r["id"])
	for _, op := range []string{"previous", "pause"} {
		out := lvRequest(t, f, "POST", path+"/"+op, map[string]any{
			"revision": r["revision"], "answers": map[string]any{"Second": strings.Repeat("a", 255)},
		}, 400)
		if code, _ := failure(out); code != "INVALID_INPUT" || strings.Contains(fmt.Sprint(out), "<") {
			t.Fatal(op, out)
		}
	}
	expectFlowResponse(t, f, "GET", path, "", 200, r)
}
